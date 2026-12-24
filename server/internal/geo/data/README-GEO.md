# geo 数据文件说明

运行期**零外呼**：IP 定位完全离线完成，访客 IP 不出本机。

## ip2region_v4.xdb（IP → 地域串）

- 来源：[lionsoul2014/ip2region](https://github.com/lionsoul2014/ip2region) v3.19.0+incompatible 的 `data/ip2region_v4.xdb`（经 goproxy.cn 模块代理获取）。
- 许可：**Apache-2.0 OR MIT 双许可**（Copyright The Ip2Region Authors），模块内 LICENSE.md 全文。
- 数据版本：created_at = 2026-11-09（xdb 头部时间戳）。
- 格式与搜索算法：见 `../xdb.go` 头注释（向量索引 + 段索引二分；段内 IP 为小端存储）。
- IPv6 库（ip2region_v6.xdb，36MB）未嵌入：v6 访问一律降级 unknown（前端回落手动选城市）。
- **更新方法**：从新版模块或官方 release 取 `ip2region_v4.xdb` 覆盖本文件，重新 `go build` 即可（纯数据，无代码变化）。

## cn_cities.json / cn_provinces.json / world.json（地域串 → 坐标/城市列表）

- 生成器：`../tools/gen-tables.mjs`（Node，无依赖）。数据源 = Open-Meteo Geocoding API
  （免费无 key）批量取精确坐标 + 策展名单；**API 未覆盖的城市用生成器内 MANUAL 表兜底**
  （人工坐标，天气场景 ±0.1° 精度足够）。
- 校验规则：country_code 必须匹配期望（CN 城市=CN/TW/HK/MO 按条目；世界城市=对应 ISO）；
  中国城市额外校验 admin1 省份一致（防「丽江」匹配到湖南同名地名一类错配）。
- **重新生成**：`node ../tools/gen-tables.mjs`（约 3-5 分钟，需服务器可达 geocoding-api.open-meteo.com）；
  产物提交进仓库，运行期不依赖网络。
- world.json 结构：ISO 码 → { en, name(中文), cities[{en, zh, lat, lon}] }，cities[0] 恒为首都。