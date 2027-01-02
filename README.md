# CloudPan

**自托管云盘 + WebOS 云端桌面，一套真正部署在自己服务器上的私有云。**

![Version](https://img.shields.io/badge/version-v2.6.5-2563eb)
![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)
![Vue](https://img.shields.io/badge/Vue-3-42b883?logo=vue.js&logoColor=white)
![License](https://img.shields.io/badge/license-MIT-22c55e)

> 在线演示：<https://yun.johngko.com> · 下载中心：<https://yun.johngko.com/downloads/> · [GitHub Releases](https://github.com/johngko-dev/cloudpan-v2/releases)

## 一键在线安装部署

无需克隆仓库、无需 Docker，复制一行命令即可完成安装并注册开机自启（默认端口 `18322`）：

**Linux / macOS（二进制版，推荐，无需 Go/Node）**

```bash
curl -fsSL https://raw.githubusercontent.com/johngko-dev/cloudpan-v2/main/install.sh | bash
```

**Linux / macOS（源码版，自动安装 Go/Node 依赖并构建）**

```bash
curl -fsSL https://raw.githubusercontent.com/johngko-dev/cloudpan-v2/main/install.sh | bash -s -- --source
```

**Windows x64（二进制版，PowerShell 5.1+）**

```powershell
powershell -ExecutionPolicy Bypass -Command "irm https://raw.githubusercontent.com/johngko-dev/cloudpan-v2/main/install.ps1 | iex"
```

**Windows x64（源码版，自动用 winget 补装 Go/Node 并构建）**

```powershell
powershell -ExecutionPolicy Bypass -Command "$env:CP_INSTALL_SOURCE='1'; irm https://raw.githubusercontent.com/johngko-dev/cloudpan-v2/main/install.ps1 | iex"
```

也可以到 [GitHub Releases](https://github.com/johngko-dev/cloudpan-v2/releases) 下载对应平台的二进制包（Linux / macOS 为 `.tar.gz`，Windows 为 `.zip`，附 `SHA256SUMS`），解压后在包目录执行 `bash install.sh`（Windows：双击 `install.bat`，或执行 `powershell -ExecutionPolicy Bypass -File .\install.ps1`；在解压目录直接双击 `start.bat` 也会自动安装并启动）即可本地一键部署。指定安装目录、端口或管理员密码时追加 `--dir` / `--port` / `--admin-user` / `--admin-password`（Windows 参数为 `-Dir` / `-Port` / `-AdminUser` / `-AdminPassword`）；安装脚本会自动下载并校验 SHA-256。

- **发布资产矩阵**：`cloudpan-linux-amd64-vX.Y.Z.tar.gz`、`cloudpan-linux-arm64-vX.Y.Z.tar.gz`、`cloudpan-darwin-amd64-vX.Y.Z.tar.gz`、`cloudpan-darwin-arm64-vX.Y.Z.tar.gz`、`cloudpan-windows-amd64-vX.Y.Z.zip` 与 `SHA256SUMS`；源码压缩包直接使用 GitHub tag 自动生成的归档。
- **安装后管理**：Linux / macOS 执行 `cloudpanctl status|logs|restart|stop|uninstall [--purge]`；Windows 执行 `powershell -ExecutionPolicy Bypass -File "$env:LOCALAPPDATA\Programs\CloudPan\cloudpanctl.ps1" status`，或直接双击安装目录内的 `start.bat` / `stop.bat` / `restart.bat` / `status.bat` / `logs.bat` / `upgrade.bat`。Linux root 安装使用 systemd，macOS 使用 launchd，Windows 使用计划任务；非 root 环境使用后台进程。
- **应用中心统一从官方商店安装插件**：无论源码版还是二进制版，安装完成后都只有一个纯核心程序；打开桌面「应用中心」后，所有可选应用（白板、云绘、云幕剪辑、Office 编辑器、天气等）统一从 `https://yun.johngko.com/appstore/v1` 下载并按官方 Ed25519 公钥验签安装，源码版与二进制版共用同一插件来源，不随包分发任何插件源码或插件二进制。
- **在线升级**：核心支持在管理后台检查并安装新版本；更新器会按当前系统与架构自动选择对应平台的 Release 资产，下载校验后替换并重启（Windows 通过重启进程完成替换）。

## 项目简介

CloudPan 是一套用 **Go + Vue 3** 编写的私有云盘与网页桌面系统：后端使用 Gin、GORM 与 SQLite/MySQL，前端使用 Vue 3、TypeScript、Vite 与 Pinia，构建时通过 `go:embed` 把前端打进单个可执行文件。部署时不需要 Docker，下载一个核心程序、运行一条安装命令，就能拥有一套带登录、桌面、多窗口、文件管理、在线办公、分享协作、应用商店和管理控制台的完整私有云。

它不只是「把文件放到网页上」。登录后你会看到一台真正的云端电脑：开机动画、登录页、桌面、开始菜单、悬浮任务栏、控制中心、通知中心、小组件和多窗口管理一应俱全；桌面内提供 Windows 12、macOS、Deepin 三套主题，支持窗口拖拽、贴边分屏、最大化、Alt+Tab 切换和应用快捷方式。文件、分享、任务、回收站、设置、管理后台都是桌面里的原生窗口应用。

**核心与插件分离，是 CloudPan 最重要的架构边界：**

- 本仓库只包含核心程序与核心桌面应用：登录、存储、上传下载、分享协作、回收站、任务、用户与权限、审计、桌面宿主、应用安装器与运行沙箱等；插件源码保存在作者私有开发环境，不进入公开仓库或发布包。
- 官方应用商店当前上架 **28 款插件**：白板、思维导图、流程图、云绘、云幕剪辑、Office 编辑器、PDF 阅读器与工具箱、代码编辑器、图库、媒体播放器、壁纸中心、浏览器、终端等，全部从 `https://yun.johngko.com/appstore/v1` 按需下载，经 Ed25519 验签后安装，可独立升级、回滚、停用和卸载。
- 核心保持轻巧、可独立升级；无论源码版还是二进制版，应用中心共用同一个官方商店，不随核心包分发任何插件源码或插件二进制。
- **大插件下载与反向代理超时说明**：流程图、CAD 看图等插件包约 75–80MB，核心下载超时已放宽到 10 分钟并按连接/响应头分段控制。若核心部署在 Nginx/Caddy 等反向代理后，请将 `proxy_read_timeout` / `proxy_send_timeout` 设置为不低于 `300s`；若站点接入了 Cloudflare，其 100 秒源站超时可能导致安装请求返回 524，建议管理接口或应用中心安装走直连域名或关闭该路径的代理缓存。

**核心亮点**

- **私有云盘底座**：多磁盘与多存储策略、秒传与断点续传、回收站、历史版本、标签、全文检索、存储分析与重复文件清理。
- **完整分享协作**：外链提取码、有效期、下载次数、E2E 客户端加密分享、文件收集分享、站内用户/用户组共享，以及在线 Office 多人协作。
- **桌面级 WebOS**：三套主题、多窗口贴边分屏、开始菜单/全局搜索、控制中心、通知中心、桌面小组件、命令面板、Alt+Tab 与独立应用模式。
- **多端覆盖**：独立竖屏移动 WebOS、PWA 安装与照片自动备份、完整原生 Android 与 HarmonyOS NEXT 客户端，以及可调用本地硬件加速视频导出的本机渲染助手。
- **开放协议与挂载**：WebDAV、S3 网关、123 云盘、阿里云盘、百度网盘、天翼云盘（实验性）与离线下载。
- **可运维、可审计**：TOTP 两步验证、API 令牌、细粒度配额、分享/共享/操作审计日志、系统监控、备份恢复，以及 GitHub 公开版的在线系统更新。
- **五平台一键部署**：Linux（amd64 / arm64）、macOS（amd64 / arm64）、Windows（amd64）二进制部署包，核心也可从源码一键构建安装。

## 功能详细介绍

### Web 桌面体验

- **三套完整主题**：Windows 12 概念版、macOS 与 Deepin DDE 风格；支持浅色/深色/跟随系统，管理员可在站点设置里全局切换站点主题。
- **桌面壳**：开机动画、登录/注册/游客入口、锁屏、桌面快捷方式、桌面右键菜单、图标按名称排序与尺寸切换。
- **窗口管理**：拖拽移动、八向缩放、最大化/还原、贴边分屏（Snap Assist）、窗口贴靠建议、Alt+Tab 切换器、任务栏窗口预览和快捷键帮助。
- **开始菜单与全局搜索**：双栏开始菜单支持应用与文件搜索、固定应用、「所有应用」列表，以及从开始菜单创建桌面快捷方式。
- **控制中心、通知中心与小组件**：快捷开关、通知历史与未读角标；时钟/日历、天气、存储空间、传输任务和 SSH 快捷连接等小组件。
- **个性化**：每套主题内置多张壁纸并支持深色模式；壁纸中心可管理自定义壁纸与定时轮换；支持 `⌘K` 命令面板。
- **独立应用模式**：通过 `#/app/<应用ID>` 可直接全屏打开单个应用，适合嵌入运维面板或作为独立工具入口。

### 文件管理

- **多存储策略与多盘符**：GitHub 公开版全新安装默认只预置一个 **1GB 本地 C 盘**，挂载目录为项目根目录下的 `storage/c`（不是 `server/data` 内；已有部署的磁盘与文件不会被改动），可在管理控制台按需增删改容量、名称与根目录或挂载更多本地盘；云盘挂载后同样出现在「此电脑」。
- **多用户权限与云盘隔离**：管理员在用户组权限矩阵里显式勾选可用的存储盘、核心功能和应用中心插件（默认全部关闭）；普通用户访问管理员挂载的百度/阿里等云盘时，只能在自动创建的个人目录内查看、上传和删除，管理员保持全盘视图。
- **资源管理器**：多标签、网格/列表双视图、虚拟滚动大目录、侧栏快速访问、最近使用、用户标签、多选批量操作与右键菜单。
- **上传与传输**：分片上传（默认 8MB）、断点续传、并发控制、SHA-256 秒传、同名文件跳过/覆盖/重命名策略、配额预检；传输面板支持暂停、继续、取消、失败重试与实时速度。
- **下载与预览**：单文件 Range 断点续传、多选流式 zip 打包下载、图片/音频/视频在线预览、视频转码（外部 ffmpeg，按硬件能力探测 qsv/nvenc/vaapi）以及 HMAC 无状态直链。
- **回收站与历史版本**：删除默认进入回收站，支持还原、彻底删除、清空和超期自动清理；编辑覆盖自动归档历史版本，可下载或还原，保留数量与天数由用户组策略控制。
- **检索与分析**：文件文本懒索引与浏览器端 OCR 入库支持全文搜索；存储分析按目录、类型、大文件盘点占用并列出同内容多副本，提供重复清理入口。
- **编辑锁与配额**：90 秒编辑锁防止多人同时覆盖写入（被锁路径返回 423，WebDAV 同拒）；启动时自动对账配额，配额不足时提前拦截上传。

### 分享与协作

- **外链分享**：支持提取码、有效期、剩余下载次数、公开分享页、在线预览与一键转存；分享链接支持目录浏览、文件下载和多文件打包。
- **E2E 加密分享**：客户端加解密、服务端零明文。使用 PBKDF2-SHA256 10 万轮派生双密钥、AES-256-CTR 与 HMAC-SHA256 encrypt-then-MAC（`v2:` 密文格式），历史 `v1` 链接只读兼容；分享中心显示 E2E 徽标。
- **文件收集分享**：适合收作业、收素材、收投稿；匿名访客通过 init/chunk/complete 三件套直接上传，单文件上限 2GB，带会话配额预检与 IP 限速。
- **站内共享**：按用户、用户组或所有人共享目录，分别设置只读（ro）或可写（rw）；收到共享后出现在「来自他人的共享」，支持继续转分享。
- **我的共享 / 分享中心**：统一管理外链分享与内部共享，查看访问数据、有效期与权限，支持撤销；管理员可查看分享审计与共享审计记录。
- **在线 Office 协作**：Word / Excel / PowerPoint 在同一编辑器内预览与协作，支持共同编辑、批注、修订、实时聊天与自动保存，并同步「正在编辑」状态。

### 办公与文档

- **Office 编辑器**：自研 Office 工作台接入 ONLYOFFICE Document Server，支持模板新建、最近文档、静态预览回退与表格编辑；在线编辑采用 34px 紧凑快捷栏与专注编辑模式释放编辑区，支持多 Document Server 健康探活与按优先级故障切换。
- **PDF 阅读器**：基于 pdf.js，支持批注高亮、便签、书签、阅读进度记忆、深色模式和多布局阅读。
- **PDF 工具箱**：页面预览与 PNG 导出、页面整理、合并拆分、压缩优化、加密/解密、水印、PDF 转图片与图片转 PDF，产物另存不覆盖源文件。
- **多功能编辑器**：基于 Ace 的多标签代码/文本编辑器，带工作区文件树、跨文件搜索替换、UTF-8/GBK/UTF-16LE 编码切换、LF/CRLF 换行切换、会话恢复与全部保存。
- **记事本与阅读器**：轻量记事本支持打开、保存、另存和加密分享；另有压缩包浏览器（zip/tar/7z/rar、密码、GBK 编码）、Epub 电子书阅读器与 EML/MHT 邮件查看器（HTML 安全消毒）。
- **办公文件预览**：未配置 Document Server 时自动回退客户端静态渲染 docx/xlsx/pptx，保证文档仍可查看。

### 创意设计与媒体

- **云绘（自研专业图像编辑工作台，v1.6.0）**：图层组、剪贴蒙版、自由变换、内阴影与斜面浮雕、蒙版与样式、文字变形、矢量形状、16 项调整、15 类滤镜、本地智能、动作批处理与自研 3D（GLB/glTF）能力，支持海报模板和新手引导。
- **云幕剪辑（v2.5.5）**：专业级在线视频/音频剪辑，支持多视频轨、多音频轨与纯音频剪辑、关键帧动画、调色抠像、字幕、PR/AE 式时间线缩放（Ctrl+滚轮、`=` / `-` / `\` 适应窗口）、离线逐帧导出与通用 MP4 输出，可接入本机渲染助手调用本地显卡加速；导出开始即在助手控制台显示进行中任务与逐帧合成进度，并修复逐帧导出与 WebM 录制中的黑帧、闪烁及尾部黑帧问题。
- **内置免费商用字体库（离线可用）**：核心随包内置 111 款可免费商用的 WOFF2 字体（中文 35 款、西文 76 款，含 16 款自研字体、5 款 OFL 衍生字体与 6 款像素字体），通过 `/fonts/index.json` 与宿主 `fonts.list` / `fonts.read` RPC 统一提供给云幕剪辑、云绘、图片编辑器、SVG 编辑器、思维导图、流程图、白板与核心设置中的「字体库」页签；无需访问 Google Fonts 或任何 CDN，联网安装插件后断网仍可正常绘制、剪辑与导出。字体生成与清单脚本位于 `scripts/fonts/`，许可声明见 `web/public/fonts/THIRD_PARTY_NOTICES.md`。
- **设计与绘图**：白板（Excalidraw）、思维导图（`.smm`）、流程图/架构图（draw.io）、CAD 看图（DXF/DWG，mlightcad + LibreDWG WASM）、SVG 编辑器与图片编辑器（TOAST UI：裁剪、滤镜、蒙版、画笔、文字标注）。
- **图库与播放**：图库按月份聚合照片墙，Picasa 图片预览支持相框式灯箱、HEIC/HEIF 与相邻翻页；媒体中心分类浏览视频与音乐；媒体播放器支持字幕、封面与波形；音乐播放器支持歌词与播放列表并解析音频内嵌封面。

### 官方应用商店与插件矩阵

核心桌面自带 9 个基础应用：资源管理器、此电脑、回收站、任务中心、我的共享、来自他人的共享、应用中心、设置、管理控制台。其余 28 个官方插件按需从官方商店安装：

| 分类 | 应用 | 版本 | 主要能力 |
|---|---|---|---|
| 办公文档 | 多功能编辑器 `codeeditor` | 2.1.2 | 多标签、工作区文件树、跨文件搜索替换、编码与换行切换 |
| 办公文档 | 记事本 `notepad` | 2.1.2 | 轻量文本编辑、另存为与加密分享，支持桌面与移动端 |
| 办公文档 | PDF 阅读器 `pdfreader` | 2.1.2 | pdf.js 批注、便签、书签、进度记忆、深色模式与多布局，支持移动端 |
| 办公文档 | PDF 工具箱 `pdfbox` | 2.1.2 | 页面整理、合并拆分、压缩、加解密、水印与图片互转 |
| 办公文档 | 压缩包浏览器 `archiveviewer` | 2.1.2 | zip/7z/tar 族浏览、密码与 GBK、解压与清单导出 |
| 办公文档 | Epub 电子书阅读器 `epubreader` | 2.1.2 | 本地解析 EPUB、目录、翻页与阅读主题 |
| 办公文档 | EML 查看器 `emlviewer` | 2.1.4 | EML/MHT 正文与附件，HTML 内容安全消毒 |
| 办公文档 | Office 编辑器 `officeeditor` | 2.2.1 | ONLYOFFICE 在线协作、模板新建、静态预览与多 DS 诊断 |
| 创意设计 | 云绘 `yunhui` | 2.1.1 | 自研专业图像编辑：图层、蒙版、滤镜、调整、批处理与 3D |
| 创意设计 | 云幕剪辑 `yunmu` | 2.6.0 | 多轨音视频剪辑、字幕、时间线缩放、MP4 导出与渲染助手任务联动 |
| 创意设计 | 白板 `whiteboard` | 2.1.2 | Excalidraw 手绘、图形、文件图片与 `.excalidraw` 保存 |
| 创意设计 | 思维导图 `mindmap` | 2.2.3 | 思维导图编辑与 `.smm` 文件保存 |
| 创意设计 | 流程图 `flowchart` | 2.1.3 | 内嵌 draw.io 的流程图、UML 与架构图编辑 |
| 创意设计 | CAD 看图 `cadviewer` | 2.0.4 | DXF/DWG 纯浏览器渲染、缩放与标注，LibreDWG WASM |
| 创意设计 | SVG 编辑器 `svgeditor` | 2.1.3 | Method Draw 矢量编辑器，适合图标与插画 |
| 创意设计 | 图片编辑器 `imageeditor` | 2.2.2 | 裁剪、滤镜、蒙版、画笔与文字标注 |
| 媒体影像 | 图库 `photos` | 2.1.1 | 按月份分组的照片墙与灯箱查看 |
| 媒体影像 | 媒体中心 `mediacenter` | 2.1.1 | 分类浏览媒体文件并投放到播放器 |
| 媒体影像 | 媒体播放器 `mediaviewer` | 2.1.2 | Artplayer/APlayer 音视频播放、封面、字幕与波形，支持移动端 |
| 媒体影像 | 音乐播放器 `musicplayer` | 2.1.3 | 歌词与播放列表的本地音乐播放器 |
| 媒体影像 | Picasa 图片预览 `picasa` | 2.1.1 | 相框式图片浏览与灯箱，支持 HEIC/HEIF 与相邻翻页 |
| 系统工具 | 计算器 `calculator` | 2.0.2 | 标准计算器、键盘输入与连续运算，支持移动端 |
| 系统工具 | 网络测速 `speedtest` | 2.0.1 | 延迟、下载、上传测速与实时曲线 |
| 系统工具 | 存储分析 `storage_analysis` | 2.1.1 | 按类型、顶层目录、大文件盘点占用与多副本清理 |
| 系统工具 | 壁纸中心 `wallpapers` | 2.0.3 | 内置与自定义壁纸管理、代理预览和定时轮换 |
| 系统工具 | 浏览器 `browser` | 2.1.1 | 受控网页代理、多标签、书签历史、黑白名单与 SSRF 防护 |
| 系统工具 | 终端 `terminal` | 2.1.1 | 本地 Shell、SSH、SFTP，多标签、重连、危险命令确认与审计 |
| 系统工具 | 天气 `weather` | 2.0.1 | 实时天气、逐时与 15 日预报、空气质量、多城市与 IP 定位 |

### 系统工具与个性化

- **终端**：本地真实 Shell（Linux pty / Windows ConPTY）+ 远程 SSH（密码/私钥，AES-256-GCM 加密存储，主机密钥 TOFU）+ SFTP 文件面板；默认仅管理员可见与可用，可在应用权限中按用户组或用户放行。
- **内置浏览器**：多标签、历史/书签、域名黑白名单，服务端代理会改写链接、样式与编码以绕过 iframe 限制；配合短时效票据、iframe 沙箱、SSRF 防护与限速。
- **网络测速**：下载并发 3、上传并发 2，随机 payload 防压缩虚高，提供延迟与实时曲线。
- **壁纸中心与天气**：内置/自定义壁纸、定时轮换、外链同源代理；天气支持 IP 自动定位、多城市、逐时与 15 日预报、空气质量。
- **计算器与存储分析**：标准计算器支持键盘输入；存储分析提供概览、目录、类型、大文件与同内容多副本清理。
- **设置**：外观主题与壁纸、上传并发与分片、缓存与关于、账号安全、TOTP、API 令牌、WebDAV 密码、S3 凭据与移动端备份偏好。

### 管理控制台与运维

- **仪表盘**：用户、存储、分享、用量、本周新增统计，近 7 天活跃趋势，CPU/内存/磁盘/网络实时监控，运行时长与存储概览。
- **用户与用户组**：创建、禁用、重置密码、设置配额；用户组统一配置功能权限、历史版本保留数/天数、回收站保留天数等策略。
- **存储策略**：本地磁盘与云盘挂载管理、容量与状态、测通与启用；支持本地、123 云盘、阿里云盘、百度网盘与天翼云盘（实验性）。
- **站点设置**：站点名称、Logo、公告、演示文档分享、全局主题、公开地址、注册开放/邀请码、游客登录、独立应用模式、WebDAV/S3 开关、ONLYOFFICE 与邮件等配置。
- **审计与任务**：分享审计、共享审计、审计日志（可导出）、通知记录、任务监控。
- **系统更新（GitHub 公开免费版）**：从 `johngko-dev/cloudpan-v2` 的 Release 自动识别系统与架构，按二进制版或源码版分别更新，校验 `SHA256SUMS`，健康检查失败自动回滚；官方母程序不提供此更新入口。
- **备份建议**：SQLite 部署定期备份 `CP_DATA` 目录（`server/data/`，含数据库与密钥）和项目根目录下的 `storage/`（用户文件存储）；MySQL 部署用 `mysqldump` 备库，并备份 `CP_DATA`、`storage/` 与 `logs/`。迁移前一并迁移这些目录和 `env.local`。

### 多端体验

- **移动 WebOS**：窄屏自动进入独立移动端界面，不是桌面端简单缩放。首页展示文件/回收站/传输/设置与轻量应用，文件页支持面包屑浏览、上传（文件/相册/拍照）、下载、分享、删除、回收站与传输中心。
- **移动应用中心**：只展示已适配竖屏、可安全使用的应用；当前包括记事本、PDF 阅读器、媒体播放器、计算器，桌面重应用不会出现在移动端。
- **PWA 能力**：支持添加到主屏幕、离线缓存与更新恢复，以及移动端照片自动备份到 `/手机备份`（10 分钟循环，进入桌面 20 秒后首次扫描，游标保存在 IndexedDB）。
- **原生客户端**：完整原生 Android（Kotlin + Compose）与 HarmonyOS NEXT（ArkTS + ArkUI）客户端，不是 WebView 套壳；首次安装输入域名与账号密码，进入类似云手机的全屏工作空间，支持文件同步、上传下载与在线打开。
- **本机渲染助手**：Windows 本机增强组件可建立 CloudPan 本地计算桥，让云幕剪辑调用访问者本机显卡承担视频导出与渲染，降低服务器压力；导出开始即在助手控制台显示进行中任务与实时阶段进度，任务完成清理临时文件后仍保留最近任务记录；支持标准安装包、图标与系统自启。

### 账号与安全

- **账号体系**：管理员可关闭公开注册或开启邀请码；游客登录使用 24 小时临时工作区，写操作白名单默认拒绝。
- **TOTP 两步验证**：支持回复码与全站强制绑定（未绑定用户写操作返回 428）。
- **API 令牌与协议凭据**：`cpt_` 前缀 API 令牌可撤销、仅存 SHA-256；WebDAV 独立密码；S3 SigV4 每用户独立凭据；SSH 凭据 AES-256-GCM 加密存储。
- **JWT 与登录防护**：access/refresh 双令牌、refresh jti 轮换；登录失败 5 次锁定 15 分钟，登录、注册、游客、分享验码、WebDAV 与浏览器代理均有独立限速。
- **Web 安全**：默认不信任任何 `X-Forwarded-For`，通过 `CP_TRUSTED_PROXIES` 显式声明反代网段；CSP 按配置精确放行 ONLYOFFICE 来源；html/htm/xhtml/svg 强制附件下载；SSRF 三层校验覆盖离线下载、浏览器代理与 Webhook（可配置禁止内网）。
- **数据安全**：E2E 分享客户端加密、服务端零明文；直链/预览令牌支持 HTTPS 保护；访问日志自动脱敏 token、提取码等敏感参数。
- **通知与集成**：Web Push（VAPID）通知、用户级与管理员级事件 Webhook、投递记录与测试触发。

### 协议与扩展

- **WebDAV**：`/dav/{username}/`，Basic Auth + WebDAV 独立密码，可挂载进 Windows 资源管理器、macOS Finder 与 rclone；独立 IP 限速 30/min。
- **S3 网关**：`/s3` path-style，bucket = `disk-<策略字母>`，SigV4 鉴权，每用户可自助创建 S3 凭据并配合 rclone/AWS CLI 使用。
- **云盘挂载**：123 云盘、阿里云盘、百度网盘、天翼云盘（实验性）；阿里云盘/百度网盘支持手机扫码授权与 token 自动续期。
- **离线下载与内置浏览器代理**：磁力/BT/HTTP 直链下载，遵循 SSRF 三层校验与资源上限；浏览器代理支持多标签、书签历史与域名黑白名单。
- **直链与媒体能力**：HMAC 无状态直链 302、20MB/s 限速；Range 下载、服务端 zip 打包、视频转码与封面/波形信息解析。

### 性能与部署特性

- **单二进制交付**：前端静态资源通过 `go:embed` 打入 Go 二进制，运行时只需要一个可执行文件与数据目录。
- **数据库可选**：默认 SQLite 零依赖开箱即用，也支持 MySQL；数据目录 `CP_DATA` 可整体备份迁移。
- **无 Docker 依赖**：一键安装脚本自动生成配置、安装服务并等待健康检查；ONLYOFFICE、ffmpeg、云盘挂载为可选增强。
- **五平台发布**：Linux amd64 / arm64、macOS amd64 / arm64、Windows amd64 发布包与 `SHA256SUMS`，支持 systemd / launchd / Windows 计划任务托管与 `cloudpanctl` 管理。
- **插件热扩展**：核心保持轻量，业务扩展按需从官方商店安装；插件包校验签名并支持平台过滤，Windows / macOS / Linux arm64 可按当前平台获取对应插件包。

## 演示视频

[![CloudPan v2.6.3 功能演示视频](docs/media/videos/cloudpan-tour-cover.jpg)](docs/media/videos/cloudpan-v2.6.3-tour.mp4)

**3 分 27 秒 · 1920×1080 · 30fps · H.264 + AAC · 中文女声旁白 + 烧录中文字幕**

视频依次演示：登录与桌面体验、文件管理与任务中心、分享与协作、Office/PDF/代码/压缩包等办公能力、云绘与云幕剪辑等创意媒体应用、官方应用商店与系统工具、管理控制台以及移动 WebOS 和原生客户端能力。全部画面来自隔离运行的 `v2.6.3` 演示实例与全新生成的演示数据。

- 在线观看/下载：[cloudpan-v2.6.3-tour.mp4](docs/media/videos/cloudpan-v2.6.3-tour.mp4)
- 章节时间轴：`00:00` 开场 · `00:22` 桌面体验 · `00:43` 文件管理 · `01:10` 分享与协作 · `01:34` 办公与文档 · `01:59` 创意与媒体 · `02:28` 应用商店与系统工具 · `02:50` 管理后台与多端

## 界面截图

以下 **53 张**截图全部采集自真实运行的 CloudPan `v2.6.3` 隔离演示实例，使用全新生成的演示账号、站点名称、文档与媒体素材；管理控制台的主机名、路径和配置信息均已脱敏。

### 一、桌面与入口

<table>
<tr>
<td width="50%"><img src="docs/media/screenshots/login.jpg" alt="登录页：账号密码登录、注册与可选游客入口"><br><sub>登录页：账号密码登录、注册与可选游客入口</sub></td>
<td width="50%"><img src="docs/media/screenshots/desktop.jpg" alt="Windows 12 主题桌面：开始菜单、悬浮任务栏与天气小组件"><br><sub>Windows 12 主题桌面：开始菜单、悬浮任务栏与天气小组件</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/media/screenshots/start-menu-all-apps.jpg" alt="开始菜单「所有应用」：全局搜索核心应用与已安装插件"><br><sub>开始菜单「所有应用」：全局搜索核心应用与已安装插件</sub></td>
<td width="50%"><img src="docs/media/screenshots/app-center.jpg" alt="应用中心：官方商店 28 款插件在线安装、升级与回滚"><br><sub>应用中心：官方商店 28 款插件在线安装、升级与回滚</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/media/screenshots/settings.jpg" alt="设置：外观主题、壁纸与个人偏好"><br><sub>设置：外观主题、壁纸与个人偏好</sub></td>
<td></td>
</tr>
</table>

### 二、文件与分享

<table>
<tr>
<td width="50%"><img src="docs/media/screenshots/files-this-pc.jpg" alt="此电脑：系统盘、资料盘、影音盘与共享入口"><br><sub>此电脑：系统盘、资料盘、影音盘与共享入口</sub></td>
<td width="50%"><img src="docs/media/screenshots/files-explorer.jpg" alt="资源管理器：多标签、网格视图与侧栏快速访问"><br><sub>资源管理器：多标签、网格视图与侧栏快速访问</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/media/screenshots/files-task-center.jpg" alt="任务中心：上传、离线下载、压缩与解压任务"><br><sub>任务中心：上传、离线下载、压缩与解压任务</sub></td>
<td width="50%"><img src="docs/media/screenshots/files-recycle-bin.jpg" alt="回收站：还原、彻底删除与超期自动清理"><br><sub>回收站：还原、彻底删除与超期自动清理</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/media/screenshots/files-shared-with-me.jpg" alt="来自他人的共享：按用户或用户组定向授权"><br><sub>来自他人的共享：按用户或用户组定向授权</sub></td>
<td width="50%"><img src="docs/media/screenshots/shares-my-links.jpg" alt="我的共享：外链、加密分享与内部共享统一管理"><br><sub>我的共享：外链、加密分享与内部共享统一管理</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/media/screenshots/share-public-directory.jpg" alt="公开分享页：目录浏览、在线预览与提取下载"><br><sub>公开分享页：目录浏览、在线预览与提取下载</sub></td>
<td width="50%"><img src="docs/media/screenshots/share-public-collect.jpg" alt="文件收集分享：访客匿名上传投稿"><br><sub>文件收集分享：访客匿名上传投稿</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/media/screenshots/storage-analysis.jpg" alt="存储分析：空间占用、类型分布与大文件排行"><br><sub>存储分析：空间占用、类型分布与大文件排行</sub></td>
<td></td>
</tr>
</table>

### 三、办公与文档

<table>
<tr>
<td width="50%"><img src="docs/media/screenshots/office-word.jpg" alt="Office 编辑器：ONLYOFFICE Word 在线协作与自动保存"><br><sub>Office 编辑器：ONLYOFFICE Word 在线协作与自动保存</sub></td>
<td width="50%"><img src="docs/media/screenshots/office-excel.jpg" alt="Office 编辑器：Excel 表格在线协作与版本归档"><br><sub>Office 编辑器：Excel 表格在线协作与版本归档</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/media/screenshots/pdf-reader.jpg" alt="PDF 阅读器：批注、书签、阅读进度与深色模式"><br><sub>PDF 阅读器：批注、书签、阅读进度与深色模式</sub></td>
<td width="50%"><img src="docs/media/screenshots/pdf-toolbox.jpg" alt="PDF 工具箱：页面整理、合并拆分、压缩、加密与水印"><br><sub>PDF 工具箱：页面整理、合并拆分、压缩、加密与水印</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/media/screenshots/code-editor.jpg" alt="多功能编辑器：多标签、工作区文件树与跨文件搜索"><br><sub>多功能编辑器：多标签、工作区文件树与跨文件搜索</sub></td>
<td width="50%"><img src="docs/media/screenshots/notepad.jpg" alt="记事本：轻量文本编辑、另存为与加密分享"><br><sub>记事本：轻量文本编辑、另存为与加密分享</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/media/screenshots/archive-browser.jpg" alt="压缩包浏览器：zip/7z/tar 在线浏览与解压"><br><sub>压缩包浏览器：zip/7z/tar 在线浏览与解压</sub></td>
<td width="50%"><img src="docs/media/screenshots/eml-viewer.jpg" alt="EML 查看器：安全消毒邮件正文与附件列表"><br><sub>EML 查看器：安全消毒邮件正文与附件列表</sub></td>
</tr>
</table>

### 四、创意设计与媒体

<table>
<tr>
<td width="50%"><img src="docs/media/screenshots/yunhui.jpg" alt="云绘：自研专业图像编辑工作台与海报模板"><br><sub>云绘：自研专业图像编辑工作台与海报模板</sub></td>
<td width="50%"><img src="docs/media/screenshots/yunmu.jpg" alt="云幕剪辑：多轨时间线、字幕与 MP4 导出"><br><sub>云幕剪辑：多轨时间线、字幕与 MP4 导出</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/media/screenshots/whiteboard.jpg" alt="白板：Excalidraw 手绘、图形与 .excalidraw 文件"><br><sub>白板：Excalidraw 手绘、图形与 .excalidraw 文件</sub></td>
<td width="50%"><img src="docs/media/screenshots/mindmap.jpg" alt="思维导图：节点编辑与 .smm 文件保存"><br><sub>思维导图：节点编辑与 .smm 文件保存</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/media/screenshots/flowchart.jpg" alt="流程图：draw.io 架构图、UML 与流程图"><br><sub>流程图：draw.io 架构图、UML 与流程图</sub></td>
<td width="50%"><img src="docs/media/screenshots/cad-viewer.jpg" alt="CAD 看图：DXF/DWG 离线渲染"><br><sub>CAD 看图：DXF/DWG 离线渲染</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/media/screenshots/image-editor.jpg" alt="图片编辑器：裁剪、滤镜、蒙版与标注"><br><sub>图片编辑器：裁剪、滤镜、蒙版与标注</sub></td>
<td width="50%"><img src="docs/media/screenshots/svg-editor.jpg" alt="SVG 编辑器：图标与矢量插画编辑"><br><sub>SVG 编辑器：图标与矢量插画编辑</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/media/screenshots/picasa.jpg" alt="Picasa 图片预览：相框式灯箱与相邻翻页"><br><sub>Picasa 图片预览：相框式灯箱与相邻翻页</sub></td>
<td width="50%"><img src="docs/media/screenshots/gallery.jpg" alt="图库：按月份聚合的照片墙"><br><sub>图库：按月份聚合的照片墙</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/media/screenshots/media-center.jpg" alt="媒体中心：视频与音乐分类浏览"><br><sub>媒体中心：视频与音乐分类浏览</sub></td>
<td width="50%"><img src="docs/media/screenshots/media-player.jpg" alt="媒体播放器：视频流式播放、字幕与画质切换"><br><sub>媒体播放器：视频流式播放、字幕与画质切换</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/media/screenshots/music-player.jpg" alt="音乐播放器：歌词、播放列表与本地音频"><br><sub>音乐播放器：歌词、播放列表与本地音频</sub></td>
<td></td>
</tr>
</table>

### 五、系统工具与个性化

<table>
<tr>
<td width="50%"><img src="docs/media/screenshots/wallpaper-center.jpg" alt="壁纸中心：内置与自定义壁纸、定时轮换"><br><sub>壁纸中心：内置与自定义壁纸、定时轮换</sub></td>
<td width="50%"><img src="docs/media/screenshots/weather.jpg" alt="天气：实时天气、逐时与 15 日预报、空气质量"><br><sub>天气：实时天气、逐时与 15 日预报、空气质量</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/media/screenshots/speedtest.jpg" alt="网络测速：延迟、下载、上传与实时曲线"><br><sub>网络测速：延迟、下载、上传与实时曲线</sub></td>
<td width="50%"><img src="docs/media/screenshots/terminal.jpg" alt="终端：本地 Shell、SSH 与 SFTP 文件面板"><br><sub>终端：本地 Shell、SSH 与 SFTP 文件面板</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/media/screenshots/browser.jpg" alt="内置浏览器：多标签、服务端代理与安全防护"><br><sub>内置浏览器：多标签、服务端代理与安全防护</sub></td>
<td width="50%"><img src="docs/media/screenshots/calculator.jpg" alt="计算器：标准键盘输入与连续运算"><br><sub>计算器：标准键盘输入与连续运算</sub></td>
</tr>
</table>

### 六、管理控制台

<table>
<tr>
<td width="50%"><img src="docs/media/screenshots/admin-dashboard.jpg" alt="管理控制台 · 仪表盘：实时资源与近 7 天活跃趋势"><br><sub>管理控制台 · 仪表盘：实时资源与近 7 天活跃趋势</sub></td>
<td width="50%"><img src="docs/media/screenshots/admin-users.jpg" alt="用户管理：账号、状态与配额配置"><br><sub>用户管理：账号、状态与配额配置</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/media/screenshots/admin-groups.jpg" alt="用户组：功能权限与组策略"><br><sub>用户组：功能权限与组策略</sub></td>
<td width="50%"><img src="docs/media/screenshots/admin-storage-policies.jpg" alt="存储策略：本地磁盘与云盘挂载"><br><sub>存储策略：本地磁盘与云盘挂载</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/media/screenshots/admin-site-settings.jpg" alt="站点设置：基础信息、主题、注册与登录策略"><br><sub>站点设置：基础信息、主题、注册与登录策略</sub></td>
<td width="50%"><img src="docs/media/screenshots/admin-audit-logs.jpg" alt="审计日志：操作记录查询与导出"><br><sub>审计日志：操作记录查询与导出</sub></td>
</tr>
</table>

### 七、移动端

<table>
<tr>
<td width="33%" align="center"><img src="docs/media/screenshots/mobile-home.jpg" width="210" alt="移动桌面：竖屏 WebOS 与常用应用入口"><br><sub>移动桌面：竖屏 WebOS 与常用应用入口</sub></td>
<td width="33%" align="center"><img src="docs/media/screenshots/mobile-files.jpg" width="210" alt="移动文件：今日概览与常用目录"><br><sub>移动文件：今日概览与常用目录</sub></td>
<td width="33%" align="center"><img src="docs/media/screenshots/mobile-folder.jpg" width="210" alt="移动目录浏览：面包屑、上传与新建菜单"><br><sub>移动目录浏览：面包屑、上传与新建菜单</sub></td>
</tr>
<tr>
<td width="33%" align="center"><img src="docs/media/screenshots/mobile-app-center.jpg" width="210" alt="移动应用中心：只展示适配竖屏的轻量应用"><br><sub>移动应用中心：只展示适配竖屏的轻量应用</sub></td>
<td width="33%" align="center"><img src="docs/media/screenshots/mobile-image-preview.jpg" width="210" alt="移动图片预览：全屏查看与分享下载"><br><sub>移动图片预览：全屏查看与分享下载</sub></td>
<td width="33%" align="center"><img src="docs/media/screenshots/mobile-settings.jpg" width="210" alt="移动设置：外观、传输并发与离线缓存"><br><sub>移动设置：外观、传输并发与离线缓存</sub></td>
</tr>
</table>

## 部署教程

以下保留完整的部署与接入说明，包括一键安装、源码运行、目录结构、配置项、安全加固、云盘挂载与 ONLYOFFICE 集成。

### 快速开始

> 只想快速部署？直接使用上方「一键在线安装部署」的一行命令即可。以下为源码开发/自托管方式。

#### Linux / macOS（源码方式）

```bash
# 源码版一键在线安装（下载 Release 源码包并校验 SHA256，本机构建后启动）
curl -fsSL https://raw.githubusercontent.com/johngko-dev/cloudpan-v2/main/install.sh | bash -s -- --source

# 或下载 cloudpan-source-vX.Y.Z.tar.gz 解压后本地构建并安装
bash build.sh
bash install.sh --source --dir /opt/cloudpan --port 18322
```

首次构建需要 Go（版本按 `server/go.mod` 自动匹配）与 Node.js 18+。安装完成后由 `cloudpanctl` 管理服务：

```bash
cloudpanctl start | stop | restart | status | logs
cloudpanctl upgrade                 # 在线更新（自动识别二进制版/源码版）
bash build.sh                       # 源码版手动重新构建
```

- 运行配置存放在 `env.local`（含数据库密码，已被 .gitignore 排除，绝不提交）：安装脚本会自动生成，也可手动 `cp env.example env.local` 后修改；模板里每项都有注释（端口 / 数据目录 / SQLite 或 MySQL / 管理员账号 / 反代网段等）
- **管理员账号**：安装时可传 `--admin-user` / `--admin-password`（密码至少 8 位）；未指定密码时随机生成并仅在安装输出中显示一次，登录后请立即修改
- 默认端口 `18322`（`CP_PORT` 修改）；数据目录默认 `server/data/`（`CP_DATA` 重定向，存数据库/密钥/回收站/临时区），本地盘默认挂载在项目根目录 `storage/`（C 盘为 `storage/c`），两者都要定期备份
- 首次使用：管理员登录 → 管理控制台 → 存储策略 → 挂载/调整磁盘，桌面「此电脑」即出现对应盘符
- **服务器运维与迁移**：Linux root 用 `install.sh` 安装为 systemd 服务（macOS 为 launchd），由 `cloudpanctl` 管理；迁移或重装前请备份 `env.local`、`server/data/`（数据库与密钥）、项目根目录 `storage/`（用户文件）以及 `logs/`。作者母程序专用的私有开发与插件发布脚本（`private/`、私有 `start.sh`）不随公开仓库分发

#### Windows

推荐使用上方「一键在线安装部署」的 PowerShell 命令（二进制版或源码版）。直接在仓库中开发构建时：

```powershell
powershell -ExecutionPolicy Bypass -File .\build.ps1   # 构建前端并嵌入，产出 server\cloudpan.exe
.\cloudpanctl.ps1 start                              # 启动（安装后也可用 cloudpanctl.ps1 管理服务）
```

配置用系统环境变量（变量名与 `env.example` 相同，如 `CP_PORT`、`CP_DATA`、`CP_DB`）。本地一键部署执行 `powershell -ExecutionPolicy Bypass -File .\install.ps1`（源码版加 `-Source`），安装后使用 `cloudpanctl.ps1 start|stop|status|logs|restart|upgrade|uninstall` 管理。

**开发模式**

```bash
cd web && npm install && npm run dev   # Vite 5173，/api 与 /dav 代理到 18322
cd server && go run .                  # 后端
```

**测试**

```bash
cd web && npm run test                 # vitest（25 个 spec）
cd server && go test ./...             # Go 测试（17 个 _test.go）
cd web && npm run typecheck            # TypeScript 类型检查
cd web && npm run lint                 # ESLint
```

**构建期三方对账**：`web/scripts/check-app-registry.mjs`（APPS↔LOADERS、AppGate↔manifest、feature↔manifest）

### 目录结构

```
cloudpan/
├── LICENSE(MIT)  README.md  .gitignore
├── build.sh / build.ps1        # 对账脚本→npm build→嵌入 dist→go build -s -w（Version 注入）
├── install.sh / install.ps1    # 公开一键安装（二进制版/源码版），生成 env.local、cloudpan.meta 与管理脚本
├── env.example                 # 模板→env.local（gitignore，绝不提交）
├── docs/                       # media（README 演示截图与视频）/ 技术设计与移植文档
├── server/
│   ├── main.go                 # 5 驱动注册、显式 listener（自更新 syscall.Exec）、trusted proxies、reset/rename-admin
│   └── internal/
│       ├── config/ model/(28 表+seed) dto/
│       ├── apps/manifest.go    # SystemApp 功能门（终端默认关闭）
│       ├── middleware/         # auth(JWT+TokenVer+refresh jti 轮换) / guest(default-deny) / security(动态 CSP/脱敏/限流) / appgate
│       ├── fscore/             # Driver 接口+注册表、秒传台账、分片、zip/tar/7z/rar、版本、路径安全、存储分析
│       ├── driver/             # pan123 / aliyun / baidu / tianyi(占位)
│       ├── handler/            # router + 50 余业务文件（fs_ops/fs_media/fs_quota/fs_settings、share/usershare/collect/dlink、
│       │                       #   s3/s3fs、webdav、terminal/sshfs、bt/tasks、office/office_ds、browser、notify/push/webhook、
│       │                       #   totp/tokens、tags/recent/contentsearch、clip/ocr/preview/pdf、wallpaper/weather/speedtest、
│       │                       #   system/update/exif/transcode/filelock/storage/throttle/secrets/apps/admin/auth）
│       ├── geo/                # IP 定位离线库（ip2region xdb + 城市表，天气卡数据源）
│       ├── mediainfo/          # 音频内嵌封面解析（含 fixtures 测试）
│       └── web/                # go:embed 静态托管 + SPA fallback
└── web/
    ├── public/                 # vendor(mindmap/pdfjs/drawio/ace…) / webapps(music/picasa/pdfjs/tui_image/epub/
    │                           #   code→ace/svg_editor/eml_viewer/cad/_bridge) / fonts / wallpapers / icons /
    │                           #   manifest.json / sw.js
    ├── scripts/                # check-app-registry.mjs / patch-excalidraw.mjs / gen-pwa-icons.mjs
    ├── tools/                  # cad-viewer 源码（mlightcad+LibreDWG wasm）
    └── src/
        ├── router/             # hash：/boot /login /register /desktop /s/:token /office /s/:token/office /app/:app
        ├── shell/              # ShellHost/SharePage/OfficePage/StandaloneApp/TransferPanel/WidgetsPanel/
        │                       #   GlobalSearchPanel/CommandPalette/AltTabSwitcher/ContextMenu/SnapFlyout/WindowPeek/
        │                       #   DesktopStrip/HotkeysHelp/WeatherWidget/DialogHost/UploadOptionsDialog
        ├── themes/             # windows(13 组件+widgets) / macos(10) / deepin(9) + registry 懒加载 + ThemeDef 契约
        ├── apps/               # 桌面应用组件 + admin/ + explorer/ + terminal/
        ├── stores/             # session/windows/apps/appstate/transfer/ui/viewport/notify/dialog/boot/
        │                       #   desktopIcons/desktopMenus/weather
        ├── api/                # http.ts（sessionStorage 双 token + 401 单飞 refresh）+ modules.ts（24 模块）
        ├── utils/              # crypto(E2E v2)/shareEncrypt/sha256/weather/lunar/ocrQueue/mediaPrep/mobileBackup/pwa/…
        ├── webapp/             # $v9os 桥 + FilePickerHost
        ├── workers/            # hash.worker / sprite.worker
        └── components/ assets/ test/
```

### 配置参考

`env.example` 全键表：

| 变量 | 说明 | 默认值 |
|---|---|---|
| `CP_PORT` | 监听端口 | 18322 |
| `CP_DATA` | 运行数据目录（数据库、密钥、回收站、临时区；本地存储默认在项目根目录 `storage/`） | server/data/ |
| `CP_DB` | 数据库类型 | sqlite |
| `CP_MYSQL_HOST` | MySQL 主机 | localhost |
| `CP_MYSQL_PORT` | MySQL 端口 | 3306 |
| `CP_MYSQL_USER` | MySQL 用户 | root |
| `CP_MYSQL_PASSWORD` | MySQL 密码 | （空） |
| `CP_MYSQL_NAME` | MySQL 库名 | cloudpan |
| `CP_MYSQL_DSN` | MySQL DSN（覆盖以上） | （空） |
| `CP_PUBLIC_URL` | 公开地址（扫码绑定/Office 回调用） | （空，自动推导） |
| `CP_TRUSTED_PROXIES` | 信任的反代网段（逗号分隔） | （空，不信任任何 XFF） |
| `CP_ADMIN_USER` | 初始管理员用户名 | admin |
| `CP_ADMIN_PASSWORD` | 初始管理员密码 | （空，随机生成仅日志打印一次） |
| `CP_WEBHOOK_ALLOW_PRIVATE` | 允许 Webhook 投递到内网 | false |

### 部署加固

**HTTPS（推荐 Caddy 自动签证书）**

```
pan.你的域名.com {
    reverse_proxy 127.0.0.1:18322
}
```

Nginx 参考：`location / { proxy_pass http://127.0.0.1:18322; proxy_set_header Host $host; client_max_body_size 0; proxy_read_timeout 300s; proxy_send_timeout 300s; }`（`client_max_body_size 0` 解除上传大小限制；应用中心安装 75–80MB 的流程图/CAD 大插件时，反代读超时建议不低于 300 秒，避免 504/524）。启用 HTTPS 后把 `CP_PUBLIC_URL` 设为 https 地址（ONLYOFFICE 集成要求两侧同协议），反代网段写入 `CP_TRUSTED_PROXIES`。

**开机自启**
- Linux systemd：`[Service] WorkingDirectory=/opt/cloudpan/server; ExecStart=/opt/cloudpan/server/cloudpan; Restart=always`（环境项建议经 EnvironmentFile 指向 env.local）
- Windows 服务（NSSM）：`nssm install CloudPan E:\cloudpan\server\cloudpan.exe` + `AppEnvironmentExtra CP_PORT=18322 CP_DATA=E:\cloudpan\server\data`

**安全说明**
- 登录防爆破：同 IP+用户名 15 分钟内失败 5 次锁定；登录接口 IP 限速（10 次/分钟）；注册 5/h、游客 30/min、分享验码 20/min、WebDAV 30/min、浏览器代理 300/min
- **客户端 IP 信任边界**：默认**不信任任何** `X-Forwarded-For`（直接取 TCP 对端地址），攻击者无法伪造 XFF 头绕过上述按 IP 的限速/锁定。部署在反向代理之后时，用 `CP_TRUSTED_PROXIES` 显式声明代理网段，系统才会从 XFF 链中还原真实客户端 IP
- **终端默认仅管理员可用**：应用清单中终端默认关闭，且默认用户组权限禁用终端（存量部署启动时自动补上，尊重已显式配置）；如需放行，在应用中心开启并给用户组/个人授权。终端以服务器进程用户身份执行命令，请仅部署在受信任环境，或用独立低权限账号运行
- **管理员账号**：初始化可自定义用户名+密码；未自定义时密码随机生成仅启动日志打印一次；`cloudpan reset-admin <新密码>` / `cloudpan rename-admin <新用户名>` 两条本机运维子命令可随时找回（需服务器 shell 权限，不构成新攻击面）；改密/改名后该账号全部旧 JWT 立即失效
- 禁用账号与密码错误返回一致提示（防用户名枚举）
- **TOTP 两步验证**：可全站强制（totp_enforce → 未绑定用户写操作 428）
- **E2E 加密分享**：客户端加解密，服务端零明文；PBKDF2 10 万轮 + AES-256-CTR + HMAC-SHA256 encrypt-then-MAC
- **S3 网关**：SigV4 鉴权（不走 JWT），每用户独立凭据
- 在线 Office 回调拉取**钉扎到配置的 Document Server 同源地址**（scheme + host 白名单），防止回调被利用发起 SSRF；支持多 DS 故障切换（60s 健康探活按 priority 切换）
- 磁力链显式 tracker（tr=）与 HTTP 直链/种子同过 SSRF 校验（内网/保留段拒绝）；BT/磁力需独立功能权限
- **html/htm/xhtml/svg 一律强制下载**（`attachment`），不以内联方式直接响应，杜绝存储型 XSS 在站内域执行；xlsx 预览 HTML 经 DOM 白名单净化
- CSP 收紧：移除 `unsafe-eval` 通配（仅 CAD 看图等确需的子树例外），`script/style/connect/frame` 按配置精确放行 ONLYOFFICE Document Server 来源
- SSH 连接凭证 AES-256-GCM 加密存储（密钥 = 服务器 secret.key）；主机密钥 TOFU 防中间人；目标地址拒绝云元数据/保留段
- 直链/预览支持 `?t=令牌` 查询参数（img/video/a 标签无法携带请求头），令牌即登录 JWT，生产环境建议全程 HTTPS
- 访问日志自动脱敏（`t`/`token`/`st`/`pt` 参数）
- 离线下载与内置浏览器代理均过 SSRF 三层防护（URL 校验 + 重定向复检 + 拨号层 DNS 复检），环回/链路本地/ftp 一律拒绝
- 资源硬上限：离线下载 / BT 种子 / 归档解压 / 上传分片均有总量与条目数上限（防 zip-bomb 与磁盘拖爆）
- **上传分片临时区清扫**：每小时 sweepUploads（终态直接回收、uploading 24h 无更新、merging 2h 无更新）；每 6 小时孤儿分片 PruneAll + 回收站超期清扫
- **编辑锁**：90s TTL，被锁写路径 423，WebDAV 同拒
- **游客 TTL**：24h 临时工作区，写白名单 default-deny
- **收集分享上限**：单文件 2GB、会话配额预检、IP 限速
- **dlink 限速**：20MB/s
- 备份建议：SQLite 部署定期备份 `CP_DATA`（默认 `server/data/`）和项目根目录 `storage/`；MySQL 部署用 `mysqldump` 备库 + 备份 `CP_DATA` 与 `storage/`；重装或重置前请先手动备份这些目录

### 云盘接入与扫码绑定教程

支持的云盘：**123云盘**（官方开放平台）、**阿里云盘**（开放平台 OAuth）、**百度网盘**（官方 API，OAuth）、**天翼云盘**（Cookie，实验性）。
阿里云盘 / 百度网盘支持**手机扫二维码一键绑定**（参考 AList 的挂载体验）：管理台把厂商授权页渲染成二维码，手机扫码→登录确认→厂商重定向回系统回调接口→token 自动落库，全程无需复制粘贴。

#### 通用前置：配置「公开地址」

扫码绑定依赖厂商把手机浏览器重定向回本系统（`<公开地址>/api/cloud/callback`），因此**手机必须能访问该地址**：

1. 管理控制台 → 站点设置 → **公开地址**，填写手机可访问的地址（如 `https://pan.example.com` 或内网 `http://192.168.1.10:18322`）
2. 纯内网部署：手机与服务器处于同一局域网，填内网 IP 即可
3. 公网部署：域名需能解析到服务器（含反向代理）
4. 手机完全不可达本站时，可改用对话框内的「粘贴授权码」回退模式（oob 授权页直接显示授权码，人工粘贴）

#### 阿里云盘（扫码绑定）

1. 打开 <https://open.alipan.com>（阿里云盘开放平台），注册开发者账号
2. 「应用管理」→ 创建应用，获得 **ClientID / ClientSecret**
3. CloudPan 管理控制台 → 存储策略 → **挂载存储** → 类型选「阿里云盘」→ 填入 ClientID/ClientSecret
4. 点「**扫码授权**」→ 对话框出现二维码 → 用**阿里云盘 App**（或手机浏览器）扫描二维码
5. 手机上登录阿里云盘账号并确认授权 → 手机页面显示「绑定成功」
6. 管理台对话框 3 秒内自动检测到绑定、token 自动填入 → 点「挂载」保存 → 列表「测通」验证
7. 此后 access_token 自动续期（refresh_token 轮换后自动落库），长期有效

#### 百度网盘（扫码绑定）

1. 打开 <https://pan.baidu.com/union/>（百度网盘开放平台）→ 创建应用，获得 **AppKey / SecretKey**
2. **在应用配置里登记回调地址**：`<本站公开地址>/api/cloud/callback`（百度要求回调地址预先登记，必须与站点设置一致）
3. CloudPan 管理控制台 → 存储策略 → 挂载存储 → 类型选「百度网盘」→ 填入 AppKey/SecretKey
4. 点「**扫码授权**」→ 手机扫二维码 → 登录百度账号并确认授权 → 自动回填
5. 保存 → 「测通」验证
6. 说明：**上传/写操作**（新建/上传/移动/删除）需向百度申请接口白名单，未获批前为**只读挂载**（浏览/预览/下载不受限）；token 自动滚动续期（30 天有效期自动刷新）

#### 123云盘 / 天翼云盘

- **123云盘**：<https://www.123pan.com/developer> 注册开发者 → 创建应用 → 填入 ClientID/ClientSecret → 挂载 → 测通（无需 OAuth 跳转）
- **天翼云盘**（实验性，社区逆向 Cookie，随时可能失效）：电脑浏览器登录天翼云盘网页版 → F12 复制 Cookie 整串填入

### WebDAV / S3 挂载速查

#### WebDAV

路径：`/dav/{username}/`（Basic Auth + 用户自设 WebDAV 独立密码）

**Windows 资源管理器**：映射网络驱动器 → `https://pan.example.com/dav/username/`

**macOS Finder**：前往 → 连接服务器 → `https://pan.example.com/dav/username/`

**rclone**：
```bash
rclone config
# n(ew) → mycloudpan → webdav
# url: https://pan.example.com/dav/username/
# vendor: other
# user: username
# password: <WebDAV 独立密码>
```

#### S3 网关

路径：`/s3`（SigV4 鉴权，bucket = `disk-<策略字母小写>`）

**rclone**：
```bash
rclone config
# n(ew) → mycloudpan-s3 → s3
# provider: Other
# url_style: path（或 endpoint 里加 force_path_style=true）
# endpoint: https://pan.example.com/s3
# access_key_id: <在设置→账号页 S3 区创建>
# secret_access_key: <同上>
```

**AWS CLI**：
```bash
aws configure --profile cloudpan
# AWS Access Key ID: <在设置→账号页 S3 区创建>
# AWS Secret Access Key: <同上>
aws s3 ls s3://disk-c/ --endpoint-url https://pan.example.com/s3 --profile cloudpan
```

### ONLYOFFICE 部署指南

配置 Document Server 后，所有 Office 文档（doc/docx/odt/rtf、xls/xlsx/ods、ppt/pptx/odp、csv）打开即进入 **ONLYOFFICE 在线协作编辑器**——预览与协作编辑是同一套界面，支持开启「共同编辑模式」多人实时协同、添加批注、跟踪修订、实时聊天与自动保存，权限决定只读/可写，保存自动归档旧版本。PDF 走内置查看器（与 Cloudreve 一致）。**未配置 Document Server 时自动回退内置静态渲染**（docx/xlsx/pptx 客户端渲染，编辑器窗口内有配置提示条）。

**支持多 Document Server**：管理台可配置多个 DS（`/api/admin/office-dses` 列表），60s 健康探活按 priority 故障切换。

**1. 部署 Document Server（Docker 推荐，官方镜像 `onlyoffice/documentserver`，约 2GB 内存）**

```bash
# JWT 密钥：生成一个随机串，DS 与 CloudPan 两侧必须一致（9.4.0+ 镜像 JWT 默认开启，环境变量名是 JWT_SECRET）
SECRET=$(openssl rand -hex 32)

docker run -d --name cloudpan-ds --restart unless-stopped --network host \
  -e JWT_SECRET="$SECRET" \
  onlyoffice/documentserver
```

- `--network host`：DS 直接监听宿主机 80 端口，且能回拉 `127.0.0.1:18322` 的文件。若用端口映射（`-p 11111:80`），DS 必须能按「公开地址」访问到 CloudPan（容器内 127.0.0.1 指向容器自身，需改用宿主机 IP 或 `--add-host=host.docker.internal:host-gateway`）。
- 首次启动需 1–3 分钟初始化（PostgreSQL/RabbitMQ/文档服务），`/healthcheck` 返回 `true` 即就绪。

**2. CloudPan 侧配置（管理控制台 → 站点设置）**

| 设置项 | 值 | 说明 |
|---|---|---|
| Document Server 地址 | `http://127.0.0.1` | **浏览器**访问 DS 的地址；外网/其他机器访问时改为服务器对外地址 |
| ONLYOFFICE JWT | 上面生成的 `$SECRET` | 必须与 DS 的 `JWT_SECRET` 一致，文档配置与回调因此带签名 |
| 公开地址 | 留空或 `http(s)://<服务器地址>:18322` | **DS 回拉文件/回调**用的 CloudPan 地址（DS 必须可达）；留空按访客浏览器地址自动推导 |

点「连接测试」应显示"连接正常"。CSP 会自动钉扎 DS 来源（10 秒缓存），无需其他改动。

**3. 行为说明**

- 编辑：可写身份（管理员/可写组/ rw 共享）打开即编辑态；只读身份（只读组/ ro 共享/游客）强制只读视图，保存回调对只读令牌一律拒写。
- 保存：DS 自动/强制保存 → 回调 CloudPan → 旧版本自动归档进版本历史 → 覆盖文件（rename-in 原子写）。
- 安全：回调拉取钉扎 DS 同源地址（防 SSRF）；文件拉取/回调走 HMAC 签名 token（24h 有效）。
- **协作编辑**：Word / Excel 协作选项卡内置「共同编辑模式」、添加批注、跟踪修订、同意/否决、比较合并与实时聊天；编辑内容自动保存并归档旧版本；`/office/status`、`status-batch` 显示「正在编辑」状态，分享侧 `/s/:token/office/status` 同步。

## 许可证与声明

- 核心程序基于 [MIT License](LICENSE) 开源；官方应用商店插件为作者私有源码，不在本仓库内，对外仅通过 `yun.johngko.com` 应用中心分发签名插件包。
- 壁纸照片来自 Unsplash 免费授权；内置字体库采用自研（CloudPan Self-Owned Font License 1.0）、SIL OFL 1.1 或其他可免费商用授权，详见 `web/public/fonts/THIRD_PARTY_NOTICES.md` 与 `web/public/fonts/licenses/`；网络测速仅参考通用测速界面布局，未复制第三方代码或资产。
- Windows、Windows 11/12、macOS、Apple、Deepin 等为各自权利人的商标，本项目为独立实现，与 Microsoft、Apple、深度科技无任何关联。
- 版本发布与更新记录请查看 [GitHub Releases](https://github.com/johngko-dev/cloudpan-v2/releases)。
