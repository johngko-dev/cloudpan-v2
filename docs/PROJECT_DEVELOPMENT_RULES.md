# CloudPan 项目开发与发布规则（长期有效）

> 本规则适用于 CloudPan 项目以及作者后续使用任何开发工具、编程语言、框架或 AI 助手参与的相关软件开发工作。所有协作者和 AI 助手接手任务前必须先阅读并遵守本文件。

## 1. 核心原则：插件源码永不公开

1. **插件源码是私有资产**：所有官方应用插件的源码、资源、构建脚本、构建缓存、签名私钥，只保存在作者母服务器/私有开发工作区（如 `/www/wwwroot/yun.johngko.com/private/plugins/`、`/www/wwwroot/yun.johngko.com/private/release/`），**禁止提交、推送、上传到 GitHub 或任何公开仓库/公开文件分享**。
2. **GitHub 只发布核心**：`github.com/johngko-dev/cloudpan-v2` 只允许包含核心网盘源码、核心文档、核心构建/安装脚本、核心发布清单和必要的核心测试；不包含任何插件源码、插件二进制、插件构建产物、`.cpapp` 包、商店签名私钥、生产数据库/配置/证书。
3. **插件只分发已签名产物（单文件二进制，或“单文件启动器 + 签名资源包”）**：每个插件在私有构建区编译为单个原生可执行文件（`go build -trimpath -ldflags="-s -w"`，内嵌最小兜底 UI 与 `manifest.json`）；大型插件的完整前端/素材可拆为独立 `resources.zip` 资源包，由 `release-plugin.py` 与启动器分别计算大小、SHA-256、Ed25519 签名并发布到官方应用商店 `https://yun.johngko.com/appstore/v1`。资源包源码与插件源码同样只保留在作者私有工作区，禁止上传 GitHub 或任何公开仓库。用户和母程序都只安装/升级官方签名的插件产物。
4. **母程序与用户程序同一规则**：`yun.johngko.com`（绑定 `110.81.153.109`）是作者私人母网盘 + 官方应用商店，但母程序自身也必须在应用中心按“安装 → 配置/测试 → 保存 → 就绪 → 启停/升级/回滚”的官方插件模式运行，不存在直接加载插件源码或绕过配置状态的特权路径。
5. **跨工具长期生效**：以后无论更换哪种开发工具、语言、框架或 AI 开发工具，都必须继续遵守“插件源码禁止公开、GitHub 只发核心、插件对外只发已签名单文件二进制”的规则。

## 2. 核心与插件职责边界

- **核心（公开）**：账号/认证/会话、用户与分组/RBAC/配额、存储策略与文件内核、上传下载/回收站/标签/收藏/搜索/缩略图/raw 流、分享、通知/Webhook/任务/离线下载/系统监控/设置/管理控制台/应用中心、插件平台（商店下载验签、二进制安装/启动/健康检查/升级回滚/卸载、配置 schema 引擎与加密存储、插件状态机、权限门控、反向代理、插件 SDK、核心更新器）。
- **插件（私有源码，对外二进制）**：Office 编辑器、在线 PS、浏览器、终端、PDF 工具箱、压缩包查看、测速、空间分析、壁纸、媒体查看/播放、白板、思维导图、流程图、CAD、SVG、代码编辑、记事本、电子书/邮件/照片/音乐/计算器等全部可选应用。
- 新功能开发前先判断：属于核心系统能力才进核心仓库；属于可选应用/集成/前端交互的一律做成插件。禁止把插件专属后端、页面、系统设置、功能权限 key 硬编码回核心。

## 3. 插件状态与配置闭环

- 状态机：`not_installed` → `needs_config`（必填配置未保存/测试失败）→ `ready`（配置测试通过且进程健康；零配置插件健康即就绪）→ `disabled`（停用保留配置）/`error`（启动或健康失败）；升级失败自动回滚旧版本。
- 每个插件在自己的 `manifest.json` 声明 `configSchema`（字段类型、必填、默认值、secret、list 子字段）与 `activation: auto | config_required`。
- 必填配置插件（如 `officeeditor` 的 Document Server 地址/JWT、`browser` 的代理安全确认与策略、`terminal` 的 Shell/SSH 安全确认与范围）在配置保存并通过连接测试前，普通用户入口、文件关联与后端路由不得开放；管理员也不能绕过 `needs_config`。
- 配置由核心统一存储到 `plugin_configs`，secret 字段使用 AES-256-GCM 加密（密钥仅留服务器 `server/data/pluginconfig.key`），接口只回掩码/是否已填写，审计与日志不记录明文。
- 插件二进制只监听核心分配的 Unix Socket，不直接接触数据库凭据、不直接暴露公网端口；核心重启/插件升级后必须重新注入已解密配置并校验握手版本，崩溃/孤儿进程需被回收。

## 4. 发布流程与防泄漏门禁

- **插件发布**：在私有目录修改源码 → 构建启动器二进制（存在 `resources/` 时自动打包 `resources.zip`）→ `release-plugin <id>` 分别签名并发布 catalog → 母程序应用中心升级 → 真机验证。旧版本产物保留用于回滚。大型插件分发设计见 `docs/PLUGIN_RESOURCE_PACK_DESIGN.md`。
- **核心发布**：修改核心 → 本地构建/测试（Go 测试、前端构建、关键 E2E）→ 提交后用 `scripts/release-core.sh --release <版本> --push` 做防泄漏扫描、构建校验、生成 `release-artifacts/cloudpan-linux-amd64-v<版本>.tar.gz` 并推送 `github.com/johngko-dev/cloudpan-v2` 与 tag（旧仓库 `johngko-dev/cloudpan` 保持不变）→ 把发布包作为资产上传到对应 GitHub Release，核心在线更新器默认读取 `johngko-dev/cloudpan-v2` 的最新 Release 完成升级。
- **防泄漏检查必须阻断**：`extensions/`、根级 `plugins/` 插件源码目录、`*.cpapp`、`.key`/证书私钥、插件 ELF 二进制、`server/data/`、`env.local`、构建缓存、数据库导出、代理解密后凭据/令牌；任何一项出现在待提交文件或被 Git 跟踪文件中，`release-core.sh` 必须中止。
- 推送 GitHub 和下载海外资源使用用户提供的 HTTP 代理（凭据仅存于用户偏好记忆/环境，不写入仓库文件、不打印日志）。GitHub 凭据仅通过环境变量或受保护的服务器凭据文件临时注入，不落入提交历史。

## 5. 安全与数据不变量

- 升级/迁移前必须备份生产数据库、站点源码、插件配置、商店 catalog 与私钥；迁移脚本幂等且可回滚。
- 不改动/删除用户文件和分享数据；卸载插件不得删除云盘用户内容。
- 插件二进制安装前必须校验 SHA-256 与官方 Ed25519 catalog 签名，并做临时启动握手校验 manifest id/version；不匹配立即拒绝。
- 前端插件运行在受控 iframe 中；除明确受信任且经过安全评审的特权插件（如 Office 需要同源 ONLYOFFICE API）外，保持严格沙箱与 CSP。


## 6. 全部插件源码本地化与私有 Git 基线

1. **28 个插件全部源码化、可编辑**：应用中心全部插件（含天气 `weather`、云幕剪辑 `yunmu`）均以完整可修改源码保存在 `/www/wwwroot/yun.johngko.com/private/plugins/<id>/`。每个插件必须包含 `manifest.json`、`main.go`、`build.sh`、`ui/`（或 `frontend/` + `vendor/`）、`README.md`、`THIRD_PARTY_NOTICES.md` 与可执行自检 `tests/smoke.sh`（`yunmu` 为 `frontend/tests/core.test.ts`）。前端静态 `ui/` 即本地化源码，可直接修改后构建；禁止只保留压缩/混淆后的黑盒产物作为唯一源码。
2. **源码索引**：`/www/wwwroot/yun.johngko.com/private/release/plugin-sources.json` 登记全部 28 个插件的 ID、名称、版本、源目录、技术栈、构建/测试命令、锁文件、上游来源与可二次开发标记。任何新增、改名或下架插件都必须同步更新索引。
3. **私有 Git（无 GitHub remote）**：`/www/wwwroot/yun.johngko.com/private/plugins` 初始化私有 Git 仓库，`.gitignore` 排除 `node_modules/`、`resources/`、`_upstream-source/`、二进制/日志/密钥。该仓库只能保存在本地私有环境，**绝不配置 GitHub 或任何公开 remote**。定期用 `git bundle create /www/wwwroot/yun.johngko.com/private/release/source-backups/<名称>.bundle --all` 做离线备份；2026-12-24 基线见 `/www/wwwroot/yun.johngko.com/private/release/source-backups/cloudpan-extensions-baseline-20261224.bundle`。
4. **上游与许可**：第三方来源与许可证保留在 `ui/vendor/`、`ui/epub/` 等目录及 `THIRD_PARTY_NOTICES.md` 中；`_upstream-source/` 仅作只读上游快照，不进入公开仓库。新增第三方组件必须同时保留来源与 LICENSE 原文。
5. **发布前置门禁**：`release-plugin.py` 在签名发布前自动执行 `bash /www/wwwroot/yun.johngko.com/private/release/verify-plugin-sources.sh`，检查 28 个插件索引、清单、README/第三方说明、构建/测试脚本、源码目录与符号链接边界；任一项缺失即中止发布。
6. **命名与迁移**：原 `premiere` 已正式更名为 **云幕剪辑（CloudMuse Studio，`yunmu`）**，旧版归档已在迁移验收后清理；旧自动保存键由核心启动迁移 `MigratePremiereToYunmu` 幂等复制到 `app.yunmu.autosave_v2`。云幕剪辑是 CloudPan 独立插件，必须在应用中心安装并在 PackageHost 内运行，禁止独立运行、独立 dev server 或独立对外部署。
