package geo

import (
	"net"
	"strings"
	"testing"
)

func approx(a, b float64) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d < 0.5 // 天气用途坐标精度 ±0.5° 足够
}

// TestInit 数据表完整性：加载成功、规模达标、引用闭合（省会必在城市表、每国必有首都）。
func TestInit(t *testing.T) {
	if err := Init(); err != nil {
		t.Fatalf("geo init: %v", err)
	}
	if len(cnCities) < 70 {
		t.Errorf("cnCities 过小: %d（应 ≥70）", len(cnCities))
	}
	if len(world) < 150 {
		t.Errorf("world 过小: %d（应 ≥150 国）", len(world))
	}
	for prov, capName := range cnProv {
		if _, ok := cnCities[capName]; !ok {
			t.Errorf("cnProv[%s]=%s 不在 cnCities 中", prov, capName)
		}
	}
	for code, wc := range world {
		if len(wc.Cities) == 0 {
			t.Errorf("world[%s] 无城市", code)
		}
		if wc.Name == "" || wc.En == "" {
			t.Errorf("world[%s] 国名缺失", code)
		}
	}
}

// TestSpotCoords 全量坐标审计：4 直辖市 + 27 省会 + 重点城市逐一核对参考坐标
// （防生成错配——Open-Meteo 库有同名乡镇/异地陷阱，MANUAL 兜底值也在此受审）。
func TestSpotCoords(t *testing.T) {
	Init()
	cnSpot := map[string][2]float64{
		// 直辖市
		"北京": {39.90, 116.40}, "上海": {31.23, 121.47}, "天津": {39.34, 117.36}, "重庆": {29.56, 106.55},
		// 省会/首府
		"石家庄": {38.04, 114.51}, "太原": {37.87, 112.55}, "呼和浩特": {40.84, 111.75}, "沈阳": {41.80, 123.43},
		"长春": {43.89, 125.32}, "哈尔滨": {45.80, 126.53}, "南京": {32.06, 118.80}, "杭州": {30.27, 120.15},
		"合肥": {31.82, 117.23}, "福州": {26.07, 119.30}, "南昌": {28.68, 115.86}, "济南": {36.65, 117.12},
		"郑州": {34.75, 113.63}, "武汉": {30.59, 114.31}, "长沙": {28.23, 112.94}, "广州": {23.13, 113.26},
		"南宁": {22.82, 108.32}, "海口": {20.03, 110.33}, "成都": {30.57, 104.06}, "贵阳": {26.65, 106.63},
		"昆明": {25.04, 102.71}, "拉萨": {29.65, 91.14}, "西安": {34.34, 108.94}, "兰州": {36.06, 103.83},
		"西宁": {36.62, 101.78}, "银川": {38.49, 106.23}, "乌鲁木齐": {43.83, 87.62},
		// 重点非省会
		"深圳": {22.54, 114.06}, "大连": {38.91, 121.61}, "青岛": {36.07, 120.38}, "宁波": {29.87, 121.55},
		"厦门": {24.48, 118.08}, "苏州": {31.30, 120.62}, "佛山": {23.02, 113.12}, "澳门": {22.19, 113.55},
	}
	for name, want := range cnSpot {
		c, ok := cnCities[name]
		if !ok {
			t.Errorf("cnCities 缺 %s", name)
			continue
		}
		if !approx(c.Lat, want[0]) || !approx(c.Lon, want[1]) {
			t.Errorf("%s 坐标可疑: (%.4f,%.4f) 期望≈(%.2f,%.2f)", name, c.Lat, c.Lon, want[0], want[1])
		}
	}
	worldSpot := map[string][2]float64{
		"US": {38.90, -77.04}, "JP": {35.68, 139.69}, "GB": {51.51, -0.13},
		"AU": {-35.28, 149.13}, "DE": {52.52, 13.40}, "FR": {48.86, 2.35},
		"IN": {28.61, 77.21}, "RU": {55.75, 37.62}, "BR": {-15.79, -47.88},
		"CA": {45.42, -75.70}, "KR": {37.57, 126.98}, "SG": {1.35, 103.82},
	}
	for code, want := range worldSpot {
		wc, ok := world[code]
		if !ok {
			t.Errorf("world 缺 %s", code)
			continue
		}
		c := wc.Cities[0]
		if !approx(c.Lat, want[0]) || !approx(c.Lon, want[1]) {
			t.Errorf("%s 首都 %s 坐标可疑: (%.4f,%.4f) 期望≈(%.2f,%.2f)", code, c.En, c.Lat, c.Lon, want[0], want[1])
		}
	}
	// 美国主要城市必须在列（需求例证：美国 IP → 多城列表）
	us := world["US"]
	for _, want := range []string{"纽约", "洛杉矶", "芝加哥"} {
		found := false
		for _, c := range us.Cities {
			if c.Zh == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("world[US] 缺主要城市 %s", want)
		}
	}
	// 印度班加罗尔（ALIAS Bengaluru 生效验证）
	for _, c := range world["IN"].Cities {
		if c.Zh == "班加罗尔" {
			return
		}
	}
	t.Error("world[IN] 缺班加罗尔（Bengaluru 别名未生效）")
}

func TestNorm(t *testing.T) {
	cityCases := [][2]string{
		{"福州市", "福州"}, {"北京市", "北京"}, {"阿里地区", "阿里"}, {"湘西", "湘西"},
		{"呼伦贝尔市", "呼伦贝尔"}, {"上海市", "上海"}, {" Toronto", "Toronto"},
	}
	for _, c := range cityCases {
		if got := normCNCity(c[0]); got != c[1] {
			t.Errorf("normCNCity(%q)=%q want %q", c[0], got, c[1])
		}
	}
	provCases := [][2]string{
		{"福建省", "福建"}, {"北京市", "北京"}, {"内蒙古自治区", "内蒙古"}, {"广西壮族自治区", "广西"},
		{"新疆", "新疆"}, {"新疆维吾尔自治区", "新疆"}, {"西藏自治区", "西藏"},
		{"宁夏回族自治区", "宁夏"}, {"澳门特别行政区", "澳门"},
	}
	for _, c := range provCases {
		if got := normCNProv(c[0]); got != c[1] {
			t.Errorf("normCNProv(%q)=%q want %q", c[0], got, c[1])
		}
	}
}

func TestResolveCN(t *testing.T) {
	Init()
	// 城市表直接命中
	r := resolveCN(Result{}, "福建省", "福州市")
	if r.Mode != ModeCity || r.City == nil || r.City.Name != "福州市" {
		t.Fatalf("福州 direct hit: %+v", r)
	}
	// 表外城市 → 省会坐标回退、显示真实城市名
	r = resolveCN(Result{}, "陕西省", "渭南市")
	if r.Mode != ModeCity || r.City == nil || r.City.Name != "渭南市" {
		t.Fatalf("渭南 fallback: %+v", r)
	}
	xian := cnCities["西安"]
	if !approx(r.City.Lat, xian.Lat) || !approx(r.City.Lon, xian.Lon) {
		t.Errorf("渭南应使用西安坐标: got (%.2f,%.2f) want (%.2f,%.2f)", r.City.Lat, r.City.Lon, xian.Lat, xian.Lon)
	}
	// 直辖市（省=市=北京市）
	r = resolveCN(Result{}, "北京市", "北京市")
	if r.Mode != ModeCity || r.City == nil || r.City.Name != "北京市" {
		t.Fatalf("直辖市: %+v", r)
	}
	// 省份也认不出 → unknown
	r = resolveCN(Result{}, "未知省", "某市")
	if r.Mode != ModeUnknown {
		t.Errorf("未知省应为 unknown: %+v", r)
	}
}

func TestResolveWorld(t *testing.T) {
	Init()
	// 国家模式（无城市）：美国 → 首都置顶的主要城市列表
	r := resolveWorld(Result{}, "US", "United States", "California", "")
	if r.Mode != ModeCountry || r.Country == nil || r.Country.Name != "美国" {
		t.Fatalf("US country mode: %+v", r)
	}
	if len(r.Cities) < 5 || r.Cities[0].Name != "华盛顿" {
		t.Errorf("US cities 异常: %+v", r.Cities)
	}
	// 城市命中：澳大利亚 墨尔本
	r = resolveWorld(Result{}, "AU", "Australia", "Victoria", "Melbourne")
	if r.Mode != ModeCity || r.City == nil || r.City.Name != "墨尔本" {
		t.Fatalf("Melbourne city mode: %+v", r)
	}
	// 表外城市 → 降级国家模式（知道国家就给国家列表）
	r = resolveWorld(Result{}, "AU", "Australia", "Victoria", "Nowheresville")
	if r.Mode != ModeCountry || len(r.Cities) < 4 {
		t.Errorf("表外城市应降级 country: %+v", r)
	}
	// ISO 缺失时按英文国名反查
	r = resolveWorld(Result{}, "XX", "United States", "", "")
	if r.Mode != ModeCountry || r.Country.Code != "US" {
		t.Errorf("英文国名反查失败: %+v", r)
	}
	// 完全未知国家 → unknown
	r = resolveWorld(Result{}, "ZZ", "Nowhere", "", "")
	if r.Mode != ModeUnknown {
		t.Errorf("未知国应为 unknown: %+v", r)
	}
}

// TestLocateRealIP 端到端：真实 xdb + 真实坐标表（样本取自官方测试向量与常见公共 IP）。
func TestLocateRealIP(t *testing.T) {
	Init()
	cases := []struct {
		ip, mode, cityName, countryZh string
	}{
		{"1.0.1.5", ModeCity, "福州市", ""},          // 中国|福建省|福州市
		{"223.5.5.5", ModeCity, "杭州市", ""},         // 阿里 DNS
		{"119.29.29.29", ModeCity, "北京市", ""},      // 腾讯 DNS（直辖市）
		{"8.8.8.8", ModeCountry, "", "美国"},         // United States|California|0（无城市）
		{"1.0.4.5", ModeCity, "墨尔本", ""},           // Australia|Victoria|Melbourne
		{"1.0.16.5", ModeCity, "东京", ""},           // Japan|Tokyo|Tokyo
		{"192.168.1.1", ModeUnknown, "", ""},       // 私网短路
		{"10.0.0.1", ModeUnknown, "", ""},
		{"127.0.0.1", ModeUnknown, "", ""},
		{"100.64.0.1", ModeUnknown, "", ""},        // CGNAT → xdb Reserved
		{"::1", ModeUnknown, "", ""},               // IPv6 降级
		{"2001:4860:4860::8888", ModeUnknown, "", ""},
		{"", ModeUnknown, "", ""},
		{"garbage", ModeUnknown, "", ""},
	}
	for _, c := range cases {
		r := Locate(c.ip)
		if r.Mode != c.mode {
			t.Errorf("Locate(%q).Mode=%s want %s (raw=%q)", c.ip, r.Mode, c.mode, r.Raw)
			continue
		}
		if c.mode == ModeCity {
			if r.City == nil || r.City.Name != c.cityName {
				t.Errorf("Locate(%q).City=%+v want name=%q", c.ip, r.City, c.cityName)
			} else if r.City.Lat == 0 && r.City.Lon == 0 {
				t.Errorf("Locate(%q) 零坐标", c.ip)
			}
		}
		if c.mode == ModeCountry {
			if r.Country == nil || r.Country.Name != c.countryZh {
				t.Errorf("Locate(%q).Country=%+v want %q", c.ip, r.Country, c.countryZh)
			}
			if len(r.Cities) < 4 {
				t.Errorf("Locate(%q) country 模式城市过少: %d", c.ip, len(r.Cities))
			}
		}
		if r.IP != c.ip {
			t.Errorf("Locate(%q).IP=%q 应回显", c.ip, r.IP)
		}
	}
}

// TestXdbSearch searcher 层行为（官方测试向量 + 边界）。
func TestXdbSearch(t *testing.T) {
	x, err := loadV4()
	if err != nil {
		t.Fatal(err)
	}
	// 官方 ip.test.txt 向量：1.0.1.0-1.0.3.255 = 中国 福建 福州（ISP 字段随数据版本可变，前缀断言）
	s, ok := x.search(net.ParseIP("1.0.2.3"))
	if !ok || !strings.HasPrefix(s, "中国|福建省|福州市") {
		t.Errorf("1.0.2.3 = %q ok=%v", s, ok)
	}
	// 段边界：向量段首/段尾都必须命中
	if s, ok := x.search(net.ParseIP("1.0.1.0")); !ok || !strings.HasPrefix(s, "中国|") {
		t.Errorf("段首 1.0.1.0 = %q ok=%v", s, ok)
	}
	if s, ok := x.search(net.ParseIP("1.0.3.255")); !ok || !strings.HasPrefix(s, "中国|") {
		t.Errorf("段尾 1.0.3.255 = %q ok=%v", s, ok)
	}
	// 私网在库内是 Reserved 段（Locate 会在搜索前短路，这里固化库行为）
	if s, ok := x.search(net.ParseIP("192.168.1.1")); !ok || !strings.Contains(s, "Reserved") {
		t.Errorf("192.168.1.1 = %q ok=%v", s, ok)
	}
	// IPv6 不在 v4 库 → 未命中
	if _, ok := x.search(net.ParseIP("2001:4860:4860::8888")); ok {
		t.Error("IPv6 不应在 v4 库命中")
	}
	// 非法输入不 panic
	if _, ok := x.search(nil); ok {
		t.Error("nil ip 不应命中")
	}
}