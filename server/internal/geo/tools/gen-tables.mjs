#!/usr/bin/env node
// gen-tables.mjs — geo 坐标表一次性生成器（离线表的「建库脚本」，产物提交进仓库、运行期不再外呼）。
//
// 数据源：Open-Meteo Geocoding API（免费无 key；已实测本服务器可达）。
// 流程：内置策展名单（国名/首都/主要城市/中国城市与省份）→ 逐个地理编码取精确坐标 →
//       按 country_code 校验归属 → 不符者剔除并汇报 → 输出 ../../data/*.json（go:embed 进二进制）。
// 用法：node gen-tables.mjs   （约 450 次请求 × 120ms 间隔 + 网络延迟 ≈ 3-5 分钟）
// 重新生成时机：城市坐标基本不变；仅新增国家/城市或校验失败剔除后补录时重跑。
import { writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const OUT = join(dirname(fileURLToPath(import.meta.url)), '..', 'data')
const GEO = 'https://geocoding-api.open-meteo.com/v1/search'
const sleep = ms => new Promise(r => setTimeout(r, ms))

// 批量取候选（count=5）：地理编码库存在跨国同名地（Bangalore 印度 vs 巴基斯坦
// Bangalore Town；St. John's 安提瓜 vs 加拿大），count=1 无法分辨——由调用方按
// 国家码/省份过滤。
async function geoList(name, lang, count = 5) {
  const u = `${GEO}?name=${encodeURIComponent(name)}&count=${count}&language=${lang}&format=json`
  for (let attempt = 0; attempt < 3; attempt++) {
    try {
      const r = await fetch(u, { signal: AbortSignal.timeout(12000) })
      if (!r.ok) throw new Error('http ' + r.status)
      const j = await r.json()
      return j.results || []
    } catch (e) {
      if (attempt === 2) { console.error(`  ✗ ${name}: ${e.message}`); return [] }
      await sleep(1500)
    }
  }
  return []
}

// 从候选中挑选：country_code ∈ codes；prov 非空则 admin1 归一化后必须一致
// （防「丽江」匹配到湖南一类跨省错配）；near=[lat,lon] 非空则取坐标最近者
// （同国歧义，如 Washington DC vs Washington State 均为 US）。
const normProv = s => String(s || '').replace(/(维吾尔自治区|壮族自治区|回族自治区|特别行政区|自治区|省|市)$/, '')
function pick(results, codes, prov, near) {
  const ok = results.filter(r =>
    (!codes || codes.includes(r.country_code)) &&
    (!prov || normProv(r.admin1) === normProv(prov)))
  if (!ok.length) return null
  if (!near) return ok[0]
  let best = ok[0], bd = (best.latitude - near[0]) ** 2 + (best.longitude - near[1]) ** 2
  for (const r of ok.slice(1)) {
    const d = (r.latitude - near[0]) ** 2 + (r.longitude - near[1]) ** 2
    if (d < bd) { best = r; bd = d }
  }
  return best
}

// 地理编码库未覆盖/错配城市的兜底坐标（人工核验；天气场景 ±0.1° 精度足够）。
// ⚠️ Open-Meteo 库对中国地级市覆盖严重不全：长沙/佛山/大连/桂林等搜索只返回同名
// 乡镇（真市不在库中），省份校验会拦下错配 → 这些城市全部走本表。
const MANUAL = {
  厦门: [24.4798, 118.0894], 温州: [27.9943, 120.6994], 汕头: [23.3541, 116.6819],
  泉州: [24.8741, 118.6756], 景德镇: [29.2688, 117.1785], 常州: [31.8107, 119.9741],
  扬州: [32.3932, 119.4210], 泰州: [32.4558, 119.9229], 连云港: [34.5967, 119.1772],
  泸州: [28.8717, 105.4426], 遵义: [27.7257, 106.9274], 曲靖: [25.4925, 103.7961],
  伊宁: [43.9181, 81.3242], 延吉: [42.8913, 129.5089], 宜昌: [30.6919, 111.2865],
  吉林: [43.8379, 126.5494], 丽江: [26.8723, 100.2350], 台北: [25.0330, 121.5654],
  台中: [24.1477, 120.6736], 高雄: [22.6273, 120.3014], 澳门: [22.1987, 113.5439],
  香港: [22.3193, 114.1694], 阿斯塔纳: [51.1694, 71.4491],
  // 第二轮省份校验拦下的同名乡镇错配（库中无真市）——人工坐标
  长春: [43.8868, 125.3245], 长沙: [28.2278, 112.9388], 海口: [20.0320, 110.3300],
  大连: [38.9140, 121.6147], 佛山: [23.0288, 113.1216], 珠海: [22.2707, 113.5767],
  烟台: [37.5128, 121.4479], 洛阳: [34.6197, 112.4540], 唐山: [39.6305, 118.1802],
  桂林: [25.2345, 110.1800], 鞍山: [41.1080, 122.9950], 大同: [40.0768, 113.3000],
  绍兴: [29.9967, 120.5800], 淮安: [33.6100, 119.0200], 绵阳: [31.4677, 104.6795],
  宝鸡: [34.3617, 107.2373], 保定: [38.8670, 115.4820], 大理: [25.6065, 100.2679]
}

// API「有匹配但匹配错」的城市：返回的是同省内同名乡镇/区县，省份校验拦不住
// （青岛实测命中潍坊一带的青岛地名，坐标偏 ~60km，2026-12-22 spot 测试揪出）。
// 这类城市跳过 API 强制人工坐标。
const FORCE = {
  青岛: [36.0671, 120.3826]
}

// 搜索名别名（地理编码库用官方名收录）：主名无合格匹配时按别名再查
const ALIAS = { Bangalore: 'Bengaluru' }

// 世界首都库中查无此处的人工兜底："ISO|首都英文名" → [lat, lon]
const MANUAL_WORLD = {
  "AG|St. John's": [17.1274, -61.8467],
  "SC|Victoria": [-4.6167, 55.4500]
}

// 查询候选并按需回退别名
async function lookup(name, lang, codes, prov, near) {
  let r = pick(await geoList(name, lang), codes, prov, near)
  if (!r && ALIAS[name]) {
    console.log(`  … ${name} 无合格匹配，尝试别名 ${ALIAS[name]}`)
    r = pick(await geoList(ALIAS[name], lang), codes, prov, near)
  }
  return r
}

// ---- 策展数据 ----
// 中国城市：[表键(归一化名), 搜索名, 期望省份]。直辖市/省会/主要城市/港澳台要点。
const CN_CITIES = [
  ['北京', '北京', '北京'], ['上海', '上海', '上海'], ['天津', '天津', '天津'], ['重庆', '重庆', '重庆'],
  ['石家庄', '石家庄', '河北'], ['太原', '太原', '山西'], ['呼和浩特', '呼和浩特', '内蒙古'], ['沈阳', '沈阳', '辽宁'],
  ['长春', '长春', '吉林'], ['哈尔滨', '哈尔滨', '黑龙江'], ['南京', '南京', '江苏'], ['杭州', '杭州', '浙江'],
  ['合肥', '合肥', '安徽'], ['福州', '福州', '福建'], ['南昌', '南昌', '江西'], ['济南', '济南', '山东'],
  ['郑州', '郑州', '河南'], ['武汉', '武汉', '湖北'], ['长沙', '长沙', '湖南'], ['广州', '广州', '广东'],
  ['南宁', '南宁', '广西'], ['海口', '海口', '海南'], ['成都', '成都', '四川'], ['贵阳', '贵阳', '贵州'],
  ['昆明', '昆明', '云南'], ['拉萨', '拉萨', '西藏'], ['西安', '西安', '陕西'], ['兰州', '兰州', '甘肃'],
  ['西宁', '西宁', '青海'], ['银川', '银川', '宁夏'], ['乌鲁木齐', '乌鲁木齐', '新疆'],
  ['深圳', '深圳', '广东'], ['青岛', '青岛', '山东'], ['大连', '大连', '辽宁'], ['宁波', '宁波', '浙江'],
  ['厦门', '厦门', '福建'], ['苏州', '苏州', '江苏'], ['无锡', '无锡', '江苏'], ['佛山', '佛山', '广东'],
  ['东莞', '东莞', '广东'], ['温州', '温州', '浙江'], ['珠海', '珠海', '广东'], ['汕头', '汕头', '广东'],
  ['泉州', '泉州', '福建'], ['烟台', '烟台', '山东'], ['洛阳', '洛阳', '河南'], ['唐山', '唐山', '河北'],
  ['桂林', '桂林', '广西'], ['三亚', '三亚', '海南'], ['珠海', '珠海', '广东'], ['宜昌', '宜昌', '湖北'],
  ['襄阳', '襄阳', '湖北'], ['岳阳', '岳阳', '湖南'], ['景德镇', '景德镇', '江西'], ['鞍山', '鞍山', '辽宁'],
  ['吉林', '吉林', '吉林'], ['大同', '大同', '山西'], ['包头', '包头', '内蒙古'], ['洛阳', '洛阳', '河南'],
  ['潍坊', '潍坊', '山东'], ['临沂', '临沂', '山东'], ['淄博', '淄博', '山东'], ['绍兴', '绍兴', '浙江'],
  ['嘉兴', '嘉兴', '浙江'], ['金华', '金华', '浙江'], ['台州', '台州', '浙江'], ['南通', '南通', '江苏'],
  ['常州', '常州', '江苏'], ['徐州', '徐州', '江苏'], ['扬州', '扬州', '江苏'], ['泰州', '泰州', '江苏'],
  ['淮安', '淮安', '江苏'], ['盐城', '盐城', '江苏'], ['镇江', '镇江', '江苏'], ['连云港', '连云港', '江苏'],
  ['芜湖', '芜湖', '安徽'], ['蚌埠', '蚌埠', '安徽'], ['绵阳', '绵阳', '四川'], ['德阳', '德阳', '四川'],
  ['宜宾', '宜宾', '四川'], ['泸州', '泸州', '四川'], ['南充', '南充', '四川'], ['遵义', '遵义', '贵州'],
  ['曲靖', '曲靖', '云南'], ['咸阳', '咸阳', '陕西'], ['宝鸡', '宝鸡', '陕西'],
  ['保定', '保定', '河北'], ['香港', '香港', '香港'], ['澳门', '澳门', '澳门'],
  ['台北', '台北', '臺灣'], ['高雄', '高雄', '臺灣'], ['台中', '台中', '臺灣'],
  ['喀什', '喀什', '新疆'], ['伊宁', '伊宁', '新疆'], ['延吉', '延吉', '吉林'], ['大理', '大理', '云南'],
  ['丽江', '丽江', '云南'], ['张家界', '张家界', '湖南'], ['秦皇岛', '秦皇岛', '河北'], ['北戴河', '北戴河', '河北']
].filter(c => c[0] && c[1])

// 省份（归一化核心名）→ 省会城市键
const CN_PROVINCES = {
  北京: '北京', 天津: '天津', 上海: '上海', 重庆: '重庆',
  河北: '石家庄', 山西: '太原', 内蒙古: '呼和浩特', 辽宁: '沈阳', 吉林: '长春', 黑龙江: '哈尔滨',
  江苏: '南京', 浙江: '杭州', 安徽: '合肥', 福建: '福州', 江西: '南昌', 山东: '济南',
  河南: '郑州', 湖北: '武汉', 湖南: '长沙', 广东: '广州', 广西: '南宁', 海南: '海口',
  四川: '成都', 贵州: '贵阳', 云南: '昆明', 西藏: '拉萨', 陕西: '西安', 甘肃: '兰州',
  青海: '西宁', 宁夏: '银川', 新疆: '乌鲁木齐', 澳门: '澳门', 台北: '台北'
}

// 世界：[ISO, 英文名, 中文名, 首都(en), 首都(zh), 主要城市[[en,zh]...]]（首都自动置顶；主要城市 ≤5）
const WORLD = [
  ['US', 'United States', '美国', 'Washington', '华盛顿', [['New York', '纽约'], ['Los Angeles', '洛杉矶'], ['Chicago', '芝加哥'], ['Houston', '休斯敦'], ['Phoenix', '菲尼克斯'], ['Philadelphia', '费城']]],
  ['GB', 'United Kingdom', '英国', 'London', '伦敦', [['Manchester', '曼彻斯特'], ['Birmingham', '伯明翰'], ['Leeds', '利兹'], ['Glasgow', '格拉斯哥'], ['Edinburgh', '爱丁堡']]],
  ['JP', 'Japan', '日本', 'Tokyo', '东京', [['Osaka', '大阪'], ['Nagoya', '名古屋'], ['Yokohama', '横滨'], ['Sapporo', '札幌'], ['Fukuoka', '福冈']]],
  ['KR', 'South Korea', '韩国', 'Seoul', '首尔', [['Busan', '釜山'], ['Incheon', '仁川'], ['Daegu', '大邱'], ['Daejeon', '大田'], ['Gwangju', '光州']]],
  ['DE', 'Germany', '德国', 'Berlin', '柏林', [['Munich', '慕尼黑'], ['Hamburg', '汉堡'], ['Cologne', '科隆'], ['Frankfurt', '法兰克福'], ['Stuttgart', '斯图加特']]],
  ['FR', 'France', '法国', 'Paris', '巴黎', [['Marseille', '马赛'], ['Lyon', '里昂'], ['Toulouse', '图卢兹'], ['Nice', '尼斯'], ['Nantes', '南特']]],
  ['IT', 'Italy', '意大利', 'Rome', '罗马', [['Milan', '米兰'], ['Naples', '那不勒斯'], ['Turin', '都灵'], ['Palermo', '巴勒莫'], ['Genoa', '热那亚']]],
  ['ES', 'Spain', '西班牙', 'Madrid', '马德里', [['Barcelona', '巴塞罗那'], ['Valencia', '瓦伦西亚'], ['Seville', '塞维利亚'], ['Zaragoza', '萨拉戈萨'], ['Bilbao', '毕尔巴鄂']]],
  ['RU', 'Russia', '俄罗斯', 'Moscow', '莫斯科', [['Saint Petersburg', '圣彼得堡'], ['Novosibirsk', '新西伯利亚'], ['Yekaterinburg', '叶卡捷琳堡'], ['Kazan', '喀山'], ['Nizhny Novgorod', '下诺夫哥罗德']]],
  ['IN', 'India', '印度', 'New Delhi', '新德里', [['Mumbai', '孟买'], ['Bangalore', '班加罗尔'], ['Kolkata', '加尔各答'], ['Chennai', '金奈'], ['Hyderabad', '海得拉巴']]],
  ['BR', 'Brazil', '巴西', 'Brasilia', '巴西利亚', [['Sao Paulo', '圣保罗'], ['Rio de Janeiro', '里约热内卢'], ['Salvador', '萨尔瓦多'], ['Fortaleza', '福塔莱萨'], ['Belo Horizonte', '贝洛奥里藏特']]],
  ['AU', 'Australia', '澳大利亚', 'Canberra', '堪培拉', [['Sydney', '悉尼'], ['Melbourne', '墨尔本'], ['Brisbane', '布里斯班'], ['Perth', '珀斯'], ['Adelaide', '阿德莱德']]],
  ['CA', 'Canada', '加拿大', 'Ottawa', '渥太华', [['Toronto', '多伦多'], ['Vancouver', '温哥华'], ['Montreal', '蒙特利尔'], ['Calgary', '卡尔加里'], ['Edmonton', '埃德蒙顿']]],
  ['SG', 'Singapore', '新加坡', 'Singapore', '新加坡', []],
  ['TH', 'Thailand', '泰国', 'Bangkok', '曼谷', [['Chiang Mai', '清迈'], ['Phuket', '普吉']]],
  ['VN', 'Vietnam', '越南', 'Hanoi', '河内', [['Ho Chi Minh City', '胡志明市'], ['Da Nang', '岘港']]],
  ['MY', 'Malaysia', '马来西亚', 'Kuala Lumpur', '吉隆坡', [['George Town', '乔治市'], ['Johor Bahru', '新山']]],
  ['ID', 'Indonesia', '印度尼西亚', 'Jakarta', '雅加达', [['Surabaya', '泗水'], ['Bandung', '万隆'], ['Medan', '棉兰']]],
  ['PH', 'Philippines', '菲律宾', 'Manila', '马尼拉', [['Cebu City', '宿务'], ['Davao City', '达沃']]],
  ['NZ', 'New Zealand', '新西兰', 'Wellington', '惠灵顿', [['Auckland', '奥克兰'], ['Christchurch', '克赖斯特彻奇']]],
  ['NL', 'Netherlands', '荷兰', 'Amsterdam', '阿姆斯特丹', [['Rotterdam', '鹿特丹'], ['The Hague', '海牙'], ['Utrecht', '乌得勒支']]],
  ['CH', 'Switzerland', '瑞士', 'Bern', '伯尔尼', [['Zurich', '苏黎世'], ['Geneva', '日内瓦'], ['Basel', '巴塞尔']]],
  ['SE', 'Sweden', '瑞典', 'Stockholm', '斯德哥尔摩', [['Gothenburg', '哥德堡'], ['Malmö', '马尔默']]],
  ['NO', 'Norway', '挪威', 'Oslo', '奥斯陆', [['Bergen', '卑尔根'], ['Trondheim', '特隆赫姆']]],
  ['DK', 'Denmark', '丹麦', 'Copenhagen', '哥本哈根', [['Aarhus', '奥胡斯'], ['Odense', '欧登塞']]],
  ['FI', 'Finland', '芬兰', 'Helsinki', '赫尔辛基', [['Espoo', '埃斯波'], ['Tampere', '坦佩雷']]],
  ['PL', 'Poland', '波兰', 'Warsaw', '华沙', [['Krakow', '克拉科夫'], ['Lodz', '罗兹'], ['Wroclaw', '弗罗茨瓦夫']]],
  ['CZ', 'Czech Republic', '捷克', 'Prague', '布拉格', [['Brno', '布尔诺'], ['Ostrava', '俄斯特拉发']]],
  ['AT', 'Austria', '奥地利', 'Vienna', '维也纳', [['Graz', '格拉茨'], ['Linz', '林茨']]],
  ['BE', 'Belgium', '比利时', 'Brussels', '布鲁塞尔', [['Antwerp', '安特卫普'], ['Ghent', '根特']]],
  ['HU', 'Hungary', '匈牙利', 'Budapest', '布达佩斯', [['Debrecen', '德布勒森']]],
  ['RO', 'Romania', '罗马尼亚', 'Bucharest', '布加勒斯特', [['Cluj-Napoca', '克卢日-纳波卡']]],
  ['GR', 'Greece', '希腊', 'Athens', '雅典', [['Thessaloniki', '塞萨洛尼基']]],
  ['PT', 'Portugal', '葡萄牙', 'Lisbon', '里斯本', [['Porto', '波尔图']]],
  ['IE', 'Ireland', '爱尔兰', 'Dublin', '都柏林', [['Cork', '科克']]],
  ['TR', 'Turkey', '土耳其', 'Ankara', '安卡拉', [['Istanbul', '伊斯坦布尔'], ['Izmir', '伊兹密尔'], ['Bursa', '布尔萨']]],
  ['MX', 'Mexico', '墨西哥', 'Mexico City', '墨西哥城', [['Guadalajara', '瓜达拉哈拉'], ['Monterrey', '蒙特雷']]],
  ['AR', 'Argentina', '阿根廷', 'Buenos Aires', '布宜诺斯艾利斯', [['Cordoba', '科尔多瓦'], ['Rosario', '罗萨里奥']]],
  ['AE', 'United Arab Emirates', '阿联酋', 'Abu Dhabi', '阿布扎比', [['Dubai', '迪拜']]],
  ['IL', 'Israel', '以色列', 'Jerusalem', '耶路撒冷', [['Tel Aviv', '特拉维夫'], ['Haifa', '海法']]],
  ['EG', 'Egypt', '埃及', 'Cairo', '开罗', [['Alexandria', '亚历山大'], ['Giza', '吉萨']]],
  ['ZA', 'South Africa', '南非', 'Pretoria', '比勒陀利亚', [['Cape Town', '开普敦'], ['Johannesburg', '约翰内斯堡'], ['Durban', '德班']]],
  ['UA', 'Ukraine', '乌克兰', 'Kyiv', '基辅', [['Kharkiv', '哈尔科夫'], ['Odesa', '敖德萨']]],
  ['KZ', 'Kazakhstan', '哈萨克斯坦', 'Astana', '阿斯塔纳', [['Almaty', '阿拉木图']]],
  ['PK', 'Pakistan', '巴基斯坦', 'Islamabad', '伊斯兰堡', [['Karachi', '卡拉奇'], ['Lahore', '拉合尔']]],
  ['BD', 'Bangladesh', '孟加拉国', 'Dhaka', '达卡', [['Chattogram', '吉大港']]],
  ['NG', 'Nigeria', '尼日利亚', 'Abuja', '阿布贾', [['Lagos', '拉各斯']]],
  ['KE', 'Kenya', '肯尼亚', 'Nairobi', '内罗毕', [['Mombasa', '蒙巴萨']]],
  ['CL', 'Chile', '智利', 'Santiago', '圣地亚哥', [['Valparaiso', '瓦尔帕莱索']]],
  ['CO', 'Colombia', '哥伦比亚', 'Bogota', '波哥大', [['Medellin', '麦德林'], ['Cali', '卡利']]],
  ['PE', 'Peru', '秘鲁', 'Lima', '利马', [['Arequipa', '阿雷基帕']]],
  ['IR', 'Iran', '伊朗', 'Tehran', '德黑兰', [['Mashhad', '马什哈德']]],
  ['IQ', 'Iraq', '伊拉克', 'Baghdad', '巴格达', [['Erbil', '埃尔比勒']]],
  ['SA', 'Saudi Arabia', '沙特阿拉伯', 'Riyadh', '利雅得', [['Jeddah', '吉达'], ['Mecca', '麦加']]],
  ['QA', 'Qatar', '卡塔尔', 'Doha', '多哈', []],
  ['AF', 'Afghanistan', '阿富汗', 'Kabul', '喀布尔', []],
  ['AL', 'Albania', '阿尔巴尼亚', 'Tirana', '地拉那', []],
  ['DZ', 'Algeria', '阿尔及利亚', 'Algiers', '阿尔及尔', []],
  ['AD', 'Andorra', '安道尔', 'Andorra la Vella', '安道尔城', []],
  ['AO', 'Angola', '安哥拉', 'Luanda', '罗安达', []],
  ['AG', 'Antigua and Barbuda', '安提瓜和巴布达', "St. John's", '圣约翰', []],
  ['AM', 'Armenia', '亚美尼亚', 'Yerevan', '埃里温', []],
  ['AZ', 'Azerbaijan', '阿塞拜疆', 'Baku', '巴库', []],
  ['BS', 'Bahamas', '巴哈马', 'Nassau', '拿骚', []],
  ['BH', 'Bahrain', '巴林', 'Manama', '麦纳麦', []],
  ['BB', 'Barbados', '巴巴多斯', 'Bridgetown', '布里奇顿', []],
  ['BY', 'Belarus', '白俄罗斯', 'Minsk', '明斯克', []],
  ['BZ', 'Belize', '伯利兹', 'Belmopan', '贝尔莫潘', []],
  ['BJ', 'Benin', '贝宁', 'Porto-Novo', '波多诺伏', []],
  ['BT', 'Bhutan', '不丹', 'Thimphu', '廷布', []],
  ['BO', 'Bolivia', '玻利维亚', 'La Paz', '拉巴斯', []],
  ['BA', 'Bosnia and Herzegovina', '波黑', 'Sarajevo', '萨拉热窝', []],
  ['BW', 'Botswana', '博茨瓦纳', 'Gaborone', '哈博罗内', []],
  ['BN', 'Brunei', '文莱', 'Bandar Seri Begawan', '斯里巴加湾市', []],
  ['BG', 'Bulgaria', '保加利亚', 'Sofia', '索非亚', []],
  ['BF', 'Burkina Faso', '布基纳法索', 'Ouagadougou', '瓦加杜古', []],
  ['BI', 'Burundi', '布隆迪', 'Gitega', '基特加', []],
  ['KH', 'Cambodia', '柬埔寨', 'Phnom Penh', '金边', []],
  ['CM', 'Cameroon', '喀麦隆', 'Yaoundé', '雅温得', []],
  ['CV', 'Cape Verde', '佛得角', 'Praia', '普拉亚', []],
  ['CF', 'Central African Republic', '中非', 'Bangui', '班吉', []],
  ['TD', 'Chad', '乍得', "N'Djamena", '恩贾梅纳', []],
  ['KM', 'Comoros', '科摩罗', 'Moroni', '莫罗尼', []],
  ['CG', 'Republic of the Congo', '刚果（布）', 'Brazzaville', '布拉柴维尔', []],
  ['CD', 'DR Congo', '刚果（金）', 'Kinshasa', '金沙萨', []],
  ['CR', 'Costa Rica', '哥斯达黎加', 'San José', '圣何塞', []],
  ['CI', 'Ivory Coast', '科特迪瓦', 'Yamoussoukro', '亚穆苏克罗', []],
  ['HR', 'Croatia', '克罗地亚', 'Zagreb', '萨格勒布', []],
  ['CU', 'Cuba', '古巴', 'Havana', '哈瓦那', []],
  ['CY', 'Cyprus', '塞浦路斯', 'Nicosia', '尼科西亚', []],
  ['DJ', 'Djibouti', '吉布提', 'Djibouti', '吉布提市', []],
  ['DM', 'Dominica', '多米尼克', 'Roseau', '罗索', []],
  ['DO', 'Dominican Republic', '多米尼加', 'Santo Domingo', '圣多明各', []],
  ['EC', 'Ecuador', '厄瓜多尔', 'Quito', '基多', []],
  ['SV', 'El Salvador', '萨尔瓦多', 'San Salvador', '圣萨尔瓦多', []],
  ['GQ', 'Equatorial Guinea', '赤道几内亚', 'Malabo', '马拉博', []],
  ['ER', 'Eritrea', '厄立特里亚', 'Asmara', '阿斯马拉', []],
  ['EE', 'Estonia', '爱沙尼亚', 'Tallinn', '塔林', []],
  ['SZ', 'Eswatini', '埃斯瓦蒂尼', 'Mbabane', '姆巴巴内', []],
  ['ET', 'Ethiopia', '埃塞俄比亚', 'Addis Ababa', '亚的斯亚贝巴', []],
  ['FJ', 'Fiji', '斐济', 'Suva', '苏瓦', []],
  ['GA', 'Gabon', '加蓬', 'Libreville', '利伯维尔', []],
  ['GM', 'Gambia', '冈比亚', 'Banjul', '班珠尔', []],
  ['GE', 'Georgia', '格鲁吉亚', 'Tbilisi', '第比利斯', []],
  ['GH', 'Ghana', '加纳', 'Accra', '阿克拉', []],
  ['GD', 'Grenada', '格林纳达', "St. George's", '圣乔治', []],
  ['GT', 'Guatemala', '危地马拉', 'Guatemala City', '危地马拉城', []],
  ['GN', 'Guinea', '几内亚', 'Conakry', '科纳克里', []],
  ['GW', 'Guinea-Bissau', '几内亚比绍', 'Bissau', '比绍', []],
  ['GY', 'Guyana', '圭亚那', 'Georgetown', '乔治敦', []],
  ['HT', 'Haiti', '海地', 'Port-au-Prince', '太子港', []],
  ['HN', 'Honduras', '洪都拉斯', 'Tegucigalpa', '特古西加尔巴', []],
  ['IS', 'Iceland', '冰岛', 'Reykjavik', '雷克雅未克', []],
  ['JM', 'Jamaica', '牙买加', 'Kingston', '金斯敦', []],
  ['JO', 'Jordan', '约旦', 'Amman', '安曼', []],
  ['KW', 'Kuwait', '科威特', 'Kuwait City', '科威特城', []],
  ['KG', 'Kyrgyzstan', '吉尔吉斯斯坦', 'Bishkek', '比什凯克', []],
  ['LA', 'Laos', '老挝', 'Vientiane', '万象', []],
  ['LV', 'Latvia', '拉脱维亚', 'Riga', '里加', []],
  ['LB', 'Lebanon', '黎巴嫩', 'Beirut', '贝鲁特', []],
  ['LS', 'Lesotho', '莱索托', 'Maseru', '马塞卢', []],
  ['LR', 'Liberia', '利比里亚', 'Monrovia', '蒙罗维亚', []],
  ['LY', 'Libya', '利比亚', 'Tripoli', '的黎波里', []],
  ['LI', 'Liechtenstein', '列支敦士登', 'Vaduz', '瓦杜兹', []],
  ['LT', 'Lithuania', '立陶宛', 'Vilnius', '维尔纽斯', []],
  ['LU', 'Luxembourg', '卢森堡', 'Luxembourg', '卢森堡市', []],
  ['MG', 'Madagascar', '马达加斯加', 'Antananarivo', '塔那那利佛', []],
  ['MW', 'Malawi', '马拉维', 'Lilongwe', '利隆圭', []],
  ['MV', 'Maldives', '马尔代夫', 'Malé', '马累', []],
  ['ML', 'Mali', '马里', 'Bamako', '巴马科', []],
  ['MT', 'Malta', '马耳他', 'Valletta', '瓦莱塔', []],
  ['MR', 'Mauritania', '毛里塔尼亚', 'Nouakchott', '努瓦克肖特', []],
  ['MU', 'Mauritius', '毛里求斯', 'Port Louis', '路易港', []],
  ['FM', 'Micronesia', '密克罗尼西亚', 'Palikir', '帕利基尔', []],
  ['MD', 'Moldova', '摩尔多瓦', 'Chisinau', '基希讷乌', []],
  ['MC', 'Monaco', '摩纳哥', 'Monaco', '摩纳哥城', []],
  ['MN', 'Mongolia', '蒙古', 'Ulaanbaatar', '乌兰巴托', []],
  ['ME', 'Montenegro', '黑山', 'Podgorica', '波德戈里察', []],
  ['MA', 'Morocco', '摩洛哥', 'Rabat', '拉巴特', []],
  ['MZ', 'Mozambique', '莫桑比克', 'Maputo', '马普托', []],
  ['MM', 'Myanmar', '缅甸', 'Naypyidaw', '内比都', []],
  ['NA', 'Namibia', '纳米比亚', 'Windhoek', '温得和克', []],
  ['NP', 'Nepal', '尼泊尔', 'Kathmandu', '加德满都', []],
  ['NI', 'Nicaragua', '尼加拉瓜', 'Managua', '马那瓜', []],
  ['NE', 'Niger', '尼日尔', 'Niamey', '尼亚美', []],
  ['MK', 'North Macedonia', '北马其顿', 'Skopje', '斯科普里', []],
  ['OM', 'Oman', '阿曼', 'Muscat', '马斯喀特', []],
  ['PW', 'Palau', '帕劳', 'Ngerulmud', '恩格鲁穆德', []],
  ['PA', 'Panama', '巴拿马', 'Panama City', '巴拿马城', []],
  ['PG', 'Papua New Guinea', '巴布亚新几内亚', 'Port Moresby', '莫尔兹比港', []],
  ['PY', 'Paraguay', '巴拉圭', 'Asuncion', '亚松森', []],
  ['RW', 'Rwanda', '卢旺达', 'Kigali', '基加利', []],
  ['KN', 'Saint Kitts and Nevis', '圣基茨和尼维斯', 'Basseterre', '巴斯特尔', []],
  ['LC', 'Saint Lucia', '圣卢西亚', 'Castries', '卡斯特里', []],
  ['VC', 'Saint Vincent and the Grenadines', '圣文森特和格林纳丁斯', 'Kingstown', '金斯顿', []],
  ['WS', 'Samoa', '萨摩亚', 'Apia', '阿皮亚', []],
  ['SM', 'San Marino', '圣马力诺', 'San Marino', '圣马力诺', []],
  ['ST', 'São Tomé and Príncipe', '圣多美和普林西比', 'São Tomé', '圣多美', []],
  ['SN', 'Senegal', '塞内加尔', 'Dakar', '达喀尔', []],
  ['RS', 'Serbia', '塞尔维亚', 'Belgrade', '贝尔格莱德', []],
  ['SC', 'Seychelles', '塞舌尔', 'Victoria', '维多利亚', []],
  ['SL', 'Sierra Leone', '塞拉利昂', 'Freetown', '弗里敦', []],
  ['SK', 'Slovakia', '斯洛伐克', 'Bratislava', '布拉迪斯拉发', []],
  ['SI', 'Slovenia', '斯洛文尼亚', 'Ljubljana', '卢布尔雅那', []],
  ['SB', 'Solomon Islands', '所罗门群岛', 'Honiara', '霍尼亚拉', []],
  ['SO', 'Somalia', '索马里', 'Mogadishu', '摩加迪沙', []],
  ['SS', 'South Sudan', '南苏丹', 'Juba', '朱巴', []],
  ['LK', 'Sri Lanka', '斯里兰卡', 'Colombo', '科伦坡', []],
  ['SD', 'Sudan', '苏丹', 'Khartoum', '喀土穆', []],
  ['SR', 'Suriname', '苏里南', 'Paramaribo', '帕拉马里博', []],
  ['SY', 'Syria', '叙利亚', 'Damascus', '大马士革', []],
  ['TJ', 'Tajikistan', '塔吉克斯坦', 'Dushanbe', '杜尚别', []],
  ['TZ', 'Tanzania', '坦桑尼亚', 'Dodoma', '多多马', []],
  ['TL', 'Timor-Leste', '东帝汶', 'Dili', '帝力', []],
  ['TG', 'Togo', '多哥', 'Lomé', '洛美', []],
  ['TO', 'Tonga', '汤加', "Nuku'alofa", '努库阿洛法', []],
  ['TT', 'Trinidad and Tobago', '特立尼达和多巴哥', 'Port of Spain', '西班牙港', []],
  ['TN', 'Tunisia', '突尼斯', 'Tunis', '突尼斯市', []],
  ['TM', 'Turkmenistan', '土库曼斯坦', 'Ashgabat', '阿什哈巴德', []],
  ['TV', 'Tuvalu', '图瓦卢', 'Funafuti', '富纳富提', []],
  ['UG', 'Uganda', '乌干达', 'Kampala', '坎帕拉', []],
  ['UY', 'Uruguay', '乌拉圭', 'Montevideo', '蒙得维的亚', []],
  ['UZ', 'Uzbekistan', '乌兹别克斯坦', 'Tashkent', '塔什干', []],
  ['VU', 'Vanuatu', '瓦努阿图', 'Port Vila', '维拉港', []],
  ['VA', 'Vatican City', '梵蒂冈', 'Vatican City', '梵蒂冈城', []],
  ['VE', 'Venezuela', '委内瑞拉', 'Caracas', '加拉加斯', []],
  ['YE', 'Yemen', '也门', "Sana'a", '萨那', []],
  ['ZM', 'Zambia', '赞比亚', 'Lusaka', '卢萨卡', []],
  ['ZW', 'Zimbabwe', '津巴布韦', 'Harare', '哈拉雷', []],
  ['PS', 'Palestine', '巴勒斯坦', 'Ramallah', '拉姆安拉', []],
  ['KP', 'North Korea', '朝鲜', 'Pyongyang', '平壤', []],
  ['NR', 'Nauru', '瑙鲁', 'Yaren', '亚伦', []],
  ['MH', 'Marshall Islands', '马绍尔群岛', 'Majuro', '马朱罗', []]
]

// ---- 生成 ----
const seen = new Set()
const dedup = arr => arr.filter(x => { const k = JSON.stringify(x); if (seen.has(k)) return false; seen.add(k); return true })

async function main() {
  console.log('== 中国城市表 ==')
  const cn = {}
  for (const [key, q, prov] of dedup(CN_CITIES)) {
    // 允许国家码：澳门=MO、香港=HK、台北/台中/高雄=TW（不验省份，admin1 命名不稳）；其余=CN 且验省份
    let codes = ['CN'], checkProv = prov
    if (key === '澳门') codes = ['MO', 'CN']
    else if (key === '香港') codes = ['HK', 'CN']
    else if (['台北', '台中', '高雄'].includes(key)) { codes = ['TW']; checkProv = null }
    if (FORCE[key]) {
      cn[key] = { lat: FORCE[key][0], lon: FORCE[key][1], province: prov }
      console.log(`  ⚠ ${key} API 同省错配风险，强制人工坐标 (${FORCE[key][0]}, ${FORCE[key][1]})`)
      continue
    }
    const r = await lookup(q, 'zh', codes, checkProv, null)
    await sleep(120)
    if (r) {
      cn[key] = { lat: r.latitude, lon: r.longitude, province: prov }
      console.log(`  ✓ ${key} → ${r.name} (${r.latitude}, ${r.longitude}) admin1=${r.admin1 || '-'}`)
    } else if (MANUAL[key]) {
      cn[key] = { lat: MANUAL[key][0], lon: MANUAL[key][1], province: prov }
      console.log(`  ⚠ ${key} API 未覆盖/错配，人工兜底坐标 (${MANUAL[key][0]}, ${MANUAL[key][1]})`)
    } else {
      console.error(`  ✗ 剔除 ${key}（无匹配且无人工兜底）`)
    }
  }
  writeFileSync(join(OUT, 'cn_cities.json'), JSON.stringify(cn, null, 1) + '\n')

  console.log('== 世界表（首都 + 主要城市）==')
  const world = {}
  const report = []
  // 同国歧义提示：坐标取最近者（Washington DC vs Washington State 均为 US）
  const NEAR = { Washington: [38.8977, -77.0365] }
  for (const [code, en, zh, capEn, capZh, majors] of WORLD) {
    const cities = []
    let r0 = await lookup(capEn, 'en', [code], null, NEAR[capEn] || null)
    await sleep(120)
    if (!r0) {
      const mw = MANUAL_WORLD[`${code}|${capEn}`]
      if (mw) { r0 = { latitude: mw[0], longitude: mw[1] }; console.log(`  ⚠ ${code} 首都 ${capEn} 人工兜底坐标`) }
    }
    if (!r0) {
      console.error(`  ✗ ${code} 首都 ${capEn} 无 ${code} 匹配，该国整体剔除`)
      continue
    }
    cities.push({ en: capEn, zh: capZh, lat: r0.latitude, lon: r0.longitude })
    for (const [men, mzh] of majors) {
      const rm = await lookup(men, 'en', [code], null, NEAR[men] || null)
      await sleep(120)
      if (rm) cities.push({ en: men, zh: mzh, lat: rm.latitude, lon: rm.longitude })
      else console.error(`  ✗ ${code} 城市 ${men} 无 ${code} 匹配，跳过该城`)
    }
    world[code] = { en, name: zh, cities }
    report.push(`${code} ${zh}: ${cities.length} 城`)
  }
  writeFileSync(join(OUT, 'world.json'), JSON.stringify(world, null, 1) + '\n')
  writeFileSync(join(OUT, 'cn_provinces.json'), JSON.stringify(CN_PROVINCES, null, 1) + '\n')

  console.log('\n== 汇总 ==')
  console.log(`中国城市 ${Object.keys(cn).length} 个；世界国家 ${Object.keys(world).length} 个`)
  console.log(report.join(' | '))
  console.log('产物已写入 data/{cn_cities,cn_provinces,world}.json —— 请人工抽查坐标后提交')
}

main().catch(e => { console.error(e); process.exit(1) })