# CloudPan

用 Go 和 Vue 写的私有云盘，带一套完整的 Web 桌面体验。登录后的界面就像一台真正的电脑——开机动画、登录页、桌面、开始菜单、任务栏、控制中心、小组件面板，核心桌面应用随开随用，扩展应用可从内置应用中心在线安装。

> 在线演示：<https://yun.johngko.com> · 下方附 **约 2 分钟（121 秒）功能演示视频**（1920×1080 · 中文字幕 + 豆包女声旁白）与 **46 张逐功能界面截图**（真实运行环境采集，演示数据均为独立生成，管理台与磁盘用量等敏感信息已脱敏打码）。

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

也可以到 [GitHub Releases](https://github.com/johngko-dev/cloudpan-v2/releases) 下载对应平台的二进制包（Linux / macOS 为 `.tar.gz`，Windows 为 `.zip`，附 `SHA256SUMS`），解压后在包目录执行 `bash install.sh`（Windows：`powershell -ExecutionPolicy Bypass -File .\install.ps1`）即可本地一键部署。指定安装目录、端口或管理员密码时追加 `--dir` / `--port` / `--admin-user` / `--admin-password`（Windows 参数为 `-Dir` / `-Port` / `-AdminUser` / `-AdminPassword`）；安装脚本会自动下载并校验 SHA-256。

- **发布资产矩阵**：`cloudpan-linux-amd64-vX.Y.Z.tar.gz`、`cloudpan-linux-arm64-vX.Y.Z.tar.gz`、`cloudpan-darwin-amd64-vX.Y.Z.tar.gz`、`cloudpan-darwin-arm64-vX.Y.Z.tar.gz`、`cloudpan-windows-amd64-vX.Y.Z.zip` 与 `SHA256SUMS`；源码压缩包直接使用 GitHub tag 自动生成的归档。
- **安装后管理**：Linux / macOS 执行 `cloudpanctl status|logs|restart|stop|uninstall [--purge]`；Windows 执行 `powershell -ExecutionPolicy Bypass -File "$env:LOCALAPPDATA\Programs\CloudPan\cloudpanctl.ps1" status`。Linux root 安装使用 systemd，macOS 使用 launchd，Windows 使用计划任务；非 root 环境使用后台进程。
- **应用中心统一从官方商店安装插件**：无论源码版还是二进制版，安装完成后都只有一个纯核心程序；打开桌面「应用中心」后，所有可选应用（白板、在线 PS、Office 编辑器、云幕剪辑、天气等）统一从 `https://yun.johngko.com/appstore/v1` 下载并按官方 Ed25519 公钥验签安装，源码版与二进制版共用同一插件来源，不随包分发任何插件源码或插件二进制。
- **在线升级**：核心支持在管理后台检查并安装新版本；更新器会按当前系统与架构自动选择对应平台的 Release 资产，下载校验后替换并重启（Windows 通过重启进程完成替换）。

## 简介

CloudPan 是一个单二进制的自托管网盘。后端 Go 1.27（Gin + GORM + modernc 纯 Go SQLite），数据库默认 SQLite（零依赖），也可切换 MySQL 8（长期/多用户部署）；前端 Vue 3 + TypeScript + Vite + Pinia，构建产物用 `go:embed` 打进二进制，编译出来一个可执行文件就能跑，不需要 Docker。

**核心设计理念**：把网盘和桌面结合起来。登录之后看到的不是一排排表单，而是一台「电脑」——可以拖拽缩放贴边的窗口、开始菜单、任务栏、控制中心、全局搜索，桌面图标双击就能打开对应的应用。支持三套主题（Windows 12 / macOS / Deepin），管理员全局切换，每套主题都有完整的桌面体验。

核心内置 9 个基础桌面应用：文件资源管理器、此电脑、回收站、任务中心、我的共享、来自他人的共享、应用中心、设置与管理后台。另有 26 个可选应用（白板、思维导图、流程图、图片编辑器、在线 PS、CAD 看图、SVG 编辑器、多功能编辑器、记事本、PDF 阅读器、PDF 工具箱、压缩包浏览器、Epub 阅读器、EML 查看器、图库、媒体中心、媒体播放器、音乐播放器、Picasa 图片预览、计算器、网络测速、存储分析、壁纸中心、浏览器、终端、Office 编辑器）以独立签名的 `.cpapp` 应用包发布在官方云端应用商店，由管理员在应用中心按需下载安装。

网盘本身该有的也都有：分块上传、断点续传、秒传（SHA-256 台账 + 硬链接去重），分享链接（提取码 / 有效期 / 下载次数）与站内用户共享，**E2E 加密分享**（客户端加解密，服务端零明文），回收站，在线解压，离线下载（HTTP / BT / 磁力，服务端代下），WebDAV，**S3 网关**（SigV4 鉴权，rclone 可直接挂载），多用户、用户组、配额、审计日志。存储层参考了 Cloudreve 的驱动注册表设计，本地目录之外，123 云盘、阿里云盘、百度网盘、天翼云盘（实验性）都能挂。

字体、模型等资源全部打包在本地，整个系统在局域网里没有外网也能正常使用（只有天气小组件等少数可选项需要联网，离线时会明确提示）。天气卡支持**离线 IP 定位**（内嵌 ip2region xdb + 中国城市/世界坐标表，运行期零外呼）。

## 核心与云端应用商店

CloudPan 从核心架构上分为「核心程序」和「云端插件应用」两部分，类似可道云的核心 + 应用市场模式：

- **GitHub 仓库与发行物只包含核心程序**：9 个基础桌面应用、文件与权限内核、分享任务、后台管理、应用安装器、隔离运行沙箱和宿主 SDK。26 个可选应用的界面源码、静态资源、构建产物和 `.cpapp` 包都不在核心仓库中，也不会被打进核心二进制。
- **插件从官方云端应用商店在线获取**：核心默认商店地址固定为 `https://yun.johngko.com/appstore/v1/`（可通过 `CP_APPSTORE_URL` 覆盖为开发或私有镜像，但包仍使用内置官方 Ed25519 公钥验签）。管理员在应用中心拉取 `catalog.json`，按 SHA-256 与 Ed25519 签名校验后下载 `.cpapp`，解包安装到本机 `server/data/apps/<应用ID>/<版本>/`，无需重启即可使用，并支持更新、回滚、启停和卸载。
- **其他部署者无需自建插件仓库**：任何人从 GitHub 下载核心并运行后，初始桌面只有核心应用；打开应用中心即可从 `yun.johngko.com` 下载安装所需插件。安装完成后文件落盘在本机，断网时已安装插件仍可正常使用，只有首次安装、更新和刷新目录需要访问商店。
- **插件安全边界**：插件只包含静态 Web 界面，在 opaque-origin 沙箱 iframe 中运行；每个窗口签发 2 小时短时会话 `cpa_`，通过 MessageChannel 宿主 RPC 和受限能力白名单访问文件、窗口、设置及受控服务端接口，拿不到用户登录 JWT。浏览器、终端、Office 编辑器等特权插件仅允许官方签名包并只允许管理员安装。

## 演示视频

[![CloudPan 功能演示视频](docs/screenshots/demo-video-cover.jpg)](docs/videos/cloudpan-demo.mp4)

▶ **[观看完整演示视频（约 2 分钟 · 1920×1080 · 中文字幕 + 豆包女声旁白）](docs/videos/cloudpan-demo.mp4)**

![CloudPan 功能演示动图预览（在线 Office 协作编辑）](docs/screenshots/demo-preview-office-collab.gif)

> 视频与截图均采集自真实部署的 CloudPan（`yun.johngko.com`）：登录 → 云桌面与开始菜单 → 文件资源管理器（图标 / 列表视图）→ **在线 Office 协作编辑（ONLYOFFICE：Word 协作选项卡、在线输入并自动保存，Excel 在线协作编辑）** → PDF 阅读器 → 图片图库 / 视频 / 音乐 → 代码查看 → 设置壁纸与深色模式 → 管理后台（敏感数据打码）→ GitHub 项目页。演示文件放在独立的「演示中心」目录，不包含任何真实用户文件。

---

## 界面截图

### 一、桌面与系统体验（Windows 12 主题）

登录页、桌面、开始菜单、全局搜索、小组件、控制中心、通知中心、桌面右键菜单与深色模式。

| 登录页 | 桌面总览 | 开始菜单 |
| :---: | :---: | :---: |
| ![登录页](docs/screenshots/login-win12.jpg) | ![Windows 12 桌面](docs/screenshots/win12-desktop.jpg) | ![开始菜单](docs/screenshots/win12-start-menu.jpg) |
| **全局搜索** | **小组件面板（时钟 / 日历 / 天气 / 存储）** | **控制中心** |
| ![全局搜索](docs/screenshots/win12-search.jpg) | ![小组件面板](docs/screenshots/win12-widgets.jpg) | ![控制中心](docs/screenshots/win12-control-center.jpg) |
| **通知中心** | **桌面右键菜单** | **深色模式桌面** |
| ![通知中心](docs/screenshots/win12-notification-center.jpg) | ![桌面右键菜单](docs/screenshots/win12-context-menu.jpg) | ![深色模式桌面](docs/screenshots/win12-dark-desktop.jpg) |

### 二、文件管理：多盘挂载、资源管理器与分享

多盘符与云盘统一挂载；资源管理器支持网格 / 列表双视图、右键操作菜单；演示数据来自 E 盘「演示中心」目录（磁盘用量已打码）。

| 「此电脑」多盘挂载（用量已打码） | 资源管理器 · 网格视图 | 资源管理器 · 列表视图 |
| :---: | :---: | :---: |
| ![此电脑](docs/screenshots/win12-thispc.jpg) | ![网格视图](docs/screenshots/win12-explorer-files.jpg) | ![列表视图](docs/screenshots/win12-explorer-list.jpg) |
| **文件右键菜单（打开方式 / 分享 / 提取直链 / 压缩）** | **PDF 工具箱子菜单** | **分享设置（提取码 / 有效期 / 下载次数 / 在线编辑）** |
| ![文件右键菜单](docs/screenshots/win12-explorer-file-context.jpg) | ![PDF 工具箱子菜单](docs/screenshots/win12-explorer-pdf-submenu.jpg) | ![分享设置](docs/screenshots/share-dialog.jpg) |
| **对外分享页（访客视角）** | **任务中心（上传 / 秒传 / 离线任务）** | **存储分析（按类型 / 目录 / 大文件 / 重复文件）** |
| ![分享页](docs/screenshots/share-page.jpg) | ![任务中心](docs/screenshots/app-task-center.jpg) | ![存储分析](docs/screenshots/app-storage-analysis.jpg) |

### 三、办公与文档

在线 Office 协作编辑（基于 ONLYOFFICE）：Word、Excel 打开即进入真实编辑器，支持共同编辑、添加批注、跟踪修订、实时聊天与自动保存，无需安装本地 Office；内置 PDF 阅读器、多功能代码编辑器（Ace）与压缩包浏览器。

| Word 在线协作编辑（协作选项卡） | Word 在线编辑与自动保存 | Excel 在线协作编辑（协作选项卡） |
| :---: | :---: | :---: |
| ![Word 在线协作编辑](docs/screenshots/office-word-collab.jpg) | ![Word 在线编辑与自动保存](docs/screenshots/office-word-edit.jpg) | ![Excel 在线协作编辑](docs/screenshots/office-xlsx-collab.jpg) |
| **PDF 阅读器（pdf.js）** | **多功能代码编辑器（语法高亮）** | **压缩包浏览器（在线查看 / 解压）** |
| ![PDF 阅读器](docs/screenshots/app-pdf-reader.jpg) | ![代码编辑器](docs/screenshots/app-code-editor.jpg) | ![压缩包浏览器](docs/screenshots/app-archive-viewer.jpg) |

### 四、图片、设计与媒体

Picasa 图片预览、按时间流聚合的图库、图片编辑器、SVG 矢量编辑器；媒体播放器支持视频与小封面音乐播放。

| Picasa 图片预览（缩放 / 幻灯片） | 图库（照片时间流，按盘筛选） | 图片编辑器（裁剪 / 滤镜 / 标注） |
| :---: | :---: | :---: |
| ![Picasa 图片预览](docs/screenshots/app-picasa.jpg) | ![图库](docs/screenshots/app-photos.jpg) | ![图片编辑器](docs/screenshots/app-image-editor.jpg) |
| **SVG 矢量编辑器** | **媒体播放器（视频播放）** | **音乐播放器（封面 / 播放列表）** |
| ![SVG 编辑器](docs/screenshots/app-svg-editor.jpg) | ![媒体播放器](docs/screenshots/app-media-player.jpg) | ![音乐播放器](docs/screenshots/app-music-player.jpg) |

### 五、系统工具与个性化

终端（本地 bash / 远程 SSH）、计算器、服务端代理浏览器、壁纸中心等可选应用从应用中心在线安装，设置与个性化配置仍由核心提供。

| 终端（本地 bash / 远程 SSH） | 计算器 | 内置浏览器（服务端代理） |
| :---: | :---: | :---: |
| ![终端](docs/screenshots/app-terminal.jpg) | ![计算器](docs/screenshots/app-calculator.jpg) | ![内置浏览器](docs/screenshots/app-browser.jpg) |
| **应用中心（云端插件下载与功能权限）** | **壁纸中心（定时轮换 / 自定义壁纸）** | **设置（主题 / 壁纸 / 深色模式）** |
| ![应用中心](docs/screenshots/app-app-center.jpg) | ![壁纸中心](docs/screenshots/app-wallpaper-center.jpg) | ![设置](docs/screenshots/app-settings.jpg) |

### 六、管理控制台

管理员后台：仪表盘、用户管理、存储策略、站点设置、审计日志等（截图中的主机 / 用户 / 路径 / 用量 / 配置值均已做脱敏打码）。

| 仪表盘（系统资源已打码） | 用户管理（用户与用量已打码） | 存储策略（路径与用量已打码） |
| :---: | :---: | :---: |
| ![管理台仪表盘](docs/screenshots/admin-dashboard.jpg) | ![用户管理](docs/screenshots/admin-users.jpg) | ![存储策略](docs/screenshots/admin-policies.jpg) |
| **站点设置（配置项已打码）** | **审计日志（用户 / 详情 / IP 已打码）** | |
| ![站点设置](docs/screenshots/admin-settings.jpg) | ![审计日志](docs/screenshots/admin-logs.jpg) | |

### 七、多主题与移动端

站点主题全局切换（Windows 12 / macOS / Deepin）；窄屏自动进入移动布局，支持安装为 PWA。

| macOS 主题（菜单栏 + 放大 Dock） | Deepin 主题（DDE 全宽任务栏） |
| :---: | :---: |
| ![macOS 主题](docs/screenshots/theme-macos.jpg) | ![Deepin 主题](docs/screenshots/theme-deepin.jpg) |

| 移动端登录 | 移动端桌面 | 移动端文件管理（用量已打码） |
| :---: | :---: | :---: |
| ![移动端登录](docs/screenshots/mobile-login.jpg) | ![移动端桌面](docs/screenshots/mobile-desktop.jpg) | ![移动端文件管理](docs/screenshots/mobile-explorer.jpg) |

---

## 功能

### Windows 12 桌面体验

CloudPan 的 Windows 12 主题不仅仅是外观模仿，而是提供了完整的桌面计算机体验：

**桌面与窗口管理**
- 完整流程：BIOS 开机动画 → 登录 / 注册 → 桌面，支持锁屏
- 窗口管理：拖拽、八向缩放、最大化 / 还原、贴边分屏（Snap Assist）、最小化动画、多标签资源管理器
- **桌面应用快捷方式**：桌面右键「创建应用快捷方式」子菜单、开始菜单图块右键创建、开始菜单拖拽到桌面创建，快捷方式可重命名/删除，持久化用户 KV
- **桌面图标自定义排序**：支持按名称排序、图标尺寸视图切换（小/中/大图标）
- 桌面右键菜单：查看、排序、刷新、新建、显示设置、个性化、创建快捷方式

**任务栏与系统面板**
- 悬浮胶囊任务栏：居中布局、应用固定、系统托盘
- **开始菜单**：双栏布局（左侧应用列表 + 右侧推荐项目），支持搜索、固定应用、用户头像
- **控制中心**：Wi-Fi、蓝牙、飞行模式、亮度、音量、深色模式快捷切换
- **通知中心**：未读角标、历史通知、一键清空
- **小组件面板**：时钟/日历/天气（离线 IP 定位）/存储空间/传输任务/收藏/SSH 快捷连接
- **传输面板**：多任务并发、暂停 / 继续 / 取消、断点续传、实时速度显示

**高级功能**
- **命令面板**（⌘K CommandPalette）：快速启动应用、搜索文件、执行命令
- **AltTab 切换器**：类似 Windows 的 Alt+Tab 窗口切换
- **窗口预览 WindowPeek**：鼠标悬停任务栏图标预览窗口
- **贴边飞出的 SnapFlyout**：窗口贴边时显示分屏建议
- **快捷键帮助 HotkeysHelp**：⌘K 或 ? 键呼出快捷键列表

**个性化**
- 每主题 9-10 张壁纸 + 深色模式
- **壁纸中心**应用：定时轮换、我的壁纸 URL、管理员目录壁纸库
- **深色模式**：跟随系统 / 浅色 / 深色三态切换，浏览器本地存储
- **站点主题**：管理员在站点设置里全局切换（win12 / macos / deepin），对全体用户生效

### 其他主题

- **macOS**：顶部菜单栏、高斯放大 Dock、Launchpad、红绿灯窗口按钮
- **Deepin**：DDE 25 风格全宽任务栏、全屏启动器
- **手机适配**：窄屏自动进入移动布局（窗口全屏铺满、单击选中再点打开、长按出菜单、侧栏抽屉化），可安装为 PWA
- **PWA 照片自动备份**：移动设备照片自动备份到 `/手机备份`（10 分钟循环 + 进桌面 20s 首扫，游标存 IndexedDB）

### 应用矩阵（9 个核心应用 + 26 个商店插件）

核心保留桌面宿主、账号安全、文件存储、分享协作、任务通知、设置与后台管理，以及应用安装器与运行沙箱；下方标出的 26 个可选应用均为独立插件包，不随 GitHub 核心仓库或发行物分发。

**文件管理**
- **资源管理器**：多标签、双视图（网格/列表）、Win11 风格表面分层、虚拟滚动支持大目录、侧栏快速访问/此电脑/标签/最近使用
- **存储分析**：四页签（概览/目录/类型/大文件）+ 同内容多副本列表 + 重复清理
- **压缩包浏览器**：支持 zip/tar/7z/rar，密码保护、GBK 编码、在线解压（路径穿越校验、防 zip-bomb）

**办公与文档**
- **Office 编辑器**：对接 ONLYOFFICE，支持在线协作编辑（共同编辑模式、添加批注、跟踪修订、实时聊天、自动保存与版本归档）及多 Document Server 故障切换（60s 健康探活按 priority 切换），协作「正在编辑」状态
- **PDF 阅读器**（pdf.js）/ **PDF 工具箱**（pdfcpu 合并拆分）
- **记事本 / 代码编辑器**（Ace）：语法高亮、多标签
- **Epub 电子书** / **EML 邮件查看器**

**创意与设计**
- **图片查看器与图库**（Picasa）：EXIF 照片时间流、幻灯片播放
- **图片编辑器**（TOAST UI）：裁剪、滤镜、标注
- **SVG 编辑器**：矢量图形编辑
- **思维导图** / **白板**（Excalidraw）/ **流程图**（drawio）
- **CAD 看图**：DXF/DWG 离线渲染（mlightcad + LibreDWG wasm）

**媒体与娱乐**
- **媒体播放器** / **媒体中心**：视频流式播放、**视频转码**（外部 ffmpeg，qsv/nvenc/vaapi 实测探测）
- **音乐播放器**：音频内嵌封面解析（ID3v2 APIC / FLAC PICTURE / OGG）
- **网络测速**：仿 LibreSpeed，下载并发 3/上传 2，随机 payload 防压缩虚高

**系统工具**
- **终端**：本地 shell（Linux pty / Windows ConPTY）+ 远程 SSH（密码/私钥，AES-256-GCM 加密存储）+ SFTP 文件面板，默认仅管理员
- **内置浏览器**：多标签 + 服务端代理（改写链接/样式/编码），SSRF 三层防护
- **任务中心**：聚合本机上传/秒传队列 + 服务端离线/BT/压缩/解压任务 5s 轮询
- **分享中心**：外链 + 内部共享双页签、E2E 加密徽标
- **壁纸中心**：定时轮换、我的壁纸 URL、管理员目录
- **应用中心**：从官方云端商店下载安装、更新、回滚、启停和卸载插件应用，并管理功能权限
- **系统监控**：gopsutil 采样器，CPU/内存/磁盘/网络实时图表
- **设置**：个人偏好、账号安全、S3 凭据、WebDAV 密码

### 网盘核心

**存储驱动**
- **本地存储**：预置 C(200G) / D(1000G) / E(500G) 三盘符（根目录在数据目录 `storage/` 下），管理台可随意增删改
- **云盘挂载**：123 云盘 / 阿里云盘 / 百度网盘 / 天翼云盘（实验性），驱动注册表架构；管理台挂载、扫码授权、token 自动续期
- **WebDAV**：路径 `/dav/{username}/`（Basic Auth + 用户自设 WebDAV 独立密码），可挂载进 Windows 资源管理器；独立 IP 限流 30/min
- **S3 网关**：`/s3` path-style，bucket = `disk-<策略字母小写>`，SigV4 鉴权（不走 JWT），每用户独立凭据自助管理（设置→账号页 S3 区）；rclone 挂载 `endpoint=.../s3, force_path_style=true`；站点开关 s3_enabled

**文件操作**
- 新建 / 重命名 / 移动 / 复制 / 删除（入回收站）/ 搜索 / 收藏 / 属性
- 网格与列表双视图，虚拟滚动支持大目录
- **文件版本管理**：`.versions/vN_原名`，组策略 KeepVersions / VersionRetentionDays，可下载/还原历史版本
- **回收站**：还原 / 彻底删除 / 清空；组策略 recycle_retention_days 超期自动清并回补配额
- **用户标签体系**：/tags CRUD + 对象关联 + 路径标签
- **最近使用**：/recent 跨盘聚合，资源管理器侧栏
- **编辑锁**：90s TTL，被锁写路径 423，WebDAV 同拒

**上传**
- **分块上传**：默认 8MB 分片，断点续传，并发 3 路
- **SHA-256 秒传**：同内容硬链接，不占额外空间；秒传台账 + 物理副本计数
- **上传策略**：skip（跳过）/ overwrite（覆盖）/ rename（重命名），配额 fail-fast 预检
- **上传选项对话框**：同名策略选择、配额提示
- **传输面板**：多任务并发、暂停 / 继续 / 取消、断点续传、实时速度显示、失败重试
- **PWA 照片自动备份**：移动设备照片自动备份到 `/手机备份`（10 分钟循环 + 进桌面 20s 首扫，游标存 IndexedDB）

**下载**
- **单文件直下**：支持 Range 请求断点续传
- **多选打 zip 包**：服务端实时压缩，流式下载
- **媒体流式预览**：视频/音频/图片在线播放，支持转码
- **视频转码**：外部 ffmpeg，qsv/nvenc/vaapi 实测探测，站点开关 video_transcode
- **直链提取**：dlink HMAC 无状态直链 302 + 20MB/s 限速

**搜索与分析**
- **全文搜索**：file_texts 懒索引 + 浏览器端 OCR（tesseract.js → 入库可全文搜）
- **重复文件清理**：存储分析「同内容多副本」行动入口
- **存储分析**：按目录 / 类型 / 大文件等维度盘点各盘占用，四页签 + 同内容多副本列表
- **启动配额对账**：reconcileQuotas 确保配额与物理文件一致

### 分享与协作

- **外链分享**：提取码、有效期、剩余下载次数、公开分享页
- **E2E 加密分享**（客户端加解密，服务端零明文）：
  - 算法：PBKDF2-SHA256 10 万轮派生 512bit 拆双密钥 + AES-256-CTR + HMAC-SHA256 encrypt-then-MAC
  - 密文格式：`v2:<b64(iv)>:<b64(ct)>:<b64(mac)>`（MAC 输入绑定 'v2' 前缀防降级）
  - v1 AES-256-CBC 只读兼容（历史链接在有效期内仍可打开）
  - 盐由属主浏览器生成、随分享存服务端；服务端只存密文
  - E2E 分享强制 allowEdit=false（编辑需解密-重加密-回传，复杂度太高）
  - ShareCenter 有「E2E 加密」徽标
- **文件收集分享**：CollectOnly 匿名上传三件套（init/chunk/complete），单文件 2GB 上限、会话配额预检、IP 限速
- **转存**：公开分享一键存己（`POST /s/:token/save`）
- **直链提取**：dlink HMAC 无状态直链 302 + 20MB/s 限速
- **站内用户共享**：按用户 / 用户组 / 所有人，ro / rw 权限
- **分享中心**应用：外链 + 内部共享双页签、E2E 徽标
- **Office 协作**：「正在编辑」状态（`/office/status`、`status-batch`）

### 存储与协议

- **本地存储**：预置 C(200G) / D(1000G) / E(500G) 三盘符（根目录在数据目录 `storage/` 下），管理台可随意增删改
- **云盘挂载**：123 云盘 / 阿里云盘 / 百度网盘 / 天翼云盘（实验性），扫码绑定、token 自动续期
- **WebDAV**：路径 `/dav/{username}/`（Basic Auth + 用户自设 WebDAV 独立密码），可挂载进 Windows 资源管理器；独立 IP 限流 30/min
- **S3 网关**：`/s3` path-style，bucket = `disk-<策略字母小写>`，SigV4 鉴权（不走 JWT），每用户独立凭据自助管理（设置→账号页 S3 区）；rclone 挂载 `endpoint=.../s3, force_path_style=true`；站点开关 s3_enabled

### 应用矩阵（35 项）

**桌面应用**（25 直接 + 10 webapp）：

- 资源管理器（多标签/双视图/虚拟滚动/Win11 表面分层）
- 存储分析（四页签 + 重复清理）
- 记事本 / 代码编辑器（Ace）
- 计算器
- 终端（本地 pty/ConPTY + SSH + SFTP，默认仅管理员）
- 内置浏览器（多标签 + 服务端代理）
- Picasa（图片查看器）
- 相册（照片时间流）
- 媒体播放器 / 媒体中心
- 音乐播放器（音频内嵌封面解析）
- Office 编辑器（ONLYOFFICE 多 DS 故障切换）
- PDF 阅读器（pdf.js）/ PDF 工具箱（pdfcpu 合并拆分）
- Epub 电子书 / EML 邮件查看器
- 思维导图 / 白板（Excalidraw）/ 流程图（drawio）
- SVG 编辑器 / 图片编辑器（TOAST UI）
- CAD 看图（DXF/DWG 离线渲染，mlightcad + LibreDWG wasm）
- 压缩包浏览器（密码/GBK）
- 网络测速（仿 LibreSpeed）
- 任务中心 / 分享中心 / 壁纸中心 / 应用中心
- 系统监控（gopsutil 采样器）
- 设置

**独立应用模式**：`#/app/:app`（StandaloneApp，站点设置 standalone_apps）

### 账号与安全

- **注册开放/邀请码**：register_open / register_invite_code
- **游客登录**：登录页「游客」页签，24h 临时工作区，写白名单 default-deny，站点开关 guest_login
- **TOTP 两步验证**：+ 恢复码 + 全站强制（totp_enforce → 未绑定用户写操作 428）
- **API 令牌**：`cpt_` 前缀，可撤销，SHA-256 存储
- **审计日志**：用户级 + 管理员全局钩子
- **Web Push**：VAPID，纯 stdlib RFC 8291/8188/8292 + sw.js 推送通知
- **事件 Webhook**：用户级 + 管理员全局钩子；`CP_WEBHOOK_ALLOW_PRIVATE` 允许内网目标；投递记录/测试触发
- **演示文档入口**：demo_share → 登录页「体验在线文档」

### 系统管理与运维

- **管理控制台页签**：总览（仪表盘）/ 用户 / 用户组 / 存储策略 / 站点设置 / 日志（可导出）/ 通知 / 任务 / 分享审计 / 用户共享审计 / 系统更新（仅 GitHub 公开免费版；官方母程序不提供）
- **系统自更新（仅公开免费版）**：固定使用 GitHub 公开核心仓库 `johngko-dev/cloudpan-v2` 的 `vX.Y.Z` Release，自动识别当前部署是二进制版还是源码版，并分别选择平台二进制包或源码包；下载后必须通过 `SHA256SUMS` 校验，二进制版备份旧二进制后替换并重启，源码版在暂存目录构建成功后再切换（保留 `env.local` / 数据 / 日志），健康检查失败自动回滚；支持更新代理、进度显示、更新历史。命令行可执行 `cloudpanctl upgrade`（Windows 为 `cloudpan.exe upgrade`），与管理台使用同一套更新逻辑
- **系统监控**：gopsutil 采样器，CPU/内存/磁盘/网络
- **外部壁纸同源代理**：`/fs/wallpaper`，SSRF 段检查 + 20MB 上限
- **网络测速**：仿 LibreSpeed，下载并发 3/上传 2，随机 payload 防压缩虚高
- **部署与备份建议**：Linux root 安装时 `install.sh` 自动生成并启用 `cloudpan.service` systemd 单元（macOS 生成 launchd 服务），非 root 用 `cloudpanctl start|stop|restart|status` 管理；请按自己的部署路径定期备份 `env.local`、`server/data/` 与存储目录，并为 `env.local` / `server/data/secret.key` 设置 600 权限。作者母程序专用的运维与私有备份脚本不随公开仓库分发。

### 终端

- 本地终端：服务端真实 shell（Linux pty / Windows ConPTY），xterm.js 前端，vim、htop 这类 TUI 程序正常使用；仅管理员可用
- 远程 SSH：多连接管理（密码 / 私钥，凭据 AES-256-GCM 加密存储），主机密钥 TOFU，SFTP 文件面板

### 内置浏览器

多标签页 + 服务端代理。有些网站不允许被 iframe 嵌入，代理会把页面内容改写后转发（链接、样式、编码都会处理）；安全上用短时效票据、iframe 沙箱、SSRF 防护和限速。

## 快速开始

> 只想快速部署？直接使用上方「一键在线安装部署」的一行命令即可。以下为源码开发/自托管方式。

### Linux / macOS（源码方式，一条脚本全托管）

```bash
./start.sh install    # 初次安装向导：依赖 → 运行配置 → 数据库(可自动建库) → 管理员账号 → 构建 → 启动
bash start.sh         # 无参数运行进入数字菜单（启动/停止/重启/构建/日志/配置/初始化全都能点选）
```

常用管理命令：

```bash
./start.sh status        # 运行状态（端口/健康/数据库）
./start.sh log 100       # 看日志
./start.sh build         # 重新构建（前端 + 嵌入 + 后端）
./start.sh restart       # 重启
./start.sh admin         # 修改管理员账号（交互式改用户名/密码，可只改一项）
./start.sh init          # 一键恢复出厂（自动先备份再清空，需 y/n 确认，随后可自定义管理员账号）
./start.sh test-db       # 测试 MySQL 连接（库不存在会自动创建）
./start.sh set db mysql  # 切换数据库等配置项（改 env.local，重启生效）
./start.sh ensure        # watchdog 健康拉起（cron 每分钟调用）
./start.sh software --check      # 检查项目所需软件（Go 版本按 server/go.mod 自动匹配；去掉 --check 自动安装）
./start.sh deps          # 安装项目依赖（核心 web/Go + 私有插件 Go/npm）
./start.sh config        # 查看配置
./start.sh reset-admin <新密码>  # 重置管理员密码

# 插件制作与应用中心（作者母程序；公开核心无 private/ 时自动跳过）
./start.sh plugin-list              # 查看 28 个插件的构建与上架状态
./start.sh plugin-build [all|id...] # 一键构建插件单文件二进制
./start.sh plugin-publish [all|id...] # 打包资源包、签名并更新官方商店 catalog
./start.sh plugin-release [all|id...] # 构建 + 签名发布一步完成
./start.sh appstore refresh         # 刷新母程序应用中心目录
./start.sh appstore update [all|id...] # 刷新并增量安装/升级插件到母程序（已最新自动跳过，--force 强制重装）
./start.sh pipeline                 # 一键全流程：软件→依赖→核心构建→全部插件发布→重启→更新应用中心
```

- 运行配置存放在 `env.local`（含数据库密码，已被 .gitignore 排除，绝不提交）：安装向导会自动生成，也可手动 `cp env.example env.local` 后修改；模板里每项都有注释（端口 / 数据目录 / SQLite 或 MySQL / 管理员账号 / 反代网段等）
- **管理员账号**：初始化时可自定义用户名和密码（密码至少 8 位，也可以选择随机生成）；未自定义时用户名 `admin`、密码随机生成**仅在启动日志打印一次**，登录后请立即修改；`./start.sh admin` 随时可改用户名或密码（修改后所有登录会话失效）
- 默认端口 `18322`（`CP_PORT` 修改）；数据目录默认 `server/data/`（`CP_DATA` 重定向），上传的文件全在这里，请定期备份
- 首次使用：管理员登录 → 管理控制台 → 存储策略 → 挂载/调整磁盘，桌面「此电脑」即出现对应盘符
- **服务器运维与迁移**：Linux root 可用 `install.sh` 安装为 systemd 服务，已安装 systemd 单元时 `cloudpanctl start|stop|restart|status` 自动改用 `systemctl` 管理；迁移或重装前请备份 `env.local`、`server/data/`（数据库、密钥、上传文件）以及 `logs/`，恢复到同版本安装目录后启动即可。

### Windows

推荐使用上方「一键在线安装部署」的 PowerShell 命令（二进制版或源码版）。直接在仓库中开发构建时：

```bat
build.bat      :: 构建前端并嵌入，产出 server\cloudpan.exe
start.bat      :: 启动，浏览器访问 http://localhost:18322
```

配置用系统环境变量（变量名与 `env.example` 相同，如 `CP_PORT`、`CP_DATA`、`CP_DB`），或使用 WSL / Git Bash 走 `./start.sh install` 向导。本地一键部署也可执行 `powershell -ExecutionPolicy Bypass -File .\install.ps1`（源码版加 `-Source`），安装后使用 `cloudpanctl.ps1 start|stop|status|logs|restart|uninstall` 管理。

**开发模式**

```bash
cd web && npm install && npm run dev   # Vite 5173，/api 与 /dav 代理到 18322
cd server && go run .                  # 后端
```

**测试**

```bash
cd web && npm run test                 # vitest（21 个 spec）
cd server && go test ./...             # Go 测试（13 个 _test.go）
cd web && npm run typecheck            # TypeScript 类型检查
cd web && npm run lint                 # ESLint
```

**构建期三方对账**：`web/scripts/check-app-registry.mjs`（APPS↔LOADERS、AppGate↔manifest、feature↔manifest）

## 目录结构

```
cloudpan/
├── AGENTS.md  LICENSE(MIT)  README.md  .gitignore
├── build.sh / build.bat        # 对账脚本→npm build→嵌入 dist→go build -s -w（Version 注入 git short hash）
├── start.sh / start.bat        # start.sh 唯一启动入口：menu/install/build/start[--build]/stop/restart/
│                               #   status/ensure/log/deps/config/set/test-db/admin[/新密码]/init/reset-admin/help
├── env.example                 # 模板→env.local（gitignore，绝不提交）
├── docs/                       # screenshots（README 演示截图）/ videos（演示视频）/ superpowers
├── server/
│   ├── main.go                 # 5 驱动注册、显式 listener（自更新 syscall.Exec）、trusted proxies、reset/rename-admin
│   └── internal/
│       ├── config/ model/(28 表+seed) dto/
│       ├── apps/manifest.go    # 37 个 SystemApp 功能门（唯一默认关：terminal）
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
        ├── apps/               # 25 应用组件 + admin/(14 页签) + explorer/(21 纯逻辑文件) + terminal/(3)
        ├── stores/             # session/windows/apps/appstate/transfer/ui/viewport/notify/dialog/boot/
        │                       #   desktopIcons/desktopMenus/weather
        ├── api/                # http.ts（sessionStorage 双 token + 401 单飞 refresh）+ modules.ts（24 模块）
        ├── utils/              # crypto(E2E v2)/shareEncrypt/sha256/weather/lunar/ocrQueue/mediaPrep/mobileBackup/pwa/…
        ├── webapp/             # $v9os 桥 + FilePickerHost
        ├── workers/            # hash.worker / sprite.worker
        └── components/ assets/ test/
```

## 配置参考

`env.example` 全键表：

| 变量 | 说明 | 默认值 |
|---|---|---|
| `CP_PORT` | 监听端口 | 18322 |
| `CP_DATA` | 数据目录 | server/data/ |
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

## 部署加固

**HTTPS（推荐 Caddy 自动签证书）**

```
pan.你的域名.com {
    reverse_proxy 127.0.0.1:18322
}
```

Nginx 参考：`location / { proxy_pass http://127.0.0.1:18322; proxy_set_header Host $host; client_max_body_size 0; }`（`client_max_body_size 0` 解除上传大小限制）。启用 HTTPS 后把 `CP_PUBLIC_URL` 设为 https 地址（ONLYOFFICE 集成要求两侧同协议），反代网段写入 `CP_TRUSTED_PROXIES`。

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
- 备份建议：SQLite 部署定期备份 `server/data/`（数据库与上传文件同目录）；MySQL 部署用 `mysqldump` 备库 + 备份 `CP_DATA` 上传文件目录；`./start.sh init` 恢复出厂时会自动先备份这两者再清空

## 云盘接入与扫码绑定教程

支持的云盘：**123云盘**（官方开放平台）、**阿里云盘**（开放平台 OAuth）、**百度网盘**（官方 API，OAuth）、**天翼云盘**（Cookie，实验性）。
阿里云盘 / 百度网盘支持**手机扫二维码一键绑定**（参考 AList 的挂载体验）：管理台把厂商授权页渲染成二维码，手机扫码→登录确认→厂商重定向回系统回调接口→token 自动落库，全程无需复制粘贴。

### 通用前置：配置「公开地址」

扫码绑定依赖厂商把手机浏览器重定向回本系统（`<公开地址>/api/cloud/callback`），因此**手机必须能访问该地址**：

1. 管理控制台 → 站点设置 → **公开地址**，填写手机可访问的地址（如 `https://pan.example.com` 或内网 `http://192.168.1.10:18322`）
2. 纯内网部署：手机与服务器处于同一局域网，填内网 IP 即可
3. 公网部署：域名需能解析到服务器（含反向代理）
4. 手机完全不可达本站时，可改用对话框内的「粘贴授权码」回退模式（oob 授权页直接显示授权码，人工粘贴）

### 阿里云盘（扫码绑定）

1. 打开 <https://open.alipan.com>（阿里云盘开放平台），注册开发者账号
2. 「应用管理」→ 创建应用，获得 **ClientID / ClientSecret**
3. CloudPan 管理控制台 → 存储策略 → **挂载存储** → 类型选「阿里云盘」→ 填入 ClientID/ClientSecret
4. 点「**扫码授权**」→ 对话框出现二维码 → 用**阿里云盘 App**（或手机浏览器）扫描二维码
5. 手机上登录阿里云盘账号并确认授权 → 手机页面显示「绑定成功」
6. 管理台对话框 3 秒内自动检测到绑定、token 自动填入 → 点「挂载」保存 → 列表「测通」验证
7. 此后 access_token 自动续期（refresh_token 轮换后自动落库），长期有效

### 百度网盘（扫码绑定）

1. 打开 <https://pan.baidu.com/union/>（百度网盘开放平台）→ 创建应用，获得 **AppKey / SecretKey**
2. **在应用配置里登记回调地址**：`<本站公开地址>/api/cloud/callback`（百度要求回调地址预先登记，必须与站点设置一致）
3. CloudPan 管理控制台 → 存储策略 → 挂载存储 → 类型选「百度网盘」→ 填入 AppKey/SecretKey
4. 点「**扫码授权**」→ 手机扫二维码 → 登录百度账号并确认授权 → 自动回填
5. 保存 → 「测通」验证
6. 说明：**上传/写操作**（新建/上传/移动/删除）需向百度申请接口白名单，未获批前为**只读挂载**（浏览/预览/下载不受限）；token 自动滚动续期（30 天有效期自动刷新）

### 123云盘 / 天翼云盘

- **123云盘**：<https://www.123pan.com/developer> 注册开发者 → 创建应用 → 填入 ClientID/ClientSecret → 挂载 → 测通（无需 OAuth 跳转）
- **天翼云盘**（实验性，社区逆向 Cookie，随时可能失效）：电脑浏览器登录天翼云盘网页版 → F12 复制 Cookie 整串填入

## WebDAV / S3 挂载速查

### WebDAV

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

### S3 网关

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

## ONLYOFFICE 部署指南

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

## 更新日志

> 每次更新推送时在此追加条目（**仅中文**），最新在上；**只保留最近 2 天**的日期段，推送时删除更早的段。

### 2026-12-25

- **v2.1.0 多平台发布与一键在线安装**：GitHub Release 除源码归档外，新增 Linux（amd64 / arm64）、macOS（Intel / Apple Silicon）、Windows x64 五种平台的单文件核心部署包与 `SHA256SUMS`；根目录新增 `install.sh` / `install.ps1`，支持一行命令在线安装二进制版或源码版（自动安装依赖、构建、注册 systemd / launchd / 计划任务并等待健康检查通过）；新增 `scripts/build-release.sh` 与 `.github/workflows/release-core.yml`，推送 `v*` tag 后自动交叉编译、在 Linux/macOS/Windows 上做安装冒烟测试并上传全部资产
- **应用中心多平台化**：应用商店目录在不破坏旧版核心的前提下增加可选 `platforms` 字段，新版核心按 `GOOS-GOARCH` 自动选择并校验对应平台插件包，Windows / macOS / Linux arm64 安装后同样可从 `https://yun.johngko.com/appstore/v1` 下载安装已上架插件；核心自更新器同步支持五平台资产选择与 Windows / macOS / Linux 重启替换
- **部署管理**：新增 `deploy/` 服务模板与 `cloudpanctl`（Linux/macOS） / `cloudpanctl.ps1`（Windows）管理脚本，支持 `start / stop / restart / status / logs / uninstall [--purge]`；README 顶部新增「一键在线安装部署」章节
- **仓库清理**：`AGENTS.md` 不再纳入 GitHub 版本控制并写入 `.gitignore`（仅保留在本地私有工作区）

### 2026-12-24

- **演示视频 1080p 重录与 Office 协作介绍重写**：重新录制约 2 分钟 1920×1080 功能演示视频 `docs/videos/cloudpan-demo.mp4`（中文字幕 + 豆包女声旁白、片尾品牌卡）；新视频按真实使用流程展示在线 Office 协作编辑——ONLYOFFICE 协作选项卡（共同编辑模式 / 添加批注 / 跟踪修订 / 实时聊天）、Word 在线输入并自动保存、Excel 表格在线协作编辑
- README 同步重写 Office 办公介绍与 ONLYOFFICE 部署指南措辞，强调「在线 Office 协作编辑」而非静态预览；新增 3 张 1920×1080 Office 协作编辑截图 `docs/screenshots/office-word-collab.jpg`、`office-word-edit.jpg`、`office-xlsx-collab.jpg`，并用新版 1080p 协作画面重制动图预览 `docs/screenshots/demo-preview-office-collab.gif`，替换旧版含「Office 在线预览」画面的 GIF

### 2026-12-23

- **README 图文与视频重制**：新增约 105 秒 1600×900 功能演示视频 `docs/videos/cloudpan-demo.mp4`（中文字幕、豆包女声旁白、片尾品牌卡）、GIF 动图预览，以及 46 张逐功能界面截图 `docs/screenshots/*.jpg`；按「桌面 / 文件管理 / 办公文档 / 图片媒体 / 系统工具 / 管理控制台 / 多主题与移动端」重新组织，移除旧版重复配图
- 演示截图均来自真实运行环境（`yun.johngko.com`）的独立「演示中心」数据；管理控制台、磁盘用量等敏感配置信息已做脱敏打码

- 壁纸照片来自 Unsplash 免费授权；网络测速仅仿 LibreSpeed 界面布局（未复制代码/资产）
- Windows、Windows 11/12、macOS、Apple、Deepin 为各自权利人的商标，本项目为独立实现，与 Microsoft / Apple / 深度科技无任何关联
