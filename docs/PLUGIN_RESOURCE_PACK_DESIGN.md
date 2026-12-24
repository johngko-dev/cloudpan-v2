# CloudPan 大型插件“单文件启动器 + 签名资源包”分发与调用设计

> 适用范围：CloudPan 官方应用插件（特别是云幕剪辑 CloudMuse Studio `yunmu`、Office 编辑器及其他体积较大的前端/素材型插件）。
> 适用范围长期约束：插件源码与资源包源码只保留在作者私有开发工作区，禁止上传 GitHub 或任何公开仓库；对外只通过官方应用商店分发签名后的产物。

## 1. 背景与目标

CloudPan 的插件分发原则是：**每个插件对用户表现为一个可安装、可升级、可回滚的独立应用，安装/升级全部在应用中心完成**。早期方案把插件 UI 与 manifest 全部 `go:embed` 进单一 Go 二进制，结构简单、校验链路短，适合计算器/记事本等小插件。

对于 Premiere 视频剪辑这类专业级插件，完整前端（多轨时间线、预览合成引擎、素材库、属性检查器、导出编码模块、图标与样式）体积会持续增长，继续强制塞进单个二进制会带来：

- 单文件体积大、每次改一行 UI 都要重新构建/重新上传整个二进制；
- 用户升级下载量大、商店和核心更新器带宽浪费；
- 难以支持“启动器稳定、UI 资源独立迭代”的节奏；
- 大型素材/模板/字体等后续扩展没有承载位置。

因此引入**“单文件二进制启动器 + 独立签名资源包”**机制：

1. 插件仍然只有一个商店条目、一个安装/升级动作、一个版本号；
2. 插件二进制保持很小，只嵌入**最小兜底页**、manifest 与 Go 运行时/SDK；
3. 完整前端资源放在独立 ZIP 资源包（`resources.zip`），与启动器一起由同一插件版本发布；
4. 核心在安装时对**启动器二进制的 size/SHA-256/Ed25519 签名**与**资源包的 size/SHA-256/Ed25519 签名**分别校验；
5. 启动插件时核心通过 `--resources-dir` 把资源目录挂载给插件，SDK 优先从资源目录读取 UI，资源缺失时回退到内嵌兜底页；
6. 对没有 `resourceUrl` 的插件完全兼容原“单文件二进制”路径，零迁移成本。

## 2. 总体架构与职责边界

```
作者私有开发工作区（不公开）
  /www/wwwroot/yun.johngko.com/private/plugins/<plugin-id>/
      manifest.json
      main.go
      go.mod
      build.sh
      fallback/index.html          # 极小兜底页，go:embed 进启动器
      resources/                   # 完整前端 UI / 样式 / 图标（不进启动器）
  /www/wwwroot/yun.johngko.com/private/release/release-plugin.py   # 私有构建、打包、签名、发布

官方应用商店（yun.johngko.com/appstore/v1）
  catalog.json + catalog.sig       # Ed25519 签名的全局目录
  packages/<id>/<version>/linux-amd64   # 启动器二进制（ELF）
  packages/<id>/<version>/resources.zip # 可选签名资源包

用户实例 / 母程序（同一套核心与安装流程）
  应用中心 → 下载 → 校验 → 解压到版本目录 → 启动 sidecar → 健康检查
  data/apps/<id>/<version>/
      plugin                       # 启动器二进制（0755）
      resources/                   # 资源包解压结果（可选）
  data/plugins/<id>/               # 插件运行数据目录
  Unix Socket 与 --resources-dir 挂载给插件进程
```

核心不感知插件内部技术栈，只认识统一清单与签名；母程序自身也通过应用中心安装/升级同一个商店里的二进制与资源包，没有“作者特权绕过”。

## 3. 清单与商店目录字段

插件 `manifest.json` 与商店 `catalog.json` 条目增加可选资源包字段（全部 `omitempty`）：

| 字段 | 类型 | 说明 |
|---|---|---|
| `resourceUrl` | string | 相对商店基址的资源包 URL，例如 `packages/premiere/1.0.0/resources.zip`；禁止以 `/` 开头或包含 `..` |
| `resourceSize` | int64 | 资源包 ZIP 字节数，必须 > 0 |
| `resourceSha256` | string | 资源包 SHA-256（64 位十六进制小写） |
| `resourceSignature` | string | 对资源包原始 ZIP 字节的 Ed25519 签名（Base64），与 catalog 签名使用同一官方密钥体系 |

一致性校验（发布前与核心接收目录时都执行）：

- 只要出现任一资源字段，则四个字段必须全部存在且合法；
- `resourceSize > 0`，`resourceSha256` 长度=64，`resourceSignature` 非空；
- `resourceUrl` 不允许绝对路径/路径穿越；
- 启动器二进制仍沿用原有 `packageUrl/size/sha256/signature/platform` 字段。

`ValidateManifest` 不要求资源字段必填，因此老插件与纯小工具插件保持原样；`release-plugin.py` 只为存在 `resources/` 目录的插件写入这组字段。

## 4. 安装流程与信任链

应用中心安装/升级时，核心 `installer.go` 的顺序：

1. **目录验签**：先验证 `catalog.json` 的 `catalog.sig`（Ed25519），确保所有条目字段（含资源包四个字段）来自官方签名目录；
2. **下载启动器二进制**：`getBytes` 受 `MaxPackageBytes` 限制；校验字节数、SHA-256、Ed25519 签名、ELF 魔数、平台 (`linux-amd64`)；
3. **下载资源包**：当 `entry.ResourceURL != ""` 时，`getBytes` 受 `MaxResourceBytes = 512 MB` 限制；校验：
   - 实际字节数 == `resourceSize`；
   - 实际 SHA-256 == `resourceSha256`；
   - `Verify(resData, resourceSignature)` 通过；
4. **启动器握手预检**：`ValidatePluginBinary` 临时运行启动器完成内嵌 manifest id/version/协议校验（确认下载到的二进制与目录条目一致）；
5. **安全解压资源包**：`safeUnzip(resData, tmpDir/resources, MaxResourceFiles=50000, MaxResourceUnpackedBytes=800 MB)`：
   - 拒绝空 ZIP、超文件数、超解压总大小；
   - 拒绝绝对路径、`..`、非法路径字符、重复条目、符号链接；
   - 每次写文件前再次确认目标在 `resources/` 目录内，限制单文件读取不超过声明大小；
6. **原子落盘**：把启动器与解压后的 `resources/` 放在临时目录，全部通过后一次性重命名为 `data/apps/<id>/<version>/`；任何一步失败清理临时目录，旧可用版本不受影响；
7. **写入发布记录**并启动插件进程；若启动/健康检查失败按原有状态机进入 `error` 或回滚逻辑。

资源包与启动器**各自独立签名、独立校验**，但共享同一个插件版本号与一次安装事务；因此用户只会看到一次“安装/升级”，不会出现“先装启动器再装资源”的割裂体验。

## 5. 运行时调用机制

### 5.1 核心启动插件

`plugins.go` 启动 sidecar 时检查 `data/apps/<id>/<version>/resources` 是否存在：

- 存在：追加参数 `--resources-dir <绝对路径>`；
- 不存在：不追加，插件按单文件内嵌 UI 运行。

插件启动后仍监听核心分配的 Unix Socket，权限、配置、沙箱 iframe、CSP 与反向代理链路完全沿用现有插件体系。

### 5.2 插件 SDK 资源解析

`server/pkg/pluginsdk`：

- 解析 `--resources-dir`；若目录存在，设置 `s.resources = os.DirFS(resourcesDir)`；
- `readAsset(rel)` 优先 `fs.ReadFile(s.resources, rel)`，未找到再回退 `fs.ReadFile(s.ui, rel)`（s.ui 为启动器 `go:embed all:fallback` 的兜底页）；
- 静态路由规则：`index.html` 与 HTML 返回 `Cache-Control: no-cache`，其他静态资源带私有缓存；由于插件内容路径包含会话短令牌（`/api/appstore/content/<cpa_...>/`），不同打开会话 URL 不同，不会因旧版本缓存导致升级后继续加载旧 UI；
- 若资源包缺失或损坏但启动器仍在：优先显示兜底页，提示“资源包未就绪，请在应用中心重新安装/更新”，而不是白屏。

### 5.3 插件前端与宿主 RPC

插件前端运行在受控 iframe（opaque-origin 沙箱）内，通过统一 SDK `_cloudpan_sdk.js` 使用 `window.__cpRpc` 调用宿主能力（`file.pick`、`file.saveAs`、`file.save`、`storage.get/set`、`ui.toast/title/close/open` 等）。资源包中的 UI 与内嵌 UI 拥有完全相同的 SDK 与权限模型，不因外置而获得额外能力。

## 6. 构建与发布流水线（私有侧）

开发者在 `/www/wwwroot/yun.johngko.com/private/plugins/<id>/` 修改源码后执行：

```bash
cd /www/wwwroot/yun.johngko.com/private/plugins/<id>
./build.sh                     # go build -trimpath -ldflags="-s -w" 生成启动器（embed fallback + manifest）
python3 /www/wwwroot/yun.johngko.com/private/release/release-plugin.py <id>
```

`release-plugin.py` 的行为：

1. 读取 `manifest.json`，按 `manifest.version` 生成版本目录；
2. 打包启动器二进制到 `public/v1/packages/<id>/<version>/linux-amd64`，计算 size/SHA-256 并 Ed25519 签名写入目录条目；
3. 若存在 `resources/` 目录：按文件名排序、ZIP_DEFLATED(9) 压缩为 `resources.zip`，跳过隐藏文件（`.` 开头或路径中含 `/.`）；
4. 计算资源包 size/SHA-256 与 Ed25519 签名，复制到 `public/v1/packages/<id>/<version>/resources.zip`，把四个 `resource*` 字段写入 catalog 条目；
5. 更新 `catalog.json` 并重新生成 `catalog.sig`，保存发布记录到 `/www/wwwroot/yun.johngko.com/private/release/releases/<id>/<version>.json`；
6. 发布产物在 `/www/wwwroot/yun.johngko.com/private/release/out/<id>/<version>/` 留存，旧版本保留用于回滚。

发布边界门禁：

- `release-plugin.py` 只读取私有目录并写商店静态目录，不接触 GitHub；
- 核心仓库 `release-core.sh` 推送前扫描 `extensions/`、`cloudpan-extensions/`、`cloudpan-release/`、`*.key`、`.cpapp`、插件 ELF、`server/data/` 等，发现即阻断；
- 插件源码、资源包源文件（`resources/` 原目录）与签名私钥永不进入 GitHub。

## 7. Premiere 视频剪辑插件实现

### 7.1 交付结构

- 插件 ID：`premiere`，显示名：`Premiere 剪辑`，版本 `1.0.0`，平台 `linux-amd64`；
- 启动器：Go 编写，仅 `//go:embed all:fallback` 与 `manifest.json`，体积约 7 MB；不包含完整剪辑 UI；
- 资源包：`resources.zip` 约 0.05 MB（随 UI 迭代增长），包含：
  - `index.html`：三栏 NLE 工作台骨架与图标；
  - `app.css`：深色专业剪辑主题；
  - `app.js`：素材库、Canvas 合成预览、多轨时间线、属性检查器、导出编码逻辑；
  - `_cloudpan_sdk.js`：宿主 RPC SDK；
  - `icon.svg`：紫色渐变剪辑图标。
- 商店图标 `icons/premiere.svg` 同步发布；核心 `appCustomIcons.ts` 包含 `premiere` 映射与内联图标，桌面/开始菜单/应用中心统一使用。

### 7.2 功能架构

- **素材库**：本地文件导入（`file.pick` 或文件选择器）与云盘素材导入；缩略图/时长/类型信息；搜索；双击或拖拽到时间线；
- **节目监视器**：Canvas 逐帧合成渲染；支持变换（位置/缩放/旋转/不透明度）、基础滤镜（亮度/对比度/饱和度/模糊等）、文本绘制（描边、底条、对齐）、转场与淡入淡出；播放/暂停、定位、时间码；
- **多轨时间线**：T1 文本轨、V2 叠加轨、V1 主视频轨、A1 音频轨；片段拖拽移动/跨轨、左右把手裁剪、吸附、缩放/适应、分割、复制、删除、撤销/重做；空格/`S`/`Delete`/`Ctrl+Z`/`Ctrl+D` 快捷键；
- **属性检查器**：项目设置（分辨率/帧率）、文本预设/内容编辑、滤镜、变换、音量、淡入淡出、素材重链接；输入框绑定渲染时的 clip id，避免切换选中片段时失焦原生 `change` 事件误写当前选中片段；
- **项目持久化**：`storage` RPC 自动保存；项目导出/导入 `.cpvideo.json`；云盘素材可自动重新拉取恢复，离线本地素材支持重新链接；
- **导出**：`MediaRecorder` + Canvas `captureStream` + WebAudio 混音输出 WebM（VP9/VP8 + Opus）；固定准备阶段等待媒体就绪后再设置导出状态与 `startPerf`，避免准备期间 rAF 提前进入逐帧导出；支持保存到云盘或下载本机；
- **错误与兜底**：资源包缺失时启动器显示兜底说明；导出流程异常捕获后恢复 UI 并清理 MediaStream/AudioNode。

### 7.3 本次实测结果（生产 instance）

- 安装 `premiere@1.0.0` 状态 `ready`，资源包 42 KB 解压到 `data/apps/premiere/1.0.0/resources`；
- 端到端：登录 → 开始菜单打开 → 导入 `test_clip.mp4` → 添加文本“导出测试”并立即点击视频片段（失焦 change 不再覆盖视频 clip 名称）→ 播放头 2s 分割（V1 成功分成两段且名称保持 `test_clip.mp4`）→ 导出 1280×720@30fps 5s WebM（约 1.2 MB，VP9+Opus）成功，控制台零错误。

## 8. 天气插件实现与核心门控

- `weather@2.0.0` 独立官方插件二进制（约 7.03 MB），`manifest.permissions = ["weather.read","ui.toast"]`；UI 含 45 个中国城市表、自动定位、Open-Meteo 当前天气/AQI/24 小时/15 日预报、城市与偏好存储、30 分钟 TTL 缓存；
- 宿主 `PackageHost.vue` 新增 `weather.locate` RPC 能力（校验 `weather.read` 权限后调用核心 `GET /api/weather/locate` 离线 IP 定位）；
- 核心 `security.go` 的插件沙箱 CSP 精确放行 `https://api.open-meteo.com` 与 `https://air-quality-api.open-meteo.com` 到 `connect-src`，其余沙箱隔离策略不变；
- 核心桌面天气卡 `WeatherWidget.vue`、日历天气条 `WinDateBox.vue`、小组件 `WxCard.vue` 通过 `hasApp('weather')` 门控：未安装天气插件时隐藏且不请求天气数据，安装并 `ready` 后自动加载；
- 商店图标 `icons/weather.svg` 与核心 `appCustomIcons.ts` 同步。

## 9. 安全边界与限制

| 项目 | 限制/策略 |
|---|---|
| 启动器二进制 | `MaxPackageBytes` 下载上限；ELF 魔数、平台匹配、SHA-256、Ed25519 签名、临时握手校验 |
| 资源包下载 | `MaxResourceBytes = 512 MB`；size/SHA-256/Ed25519 签名三重校验 |
| 资源包解压 | `MaxResourceFiles = 50000`；`MaxResourceUnpackedBytes = 800 MB`；禁止符号链接/路径穿越/重复路径/绝对路径 |
| 运行挂载 | 只通过 `--resources-dir` 指向核心版本目录；插件仍只能写 `--data-dir`；不暴露商店私钥与插件源码 |
| 权限 | 资源包 UI 与内嵌 UI 使用同一 `manifest.permissions` 白名单；新增 RPC 必须显式授权 |
| 沙箱 | iframe opaque-origin + CSP `sandbox allow-scripts ...`；天气插件仅精确放行 Open-Meteo 两个域名 |
| 发布 | 商店静态目录只包含 catalog/catalog.sig/icons/packages 签名产物；私有源码目录与 `cloudpan-release` 永不进 Git |

资源包限制按当前实现常量记录；如未来需要 1 GB+ 资源包，应单独调大 `MaxResourceBytes`/解压限制并评估磁盘配额与下载超时，而不是绕过校验。

## 10. 升级、回滚与失败处理

- **同版本重装**：应用中心重新安装同版本会重新下载并校验启动器+资源包，替换版本目录后重启插件进程；
- **新版本升级**：新版本写入新的 `data/apps/<id>/<newver>/`，保留旧版本目录用于回滚；插件进程切换到新版本；
- **资源包缺失**：`--resources-dir` 不追加或目录不存在时，启动器使用内嵌兜底页，避免白屏；应用中心可重装修复；
- **签名/哈希失败**：安装直接在临时目录阶段失败并清理，不覆盖现有可用版本；
- **导出/宿主异常**：前端在 `try/catch` 中恢复 UI 与资源（停止 MediaStream tracks、释放 AudioNode、恢复 Canvas 尺寸），错误以 toast 提示；
- **缓存**：内容路径按会话短令牌隔离，打开应用即新 URL；更新资源后用户重新打开应用即可加载新版本。

## 11. 运行维护命令（私有侧）

```bash
# 构建并发布插件（启动器 + 可选 resources.zip + 重新签 catalog）
cd /www/wwwroot/yun.johngko.com/private/release
python3 release-plugin.py <plugin-id>

# 同步商店图标（发布器不会自动复制）
cp /www/wwwroot/yun.johngko.com/private/plugins/<id>/resources/icon.svg /www/wwwroot/yun.johngko.com/private/appstore/public/v1/icons/<iconKey>.svg

# 刷新目录并安装/升级（生产管理 API）
# POST /api/admin/appstore/catalog?refresh=1
# POST /api/admin/appstore/install {"id":"...","version":"..."}

# 核心发布（防泄漏扫描 + 测试 + 构建发布包 + 推 GitHub + tag）
cd /www/wwwroot/yun.johngko.com
bash scripts/release-core.sh --release <version> --push
```

## 12. 后续演进

1. **多资源包拆分**：在现有四字段基础上可扩展 `resourcePacks[]`（名称/路径/大小/哈希/签名/挂载子目录），支持“核心 UI 包 + 素材模板包 + 字体包”按需下载；
2. **增量升级**：为资源包增加内容哈希文件名/版本清单，减少大 UI 包重复下载；
3. **启动器瘦身**：将 `pluginsdk` 最小运行时保持在 3–8 MB 量级，把非必要调试/遥测能力移出；
4. **跨平台**：`catalog` 条目按 `platform` 提供 `linux-amd64`/`windows-amd64`/`linux-arm64` 启动器与对应资源包（资源包可跨平台共享同一份）；
5. **可观测性**：在插件健康检查中上报资源来源（external/fallback）与资源版本，便于应用中心展示“资源包已就绪/兜底模式”。


## 13. Vue 构建型插件（云幕剪辑 yunmu）的构建与资源包

`yunmu` 是首个完整采用 Vue 3 + TypeScript + Pinia + Vite 构建的插件：前端位于 `frontend/`，时间线交互层本地化 vendor 在 `vendor/vue-clip-track/`（MIT；已移除嵌套 `.git`，上游历史备份在 `/www/wwwroot/yun.johngko.com/private/release/source-backups/vue-clip-track-upstream.git`），资源输出目录为插件根下的 `resources/`。

构建链路（`/www/wwwroot/yun.johngko.com/private/plugins/yunmu/build.sh`）：

1. 若 `frontend/node_modules` 不存在则执行 `npm ci`（锁定 `frontend/package-lock.json`）；
2. 执行 `cd frontend && npm run build`，Vite 将产物写入 `../resources/`（`index.html`、`assets/index-*.js`、`assets/index-*.css`、`icon.svg` 等）；
3. 执行 `go build -mod=mod -trimpath -ldflags "-s -w" -o /www/wwwroot/yun.johngko.com/private/release/out/yunmu/2.0.0/linux-amd64 .`（必须 `-mod=mod`，避免顶层 JS `vendor/` 干扰 Go vendor 机制）；
4. `release-plugin.py yunmu` 把 `resources/` 打成 `resources.zip`（约 0.10MB），与约 7MB 的启动器二进制分别计算 size/SHA-256/Ed25519 签名并写入 catalog；
5. 核心安装时分别验签并解包到插件数据目录，插件启动通过 `--resources-dir` 挂载，SDK 优先读取外部资源包，缺失时回退到内嵌 `fallback/index.html`。

二次开发规则：修改前端源码后必须重新 `npm run build` 并走 `release-plugin.py yunmu` 重新签名发布（`yunmu/resources/` 是再生成物，已列入私有 Git `.gitignore`）；新增依赖必须提交更新后的 `package-lock.json`；不得为插件提供独立运行入口或独立 dev server，所有验收均在 CloudPan PackageHost 内完成。

### 插件源码基线与发布前校验

- 全部 29 个插件（27 个 `go:embed ui` 静态插件 + yunhui、yunmu 两个资源包插件）均本地化到 `/www/wwwroot/yun.johngko.com/private/plugins`，并建立无 remote 的私有 Git 仓库；
- `/www/wwwroot/yun.johngko.com/private/release/plugin-sources.json` 是机器可读索引；`/www/wwwroot/yun.johngko.com/private/release/verify-plugin-sources.sh` 是发布前置校验脚本（要求每个插件包含 `manifest.json`、`README.md`、`THIRD_PARTY_NOTICES.md`、可执行 `build.sh`、源码目录与自检脚本，且不得有越界符号链接）；
- `release-plugin.py` 在发布任何插件前自动执行上述校验，缺项即阻断签名发布。
