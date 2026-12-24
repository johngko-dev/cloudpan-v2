# 未处理项修复报告（2026-12-14）

承接 `20-medium-fix.md` 末尾「未处理项」清单，用户明确要求处理（m01626）。本轮共修改 4 个后端文件 + 1 个前端文件，另有 3 项经核实**不改**（理由见下）。全部改动已部署并通过验证链。

## 一、已修复

### 1. admin.go UserUpdate 自我降权防护（:130-137）
管理员此前可把**自己**的 Role 改成 user 或 Disabled=true——若他是唯一管理员，管理台将无人可进、无人能改回（UserDelete 已有「不能删除自己」，UserUpdate 缺失同语义）。
修法：加载目标用户后，`u.ID == middleware.CurrentUser(c).ID` 且（role 改为非 admin 或 disabled=true）→ 400「不能修改自己的角色或禁用状态（请由其他管理员操作）」。昵称/用户组/配额/应用权限不构成锁死风险，仍允许自改。

### 2. admin.go Dashboard 补齐「最近 7 天新增用户」（:34-39）
原注释声明了该统计但无实现、响应无此字段（前端也无展示位）。
修法：`WHERE created_at >= now-7d` 计数，响应加 `weekUsers`；前端 DashTab.vue 统计卡新增第 5 张「本周新增」（`dash` 为 `ref<any>`，无类型问题）。

### 3. tags.go 同名查重跨库一致 + TagUpdate 补查重
- 原 TagCreate 用 SQL `name = ?` 查重，行为依赖 DB collation：MySQL 默认排序规则不区分大小写、SQLite（BINARY）区分——同一份代码两库判定不一致。
- TagUpdate 改名完全无查重，可撞出同名标签。
修法：新增 `tagDuplicate(userID, name, excludeID)`——取该用户全部标签（≤ maxTagsPerUser）内存 `strings.EqualFold` 比较，跨库行为一致；TagCreate 改调它（excludeID=0），TagUpdate 在加载后、Updates 前调用（excludeID=t.ID，排除自身）。

### 4. wallpaper.go :90-93 陈旧注释修正
原注释称「校验后由默认 Dialer 再次解析 DNS，理论上存在 rebinding 窗口……故不做 IP 钉死」——与同文件 :51-53（client 复用 `ssrfHTTP.Transport`）矛盾。核实 ssrf.go:157-174：DialContext 拨号前解析、任一解析结果落受禁范围即整体拒绝、只拨被校验 IP，重定向逐跳复检。**代码本来就有防护，注释是修复前的旧描述**，已重写为现状。

### 5. usershare.go decorate N+1 批量化（:186-256）
Mine/WithMe 每行最多 3 次查询（owner、target user、target group）。改为收集 ownerIDs/userTargets/groupTargets 各一次 `WHERE id IN ?` 建 map 后回填；目标查不到保持空串、`target_type` 空串按 user、默认名「所有人」，输出与旧版逐字段一致。

## 二、核实后不改（3 项）

| 项 | 结论 | 理由 |
|---|---|---|
| usershare.go Users/Groups 向所有登录用户枚举 | **不改** | 已有游客拦截（`model.IsGuestUser` → 403）+ 最小字段 Select（id/username/nickname/avatar、id/name）。共享选择器需要可选用户列表，属功能设计（同类 Nextcloud 分享 UI 一致），非泄露。 |
| usershare.go List rootPrefix 死代码 | **不存在** | 当前代码 grep `rootPrefix/RootPrefix/prefix` 零匹配——可能早已修复或原报告误记。 |
| speedtest.go rand 并发注释 | **不改** | :57-58 注释是**正确的修复记录**：顶层 `rand.Read`（带锁全局源）并发安全；`rand.New(rand.NewSource(...))` 无锁源并发 Read 曾致生产 panic "index out of range [-1]"。当前代码 :59 用 `rand.Read`，正确。 |

## 三、验证链（全部通过）

1. 本地 grep 复核：6 处锚点全部落地（tagDuplicate×3、weekUsers×3、自我保护×2、拨号前解析×1、批量回填×1、DashTab 卡片×1）。
2. `remote_ssh_sync` 推送 `server/internal/handler`、`web/src/apps/admin`。
3. 远端 `go build ./...` EXIT 0；`go vet ./internal/handler/` EXIT 0；`go test ./internal/...` 全 ok（handler 0.091s、fscore/middleware cached ok）。
4. `./build.sh`：前端 ✓ built in 44.46s → 嵌入 dist → BUILD OK。
5. `./start.sh restart`：PID 1760658，本地 HTTP 200。
6. `curl 127.0.0.1:18322/api/site/public` → `{"code":0,...}`；公网 `https://yun.johngko.com/api/site/public` → HTTP 200 `{code:0}`（web_fetch 复核）。
7. 日志无 panic/fatal；`数据库类型: mysql` 确认。

## 四、改动文件清单

- `server/internal/handler/admin.go`（UserUpdate 防护 + Dashboard weekUsers）
- `server/internal/handler/tags.go`（tagDuplicate helper + TagCreate/TagUpdate 接入）
- `server/internal/handler/usershare.go`（decorate 批量化）
- `server/internal/handler/wallpaper.go`（注释修正，代码未动）
- `web/src/apps/admin/DashTab.vue`（第 5 张统计卡）