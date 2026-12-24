// Package geo 离线 IP 定位：ip2region xdb（IP→地域串）+ 内嵌城市坐标表
// （地域串→城市坐标 / 国家主要城市列表）。运行期零外呼、访客 IP 不出本机
// （自托管隐私立场；数据源与更新方式见 data/README-GEO.md）。
//
// 地域串实测格式（xdb v3，5 段 '|' 分隔）：
//
//	国内：中国|福建省|福州市|中国电信|CN      直辖市：中国|北京市|北京市|腾讯|CN
//	国外：Australia|Victoria|Melbourne|0|AU   无城市：United States|California|0|Google LLC|US
//	保留：Reserved|Reserved|Reserved|0|0      （私网/回环/组播/CGNAT 等）
//
// 定位结果三态：city（定位到城市，含坐标）/ country（只到国家，返回主要城市列表
// 供前端逐城展示天气）/ unknown（私网、库无数据、IPv6 等——前端降级为手动选城市）。
package geo

import (
	_ "embed"
	"encoding/json"
	"net"
	"strings"
	"sync"
)

//go:embed data/cn_cities.json
var cnCitiesJSON []byte

//go:embed data/cn_provinces.json
var cnProvincesJSON []byte

//go:embed data/world.json
var worldJSON []byte

// Place 一个可定位的地点（城市坐标）。Name 为展示名：国内用 ip2region 原始城市名
// （「福州市」），国外用坐标表中文名（「墨尔本」），省会回退时用真实城市名。
type Place struct {
	Name string  `json:"name"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
}

type CountryInfo struct {
	Code string `json:"code"`
	Name string `json:"name"` // 中文国名（展示用）
	En   string `json:"en"`
}

// Result 定位结果。Mode: city | country | unknown。
type Result struct {
	Mode     string       `json:"mode"`
	IP       string       `json:"ip"` // 回显调用者自己的 IP（排查定位偏差用，无隐私外泄）
	Province string       `json:"province,omitempty"`
	City     *Place       `json:"city,omitempty"`
	Country  *CountryInfo `json:"country,omitempty"`
	Cities   []Place      `json:"cities,omitempty"` // country 模式：主要城市列表（含首都）
	Raw      string       `json:"raw,omitempty"`    // xdb 原始地域串（调试用）
}

type cnCity struct {
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	Province string  `json:"province"`
}

type worldCity struct {
	En  string  `json:"en"`
	Zh  string  `json:"zh"`
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

type worldCountry struct {
	En     string      `json:"en"`
	Name   string      `json:"name"`
	Cities []worldCity `json:"cities"`
}

const (
	ModeCity    = "city"
	ModeCountry = "country"
	ModeUnknown = "unknown"
)

var (
	initOnce sync.Once
	initErr  error
	db       *xdbV4
	cnCities map[string]cnCity
	cnProv   map[string]string
	world    map[string]worldCountry
)

// Init 加载 xdb 与坐标表（main 启动时调用一次；失败不崩站，定位全部降级 unknown）。
// Locate 内部也有 sync.Once 兜底，测试可直接调用。
func Init() error {
	initOnce.Do(doInit)
	return initErr
}

func doInit() {
	db, initErr = loadV4()
	if initErr != nil {
		return
	}
	if initErr = json.Unmarshal(cnCitiesJSON, &cnCities); initErr != nil {
		return
	}
	if initErr = json.Unmarshal(cnProvincesJSON, &cnProv); initErr != nil {
		return
	}
	if initErr = json.Unmarshal(worldJSON, &world); initErr != nil {
		return
	}
}

// Err 返回最近一次 Init 的错误（main 记日志用）。
func Err() error {
	initOnce.Do(doInit)
	return initErr
}

// Locate 解析 IP → 定位结果。任何不确定因素（私网/IPv6/库无数据/表缺失）都安全
// 落到 unknown，绝不 panic。
func Locate(ipStr string) Result {
	initOnce.Do(doInit)
	res := Result{Mode: ModeUnknown, IP: ipStr}
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil || initErr != nil {
		return res
	}
	// 私网/回环/链路本地/未指定：xdb 也会给 Reserved，显式短路省一次查找
	if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
		return res
	}
	region, ok := db.search(ip)
	if !ok || region == "" {
		return res
	}
	res.Raw = region
	parts := strings.Split(region, "|")
	get := func(i int) string {
		if i < len(parts) {
			return strings.TrimSpace(parts[i])
		}
		return ""
	}
	country, sub, city, iso := get(0), get(1), get(2), get(4)
	if city == "0" {
		city = ""
	}
	// 保留地址/无 ISO 码：unknown
	if country == "" || country == "Reserved" || iso == "" || iso == "0" {
		return res
	}
	// 中国（含港澳台）分支
	if iso == "CN" || iso == "TW" || iso == "HK" || iso == "MO" || country == "中国" {
		return resolveCN(res, sub, city)
	}
	return resolveWorld(res, iso, country, sub, city)
}

// resolveCN 国内定位：城市表命中 → 城市模式；未命中 → 省会坐标回退（显示真实城市名）；
// 省份也认不出 → unknown。Mode 显式从 unknown 起步，不依赖调用方初值（函数自含）。
func resolveCN(res Result, sub, city string) Result {
	res.Mode = ModeUnknown
	provKey := normCNProv(sub)
	if city != "" {
		if c, hit := cnCities[normCNCity(city)]; hit {
			res.Mode = ModeCity
			res.Province = provKey
			res.City = &Place{Name: city, Lat: c.Lat, Lon: c.Lon}
			return res
		}
	}
	// 省会回退：坐标用省会、展示名保留真实城市（「渭南市」显示但按西安坐标取天气）
	if provKey != "" {
		if capName, hit := cnProv[provKey]; hit {
			if c, hit2 := cnCities[capName]; hit2 {
				name := city
				if name == "" {
					name = capName
				}
				res.Mode = ModeCity
				res.Province = provKey
				res.City = &Place{Name: name, Lat: c.Lat, Lon: c.Lon}
				return res
			}
		}
	}
	return res
}

// resolveWorld 国外定位：表内城市命中 → 城市模式；否则国家模式（主要城市列表）。
// 城市缺失时回退用 region 字段匹配（日本数据常见 region=都道府县、city=0，
// 如 Japan|Tokyo|0 —— Tokyo 即城市）。ISO 码不在表内时按英文国名反查一次。
// Mode 显式从 unknown 起步，不依赖调用方初值（函数自含）。
func resolveWorld(res Result, iso, country, sub, city string) Result {
	res.Mode = ModeUnknown
	wc, hit := world[iso]
	if !hit {
		for code, w := range world {
			if strings.EqualFold(w.En, country) {
				wc, hit, iso = w, true, code
				break
			}
		}
	}
	if !hit {
		return res
	}
	res.Country = &CountryInfo{Code: iso, Name: wc.Name, En: wc.En}
	// 城市候选：city 优先，region 回退（日本等数据 city=0 时 region 即城市；
	// 州名如 California 不在城市表中，自然落到国家模式，无误伤）
	for _, cand := range []string{city, sub} {
		if cand == "" {
			continue
		}
		for _, c := range wc.Cities {
			if strings.EqualFold(c.En, cand) {
				res.Mode = ModeCity
				res.Province = sub // 邦/州原名保留（英文），前端 city 模式不强制展示
				res.City = &Place{Name: c.Zh, Lat: c.Lat, Lon: c.Lon}
				return res
			}
		}
	}
	// 国家模式：返回该国主要城市列表（首都恒为首项）
	res.Mode = ModeCountry
	for _, c := range wc.Cities {
		res.Cities = append(res.Cities, Place{Name: c.Zh, Lat: c.Lat, Lon: c.Lon})
	}
	return res
}

// normCNCity 城市名归一化：福州市→福州、北京市→北京、阿里地区→阿里、呼伦贝尔市→呼伦贝尔。
// 自治州简称（湘西）原样保留。
func normCNCity(s string) string {
	s = strings.TrimSuffix(strings.TrimSpace(s), "市")
	for _, suf := range []string{"地区", "盟", "自治州"} {
		if strings.HasSuffix(s, suf) && len([]rune(s)) > len([]rune(suf)) {
			return strings.TrimSuffix(s, suf)
		}
	}
	return s
}

// normCNProv 省份归一化：福建省→福建、北京市→北京、内蒙古自治区→内蒙古、
// 广西壮族自治区→广西、新疆（数据源对自治区用短称）→新疆、特别行政区→港/澳核心名。
func normCNProv(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, "省")
	s = strings.TrimSuffix(s, "市")
	for _, suf := range []string{"壮族自治区", "回族自治区", "维吾尔自治区", "自治区", "特别行政区"} {
		if strings.HasSuffix(s, suf) && len([]rune(s)) > len([]rune(suf)) {
			return strings.TrimSuffix(s, suf)
		}
	}
	return s
}