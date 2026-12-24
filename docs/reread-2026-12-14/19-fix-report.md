# 19 · 高危修复实施与部署验证报告（2026-12-14）

执行方式：按用户答复（m00639），全部由 lead 亲自修复，未再使用子代理。
决策依据：`18-fix-plan.md`（D1–D6）。问题清单：`00-overview.md` §7/§8。
本报告所有「已核实」均指：本地镜像 grep/read 复核 + 远端 `/www/wwwroot/yun.johngko.com` 实际状态复核。

## 0. 结论速览

| 项 | 状态 |
|---|---|
| 高危 12 项 | 修复 7 项（H6–H11 + H5 吞错日志）；driver 类 5 项按 D1 暂缓（文件头留清单注释） |
| 认证升级（D4） | 完成：refresh_tokens 表 + jti 轮换/重用检测 + POST /api/auth/logout（按设备） |
| E2E v2（D3） | 完成：**实现为 CTR+HMAC 而非计划所写 GCM**（crypto-js 无 GCM 模式，等价 AEAD），v1 CBC 只读兼容 |
| 前端实锤 bug | 8 项全修 + 2 项顺带（tabs.spec 同步、vitest 超时放宽） |
| 死代码（D5） | 全删（3 个 .vue + 4 处残留），远端已核实 |
| AGENTS.md（D6） | 6 处更新（含把 E2E 条目纠正为实际的 CTR+HMAC 格式） |
| 部署验证 | build.sh 成功、重启成功（mysql）、本地回环 API 全通、vitest **166/166 全绿** |
| ⚠️ 公网可达性 | 服务器本机无 80/443 监听（入口在上游代理），本机无法验证公网 URL——**请用户在浏览器确认 yun.johngko.com 正常** |

## 1. 高危项处置对照（00-overview §7「高」1–12）

| # | 问题 | 处置 | 证据（当前磁盘） |
|---|---|---|---|
| 1 | pan123 curPathOf 空壳 | D1 暂缓 | `server/internal/driver/pan123.go:23` 已知问题清单注释 |
| 2 | pan123 CreateFile 静默截断 | D1 暂缓 | 同上 |
| 3 | aliyun 分片循环重传整文件 | D1 暂缓 | `server/internal/driver/aliyun.go:23` 同上 |
| 4 | 三家 driver token() 无并发锁 | D1 暂缓 | 同上（baidu.go:20 也有） |
| 5 | persistPolicyOpt 静默吞错 | **已修**（加日志） | 各 driver persistPolicyOpt 调用处 |
| 6 | contentsearch budget 不递减 | **已修** | `server/internal/handler/contentsearch.go:178` budget-- |
| 7 | system.go Rx/Tx 互换 | **已修** | `server/internal/handler/system.go:180-193`（Rx=BytesRecv、Tx=BytesSent） |
| 8 | update.go 砖化路径 | **已修** | `server/internal/handler/update.go:376-393`：.bak 保留至新二进制验证通过、失败回滚、req 错误检查 |
| 9 | webhook SSRF 缺口 | **已修** | `server/internal/handler/webhook.go:267-272`：投递 client 改用 `ssrfHTTP.Transport`（拨号层 DNS 复检）+ redirectCheck |
| 10 | TaskPool.Zips 未初始化 | **已修** | `server/internal/handler/tasks.go:40-45`：Zips 赋值 + 注释 |
| 11 | office.go Callback 静默 | **已修** | `server/internal/handler/office.go:802/812/821/827` 回调日志 |
| 12 | baidu errno 不检查 | D1 暂缓 | `server/internal/driver/baidu.go:20` 清单注释 |

附带项（18-fix-plan「附带」行）：
- **auth.go issueTokens 吞错**：已修——签名改为 `(string, string, error)`（auth.go:26），全部 5 个调用点处理（auth.go:175/243/300/353、totp.go:187）。
- **Refresh 消费原子性**：`used_at` 条件更新（`WHERE id=? AND used_at IS NULL` + RowsAffected 检查，auth.go:236-241），签发失败回滚消费标记防误判「重用」（auth.go:243-251）。
- **SSRF 清单补 240.0.0.0/4 与 IPv6 过渡段：未做**。理由：`ssrf.go:50-52` 已用 Go 标准库覆盖 RFC1918/环回/链路本地/组播/fc00::7；生产机 eth0 无 IPv6 地址，过渡段（6to4/Teredo/NAT64）在此环境无载体；240/4 为不可达保留段。记为已知小缺口，如未来启用 IPv6 需重审。

## 2. D4 认证升级（实现优于原计划，语义记录如下）

计划原写「users 表加 refresh_jti 列 + 登出 TokenVer+1」，**实际落地为独立 `refresh_tokens` 表**（更标准、按设备管理）：
- 表结构（远端 MySQL 已核实）：`id / user_id / jti(UNI) / expires_at / used_at / created_at`，AutoMigrate 自动建表，当前 0 行（重启后尚未签发）。
- **登出语义**（auth.go:255-265 注释为准）：`POST /api/auth/logout`（需鉴权）只吊销**本设备**的 refresh token；body 不带 refreshToken 时注销该用户**全部** refresh token（全端登出）；access JWT 无状态、随短 TTL 自然过期；需要全量失效（含访问令牌）走改密/管理员操作的 TokenVer+1。
- **jti 轮换 + 重用检测**：每次 refresh 换发新 jti；旧 jti 再使用（used_at 已置位）→ 拒绝并 TokenVer+1（视同泄露，全端踢下线）。
- 前端：`web/src/stores/session.ts:115-122` logout 先打后端（带 refreshToken），失败仍本地清理，不阻塞登出。
- 兼容过渡：旧客户端持旧 refresh token 首次 refresh 即自然换发新 jti，无需强制迁移。

## 3. D3 E2E 分享 v2（实现与计划的偏差及理由）

- **偏差**：计划写 GCM，实际实现 **AES-256-CTR + HMAC-SHA256（encrypt-then-MAC）**。理由（crypto.ts 头注:6-11）：crypto-js 核心库无 GCM 模式；CTR+HMAC 为等价 AEAD（篡改即报错），且保持同步调用、不依赖安全上下文（http 部署下 crypto.subtle 不可用也能工作）。
- 派生：PBKDF2-SHA256 10 万轮 → 512bit 拆双密钥（前 256 加密 / 后 256 认证，避免密钥复用）。
- 格式：`v2:<b64(iv)>:<b64(ct)>:<b64(mac)>`；MAC 输入 = `'v2'` + iv + ct（绑定版本，防格式降级改写）；MAC 比较为常数时间（timingSafeEqual，crypto.ts:78-83）。
- v1 兼容：无前缀旧密文按 CBC+PKCS7 只读解密（encDecryptV1，crypto.ts:127-138），历史分享链接在有效期内仍可打开；加密端只产 v2。
- `shareEncrypt.ts` / `SharePage.vue` **无需改动**：导出签名（genEncSalt/encEncryptBytes/encDecryptBytes/encDecryptText/encDecryptBlob）保持兼容，已 grep 核对。
- 测试：`web/src/utils/crypto.spec.ts` 12 用例（格式/随机 IV/完整性篡改/错误密码/盐隔离/v1 兼容/空数据/70KB 大文件/UTF-8）**全过**；`vitest.config.ts` testTimeout 放宽至 60s（crypto-js 纯 JS PBKDF2 在生产服务器 Node 上单用例 5-11s，原默认 5s 必超时——这是首跑 4 个「失败」的真因，非逻辑错误）。

## 4. 前端实锤 bug（00-overview #21-25、28 相关，用户第⑧项）

| 问题 | 修复 |
|---|---|
| #21 SharedBrowser canBack 恒禁用（history 非 ref） | `web/src/apps/SharedBrowser.vue` history 改 ref，canBack 恢复响应式 |
| #22 CalendarCard 公历 1 日恒显「初一」 | `web/src/apps/widgets/CalendarCard.vue:22` 改用 `lunarShort.endsWith('初一')` 判断真实农历日 |
| #23 WidgetsPanel taskState 漏 'skipped' | 补 `skipped: '已跳过'` |
| #24 globalSearchTick 死信号（三主题 watch 无写入方） | **删除**：hotkeys.ts 去 ref（留历史注：Ctrl/⌘+K 由命令面板 paletteTick 承接）、useShellHotkeys/WinTaskBar/DeepinDock/MacMenuBar 四处 watch 与 import 清理（各文件 watch 已无其他用途方移除） |
| #25 DeepinLauncher catIds 'music' | 改 'musicplayer'（对齐 stores/apps.ts:43 实际 id） |
| #28 UserDialog 密码明文 | `web/src/apps/admin/.../UserDialog.vue:7` 加 `type="password"` |
| #28 UsersTab/SharesTab/UserSharesTab 静默截断 | `web/src/apps/admin/state.ts` 加 `fetchPaged`（最多 20 页×100，超限写 `listTruncNote`）+ 三个 Tab 截断警示条 |
| Explorer.vue 测试标记 | `ZTESTMARKERQWX 9f3a` 删除 |

顺带两项：
- `web/src/apps/explorer/tabs.spec.ts:8` 期望对象补 `contentMode: false`——tabs.ts 的 newTab 早已含该字段（zcode 引入 contentMode 未同步 spec），属**既有失败**，非本轮改动造成。
- `web/vitest.config.ts` testTimeout 60s（见 §3）。

## 5. 死代码清理（D5）与「apply_patch 回退」事故

已删除（本地镜像 + 远端均核实）：
- `web/src/apps/ImageViewer.vue`、`PdfReader.vue`、`ImageEditor.vue`（全库无 import；图片走 picasa、PDF 走 pdfjs、修图走 tui_image webapps）——远端 `rm` 后 ls 确认不存在。
- `web/src/webapp/bridge.ts` wallpaper 死契约块 + useSession import（iframe 侧 _bridge/cloudpan.js 不转发 wallpaper，birdpaper 遗留；compat 层对缺失 API 报错不破坏）。
- `web/src/assets/wallpapers.ts:1-10`（WallpaperDef+WALLPAPERS 无引用；themes/*/wallpapers.ts 用的是 themes/types.ts 自己的定义，wallpaperClass/applyWallpaperEffect/wallpaperProxyUrl 17 处消费，保留）。
- `server/internal/handler/filelock.go` rejectIfEditLockedUID + editLockHolders（无调用者；time/editLockEntry/pruneEditLocksLocked 仍被使用，未动）。
- `server/internal/handler/usershare.go` rootPrefix 死变量 + `_ = rootPrefix`。
- `web/src/themes/registry.ts:72` 注释更新为「已删除」。

**事故记录（重要教训）**：首轮用 `apply_patch` 做的修改（含 3 个文件删除）在首次 push 前被远端工作区插件**整体回退**（镜像内复活）；同批次中经 `edit` 工具二次触碰的文件（如 bridge.ts）幸存。处置：全部改用 `edit`/`pwsh Remove-Item` 重做并逐文件 grep 复核；远端残留的 3 个 .vue 用 `remote_ssh_exec rm` 清除。**规则：此远程工作区内删除/批量改动避免 apply_patch；每次 push 后必须 grep 核实本地与远端双侧。**

## 6. AGENTS.md 更新（D6，6 处）

1. §1 model 行：19 张表 → **28 张表**（实核 model.go AutoMigrate 共 28，含本轮新增 refresh_tokens；00-overview 写作时的 27 为加表前口径）。
2. §2 build.sh 路径：/www/wwwhdd/cloudpan → **/www/wwwroot/yun.johngko.com**（与镜像脚本一致，用户确认的生产路径）。
3. §2 go build 块路径同步。
4. §3 TokenVer 行 → 「改密/重置 → TokenVer+1 全端失效；logout 只吊销本设备 refresh token；refresh jti 轮换，旧 jti 重用 → 拒绝 + TokenVer+1」。
5. §3 解压上限 → 澄清「**解压路径无深度校验**，≤12 只在打包侧与 WalkEntries」（纠正历史文档错误，fscore 重读结论）。
6. §4 E2E 行 → 按实际实现改写：CTR+HMAC、`v2:<b64(iv)>:<b64(ct)>:<b64(mac)>`、双密钥派生、v1 CBC 只读兼容、crypto.spec 必过、testTimeout 60s。

## 7. 部署与验证记录（远端 /www/wwwroot/yun.johngko.com）

- `./build.sh`：npm 构建 46.0s ✓（chunk>1500kB 警告为既有状况）→ dist 嵌入 ✓ → `BUILD OK: server/cloudpan` ✓。
- `./start.sh restart`：PID 1729298，本地 `http://127.0.0.1:18322/` HTTP 200 ✓；日志首行「数据库类型: mysql」✓。
- API 抽查（回环）：`GET /api/site/public` → `{"code":0,...}` ✓；`POST /api/auth/logout`（无 token）→ `{"code":401,"msg":"未登录"}` ✓（路由已注册且鉴权生效；若路由缺失应 404）。
- MySQL：`refresh_tokens` 表已建（schema 见 §2）✓。
- vitest 全量：**16 文件 / 166 用例全过** ✓（修复前：crypto.spec 4 个超时 + tabs.spec 1 个既有失败）。
- gofmt -l 列出 30+ 文件（含大量本轮未触碰文件）→ 判定为**仓库既有基线**（未经 gofmt / 行尾差异），未全量格式化以免制造巨量无关 diff；go build 不依赖 gofmt。
- ⚠️ **公网 URL 未能本机验证**：`ss -ltn` 显示本机仅监听 18322（无 80/443），docker 仅 onlyoffice 容器；`curl https://yun.johngko.com` 与 `--resolve` 到 127.0.0.1:443 均 000 → 公网入口是**上游代理/其他机器**，从本服务器无法验证。应用层（18322）全部正常。**请用户在浏览器打开 https://yun.johngko.com 确认。**
- 日志中可见外部探测流量（对 `/?explorer/index/fileDownload&path=...` 的畸形请求，已 416 拒绝）——既有噪声，与本轮改动无关。

## 8. 遗留与下一步

1. **driver 5 项（H1–H4、H12）+ pan123/baidu 缓存字段大小写**：按 D1 暂缓，待实际挂载云盘时一并修复（文件头清单注释已留）。
2. **中低危项**（18-fix-plan「明确不做」）：配额四份手抄合并（#15）、usershare UploadInit 检查（#16）、ReadText 短读（#17）、SaveToDrive AppGate（#18）、bt.go 配额（#19）、collect chunk 限速（#29）、push 换钥日志（#30）、admin PolicyToggle/PolicyDelete 校验（#28 余下）等——记录在案，单独排期。
3. **疑点 Q15**（s3fs.go:109 gofakes3 ErrNoSuchBucket 等值比较）：仍未核实，需拉 gofakes3 v1.2.0 源码。
4. **git 历史**：镜像仍无 .git，zcode 改动痕迹只能靠注释推断（Q2 未决）。
5. **GUI 回归**：AGENTS.md §7 要求 GUI 改动 browser-use 实测截图；本轮前端改动（共享盘后退、日历、小组件、launcher、admin 列表）建议部署确认后人工点验一轮，证据存 `docs/test-evidence/`。