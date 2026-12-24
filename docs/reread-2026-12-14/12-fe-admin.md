# 12 - 前端：管理控制台（AdminConsole/admin/*）与用户级应用（SettingsApp/AppCenter/TaskCenter）重读报告

重读日期：2026-12-14 · 执行：fe-admin 子代理 · 依据：本地镜像磁盘文件（无 .git，Test-Path=False，改动痕迹只能靠代码注释推断）

## 0. 总览

| 文件 | 行数 | 职责一句话 |
|---|---|---|
| web/src/apps/AdminConsole.vue | 75 | 管理台外壳：侧栏 11 页签导航 + 内容区按 tab 渲染 + 5 个常驻对话框 |
| web/src/apps/admin/state.ts | 516 | 管理台模块级单例：全部 ref/加载器/轮询/变更操作（无 props/emits） |
| web/src/apps/admin/format.ts | 125 | 纯展示逻辑：容量/速率/时长格式化 + 类型/状态/权限中文映射 + 配额/更新模式推导 |
| web/src/apps/admin/format.spec.ts | 122 | format.ts 的 vitest 单测（5 组 describe） |
| web/src/apps/admin/DashTab.vue | 95 | 仪表盘：4 统计卡 + 系统资源（3s 轮询）+ 存储概览 |
| web/src/apps/admin/UsersTab.vue | 36 | 用户管理表：配额/权限/启停/重置密码/删除 |
| web/src/apps/admin/GroupsTab.vue | 31 | 用户组卡片：配额/开关/应用权限摘要/版本保留 |
| web/src/apps/admin/PoliciesTab.vue | 40 | 存储策略表：盘符/类型/状态/用量 + 编辑/测通/启停/卸载 |
| web/src/apps/admin/SharesTab.vue | 24 | 外链分享审计表 |
| web/src/apps/admin/UserSharesTab.vue | 35 | 站内共享审计表（目录直接授权，无链接） |
| web/src/apps/admin/TasksTab.vue | 25 | 后台任务队列监控表 |
| web/src/apps/admin/SettingsTab.vue | 167 | 站点设置：基础/注册/登录/ONLYOFFICE/多DS/WebDAV/2FA强制/S3/通知外发/转码 |
| web/src/apps/admin/UpdateTab.vue | 92 | 系统更新：当前版本/来源配置（github|direct）/检查与更新/更新记录 |
| web/src/apps/admin/LogsTab.vue | 33 | 审计日志（分页+关键词+导出 CSV） |
| web/src/apps/admin/NotifyTab.vue | 41 | 通知记录（含软清除审计） |
| web/src/apps/admin/UserDialog.vue | 30 | 新建用户对话框 |
| web/src/apps/admin/QuotaDialog.vue | 33 | 用户配额三选一（随组/不限量/自定义） |
| web/src/apps/admin/PermsDialog.vue | 34 | 用户个人应用权限三态网格（继承/允许/禁止） |
| web/src/apps/admin/GroupDialog.vue | 51 | 新建/编辑用户组（含组级三态权限网格） |
| web/src/apps/admin/PolicyDialog.vue | 100 | 挂载/编辑存储（本地目录/pan123/aliyun/baidu/tianyi + 扫码授权） |
| web/src/apps/admin/console.css | 151 | 管理台全局样式表（原 scoped 整段迁出） |
| web/src/apps/SettingsApp.vue | 981 | 用户设置应用：个性化/外观/账号/分享/上传/手机/离线下载/Webhook/操作记录 |
| web/src/apps/AppCenter.vue | 178 | 应用中心：系统功能启停（管理员）+ 可安装应用（用户） |
| web/src/apps/TaskCenter.vue | 379 | 统一任务中心：本机上传队列 + 服务端上传/离线下载/文件任务（5s 轮询） |

应用注册（web/src/themes/registry.ts APP_COMPONENTS 懒加载）：`:75 tasks: () => import('../apps/TaskCenter.vue')`、`:102 appcenter: () => import('../apps/AppCenter.vue')`、`:104 admin: () => import('../apps/AdminConsole.vue')`。web/src/stores/apps.ts 与 web/src/router/index.ts 中 grep 不到这三个组件名（注册在 registry.ts 一处完成）。

## 1. AdminConsole.vue（75 行，外壳）

- 职责：拆分后的管理台壳。侧栏 `ac-user`（昵称首字母头像 + 「管理员 · session.site.siteName」）+ `tabs` 导航（ac-nav/ac-badge）；内容区按 `tab` v-if 渲染 11 个页签组件（dash/users/groups/policies/shares/usershares/tasks/settings/update/logs/notify）。
- 5 个对话框（UserDialog/QuotaDialog/PermsDialog/GroupDialog/PolicyDialog）挂在壳上，注释 `:38`：「各自内部按开关渲染，挂在壳上避免随页签销毁导致输入态丢失」。
- 生命周期：`onMounted(() => { loadAll(); startSysPoll() })`、`onUnmounted(() => { stopSysPoll(); stopAuthPoll(); stopUpdPoll() })`（`:73-74`）。
- `import './admin/console.css'`（`:69`，注释指向 css 文件头说明迁出原因）。
- 接口：无 props/emits；从 ./admin/state 导入 tab/tabs/switchTab/loadAll/startSysPoll/stopSysPoll/stopAuthPoll/stopUpdPoll。
- 异常点：`tabs` computed 定义 `badge?: string` 且模板有 `v-if="t.badge"`（`:17`），但 11 个页签均未设置 badge —— 预留的死 UI 钩子。

## 2. admin/state.ts（516 行，模块级单例）★核心

- 设计（头注 `:1-5`）：ref 定义在模块作用域并具名导出 —— AdminConsole 是单实例应用（stores/apps.ts 未标 multi），全站一份状态，各页签/对话框直接 import 同一批 ref，无需 props/emits；生命周期仍由 AdminConsole.vue 负责。
- 依赖：vue；stores/session、stores/appstate、stores/dialog（useUiDialog/useToast）；api/modules（adminApi、appsApi + 类型 AdminUser/AdminPolicyRow/AdminShare/AdminUserShare/UserGroup/SysApp/TaskItem/AuditItem）；qrcode（`:15-17` 注释：@types/qrcode 依赖 @types/node 会污染浏览器端全局类型（setTimeout 等），故不装类型包、局部 @ts-ignore）；./format（fmt/quotaModeOf/quotaModeToMB/resolveUpdMode/QuotaMode/UpdMode）。`../../api/http` 的 get/post 均为**动态 import**（checkPolicy/startAuth/pollAuth 内）。
- 页签：`tab = ref('dash')`；`tabs` computed 11 项（id/name/icon，badge 可选未用）。
- 数据 ref（`:43-64`）：dash<any>、users<AdminUser[]>、groups<UserGroup[]>、policies<AdminPolicyRow[]>、allShares<AdminShare[]>、allUserShares<AdminUserShare[]>、userShareKw、tasks<TaskItem[]>、logs<AuditItem[]>、logPage/logTotal/logKw、notifList<any[]>（`:56` 注释：后端该端点 DTO 不含 userId，模板 `n.username || n.userId` 兜底）、notifPage/notifTotal/notifKw/notifClearedOnly、settings<Record<string,string>>、appDefs<SysApp[]>（应用权限 UI 数据源 = `appsApi.list()`，`:265`）。
- 系统监控轮询（`:66-88`）：`startSysPoll` 3s setInterval loadSys=adminApi.system()；`sysOn = appstate.isOn('system_monitor')`，关→sysMsg「系统监控已被管理员停用（应用中心可开启）」；403 或 /停用/ 正则→「系统监控已被管理员停用」。
- 更新（`:90-168`）：updStatus{current,status,progress,received,total,speed,msg}/updInfo/updHistory/updChecking；`updBusy`=computed(status∈downloading,replacing)；updMsgText（replacing→「重启中，页面几秒后自动恢复…」）；`startUpdPoll` 2s 轮询，回 idle/error 停止并 loadUpdHistory，idle 时再 checkUpdate；`startUpdate` 用**原生 confirm**（「将下载并替换当前运行的二进制（自动备份旧版本后重启）。继续？」）；`saveUpdSource`→settingsSet({update_repo||'johngko/cloudpan', update_proxy||'', update_url||'', update_version||''})。
- **★updMode「本地覆盖值」修复——已落实**：`:103-105` 注释完整记录原缺陷（后端以 update_url 是否为空判定直链/仓库；地址为空时选「直链」不改变该真值→Vue 判定绑定值未变、不回写已被交互改动的 DOM，表现为「下拉变直链、面板仍是仓库」）。实现：`updModeOverride = ref<UpdMode|null>(null)`；`updMode = computed({ get: () => resolveUpdMode(settings.value.update_url, updModeOverride.value), set: m => { updModeOverride.value = m; if (m==='github') settings.value.update_url = '' } })`（`:106-113`，切回 github 清直链地址=原语义）；保存成功后 `updModeOverride.value = null`（`:163`，注释「已落库：显示重新以数据为准」）。配套 format.ts `resolveUpdMode` + format.spec.ts 三组断言。
- 用户/配额/权限（`:170-217`）：emptyUser{username,password,nickname,role:'user',groupId:0}；quotaShow/quotaUser/quotaMode('group')/quotaCustom(1024)/groupQuotaMB(id)/openQuota(quotaModeOf 反推；quotaMB>0 回填 custom)/saveQuota(quotaModeToMB→userUpdate({quotaMB}))；`permShow/permUser/permForm<Record<string,boolean>>`；openPerms 拷贝 `{...(u.appPerms||{})}`；`:192` 注释「三态：键缺失=继承用户组 / true=允许 / false=禁止」；setPerm(inherit→delete 键)；setGroupPerm 同构作用于 editGroup.appPerms；savePerms→`adminApi.userUpdate(u.id,{appPerms:permForm.value})`→loadAll；savingPerms 防重。
- 组（`:219-233`）：emptyGroup{name,quotaMB:10240,allowShare:true,allowWebdav:true,allowArchive:true,allowOffline:false,shareAllowDownload:true,readOnly:false,downloadSpeedKB:0,recycleRetentionDays:0,keepVersions:10,versionRetentionDays:0,appPerms:{},remark:''}；saveGroup 防重（注释「远端 DB 慢响应时连点会打出多个重复写请求」）；groupSave({...editGroup, allowedPolicyIds: editGroup.allowedPolicyIds||''})；openEditGroup **深拷贝**（`:320` 注释「否则 appPerms 三态开关会直接改到列表数据上」）；delGroup 原生 confirm。
- 存储策略（`:235-243,328-375`）：emptyPolicy{type:'local',name,letter,rootPath,quotaGB:0}/pOpts<Record<string,string>>/authMsg；editPolicyRow（quotaBytes/(1<<30)→quotaGB；pOpts={...p.options}；stopQr）；checkPolicy→GET `/cloud/status?policyId=`→uiDlg.alert（有 used/total 显示「已用 X / 总量 Y」，否则 msg；注释：本地策略无配额信息避免「已用 -」）；togglePolicy（active↔disabled）；delPolicy confirm「不会删除磁盘上的文件」；savePolicy(silent) 合并 options，有 id→update 否则 create 回填 id；createPolicy 包装。
- 扫码绑定（`:377-430`）：startAuth(codeMode=false)→先 savePolicy(true) 静默落库→GET `/cloud/auth-url?policyId=[&mode=code]`→mode==='qr'&&!codeMode：`QRCode.toDataURL(url,{width:180,margin:1,errorCorrectionLevel:'M'})` + pollAuth（2.5s 轮询 GET /cloud/status 直到 ok，再拉 /admin/policies 回填 pOpts 的 token + toast「云盘绑定成功」）；否则（codeMode 回退）window.open + **原生 prompt** 粘贴授权码→POST `/cloud/exchange`{policyId,type,code}。stopQr/stopAuthPoll/closePolicy。
- switchTab（`:243-253`）：tasks→loadTasks；notify→loadNotif；settings→loadDsList；update→loadUpdStatus+loadUpdHistory 且 downloading/replacing 时恢复轮询，否则 stopUpdPoll；dash→startSysPoll 否则 stopSysPoll。
- **loadAll 单飞合并**（`:255-276`，注释「保存/操作后多处都会触发 loadAll（9 路并发 GET），远端 DB 慢时连点保存会打出多倍重复请求、界面数据反复回跳——同一时刻只允许一轮」）：loadAllInflight promise 去重；内部**串行 await**：dashboard→users(1,100).items→groups→appsApi.list()→policies→settings（video_transcode 缺省补 'off'）→shares(1,100).items→userShares(1,200).items→tasks→loadLogs。⚠注释说「9 路并发」而实现是串行——注释与代码不符（疑点）。
- 用户/组/策略/分享变更操作完成后统一 loadAll；resetPwd 用 uiDlg.prompt；delUser/adminDelShare/adminDelUserShare 用 uiDlg.confirm(danger)；delGroup/delPolicy/startUpdate/startAuth 用原生 confirm/prompt——两种确认风格并存。
- exportLogs=window.open(adminApi.logsExport(kw))（URL 带 ?t=token，符合 AGENTS.md 资源 URL 约定）。
- groupName(id?)（`:296-298` 注释：quotaUser?.groupId 可能 undefined，找不到时返回 id 本身渲染空白——与拆分前一致）。
- 转码探测 probeTranscode→tcInfo「ffmpeg {version}｜可用编码器: …」/「未检测到 ffmpeg」/「检测失败: …」。
- saveSettings→settingsSet(settings.value)→session.loadSite()。testOffice：未填 url 先 toast「请先填写 Document Server 地址并保存」；**先 settingsSet 落库再 officeTest**（`:452,461` 注释「未保存的地址探测不到：先落库再测」）。
- 多 DS（`:489-516`）：loadDsList 映射 _healthy/_checked/_active；saveDsList 过滤空 url、url 去尾斜杠、priority Number→officeDsesSave→toast「DS 列表已保存（已立即探测一次）」→loadDsList；testDsRow 单行探测 officeTest(url)。

## 3. admin/format.ts（125 行）+ format.spec.ts（122 行）

- 头注：「管理控制台的纯展示逻辑：格式化与名称映射。与 Vue/接口无关，可脱离组件单测。注意：这些函数的输出文案是既有 UI 的一部分，改文案必须同步改测试。」
- 导出清单：`TB=Math.pow(2,40)`；`fmt(n)`（0/空→'-'；>TB→'N.NN TB'；>1GB→'N.NN GB'；else 'N.N MB'）；`fmtGB`（0→'0'，仅 GB 档 1 位）；`fmtBytes`（GB 2 位/MB 1 位/KB 1 位/B 兜底，0→'0 B'）；`fmtRate`（MB/s、KB/s、B/s）；`fmtUptime`（'X天Y时Z分'，不足一天省略天，0→'-'）；`yn`（✓/✗）；`typeName`（local 本地目录/pan123 123云盘/aliyun 阿里云盘/baidu 百度网盘/tianyi 天翼云盘（实验性·暂不可用），未知原样）；`taskTypeName`（offline 'HTTP 离线'/bt 'BT/磁力链'/compress 压缩/decompress 解压/upload 上传/transfer 转存）；`taskStatusName`（queued 排队中/processing 执行中/finished 完成/error 失败/canceled 已取消）；`notifTypeName`（task 任务/quota 配额/system 系统/offline 离线下载）；`permSummary(g)`（无显式设置→'全部默认'，否则 `${allow} 允许 / ${deny} 禁止`）；`userQuotaText`（0→'不限量'，>0→'N MB（专属）'，负→'随组'）；`QuotaMode='group'|'unlimited'|'custom'`；`quotaModeOf`（0→unlimited，>0→custom，else group）；`UpdMode='github'|'direct'`；`resolveUpdMode(updateUrl, override=null)`（override 优先；updateUrl 非空→direct 否则 github）；`quotaModeToMB`（group→-1，unlimited→0，custom→Number>0?floor:0——非法值按不限量）。
- **★AdminPolicyRow 类型修正——已落实（位置与任务简报不同）**：类型定义在 `web/src/api/modules.ts:27-33`（不在 format.ts），注释明确「管理端存储行（GET /admin/policies）：内含 options（密钥）等仅管理员可见字段，与基础 Policy 的差别是 totalBytes/quotaBytes 恒有值、并多出 statusMsg——别把它当 Policy 用」；state.ts:46 `policies = ref<AdminPolicyRow[]>([])` 引用；AdminShare/AdminUserShare/AdminNotification/AdminSystem/AdminDashboard/OfficeDs 等管理端类型也都在 modules.ts:371-412。
- spec：vitest，5 组 describe（容量格式化/名称映射/权限摘要/配额文案与模式/更新来源模式推导），含非法值（NaN/-5→0）与 override 三组断言，覆盖完整。

## 4. 页签组件（DashTab/UsersTab/GroupsTab/PoliciesTab/SharesTab/UserSharesTab/TasksTab）

均为「模板 + 从 ./state 导入 ref/动作 + 从 ./format 导入文案函数」的薄展示层，无自身状态。

- **DashTab.vue（95）**：4 统计卡（dash.users/policies/shares ?? '-'、fmtGB(dash.usedBytes)）；系统资源卡（sys-live 徽标：sys&&!sysMsg→「实时」、sysMsg→「已停用」；sys-grid 两列：CPU 进度条 Math.min(100,cpuPct)+model||'处理器'·cores 核+perCore.slice(0,16) 逐核格（title「核心 N: p%」，>16 显 ×N）、内存 fmt(memUsed)/fmt(memTotal)·memPct%、主机名/platform kernel/fmtUptime、磁盘循环（mount·label、fmt(used)/fmt(total)·pct%、进度条 pct>85 加 .warn、width Math.max(2,…)）、网络 nets（fmtRate(rxRate/txRate)，空→「暂无活动的网络接口」）；存储概览：policies 循环 name(letter)、fmt(usageBytes) 已用·typeName(type)、进度条。⚠`:86` 进度条宽度公式 `usageBytes / ((1<<30)*10) * 100` —— **分母硬编码 10GB**，超过 10GB 的盘进度条恒满，疑为占位/未接入 totalBytes（AdminPolicyRow 明明有 totalBytes）。
- **UsersTab.vue（36）**：表列 username/nickname/role tag(admin 紫)/groupName(u.groupId)/userQuotaText(u)/fmt(u.usedBytes)/disabled 状态点；操作钮：配额 openQuota、权限 openPerms、启用|禁用 toggleUser、重置密码 resetPwd、删除 delUser(danger)；「新建用户」openNewUser。⚠无分页——loadAll 一次 users(1,100)，超 100 用户不可见（LogsTab/NotifyTab 有分页，此处没有，口径不一致）。
- **GroupsTab.vue（31）**：卡片 grid minmax(300px,1fr)：lock 图标+name+isDefault tag「默认」；配额 quotaMB>0?'N MB':'不限'；「分享 / WebDAV / 压缩 / 离线」yn×4；分享可下载 yn；应用权限 permSummary（title「显式设置的应用权限（默认=继承允许；详情点『编辑』查看三态网格）」）；版本保留 keepVersions===-1?'不限':(keepVersions||10)+' 个'+(versionRetentionDays?'/N 天':'/永久')；编辑 openEditGroup、删除 delGroup(danger)；「新建用户组」openNewGroup。
- **PoliciesTab.vue（40）**：表列 盘符 letter:/name/typeName tag(非 local 紫)/rootPath||statusMsg||'-'（ellipsis+title）/状态点（active 正常、disabled 已停用、else 异常）/用量 fmt(usageBytes)+(totalBytes>0?' / fmt(totalBytes)')+'剩余 fmt(max(0,total-usage))' 或 local→'未设分区大小（按真实分区）'/云盘→'云盘配额'；操作：编辑 editPolicyRow、测通 checkPolicy、启用|停用 togglePolicy、卸载 delPolicy(danger)；「挂载存储」newPolicy；空态提示文案完整。
- **SharesTab.vue（24）**：外链分享审计表：name+(目录)/owner(ownerName)/hasPassword?有:无/views / downloads/expiresAt?toLocaleDateString():'永久'/取消 adminDelShare(danger)。无分页（loadAll shares(1,100)）。
- **UserSharesTab.vue（35）**：头注说明与外链审计的区别（站内共享=目录直接授权，对方登录即可在「共享」查看/下载，无链接与提取码）；userShareKw 搜索+loadUserShares；列：name+path（'/'→（整盘））/policy 所在盘/owner(ownerName)/targetName(targetType all→所有人、group→用户组、else→用户)/perm rw 可写:只读/views / downloads/createdAttoLocaleString/取消 adminDelUserShare(danger)。loadUserShares 用 (1,200,kw)。
- **TasksTab.vue（25）**：任务队列监控表：#id/taskTypeName tag/taskStatusName+状态点（error|canceled 灰）/进度条 t.progress%/createdAt/error（红 200px ellipsis）；空态「暂无后台任务」。数据由 switchTab('tasks')→loadTasks 触发（GET /admin/tasks → adminApi.tasks）。

## 5. SettingsTab.vue（167 行，站点设置）

- 分区与键（settings Record<string,string>，saveSettings 一次 PUT /admin/settings + session.loadSite()）：
  - 基础：site_name（登录页与开始菜单）/brand_logo（图片 URL，登录页与分享页显示）/announcement（textarea 5 行，Markdown，登录页展示）/demo_share（分享 token，登录页「体验在线文档」入口，分享不存在或过期自动隐藏）/site_theme 下拉（win12 Windows 12 概念版/macos macOS（Sonoma）/deepin Deepin（DDE）；注释：全局生效，非管理员无设置入口）。
  - 注册：register_open 开关（关→只有管理员能创建账号）/register_invite_code（开启注册时可要求，留空不需要）。
  - 登录：guest_login（`:checked="settings.guest_login !== 'false'"` —— **缺省=开**；游客=访客组只读共享账号）/standalone_apps（同 !=='false' 缺省=开；#/app/<应用ID> 直开，未登录显示极简登录；关→拦截页）。
  - ONLYOFFICE：onlyoffice_url（留空=内置预览）/public_url（留空自动推导，可 CP_PUBLIC_URL 强制）/onlyoffice_jwt（留空=免 JWT）/testOffice 连接测试（服务端探 {{url}}/healthcheck；state.ts 先落库再测）。
  - 多 Document Server：说明（列表非空优先于单 DS；健康且优先级最高；60s 自动探测）；dsList 行 name/url/jwt/priority(number)+健康色（_healthy 绿●健康、_checked 红●离线、○未检测、_active→（使用中））；testDsRow/移除 splice/＋添加 DS(priority=length+1)/saveDsList(dsSaving 禁用)/loadDsList。
  - WebDAV：webdav_enabled 开关。
  - 两步验证：totp_enforce 开关（全站强制：未绑定 TOTP 用户被挡全部写操作、仅可查看/下载；**管理员同样适用**；恢复码兜底不永久锁死）。
  - S3 兼容网关：s3_enabled 开关（端点 /s3 path-style SigV4；用户自助 AccessKey/Secret 可只读；关→网关立即整体 403）。
  - 通知外发：notify_webhook_url（POST JSON，留空关闭）/notify_webhook_token（Authorization 头，留空=不带）/notify_email_enabled/notify_email_host/notify_email_port（placeholder 465/587，支持 STARTTLS）/notify_email_user/notify_email_pass（type=password）/notify_email_from（留空=同账号）/notify_email_to（逗号分隔多个）。
  - 视频转码：video_transcode 下拉（off 关闭（原盘直出）/auto 自动（优先硬件编码）/sw 强制软件编码；auto=优先实测可用硬件编码器，无 GPU 自动回落软编）+probeTranscode「重新检测编码器」(tcProbing 禁用「检测中…」)+tcInfo 展示。
- 开关语义不一致（有意但值得记录）：guest_login/standalone_apps 用 `!== 'false'`（缺省开），totp_enforce/s3_enabled/webdav_enabled 用 `=== 'true'`（缺省关）。
- script 仅导入 state 的 15 个成员 + AppIcon，无自身逻辑。

## 6. UpdateTab.vue（92 行，系统更新）

- 当前版本：updStatus.current（构建时注入，dev=本地构建）。
- 更新来源：`updMode` 下拉直接 v-model 绑定 state 的 computed（github GitHub 仓库/direct 直链下载）；github 分支：update_repo（owner/repo，默认 johngko/cloudpan）+update_proxy（如 https://ghproxy.com 或自建镜像，拼在资产 URL 前，留空=直连）；direct 分支：update_url（二进制或 .tar.gz/.zip，包内需含 cloudpan 可执行文件）+update_version（可选，用于显示与「是否有更新」判断）；「保存来源配置」saveUpdSource（保存后 override 清空）。
- 检查与更新：checkUpdate（updChecking→「检查中…」）；updInfo.hasUpdate→「下载并更新」startUpdate（updBusy→「更新中…」）；checkedAt&&!hasUpdate&&!updBusy→绿字「已是最新版本」；最新 N（当前 M）+release.size fmtBytes；release.notes 截 400 字+…；更新进度条（updBusy：width=status==='replacing'?100:progress%；updMsgText·fmtBytes(received)[/total]·fmtRate(speed)）；status==='error'→updStatus.msg 红字。
- 更新记录：updHistory 表（createdAt/from||'?'→to/success ✅ 成功 : ❌+error）。

## 7. LogsTab.vue（33）/NotifyTab.vue（41）

- LogsTab：logKw 搜索（placeholder 搜索用户/动作/详情，Enter/查询→logPage=1+loadLogs）；exportLogs 导出 CSV（window.open 带 ?t=）；上/下一页（每页 20，`Math.ceil(logTotal/20)||1`）；表 createdAt/username/action tag/detail/ip。数据 GET /admin/logs?page&size&keyword。
- NotifyTab：notifKw（搜索用户/类型/标题/内容）+notifClearedOnly「只看已清除」+分页 20；表 createdAt/username||userId/notifTypeName tag/title/content（320px ellipsis+title）/状态三态（cleared→已清除红、read→已读、else 未读 theme-2 色）。数据 GET /admin/notifications?page&size&keyword&cleared。

## 8. 五个对话框

- **UserDialog.vue（30）**：新建用户（userShow，点遮罩关闭）：username/password/nickname/role 下拉(user|admin)/groupId 下拉(groups)；createUser（state→userCreate+loadAll）。⚠`:7` 密码输入**无 type=password**，明文显示（肩窥风险；QuotaDialog 等无此问题）。
- **QuotaDialog.vue（33）**：「设置配额 — {username}」；radio×3：group 跟随用户组（groupName+groupQuotaMB>0?'，NMB':'，不限量'）/unlimited 不限量/custom 自定义上限（number min=1 v-model.number quotaCustom，非 custom 禁用）；当前用量 fmt(usedBytes||'0')；saveQuota。
- **PermsDialog.vue（34）**：★29/31 项权限三态网格。头注「用户个人应用权限（三态：继承 / 允许 / 禁止）」；说明行「个人设置优先于用户组；『继承』表示跟随该用户所属用户组的设置」；`v-for a in appDefs`（**动态清单=GET /apps=后端 manifest.go SystemApps，当前 31 项**；任务简报说 29 项已过时，前端无硬编码数量）；perm-item class allow(true)/deny(false)；perm-seg 三钮：继承（permForm[key]===undefined）/允许（===true）/禁止（===false）→setPerm(key,'inherit'|'allow'|'deny')；savePerms（savingPerms 防重，「保存中…」）。与后端对应：User.AppPerms string JSON（model.go:41，size:512）↔ admin.go userOut 解析为 map 下发（modules.ts:384 注释「appPerms 被后端覆盖成了对象，无需再解析」）；保存 PUT /admin/users/:id {appPerms}（admin.go:117 注释「传 {} = 全部恢复跟随用户组」→:144-145 AppPermsJSON 落库）；优先级链 appperm.go:9「全局开关(SystemApp) > 用户个人覆盖(User.AppPerms) > 用户组设置(UserGroup.AppPerms) > 默认允许」，只存显式设置的键。
- **GroupDialog.vue（51）**：新建/编辑用户组（editGroup.id 判标题）：name/「配额 MB（-1 不限）」/downloadSpeedKB（0 不限速）/recycleRetentionDays（0 永久）/keepVersions（-1 不限）/versionRetentionDays（0 永久）/6 复选（allowShare 允许分享、allowWebdav 允许 WebDAV、allowArchive 允许压缩解压、allowOffline 允许离线下载、shareAllowDownload 分享可下载、readOnly 只读（仅查看/下载）title「成员仅可查看/下载自己的盘，不能新建/上传/移动/删除（管理员豁免；不影响他人授予的可写共享）」）；应用权限三态网格（label「组内所有用户生效，可被用户个人设置覆盖」，第一钮文案是**「默认」**而非「继承」——组级键缺失=允许（modules.ts:15、admin.go:228），用户级键缺失=继承，两处网格第一钮语义不同但实现同为 delete 键，文案区分正确）；remark；saveGroup（savingGroup 防重）。
- **PolicyDialog.vue（100）**：挂载/编辑存储：type 下拉 local 本地磁盘目录/pan123 123云盘（官方开放平台）/aliyun 阿里云盘（开放平台）/baidu 百度网盘（官方 API，默认只读）/tianyi（**仅编辑既有 tianyi 策略时显示且 disabled**——新建不提供，与 format.ts typeName「实验性·暂不可用」一致）；name 显示名称/letter 虚拟盘符（placeholder「C / D / X / 阿里 ...」）；local→rootPath 服务器上的物理目录+quotaGB 分区大小 GB（留空=自动取真实分区；ac-guide 说明管理员视角标称容量，如整盘 5TB 划 500GB）；pan123→pOpts.client_id/client_secret；aliyun→client_id/client_secret+refresh_token（placeholder「扫码授权后自动填入，也可手动粘贴」）+「扫码授权」startAuth()；baidu→AppKey=client_id/SecretKey=client_secret+access_token 同构+扫码授权；tianyi→pOpts.cookie（网页版 Cookie 实验性）。qr-panel（qrImg）：授权二维码 img+「手机不便？点此在电脑浏览器打开授权页」(qrUrl target=_blank rel=noopener)+取消 stopQr+「手机无法访问本站？改用『粘贴授权码』模式」startAuth(true)；authMsg（theme-2 色）；ac-guide 按类型教程（123：123pan.com/developer 注册→创建应用→测通；aliyun：open.alipan.com+「确认站点设置→公开地址为手机可访问的地址（纯内网部署填内网地址）」+扫码→token 自动填入；baidu：console.bce.baidu.com+**回调地址登记「本站公开地址 + /api/cloud/callback」**+「上传/写操作需申请接口白名单，未获批前为只读挂载」；tianyi：接口联调中，历史遗留仅保留配置）。createPolicy（有 id→「保存」否则「挂载」）。

## 9. console.css（151 行）

- 头注（b6 原文命中）：「管理控制台样式（原 AdminConsole.vue 的 <style scoped> 整段迁出）。为什么改成全局样式表：拆分后内容分散在 16 个子组件里，而 Vue 的 scoped 样式不会作用到子组件内部…」——拆分的直接产物。
- 类组：布局（ac-head/ac-cards minmax(170px,1fr)/ac-card/ac-stat(-num 26px 300/-lbl)/ac-row-title/ac-grid/ac-ico/ac-name/ac-ver(.on)/ac-desc/ac-inst-btn/ac-search/ac-tag-deny/empty-hint）；进度（ac-progress 5px/ac-progress-fill 渐变 theme-1→2/.warn 变体）；表格（ac-table th 10px 16px/td 9px 16px/hover）；标签点（ac-tag/.admin 紫 #8a6ef0/ac-dot/.off 灰/ac-status/ac-kv）；设置行（ac-set-title/-row space-between/-lbl/-sep）；开关（ac-switch 44×22+ac-slider::before 16px 白圆，checked 渐变+translateX(22px)）；说明块（ac-guide accent-weak）；权限网格（perm-grid 2 列/perm-item .allow theme-2 边+8% 底、.deny danger/perm-seg/perm-btn .on 渐变白字，deny .on 橙红渐变）；二维码（qr-panel 居中列 img 圆角 8）；系统监控（sys-card/sys-live ●2s sys-blink 闪烁、.off ○ 静止/sys-muted/sys-grid 1fr 1.1fr/sys-col/sys-block/sys-line/sys-name/sys-val tabular-nums/sys-sub/sys-cores 26px flex-end/sys-core/sys-core-fill 渐变/sys-core-more/sys-disk(-head/-name ellipsis 注释「长挂载点路径（docker overlay 等）省略号截断，容量数字固定右侧不被挤出窗口」/-num tabular-nums flex:none/sys-net/sys-rx theme-2/sys-tx）。
- 疑点：全局命名空间（ac-/sys-/perm- 前缀），无 scoped 隔离——依赖前缀约定防冲突。

## 10. SettingsApp.vue（981 行，用户设置应用）★

- 结构：左侧 220px 侧栏（tabs side-item active，点击切 tab）+ 右侧内容按 tab v-if/v-else-if。页签（依模板顺序）：person 个性化 / display 外观 / account 账号 / shares 我的分享 / upload 上传设置 / mobile 手机（B9）/ offline 离线下载 / webhook（B16）/ logs 操作记录。
- **person 个性化**（`:11-38`）：站点主题卡片循环（themes，session.osTheme===t.id 高亮+check→session.setOsTheme(t.id)；说明「站点主题（管理员设置，对全体用户生效——游客与普通用户访问都看到该主题，且无此设置入口）」）；深色模式按钮（session.setDark(!session.dark)）；壁纸（theme.wallpapers 循环 wp-thumb 130×78，选中 outline theme-2→session.setWallpaper(w.key)）。
- **display 外观**（`:41-`）：★mobile_layout 落实——布局偏好 layoutModes 卡片（viewport.override===m.id 高亮→viewport.setOverride(m.id)），注释「界面布局。窄屏（手机）会自动切换为手机布局：应用窗口铺满屏幕、触屏单击即打开文件。若自动判定不合适（平板、触屏笔记本等），可在此强制指定」+「布局偏好（所有用户可用；也是手机布局的『逃生口』）」；底部实时状态（viewport.narrow→「≤640px 窄屏」、viewport.mobile→当前生效手机/桌面布局）；深色模式 darkModes（session.setDarkMode，跟随系统实时切换 OS 深浅）。viewport 来自 utils/mobile（MobileOverride，b9 块曾全量读：setOverride fire-and-forget 写失败本次 UI 仍生效、下次加载回退服务端值；auto 失败按 auto）。
- **account 账号信息**：头像 initial/昵称/@username·组名/已用 fmt(usedBytes)/组配额（quotaMB>0?'N MB':'不限量'）；游客（session.isGuest）→临时空间说明（24h 自动清除、不适用昵称/密码管理）；普通用户：
  - 昵称 saveNickname（`:947` authApi.updateMe({nickname})+session.loadMe，错误用 **alert(e.message)**）；
  - 修改密码 doChangePwd（`:949-951` authApi.changePassword(oldPwd,newPwd)，新密码至少 6 位（模板校验），成功后清空——后端 TokenVer+1 使旧 JWT 全失效（AGENTS.md §3）；
  - WebDAV 独立密码 doDavPwd（`:952-954` authApi.setWebdavPassword(davPwd)，挂载地址 http://…/dav/username，组未启用有提示）；
  - **★2FA/TOTP 三态 UI**（script `:648-702`，节注释「A3 两步验证（TOTP + 恢复码）账号页签」）：totp{enabled,step:'idle'|'setup'}/totpSecret/totpCode/totpQr/totpRecovery<string[]>；loadTotp（totpApi.status，catch 游客/网络异常保持原状）；startTotpSetup（totpApi.setup→secret；totpQr=totpApi.qrcodeUrl()，`:663` 注释「?t= 约定，验证器扫码前不经 axios」）；enableTotp（totpApi.enable(code)→**`:673` 注释「启用时 TokenVer 自增踢旧会话，换发新令牌」setToken(r.token,r.refreshToken)**→recoveryCodes 展示→session.loadMe()）；disableTotp（需当前验证码或恢复码，`:683`）；regenRecovery（totpApi.regen(code)，「旧码全部作废」）；UI 三态：enabled→已启用块（验证码输入+重新生成恢复码+关闭）；step==='setup'→totpQr 200px+totpSecret 手动录入+确认/取消；else→「开启两步验证」+说明「管理员可在管理后台开启全站强制」（对应 SettingsTab totp_enforce）。
  - S3 网关（`:704-725+`，节注释「C1 S3 网关凭据」；模板 v-if session.site?.s3Enabled）：s3Endpoint=location.origin+'/s3'；s3Info{configured,accessKey,scope,createdAt}/s3Scope rw|ro/s3SecretShown（仅一次显示警示）；s3Create/s3Rotate（confirm「旧 Access Key/Secret 立即失效，正在使用的 S3 客户端需更新配置。继续？」）/s3Remove；Bucket 提示 disk-C/disk-D 对应本地盘符、Region 任意、V4 签名。
  - API 令牌（`:620-645`）：tokName/tokScope(rw|ro)/tokExpire(0 永久|30|90|365 天)→createToken（`:633` newToken 仅一次+警示块+copyText 复制）；removeToken（`:638-645` uiDlg.confirm danger「撤销后使用该令牌的第三方工具将立即无法访问」）；tokens 表 name/scopes/prefix/expiresAt(永久)/lastUsedAt(从未使用)/撤销。tokenApi 明文只在创建响应出现一次（modules.ts:58 注释一致）。
  - `:646` `watch(tab, v => { if (v==='account' && !session.isGuest) { loadTokens(); loadTotp(); loadS3() } }, { immediate: true })`。
- **shares 我的分享**（`:240-272`）：外链分享表（name/hasPassword?有密码:公开/views / downloads/expiresAt 或永久/复制链接 copyShare+取消 cancelShare）；copyShare（`:955-959` 注释「HTTP 环境（非安全上下文）下 navigator.clipboard 不可用，copyText 内部回退 execCommand」；链接=location.origin+location.pathname+'#/s/'+token+(hasPassword?'  提取码见分享设置':'')）；「共享给用户」表（name/owner(ownerName)/perm rw 可写:只读 tag/createdAt/cancelUserShare）。
- **★upload 上传设置**（`:275-321`，script `:900-931`，注释「上传设置（并发/分片大小/同名策略，用户级、跟随账号）」）：upConc 并发下拉（CHUNK 同源 CONCURRENCY_MAX）/★**upConflict 同名文件下拉已加**（`:288-290` `<select v-model="upConflict">` v-for CONFLICT_OPTIONS；`:293` 说明「上传时服务器已存在同名文件：跳过 = 大小一致视为已传完整、不重复传输；覆盖 = 替换旧文件（旧版自动归档到版本历史）；重命名保存 = 自动加 (1) 后缀」）/upChunk 分片下拉（CHUNK_MB_OPTIONS）；三者 @change="saveUploadSettings"；`:909-911` saveUploadSettings→`transfer.savePrefs({concurrency:upConc.value, chunkMB:upChunk.value, conflict:upConflict.value})`；upSaved→绿字「已保存」（`:320`）。**zcode WIP 要求已落实**：下拉存在，且 upload_conflict 随 savePrefs 落服务端——web/src/stores/transfer.ts:206 `await settingsApi.set('upload_conflict', next.conflict)`（用户设置 KV，PUT /settings）；:187-196 loadPrefs 用 settingsApi.get(['upload_concurrency','upload_chunk_size_mb','upload_conflict']) 校验后采纳（cf∈skip|overwrite|rename），失败保持默认，完毕 pump() 补槽位；:96 `ConflictStrategy='skip'|'overwrite'|'rename'`；:104 DEFAULT_PREFS={concurrency:3,chunkMB:8,conflict:'skip'}；:37 注释「入队时定格（缺省取 prefs.conflict），上传中途改全局设置不影响已入队任务」；:230/:470 `strategy: strategy || this.prefs.conflict`。SettingsApp `:904` upConflict=ref(transfer.prefs.conflict)、`:931` loadPrefs().then 回填三值。
- **mobile 手机**（`:323-384`，节注释「B9：浏览器推送 + 相册备份 / 系统分享收件箱」）：浏览器推送 Web Push（!pushOk→不支持说明「需要 https + Service Worker；iOS 需把网站『添加到主屏幕』后在站点设置里允许通知」；doEnablePush（pushBusy「等待系统授权…」）；pushSubs 表 host/createdAt/dropPushSub；移除说明「只停止服务端向该端点推送；本浏览器下次打开桌面还会重新上报订阅，彻底关闭请在浏览器站点设置里关闭『通知』权限」）；相册自动备份（上传到本地盘 BACKUP_DIR 目录；mbPolicyId 选盘；chooseBackupDir（目录句柄存 IndexedDB，换浏览器/设备需重选）；toggleAutoBackup 暂停|恢复；scanNow「立即扫描一次」；clearBackup；机制说明「应用打开期间每 10 分钟自动扫描一次，只上传游标里没见过的文件（按文件名+大小+修改时间去重）」；!mbSupported→需 Chrome/Edge+手动增量备份 pickManual（mbFileEl multiple accept=image/*,video/*，同一份文件只会备份一次）；PWA 系统分享收件箱说明（文件进上传队列，文本/链接存成 BACKUP_DIR 旁的「/来自分享」Markdown）。
- **offline 离线下载**（`:386-419`）：offPolicyId 选盘/offUrl（支持 HTTP 直链 / 磁力链(magnet:) / .torrent 种子）/offName 可选/offDest（根目录+stars 收藏目录）/addOffline（:disabled=!offUrl）；说明「磁力链/.torrent 由内置 BT 引擎（DHT+Tracker）下载，完成后自动导入所选磁盘；HTTP 链接为服务器代下载」；offTasks 表 taskName/taskStatus（error 红）/进度条/createdAt/cancelOffline（queued|processing 才显示）。
- **webhook**（`:421-482`，节注释「B16 文件事件 Webhook」）：说明（文件创建/改名/删除/分享等变更实时 POST 到自动化服务 n8n/HomeAssistant/自建接收端；请求带 X-CloudPan-Event 与可选 X-CloudPan-Signature: sha256=HMAC(secret)；失败自动重试 5 次退避；投递记录保留 7 天；**默认禁止内网目标**，服务端 CP_WEBHOOK_ALLOW_PRIVATE=1 放开（同局域网 HA/n8n 场景））；hooks 表（name/url/events（JSON.parse(h.events).length+' 项'，空→「全部」）/pathRegex||'—'/启用 toggleHook/测试 testHook/删除 removeHook；空态「暂无钩子，用下方表单创建一个」）；新建钩子表单（whForm.name/url（placeholder https://n8n.example.com/webhook/xxx）/secret 签名密钥可选/pathRegex 路径正则如 \.docx$（留空=不过滤）/isAdmin→「全局钩子（对所有用户生效）」复选/whEvents 事件复选列表（不勾=订阅全部事件）/createHook（whBusy 禁用））；最近投递表 whDeliveries（createdAt/#hookId/status（failed 红、pending 黄）/attempts/lastError；空态「暂无投递记录」）。
- **logs 操作记录**（`:485+`）：本人审计（auditApi.mine 分页+关键词，后端按 user_id 严格过滤——modules.ts:363 注释；管理员全量走 adminApi.logs）。
- script 风格异常：`:530` import { useTransfer, CHUNK_MB_OPTIONS, CONCURRENCY_MAX, CONFLICT_OPTIONS } from '../stores/transfer'；文件中段还有二次 import（pushApi 等，约 `:743-745`）——非惯用但合法；fmt 本地实现（`:963-967` GB 2 位/MB 1 位/else KB 1 位——⚠0 字节显示 '0.0 KB'，<1KB 一律 KB 档，与 admin/format.ts fmtBytes 不一致）；错误处理混用 alert()（saveNickname/cancelShare）与 toast（其余）。
- 依赖：stores/session（user/site/isGuest/dark/darkMode/osTheme/wallpaper/setDark/setDarkMode/setOsTheme/setWallpaper/loadMe/loadSite）、stores/dialog（toast/uiDlg）、utils/mobile（viewport）、utils（copyText）、stores/transfer、api/modules（authApi/tokenApi/totpApi/s3Api/shareApi/settingsApi/auditApi 等）、AppIcon。被依赖：themes/registry 或桌面启动器（设置应用图标）。

## 11. AppCenter.vue（178 行，应用中心）

- 模板（`:1-52`）：工具栏（标题+kw 搜索框+右侧「管理员：可启停系统功能」/「普通用户：只读」）；「系统功能」区 ac-grid 卡片：ac-ico（AppIcon 38）/ac-name+ac-ver v{version}+（enabled&&!allowed→ac-tag-deny「无权限」）/ac-desc/ac-switch（class on=enabled&&allowed；disabled=!isAdmin||(enabled&&!allowed&&!isAdmin)；@click=toggle(a)；:title=switchTitle(a)）；空态「未找到匹配的功能」；「我的应用」区 installable 卡片（ac-ver on→「已安装」:「可安装」；ac-desc=installDesc；安装|卸载按钮 primary=未装时；busyInst 禁用）。
- script（`:54-140`）：isAdmin=computed(session.user?.role==='admin')；**filtered**=`list.filter(a => (isAdmin || (a.enabled && a.allowed)) && (!kw || name.includes || desc.includes))`，注释「非管理员只看『全局启用 且 自己有权限』的功能——无权限的功能不显示（连图标都不见）；管理员看全部（启停管理面）」。
- **★应用清单来源=后端**：`appsApi.list()` = GET /apps（modules.ts:324-326；router.go:255 `ug.GET("/apps", site.AppList)`，登录用户组）；SysApp{key,name,icon,desc,version,enabled,allowed}（modules.ts:323）。
- **★启停门控 UI**：toggle(a)（`:121-139`）：!isAdmin||busy→return；`a.enabled && !a.allowed`→toast error「你的账号无权使用此功能」（注释「无权限的功能不允许通过全局开关『启用』（权限仍由组/用户控制）」）；busy=a.key→`adminApi.appToggle(a.key,!a.enabled)`=POST /admin/apps/:key/toggle（router.go:348 ag 管理组）→本地改 a.enabled+`appstate.set(a.key,a.enabled)`（即时同步本端功能开关）→toast；switchTitle 三态（!enabled→「点击启用」；!allowed→「你的账号无权使用此功能（可在管理控制台为用户组/用户授权）」；else→「点击停用」）。
- 「我的应用」：installable=computed(installableApps())（stores/apps.ts:95-97 `APPS.filter(a => a.installable)`；注释「用户自装自卸；安装态存用户设置 KV，启动器按安装态过滤」）；INSTALL_DESCS 硬编码两条（mediacenter 视频/音乐媒体库…/photos 图库…EXIF），installDesc 缺省「可选应用，安装后出现在桌面与开始菜单。」；isInstalled=appstate.isInstalled(id)；installApp(id,on)：appstate.setInstalled(id,on)（写用户设置 KV，经 settingsApi PUT /settings）→toast——**纯前端+用户 KV，无服务端门控**（注释即设计：安装态跟随账号，启动器过滤；后端无 per-user 安装校验）。
- onMounted：appstate.load()+appstate.loadInstalled()+load()（appsApi.list catch 静默）。
- 关联：stores/apps.ts:80-92 可见应用过滤（管理员→全部 APPS，注释「管理员是这些设置的设定者，后端 AppAllowed 同样对管理员全放行」；普通用户→!adminOnly && (!feature||apps.isAvailable(feature)) && (!installable||apps.isInstalled(id))，注释「全局停用 或 当前用户（组/个人）无权限 的应用从所有入口隐藏（桌面/开始菜单/Dock/Launchpad）」）。

## 12. TaskCenter.vue（379 行，任务中心）

- 头注：「统一任务中心：聚合『本机上传/秒传队列（transfer store）』与『服务端离线下载队列（5s 轮询）』」。工具栏：进行中 runningCount·已完成 finishedCount（四区聚合 queued|processing / done|instant|finished）；刷新钮 loadOffline()+loadTasks()（refreshing 禁用）；「清除已完成」（disabled 除非有 done|instant…）。
- **本机上传/秒传区**：tc=useTransfer() 队列行（状态 hashing 计算哈希…/uploading 上传中/merging 合并中…/paused 已暂停/done 已完成/instant 秒传/error 失败：前 40 字）；操作：error→重试 tc.retry(t.id)（title「重试（自动续传已上传分片）」）；uploading|hashing|merging→暂停 tc.pause；paused→继续 tc.resume；取消 tc.cancel(id)。
- **服务端上传任务行**（`:48` 注释「刷新/重登后仍可见（含合并中/已完成/失败历史）」）：serverUploads=GET /tasks 过滤 type==='upload'（props JSON 解析 name/parent/size/sid/phase；parent!=='/' 显示 subline）；进度条 finished→100 否则 progress%；取消钮仅 status==='processing'&&sid→cancelServerUpload=`del('/upload/${t.sid}')`；**与本机队列去重**：liveSids=tc.tasks 中 hashing/uploading/merging/paused 的 sessionId，服务端行 filter(!sid||!liveSids.has(sid))（避免同任务双行）；suStatusText（queued 排队中/processing→phase==='merge'?'合并中…':'上传中'/finished 已完成/error 失败：前 24 字/canceled 已取消）。
- **离线下载区**：`v-if="offlineAllowed"`=computed(canUseOffline())（stores/apps.ts:101-105：`(apps.isAvailable('offline_http') || apps.isAvailable('bt')) && !!session.group?.allowOffline`；注释「与后端一致…无权限时所有入口（设置页签/资源管理器右键/搜索面板）整体隐藏」——后端对应 router.go:217 AppGateAny("offline_http","bt")）。新建表单：offUrl（http(s) 直链/.torrent/magnet:）/offPolicyId（offPolicies=GET /policies，首个默认）/offDest（默认 '/downloads'）；addOffline=POST /offline {policyId,dest||'/',url}；行（queued 排队中/processing 下载中/finished 已完成/error 失败/canceled 已取消；bt→cloud 图标否则 upload；props JSON url/name/dest/kind（默认 'http'））；取消 cancelOffline(id)=`del('/offline/${id}')`（仅 queued|processing）。
- **文件任务区（压缩/解压）**：fileTasks=GET /tasks 过滤 type compress|decompress；命名 compress→p.name||'压缩任务'、decompress→path 末段+' → 解压'；subline=压缩 N 项→名 / path→dst；ftStatusText（processing→compress?'压缩中':'解压中'）；取消 cancelFileTask(id)=`del('/offline/${id}')`（`:314-316`）；toastFile(msg)=写 offMsg（`:317` 注释「文件任务取消失败提示（复用离线区错误位避免跨区干扰）」——⚠实际显示在离线区，跨区错位是已知妥协）。
- **轮询**：onMounted→loadOffline+loadTasks+loadPolicies+`setInterval(5000)`（loadOffline+loadTasks）；onBeforeUnmount 清 timer；所有轮询失败静默（loadOffline catch 注释「轮询失败静默，下轮重试」）；⚠loadPolicies 仅 mount 一次，新挂载策略需重进才出现在下拉。
- **后端核对**（server/internal/handler/tasks.go）：`List`（:899-904）只查 type IN (offline,bt) limit 50；`TaskList`（:906-912，注释「列当前用户全部任务（offline/bt/compress/decompress），任务中心统一轮询用」）查全部类型 limit 50；`Cancel`（:914-925）按 id+user_id 查 model.Task（**类型无关**）→pool.cancel(id)+UpdateColumn status='canceled'，找不到→404「任务不存在」。router.go:217-221：POST /offline（AppGateAny offline_http/bt）、GET /offline（List）、DELETE /offline/:id（Cancel）、GET /tasks（TaskList，注释「任务中心统一轮询（offline/bt/compress/decompress 全类型）」）。**结论：cancelFileTask 打 /offline/:id 功能正确（Cancel 类型无关、同表 model.Task），非 bug，但端点命名误导；Cancel 无状态守卫（理论上可把 finished/error 置 canceled，前端只在 queued|processing 显示按钮，实际不构成问题）。**
- ⚠limit 50：TaskList 只回最近 50 条，历史任务多时旧记录不可见（前端无「加载更多」）。

## 13. 组内调用关系

```
AdminConsole.vue ──import──> admin/state.ts（tab/tabs/switchTab/loadAll/3 组轮询启停）
   │                           │
   ├──11 个 Tab 组件──ref/动作──┤<──5 个 Dialog 组件（挂壳上，v-if 各自开关）
   │      （薄展示层）          ├──format.ts（文案；spec 单测）
   └──console.css（全局样式）    ├──api/modules：adminApi(20+ 端点)/appsApi/类型
                                ├──stores/session、appstate、dialog(uiDlg/toast)
                                ├──api/http（动态 import：cloud/status、auth-url、exchange）
                                └──qrcode（QRCode.toDataURL，@ts-ignore）
AppCenter.vue ──> api/modules(appsApi.list=GET /apps、adminApi.appToggle=POST /admin/apps/:key/toggle)
   │            └──> stores/appstate(load/loadInstalled/isInstalled/setInstalled/set)、stores/apps(installableApps)、stores/session、stores/dialog
TaskCenter.vue ──> stores/transfer(本机队列)、api/http(GET /tasks、/offline、/policies、POST /offline、DELETE /upload/:sid、DELETE /offline/:id)
   │            └──> stores/apps(canUseOffline)、stores/dialog
SettingsApp.vue ──> stores/session、utils/mobile(viewport)、stores/transfer(prefs/savePrefs/loadPrefs→settingsApi KV upload_conflict)、
                    api(authApi/tokenApi/totpApi/s3Api/shareApi/settingsApi/auditApi)、stores/dialog、utils(copyText)
后端对应：themes/registry.ts:75/102/104 懒加载注册三应用；admin/* 全部走 /admin/* 管理端点（router.go ag 组）。
```

## 14. 与后端 admin API 的对应（modules.ts:432-469 adminApi ↔ router.go/admin.go/tasks.go）

| 前端 adminApi | 端点 | 后端要点 |
|---|---|---|
| dashboard/system | GET /admin/dashboard、/admin/system | AdminSystem.perCore 逐核（DashTab slice(0,16)） |
| users/userCreate/userUpdate/userResetPwd/userDelete | GET/POST /admin/users、PUT/DELETE /admin/users/:id、PUT …/password | admin.go userOut 把 AppPerms 解析为对象下发（:43-46）；userUpdate 的 AppPerms *map[string]bool，传 {} = 全部恢复跟随用户组（:117、:144-145） |
| groups/groupSave/groupDelete | GET/POST /admin/groups、DELETE /admin/groups/:id | groupOut AppPerms map；组级缺省键=允许（admin.go:228） |
| policies/policyCreate/policyUpdate/policyToggle/policyDelete | /admin/policies… | AdminPolicyRow 含 options（密钥，仅管理员可见）+statusMsg（modules.ts:25-26 注释「别把它当 Policy 用」） |
| settings/settingsSet | GET/PUT /admin/settings | SettingsTab/UpdateTab 共用 Record<string,string> KV |
| logs/logsExport | GET /admin/logs、/admin/logs/export?t= | 分页 20；导出 URL 带 token（AGENTS.md ?t= 约定） |
| notifications | GET /admin/notifications | AdminNotification 无 userId（state.ts:56 注释吻合） |
| tasks | GET /admin/tasks | TasksTab 全量监控 |
| shares/shareDelete/userShares/userShareDelete | /admin/shares、/admin/usershares | 审计表 |
| appToggle | POST /admin/apps/:key/toggle | router.go:348（ag 管理组）；清单 GET /apps=router.go:255 site.AppList |
| officeTest/officeDses/officeDsesSave | /admin/office-test、GET/POST /admin/office-dses | jwt 明文仅管理员端点（modules.ts:407） |
| updateCheck/updateStart/updateStatus/updateHistory | /admin/update/* | UpdateTab；后端以 update_url 空否判定来源（format.ts:107 注释引 update.go latestRelease） |
| transcodeProbe | GET /admin/transcode/probe | ffmpeg 编码器探测 |
| （用户侧）tokenApi/totpApi/s3Api/settingsApi/auditApi | /tokens、/settings KV、/audit/mine | SettingsApp 账号页 |

权限模型（server/internal/model/appperm.go:9-26）：优先级「全局开关(SystemApp) > 用户个人覆盖(User.AppPerms) > 用户组设置(UserGroup.AppPerms) > 默认允许」；AppPerms 为 JSON 对象只存显式键（空 map 存空串）；model.go:41/79 User/UserGroup.AppPerms string size:512；guestAppPerms（model.go:616）：terminal/browser/webdav/share/bt/system_monitor/app_center/speedtest=false，office/offline_http=true；默认用户组 {"terminal":false}（model.go:668）；manifest.go 31 项 SystemApp，terminal 唯一 DefaultEnabled:false（router.go:259 注释「默认仅管理员可用」）。

## 15. 特别要求核对结论

1. **state.ts updMode 修复：✓已落实**（state.ts:103-113 override computed + :163 保存后清空 + format.ts:115-118 resolveUpdMode + spec:106-121 测试；缺陷机理有完整注释）。
2. **AdminPolicyRow 类型修正：✓已落实**（定义在 modules.ts:27-33 而非 format.ts，含「别把它当 Policy 用」注释；state.ts policies 引用；PoliciesTab/DashTab 用 totalBytes/statusMsg）。
3. **SettingsApp：同名文件策略下拉 ✓已加**（:288-293 upConflict+CONFLICT_OPTIONS 跳过/覆盖/重命名保存+说明文案）；**upload_conflict 随 savePrefs 落服务端 ✓**（transfer.ts:206 settingsApi.set('upload_conflict')；loadPrefs :190-196 读回校验；入队定格 :37）。2FA/TOTP ✓（A3 节三态 UI+恢复码+全站强制开关联动）；改密 ✓（doChangePwd→authApi.changePassword，服务端 TokenVer+1）；TokenVer 相关 ✓（enableTotp :673 注释「启用时 TokenVer 自增踢旧会话，换发新令牌」setToken 换发）；mobile_layout ✓（display 页签 viewport.setOverride 三档+实时状态，「手机布局的逃生口」）。
4. **AppCenter：清单来源 ✓后端 GET /apps**（router.go:255 site.AppList；非 /admin 前缀，登录即可读）；**启停门控 ✓**（isAdmin 才可 toggle + enabled&&!allowed 拒绝启用 + filtered 对非管理员隐藏无权限项 + appstate.set 即时同步）。
5. **PermsDialog：三态网格 ✓**（继承=delete 键/允许=true/禁止=false，动态清单=GET /apps 当前 **31 项**（manifest.go），任务简报「29 项」已过时；用户级键缺失=继承用户组、组级键缺失=允许，与 appperm.go 优先级链和 admin.go 注释完全对应；GroupDialog 组级网格第一钮文案「默认」区分正确）。

## 16. 改动痕迹

- 镜像无 .git（Test-Path .git = False），无法查提交历史；痕迹均为代码内注释标记：
- 功能批次标记：「B9 浏览器推送+相册备份」「B16 文件事件 Webhook」（SettingsApp）、「A3 两步验证」「C1 S3 网关凭据」（SettingsApp script 节注）。
- 重构痕迹：AdminConsole 拆分为 11 页签+5 对话框+state.ts 单例+console.css 全局样式（css 头注、state.ts 头注、AdminConsole :22/:38 注释均记录拆分动机）；format.ts/format.spec.ts 拆出（「可脱离组件单测」「改文案必须同步改测试」）。
- 修复痕迹：updMode override（state.ts:103-105 缺陷注释）；AdminPolicyRow 类型分离（modules.ts:25-26）；loadAll 单飞合并（:255-257 连点重复请求）；saveGroup/savingPerms 防重；openEditGroup 深拷贝（:320）；testOffice 先落库再测（:452）；serverUploads 与本机队列 sessionId 去重（TaskCenter）。
- 下线痕迹：manifest.go:48-49 注释「birdpaper（小鸟壁纸）已下线：与壁纸中心功能重复且依赖第三方公开 API（system_apps 旧行由部署方清理）」；tianyi 云盘「实验性·暂不可用」仅保留编辑入口（PolicyDialog:13 disabled option + format.ts typeName 文案 + guide「历史遗留，仅保留配置信息」）。
- docs/reread-2026-12-14/ 已有 01-09、11、13-16 号报告（10、12 缺，12=本报告）。

## 17. 疑点列表（按严重度排序）

1. **DashTab.vue:86 存储概览进度条分母硬编码 10GB**：`usageBytes / ((1<<30)*10) * 100`，>10GB 的盘恒满；AdminPolicyRow.totalBytes 就在手边却未用——疑为占位实现未收尾。
2. **UserDialog.vue:7 密码输入无 type=password**：新建用户密码明文显示（肩窥/截图风险）。
3. **UsersTab/SharesTab 无分页**：loadAll 一次拉 users(1,100)/shares(1,100)/userShares(1,200)，超出即不可见且无提示；同壳的 LogsTab/NotifyTab 却有分页——口径不一致。
4. **state.ts:255 注释与实现不符**：注释说 loadAll 是「9 路并发 GET」，实现为串行 await（单飞合并本身正确）。
5. **TaskCenter cancelFileTask 复用 DELETE /offline/:id**：经后端核对（tasks.go:914 Cancel 类型无关）功能正确，但端点命名误导后续维护；Cancel 无状态守卫。
6. **TaskCenter limit 50**：GET /tasks 后端只回最近 50 条（tasks.go:910），历史任务多时旧行静默消失。
7. **TaskCenter loadPolicies 仅 mount 一次**：会话中途新挂载的存储策略不出现在离线下载策略下拉。
8. **toastFile 错位**：文件任务取消失败提示写进离线区 offMsg（TaskCenter:317 注释自认妥协）。
9. **确认框风格混用**：uiDlg.confirm/prompt（delUser/resetPwd/tokens/s3Rotate/adminDelShare）与原生 confirm/prompt（startUpdate/delGroup/delPolicy/startAuth 授权码）并存；SettingsApp 错误处理 alert()（saveNickname/cancelShare）与 toast 并存。
10. **tabs badge 死钩子**：AdminConsole 模板支持徽标但 11 页签均未设置。
11. **SettingsApp fmt() 本地实现与 admin/format.ts fmtBytes 不一致**：0 字节→'0.0 KB'；<1KB 一律 KB 档。
12. **notifList/多处以 any 承载**（state.ts dash/sys/upd*/dsList/editGroup/editPolicy/userForm/policy 表单均 any）：宽松类型与「表单/三方形状保持宽松，与原实现一致」注释一致，属已知取舍。
13. **AppCenter installApp 纯前端**：安装态只写用户设置 KV，无服务端校验/门控（注释即设计，但与「后端 AppGate 三级门」的安全红线体系不同轨——安装的应用本身功能仍受后端门控，故风险有限）。
14. **console.css 全局命名空间**：ac-/sys-/perm- 等类无 scoped 隔离，依赖前缀约定。
15. **SettingsTab 开关缺省语义两套并存**：guest_login/standalone_apps 缺省=开（!== 'false'），totp_enforce/s3_enabled/webdav_enabled 缺省=关（=== 'true'）——有意设计（体验开关默认开、安全开关默认关），但维护时易误读。
16. **update_repo 默认值 'johngko/cloudpan' 双处硬编码**（UpdateTab placeholder + state.ts saveUpdSource 兜底）：与 AGENTS.md「项目不得推送 GitHub」不冲突（自更新拉 release 属部署配置），但换仓库需改两处。

—— 报告完（fe-admin，2026-12-14）。所有 24 个文件均全文读完，无跳过。
