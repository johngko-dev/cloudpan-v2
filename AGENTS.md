# CloudPan 工作区开发规范（AGENTS.md）

单二进制自托管网盘 + Web 云桌面：Go (Gin + GORM + modernc 纯 Go SQLite) 后端，Vue3 + TS + Vite 前端（`go:embed` 嵌入 `server/internal/web/dist`）。默认端口 **18322**，数据目录 `server/data`（WAL 模式）。

## 1. 分层结构（改动前先定位层）

```
server/main.go                 入口：driver 注册、显式 listener（自更新 syscall.Exec 用）、trusted proxies
server/internal/
  model/                       28 张表 + seed()（随机 admin 密码/guest 账号/站点默认/SystemApp 种子；
                               2026-12-14 新增 refresh_tokens，见 §3 登出/轮换语义）
  fscore/                      核心抽象：Driver 接口、注册表(cachedDriver)、秒传台账、分片上传、
                               zip/tar/7z/rar、版本(.versions)、路径清洗、Windows 名净化
  middleware/                  auth(JWT+TokenVer)、guest(写白名单 default-deny)、
                               security(动态 CSP/日志脱敏/IP 限流)、appgate(三级应用门)
  handler/                     router.go 路由表 + 各业务 handler + 终端/通知/任务
                               （fs.go 2445 行已拆 fs_ops/fs_media/fs_quota/fs_settings 四文件，2026-12-22）
  driver/                      pan123 / aliyun / baidu / tianyi（外部网盘接入，token 轮换必须 persistPolicyOpt）
  web/                         go:embed 静态托管 + SPA fallback
  geo/                         IP 定位离线库（ip2region xdb 内嵌 + 中国城市/世界坐标表，
                               天气卡「自动(IP)」定位数据源；运行期零外呼，更新见 geo/data/README-GEO.md）
  mediainfo/                   音频内嵌封面解析（ID3v2 APIC / FLAC PICTURE / OGG 注释头，纯字节入出、
                               畸形/截断安全，含 fixtures 测试；调用方 handler/fs_media.go serveCover）
  （注：海报设计应用与内置海报资源库 T:/builtin、/vendor/poster 已整体下线删除，2026-09-19；用户数据不受影响）
  （注：CAD 看图 = webapps/cad，源码 web/tools/cad-viewer/（mlightcad MIT 核心 + LibreDWG GPL wasm 可选），DXF/DWG 离线渲染，CSP 需 unsafe-eval 子树例外）
  apps/manifest.go             SystemApp 定义（应用商店的"已内置"清单）
web/src/
  api/http.ts                  axios + sessionStorage 双 token + 401 单飞 refresh
  api/modules.ts               全部 API 模块（rawUrl/coverUrl/downloadUrl 的 ?t= 约定在此）
  router/index.ts              hash 路由：/boot /login /register /desktop + /s/:token + /office + /app/:app
  stores/                      session / windows / transfer / apps / appstate / dialog / notify / ui
  shell/                       ShellHost、useWindowChrome(窗口 chrome)、OfficePage、SharePage、StandaloneApp
  themes/                      ThemeDef 契约 + registry(懒加载 APP_COMPONENTS，404 自动 reload 一次)
  utils/                       sha256 / crypto(E2E 分享) / shareEncrypt / drop / markdown / clipboard
```

## 2. 构建与重启（⚠️ 最重要的规则）

**前端产物必须同步进 `server/internal/web/dist` 再 go build**，否则改前端不生效（build.sh 已自动化）：

```bash
cd /www/wwwroot/yun.johngko.com/ && ./build.sh        # npm build → rm+cp dist → touch .keep → go build
```

**重启必须用 `./start.sh`（它会加载 `env.local`，其中 CP_DB=mysql 等；裸启二进制会回落 SQLite 新建空库，导致"admin 密码登不上"的事故，2026-09-19 已发生过一次）**。改后端后推荐完整流程：

```bash
cd /www/wwwroot/yun.johngko.com/server
go build -ldflags "-s -w -X cloudpan/internal/handler.Version=$(git -C /www/wwwroot/yun.johngko.com rev-parse --short HEAD)" -o cloudpan .
cd /www/wwwroot/yun.johngko.com && ./start.sh restart
sleep 3 && curl -s -o /dev/null -w "up:%{http_code}\n" https://yun.johngko.com/   # 预期 up:200
# 确认日志首行是「数据库类型: mysql」：grep -a "数据库类型" /tmp/cloudpan-native.log | tail -1
```

环境变量见 `env.local`（`CP_PORT` / `CP_DATA` / `CP_DB`=mysql / `CP_MYSQL_*` / `CP_PUBLIC_URL` / `CP_TRUSTED_PROXIES`）；`./start.sh` 是唯一启动入口（含菜单/子命令 status|log）。
**Go 工具链**：本机在 `/usr/local/go/bin`（不在默认 PATH，构建前 `export PATH=/usr/local/go/bin:$PATH`）；模块代理须用国内源（`proxy.golang.org` 直连超时）：`GOPROXY=https://goproxy.cn,https://mirrors.aliyun.com/goproxy/,direct`（2026-12-20 安装 go1.27.5，SHA256 与官方一致）。

## 3. 数据不变量（改 fscore/model 必须保持）

- **秒传台账**：`file_hashes`(索引) + `file_hash_copies`(物理副本计数)。索引只在**最后一个物理副本消失**时删除；新增副本走 `RegisterHash`，重命名 `Renamed`，复制 `Copied`，删除路径 `HashPathGone`，启动 `reconcileHash` 兜底。百度语义。
- **TokenVer / 登出 / refresh 轮换**（2026-12-14 起）：改密、admin 重置密码/改名 → `User.TokenVer+1`，该用户全部旧 JWT 失效（Claims.Ver 校验）。**登出（POST /api/auth/logout，需鉴权）只吊销本设备的 refresh token**（refresh_tokens 表按 jti 删除），access JWT 因短 TTL 自然过期；refresh 采用 jti 轮换（每次刷新换发新 jti），**旧 jti 重用 → 拒绝并 TokenVer+1**（视同泄露，全端踢下线）。
- **guest**：系统托管共享账号（24h TTL 工作区），写接口白名单见 `middleware/guest.go`，**default-deny**。
- **本地盘按用户隔离**：每用户 driver 根 = `root/fscore.UserDirOf(u)`。
- 版本文件存 `.versions/vN_原文件名`，`SaveVersion` 取 MAX+1。
- 解压上限：输入/总输出 20GB、10 万条目（fscore/service.go 常量，zip-bomb 防护）。**注意：解压路径本身没有深度校验**——「深度 ≤12」只存在于打包侧（CreateZip 等）与 WalkEntries；历史文档曾误写为解压也有深度限制（2026-12-14 重读核实）。

## 4. 安全红线（不要碰）

- 新增**任何写接口**必须挂 `middleware.AppGate(key)`（游客会被 default-deny 挡住）；读接口按需 `AppGateAny`。
- `middleware/security.go` 的 CSP 是动态收紧的：不为省事加通配符；`/vendor/*` 的 frame-ancestors 例外按清单维护。
- 日志（AccessLogger）会脱敏 `t/token/st/pt` 与 `/s/<token>`；不要把凭据/token 打进新日志。
- 云盘 driver 的 token 轮换成功后必须 `persistPolicyOpt` 落库，否则重启后 refresh_token 丢失。
- 前端 E2E 加密分享只在客户端解密，密钥不过服务端；别加"服务端解密"捷径。现行 v2（utils/crypto.ts）：**PBKDF2 10 万轮派生 512bit 拆双密钥**（前 256 加密/后 256 认证）+ **AES-256-CTR + HMAC-SHA256 encrypt-then-MAC**（crypto-js 无 GCM 模式，CTR+HMAC 为等价 AEAD；MAC 输入 = `'v2'`+iv+ct，绑定版本防降级改写）。密文格式 `v2:<b64(iv)>:<b64(ct)>:<b64(mac)>`；盐由属主浏览器生成、随分享存服务端。解密端保留旧 **v1 AES-256-CBC**（`<b64(iv)>:<b64(ct)>` 无前缀）只读兼容，历史链接在有效期内仍可打开。改动 crypto.ts 时两种格式都要能解，且必须过 `web/src/utils/crypto.spec.ts`（vitest testTimeout 已放宽到 60s——crypto-js 纯 JS 的 PBKDF2 在慢机器上远超默认 5s）。
- **仓库与文档中禁止出现任何密码/密钥**（admin 口令、PAT 等一律不进文件）。本机**无持久化凭据**（origin URL 无 PAT、无 credential helper）；推送时 PAT 只经环境变量 + 一次性 askpass 脚本临时传入，用完即删、不打印、不落盘。

## 5. 前端约定

- 鉴权 token 存 **sessionStorage**（每标签页独立）；资源 URL（img/video/下载/WS/SSE）走 `?t=` 查询参数传 token。
- 新应用 = `stores/apps.ts` 注册 + `themes/registry.ts` 的 `APP_COMPONENTS` 懒加载项 + `server/internal/apps/manifest.go`（若进应用商店）；单实例 vs 多开见 `windows.ts` 清单。
- 主题必须满足 `themes/types.ts` 的 ThemeDef 契约（含 geometry/snapEdges）；未知主题回落 win12。
- 上传走 `transfer.ts` 泵（并发 3、秒传 SHA-256 比对、分片循环），新上传入口不要自己造轮子。

## 6. Git 与发布

**长期硬性规则（先阅读 `docs/PROJECT_DEVELOPMENT_RULES.md`）**：
- `github.com/johngko-dev/cloudpan-v2` 只发布核心源码/核心发布物；旧仓库 `github.com/johngko-dev/cloudpan` 保持不变。
- **插件源码、插件前端资源、`.cpapp`、插件二进制、构建缓存、商店私钥、生产配置/数据严禁提交或推送到 GitHub 或任何公开仓库**；插件由私有工作区编译为签名单文件二进制，经官方应用商店 `https://yun.johngko.com/appstore/v1` 分发。母程序和普通用户一样通过应用中心安装/配置/升级插件。
- 以后无论使用任何开发工具、语言或 AI 助手都遵守上述规则；新成员/AI 接手先读 `docs/PROJECT_DEVELOPMENT_RULES.md`。
- 项目默认不得提交/推送 GitHub，除非用户明确要求本次发布；推送前必须执行 `scripts/release-core.sh --check`（或带 `--push`），自动扫描插件源码/二进制/私钥/凭据，发现问题立即中止。
- env.local / 备份/ / server/data/ / web/dist/ 已在 .gitignore，永不提交；核心推送通过用户提供的 HTTP 代理并使用一次性凭据，不落盘、不打印。

## 7. 验证习惯

- 后端：`curl -s https://yun.johngko.com/api/site/public` 应返回 `{code:0,...}`；日志看 `/tmp/cloudpan-native.log`。
- GUI 改动：用 browser-use 实际点一遍验证；临时截图放本地，不提交仓库。
- 查库用 MCP `cloudpan-db`（只读，工具 `list_tables`/`table_schema`/`query`/`overview`）；表名以 `list_tables` 实际结果为准（如用户表是 `users` 不是 `user`）。



## 8. 运维修固（2026-12-22 安装，系统态不进仓库）

- **watchdog**：root cron 每分钟 `start.sh ensure`——健康静默跳过；进程不在则拉起并往
  /var/log/cloudpan-watchdog.log 写一行（该日志有内容 = 发生过崩溃/被杀）。
- **备份**：root cron 每日 03:30 `ops/backup-cloudpan.sh`：mysqldump→gzip→
  /www/backup/database/cloudpan/，保留 14 份；日志 /var/log/cloudpan-backup.log。
  项目路径随脚本位置推导（旧版写死迁移前路径、从未跑通，已修）；密码走 MYSQL_PWD
  （命令行 -p 会进 ps）；umask 077 产物 600。
- **日志轮转**：/etc/logrotate.d/cloudpan——/tmp/cloudpan-native.log 50M×7 压缩，
  copytruncate（进程长期持有 fd）。
- **权限**：env.local / server/data/secret.key = 600；/www/backup 树 = 700
  （旧权限 755/644 且备份目录缺遍历位，均已修）。
