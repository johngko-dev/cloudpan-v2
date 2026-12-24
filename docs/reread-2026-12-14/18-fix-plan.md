# 修复方案与决策记录（2026-12-14）

用户答复（m00639）：①生产环境=/www/wwwroot/yun.johngko.com；②pan123/aliyun/baidu 云盘未挂载、属预留，后期再完善开发；③TaskPool.Zips 由我决策；④高危项由我出方案并修复；⑤E2E CBC 无 MAC 由我决策；⑥refresh 轮换/登出由我优化补充；⑦死代码由我决定完善或删除；⑧前端实锤小 bug 与 admin 体验项一并修复。不再使用子代理，全部由 lead 亲自执行。

## 决策

| # | 事项 | 决策 | 理由 |
|---|------|------|------|
| D1 | 云盘 driver 五个高危 bug（curPathOf 空壳/截断/分片重传/无锁/persistPolicyOpt 吞错） | **暂缓深度修复，仅修 persistPolicyOpt 静默吞错（加日志）**，其余在 driver 文件头留「已知问题清单」注释 | 用户明确未挂载、预留后期开发；现在深修无验证环境，投入浪费且无回归保障 |
| D2 | TaskPool.Zips 未初始化 | **修复**：runCompress 处 Zips 为空时回落到 TaskPool 数据目录（btDir 同级的 task_tmp/）并 MkdirAll | 零配置依赖、行为可预期；不动 main.go 签名 |
| D3 | E2E 分享 CBC 无 MAC | **升级 AES-256-GCM，格式加版本前缀 `v2:`，解密端保留 CBC 兼容回退** | GCM 同时提供完整性（防篡改），单密钥无迁移负担；旧分享链接在有效期内仍可打开，新分享自动用 v2；纯客户端改动，服务端零感知 |
| D4 | Refresh 无轮换/重用检测、无服务端登出 | **补两件事**：① POST /api/auth/logout（TokenVer+1，全端旧 JWT 失效）② users 表加 refresh_jti 列，refresh 时校验 jti 并轮换；旧 jti 重用→拒绝并 TokenVer+1（视同泄露） | 标准实践；AutoMigrate 自动加列，无破坏性 |
| D5 | 死代码 ImageViewer/PdfReader/ImageEditor | **删除**（连同 registry 中残留注释清理） | 全库无 import、未注册、功能已由 webapps（picasa/pdfjs/tui_image）承接；删除即清理 |
| D6 | AGENTS.md 过时 | **更新**：生产路径、27 表、解压深度描述、登出语义 | 文档与代码矛盾会误导后续开发 |

## 修复清单（本次执行）

### 后端高危（对应 00-overview §7 高）
- H6 contentsearch budget 不递减 → 递减修复
- H7 system.go Rx/Tx 互换 → 对调修复
- H8 update.go 砖化路径 → .bak 保留至新二进制验证通过 + req 错误检查
- H9 webhook.go SSRF 缺口 → 投递改用 ssrfHTTP.Transport + 修 :127 门控
- H10 TaskPool.Zips → 见 D2
- H11 office.go Callback 静默 → 加日志
- H12（driver 类）→ 见 D1
- 附带：auth.go Register 吞 issueTokens 错误、totp 恢复码双重写库、SSRF 清单补 240.0.0.0/4 与 IPv6 过渡段、web.go fs.Sub 失败加日志、appperm 注释修正、upload.go:485 陈旧注释、dlink 注释矛盾

### 认证升级（D4）
- POST /api/auth/logout（鉴权，TokenVer+1）
- refresh_jti 轮换 + 重用检测
- 前端 logout 改打后端（失败仍本地清理，不阻塞登出）

### E2E v2（D3）
- utils/crypto.ts：GCM 加密 v2 格式 + 旧 CBC 解密回退
- shareEncrypt.ts / SharePage.vue 适配
- crypto.spec.ts 补 v2 用例

### 前端实锤 bug（用户第⑧项）
- SharedBrowser canBack 恒禁用（history 非响应式）
- CalendarCard 公历 1 日恒显「初一」
- WidgetsPanel taskState 漏 'skipped'
- globalSearchTick 死信号（三主题 watch 无写入方）→ 接线或删除，读码后定
- DeepinLauncher catIds 'music'→'musicplayer'
- admin UserDialog 密码明文 → type=password
- admin UsersTab/SharesTab 静默截断 → 截断警示条（后端 cap 100，无分页参数则不动接口）
- Explorer.vue ZTESTMARKERQWX 测试标记清理

### 验证与部署
- 本地无 go/node → 改动 push 到远端后：远端 go build + gofmt 校验、vitest（如可用）、build.sh 全量构建、start.sh restart、curl 200 验证、日志确认「数据库类型: mysql」
- 回归风险最高处：E2E 旧分享兼容（保留 CBC 回退即无风险）、refresh 轮换（旧客户端持有旧 refresh token 会被轮换机制自然过渡：首次 refresh 即换发新 jti）

## 明确不做（本轮）
- driver 深度修复（D1 暂缓）
- 配额四份手抄合并（中危 #15，重构面大，单独排期）
- ReadText 短读/entryBytes 部分和/SaveToDrive AppGate/bt.go 配额（中低危，记录在案）
- baidu List 分页、pan123 缓存字段大小写（随 D1 一起后期完善）