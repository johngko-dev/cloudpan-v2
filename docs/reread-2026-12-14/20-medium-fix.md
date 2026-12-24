# 中低危项修复报告（2026-12-14）

按用户指示解决：配额手抄合并、collect 限速、push 换钥日志、admin Policy 校验、ReadText 短读等 + Q15（gofakes3 ErrNoSuchBucket 等值比较）。全部改动已推送远端、构建、重启、验证通过。

## 修复清单（12 处，均已落地）

### 1. 配额判定手抄合并（#15）
- `fs.go:603-624` 新增共享底座 `quotaOwnerState(ownerID uint, x ctx3) (u *model.User, limit int64, limited, ok bool)`：重读属主最新用量 + 解析配额组（属主即操作者用 `x.group`，否则用属主自己的组；组加载失败按 nil）。
- 四处同判定式收敛为复用该底座：
  - `fs.go:688` `commitQuotaCore`（原子提交，最终兜底，语义不变）
  - `upload.go:102` `quotaWouldExceed`（complete 前 dry-run）
  - `usershare.go:644` `ownerQuotaPrecheck`（共享盘写入预检）
  - `fs.go:592` `quotaExceeded` + `checkQuota` 保留（操作者本人路径，判定式本就唯一）
- **行为差异（已注释说明）**：`ownerQuotaPrecheck` 旧实现「属主组记录加载失败 → 直接放行」，现改为按个人配额继续判（更严更正确）。

### 2. ReadText 短读（#17）
- `fs.go:1192-1199`：单次 `rc.Read(buf)`（忽略错误、网络驱动短读静默截断）→ `io.ReadFull(rc, buf)`；仅 `io.EOF`/`io.ErrUnexpectedEOF` 容忍，其余 500「读取文件失败」。

### 3. entryBytes fail-closed（#17）
- `fs.go:546-571`：顶层 `d.List(vp)` 失败由「返回已累计部分和」改为 `return 0, err`——调用方（Copy:725、跨盘复制:926/1002、转存 share.go:464）都会转 404/失败，配额预检不再被部分和低估。子项 Stat/Join 失败仍跳过（单个坏子项不阻塞整体，best-effort 语义保留，已注释）。

### 4. SaveToDrive 补 AppGate（#18）
- `router.go:206`：`ug.POST("/s/:token/save", sh.SaveToDrive)` → 挂 `middleware.AppGate("share")`，与同组全部路由一致（安全红线：写接口必须挂门）。

### 5. collect 限速 + 配额 TOCTOU（#29）
- `router.go:44-51`：chunk 数据面新增宽松 IP 限流 `chunkLimiter := NewIPRateLimiter(3000, 60)`（≈12GB/分钟 @4MB 分片，只挡异常刷量；字节总量另有 init 配额预检 + 单文件 2GB + 每分享活跃会话上限兜底）。
- `collect.go:71-81`：CollectInit 预检计入属主名下进行中会话（uploading/merging）的声明大小 `inflight+in.Size`——堵住「多开会话只传不合并写爆 upload_tmp」的 TOCTOU 绕过。

### 6. push 换钥日志（#30）
- `push.go:64-86` `loadOrCreateVapid`：已存密钥校验失败/解析失败 → `log.Printf` 留痕（明示"既有推送订阅将失效，需重新订阅"）；`Save` 落库失败 → 日志留痕。只记事件，不打印任何密钥材料（安全红线）。

### 7. admin Policy 校验（#28）
- `admin.go:423-427` PolicyToggle：`status` 仅接受 `active|disabled`——`error` 是探测写入的系统状态，手动置值会污染探测判活语义。
- `admin.go:448-455` PolicyDelete：删除前增查 `UserShare.policy_id` 引用（此前只查 `Share`，会留悬空引用）。

### 8. bt.go 配额记账与任务提示（#19 关联）
- `bt.go:145-161` `importOne`：`imported += size` 移到 `CreateFile` 成功之后——旧实现先加后写，写入失败的文件虚增属主 `used_bytes`。
- `bt.go:97-99`：元数据到手（GotInfo）即 `setTaskMsg(t.ID, "")` 清除等待期临时提示——`Task.error` 列语义是失败原因，留着会让进行中任务在管理台被当错误红字展示。
- `web/src/apps/admin/TasksTab.vue:14`：错误列仅 `t.status === 'error'` 时显示（与后端清理双保险）。

### 9. Q15 实锤与修复（s3fs BucketExists）
- **证据链**（远端模块缓存 gofakes3 v1.2.0 `error.go`）：`ErrorCode` 是 `string` 定义类型且实现了 `Error()`（:209-212），所以 `err == gofakes3.ErrNoSuchBucket` **能编译**；但 `policyFor` 返回的是 `BucketNotFound()` = `ResourceError(...)` = `*resourceErrorResponse` 指针（:335-342），动态类型 ≠ `ErrorCode`，`==` **恒为 false** → "桶不存在"以内部错误冒泡而非干净的"不存在"。
- 官方判定函数 `HasErrorCode(err, code)`（:311，经 `interface{ ErrorCode() ErrorCode }` 断言按错误码比较）可正确命中。
- `s3fs.go:107-120` 修复：`err == gofakes3.ErrNoSuchBucket` → `gofakes3.HasErrorCode(err, gofakes3.ErrNoSuchBucket)`，附证据注释。

## 验证（全部通过）
- 本地锚点 grep 复核：12 处全部落地、无残留旧代码。
- 远端 `go build`：EXIT 0；`go vet ./internal/handler/`：EXIT 0。
- 远端 `go test ./internal/...`：fscore ok 0.318s / handler ok 0.095s / middleware ok 0.011s。
- `./build.sh`：前端 45.31s 构建 + 嵌入 + 后端 BUILD OK。
- `./start.sh restart`：运行中（PID 1751288），HTTP 200，数据库 mysql。
- 公网 `https://yun.johngko.com/api/site/public` → `{code:0,...}`（本机 web_fetch HTTP 200 确认）。
- 日志无 panic/fatal，首行「数据库类型: mysql」。

## 未处理（不在本次指示范围，留档）
- admin `UserUpdate` 可自我降权（自我降权属自损而非提权，风险低）；`Dashboard` "最近 7 天新增用户"注释无实现；tags 同名查重依赖 DB collation；`speedtest` 历史并发修复注释；`wallpaper.go:90` 陈旧注释；`usershare.go` List rootPrefix 死代码 / decorate N+1。
- 驱动组（D1）仍按既定决议延后。