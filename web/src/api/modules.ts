import { api, get, post, put, del, getToken, clearToken } from './http'

/** 影响回收站条数的写操作成功后广播，全局回收站状态据此刷新 */
function notifyRecycleChanged() {
  if (typeof window !== 'undefined') window.dispatchEvent(new CustomEvent('cp-recycle-changed'))
}
export interface User {
  id: number; username: string; nickname: string; avatar: number
  role: string; groupId: number; usedBytes: number
  appPerms?: Record<string, boolean> // 个人应用权限覆盖（键缺失=跟随用户组）
  totpEnabled?: boolean // A3 两步验证绑定状态
  email?: string // 规范化后的绑定邮箱（未绑定时不返回）
  emailVerified?: boolean // 邮箱是否已验证（注册邮箱激活或已登录状态下验证）
  email2faEnabled?: boolean // 邮箱验证码二次认证开关
}
export interface GroupPolicyQuota { policyId: number; mode: 'default' | 'unlimited' | 'limited'; bytes: number }
export interface UserGroup {
  id: number; name: string; quotaMB: number; allowShare: boolean; allowWebdav: boolean
  allowArchive: boolean; allowOffline: boolean; shareAllowDownload: boolean
  readOnly: boolean // 只读用户组：成员仅可查看/下载
  downloadSpeedKB: number; recycleRetentionDays: number
  keepVersions: number; versionRetentionDays: number
  isDefault: boolean; remark: string
  core: string[]; plugins: string[]; policyIds: number[]; policyQuotas?: GroupPolicyQuota[]
}
export interface FsJobSource { policyId: number; policyName: string; path: string }
export interface FsJob {
  id: string; op: 'copy' | 'move'; status: 'queued' | 'running' | 'done' | 'error' | 'cancelled';
  phase: 'copying' | 'deleting' | 'done'; srcPolicyId: number; srcPolicyName: string;
  dstPolicyId: number; dstPolicyName: string; dstDir: string; sources: FsJobSource[];
  currentPath: string; itemCount: number; totalBytes: number; doneBytes: number;
  totalFiles: number; doneFiles: number; percent: number; speed: number; error?: string;
  createdAt: string; updatedAt: string;
}
export interface Policy {
  id: number; name: string; letter: string; type: string; rootPath: string
  status: string; usageBytes: number; physicalBytes?: number
  // 展示口径按角色分离（后端计算）：
  // 管理员 = 整盘已用 / 分区大小（挂载时设定或真实分区大小）；非管理员 = 本人已用 / 本人配额
  totalBytes?: number // 0/缺省 = 不限量或未知（进度条中性显示）
  quotaBytes?: number // 管理员设定的分区标称大小（0=自动）
  uploadCapable?: boolean // 云盘驱动是否允许上传；local 恒支持，缺省按原驱动能力判断
}
/** 管理端存储行（GET /admin/policies）：options 仅含非敏感字段，敏感项只返回 secretOptions 是否已设置 */
export interface StoragePathInfo {
  os: string; programDir: string; installDir: string; dataDir: string; storageRoot: string
  defaultRoot: string; separator: string
}
export interface AdminPolicyRow {
  id: number; name: string; letter: string; type: string; rootPath: string
  options: Record<string, string>
  secretOptions?: string[]
  status: string; statusMsg: string
  usageBytes: number; physicalBytes?: number; quotaBytes: number; totalBytes: number
  createdAt: string
}
export interface FileItem {
  name: string; isDir: boolean; size: number; modTime: number; ext: string
  path: string; starred?: boolean
  /** 目录列表装饰：该条目身上的标签 ID（无标签时后端不下发该字段） */
  tags?: number[]
  letter?: string // 搜索/跨盘结果带盘符，用于同名路径去重（grid key）
  snippet?: string // 内容检索命中的上下文摘要（仅搜内容时下发）
}

/** 通知（GET /notify：裸数组，直接序列化后端 model.Notification） */
export interface NotifyItem {
  id: number; userId: number; audience?: 'user' | 'admin' | string; type: string; title: string; content: string
  refId: number; read: boolean; cleared: boolean; createdAt: string
}
/** 收藏的目录/文件（GET /stars；isDir=false 为文件，点击进所在目录并选中） */
export interface StarItem {
  id: number; userId: number; policyId: number; path: string; name: string; isDir: boolean; createdAt: string
}
/** 用户标签（GET /tags；count = 关联对象数） */
export interface TagItem { id: number; name: string; color: string; count: number }
/** 标签下的对象（GET /tags/:id/objects；冗余 name/isDir 供聚合视图直接渲染） */
export interface TagObject { id: number; tagId: number; userId: number; policyId: number; path: string; name: string; isDir: boolean; createdAt: string }
/** 最近打开（GET /recent） */
export interface RecentItem { id: number; userId: number; policyId: number; path: string; name: string; isDir: boolean; openedAt: string }
/** API 令牌（GET /tokens；明文只在创建响应里出现一次，列表仅含 prefix） */
export interface ApiTokenItem {
  id: number; userId: number; name: string; prefix: string; scopes: string
  expiresAt: string | null; lastUsedAt: string | null; createdAt: string
}
/** 回收站条目（GET /recycle；后端 trashPath 标了 json:"-"，不会下发） */
export interface RecycleItem {
  id: number; userId: number; ownerId: number; policyId: number
  origPath: string; name: string; isDir: boolean; size: number; deletedAt: string
}
/** 历史版本（GET /fileversions） */
export interface FileVersionItem {
  id: number; userId: number; policyId: number; path: string
  version: number; size: number; ext: string; operator: string; createdAt: string
}
/** 属性面板（GET /fs/properties）：sha256 仅文件有；文件 >4GB 时另给 sha256Note */
export interface FileProps {
  entry: FileItem
  count: number; dirCount: number; size: number; path: string
  sha256?: string; sha256Note?: string
}

/** 存储分析（GET /fs/analysis）—— 字段与服务端 handler.StorageAnalysis 的响应严格对应 */
export interface StorageTypeBucket { key: string; label: string; bytes: number; count: number }
export interface StorageDirBucket { path: string; bytes: number; count: number }
export interface StorageLargestItem { path: string; name: string; size: number; modTime: number; ext: string }
/** 同内容多副本：hardLinked 为真表示秒传硬链接产物，不额外占空间（前端据此避免误导） */
export interface StorageDupGroup { hash: string; size: number; count: number; hardLinked: boolean; paths: string[] }
export interface StorageAnalysis {
  totalBytes: number; totalFiles: number
  byType: StorageTypeBucket[]; byTopDir: StorageDirBucket[]
  largest: StorageLargestItem[]
  duplicates: StorageDupGroup[]
  truncated: boolean   // 遍历触顶（统计不完整）
  scanned: number
}
/** 全局搜索命中（GET /fs/global-search；kind=browse 时为各盘顶层首屏；
 *  kind=content 时返回 {items,partial,note} 包装且命中带 snippet 上下文摘要） */
export interface SearchHit extends FileItem {
  policyId: number; letter: string; policyName: string; policyType: string
  snippet?: string
}
export interface ContentSearchResult { items: SearchHit[]; partial: boolean; note: string }
/** 后端任务（GET /tasks、GET /offline：直接序列化 model.Task）。
 *  注意 props 是 **JSON 字符串**（字段随任务类型不同），用前必须 JSON.parse */
export interface TaskItem {
  id: number; userId: number; username?: string; type: string; status: string
  progress: number; error: string; props: string; createdAt: string; updatedAt: string
}
/** Office 协作状态（GET /office/status） */
export interface OfficeStatus {
  docKey: string; modTime: number
  editors: { name: string; mode: string; me: boolean }[]
}
/** 站内共享（GET /usershares、/usershares/with-me）。
 *  注意 owner=昵称、ownerName=用户名 —— 与公开分享同名概念但字段名不同，别混用 */
export interface UserShareItem {
  id: number; name: string; perm: string; path: string
  targetType: string; targetName: string
  ownerId: number; owner: string; ownerName: string; createdAt: string
}
/** 共享信息（GET /shared/:id/info） */
export interface UserShareInfo { name: string; perm: string; owner: string; ownerName: string }
/** 共享目录条目（GET /shared/:id/list） */
export interface SharedEntry {
  name: string; isDir: boolean; size: number; modTime: number; ext: string
  relPath: string
}
/** 我的公开分享列表项（GET /shares：手工拼的 gin.H，给的是 hasPassword 而非 passwordHash） */
export interface ShareItem {
  id: number; userId: number; policyId: number; path: string; name: string; isDir: boolean
  token: string; hasPassword: boolean; expiresAt: string | null; remainDownloads: number
  previewEnabled: boolean; allowDownload: boolean; allowEdit: boolean; encrypted: boolean; collectOnly: boolean
  views: number; downloads: number; createdAt: string
}
/** 新建分享的返回（POST /shares：直接序列化 model.Share → 无 hasPassword，多 encSalt） */
export type ShareCreated = Omit<ShareItem, 'hasPassword'> & { encSalt: string }
/** 上传会话状态（GET /upload/:sid/status） */
export interface UploadStatus {
  status: string; progress: number; received: number; totalChunks: number
  size: number; uploaded: number; error: string
}
/** 分块上传初始化（POST /upload/init）：秒传 / 跳过 / 普通三种形态。
 *  注意：判别式 instant 是布尔字面量，TS 对它的**真值判断不会收窄**
 *  （`if (r.instant)` 之后仍拿不到 sessionId），必须写 `if (r.instant === true)`。
 *  skipped=百度式同名策略命中（服务器已有同名同大小文件，无需上传）；
 *  name=实际保存文件名（rename 策略改名时返回，与请求名不同） */
export type UploadInit =
  | { instant: true; path: string }
  | { instant: false; skipped: true; path: string }
  | { instant: false; skipped?: false; sessionId: string; chunkSize: number; totalChunks: number; received: number[]; name?: string }

/** PUT /users/me 请求体（两个字段都可单独省略） */
export interface MeUpdateIn { nickname?: string; avatar?: number }
/** 管理端：新建用户请求体 */
export interface AdminUserCreateIn { username: string; password: string; nickname: string; role: string; groupId: number; quotaMB: number }
/** 管理端：改用户请求体（全字段可选） */
export interface AdminUserUpdateIn { nickname?: string; role?: string; groupId?: number; disabled?: boolean; quotaMB?: number; appPerms?: Record<string, boolean> }
/** 管理端：存储策略新建/更新请求体（同一结构） */
export interface PolicyIn { name: string; letter: string; type: string; rootPath: string; options?: Record<string, string>; quotaGB?: number }
/** 新建公开分享请求体 */
export interface ShareCreateIn {
  policyId: number; path: string; password?: string; expireDays?: number
  remainDownloads?: number; allowDownload?: boolean; previewEnabled?: boolean; allowEdit?: boolean
  collectOnly?: boolean // 文件收集模式：只进不出（须为目录；强制禁下载/预览/编辑）
}

export interface LoginResult {
  token?: string; refreshToken?: string; user?: User; isGuest?: boolean
  // 口令已通过但账号启用了两步验证：无 token，需带 totp 码重发（见 shell/usePasswordLogin.ts）
  needTotp?: boolean
  // 口令已通过但账号启用了邮箱验证码二次认证：无 token，需带 emailCode 重发
  needEmailCode?: boolean; maskedEmail?: string; retryAfter?: number
}

export const authApi = {
  // isGuest：是否游客共享账号（系统托管身份，前端据此隐藏账号自管理入口；后端另有 GuestReadOnly 兜底）
  login: (username: string, password: string, extra?: { totp?: string; emailCode?: string }) =>
    post<LoginResult>('/auth/login', { username, password, ...(extra || {}) }),
  // 游客登录：登录页「游客登录」入口，无需凭据（后端为共享游客账号签发 24h 令牌）
  guest: () => post<{ token: string; refreshToken: string; user: User; isGuest: boolean }>('/auth/guest', {}),
  register: (username: string, password: string, nickname: string, inviteCode: string, email?: string, emailCode?: string) =>
    post<{ token: string; refreshToken: string; user: User; isGuest: boolean }>('/auth/register', { username, password, nickname, inviteCode, ...(email ? { email, emailCode } : {}) }),
  registerSendCode: (username: string, email: string) =>
    post<{ sent: boolean; retryAfter: number; expiresIn: number }>('/auth/register/send-code', { username, email }),
  me: () => get<{ user: User; group: UserGroup; isGuest: boolean; quotaBytes: number; quotaLimited: boolean }>('/auth/me'),
  updateMe: (d: MeUpdateIn) => put<User>('/users/me', d),
  changePassword: (old_: string, new_: string) => put('/users/me/password', { old: old_, new: new_ }),
  setWebdavPassword: (password: string) => put('/users/me/webdav-password', { password })
}

// A3 两步验证：绑定自助管理（二维码走 ?t= 约定的图片资源）
export const totpApi = {
  status: () => get<{ enabled: boolean; seedPending: boolean }>('/me/totp'),
  setup: () => post<{ otpauth: string; secret: string }>('/me/totp/setup'),
  qrcodeUrl: () => '/api/me/totp/qrcode?t=' + encodeURIComponent(getToken() || ''),
  enable: (code: string) => post<{ recoveryCodes: string[]; token: string; refreshToken: string }>('/me/totp/enable', { code }),
  disable: (code: string) => post('/me/totp/disable', { code }),
  regen: (code: string) => post<{ recoveryCodes: string[] }>('/me/totp/recovery-regen', { code })
}

export interface EmailStatus {
  email: string; verified: boolean; enabled: boolean; totpEnabled: boolean
  siteAllows2FA: boolean; smtpReady: boolean
}
// 账号邮箱绑定与邮箱验证码二次认证（与 TOTP 互斥，二者择一）
export const emailApi = {
  status: () => get<EmailStatus>('/me/email'),
  sendBindCode: (email: string) => post<{ sent: boolean; retryAfter: number; expiresIn: number }>('/me/email/send-code', { email }),
  verifyBind: (email: string, code: string) => post<{ email: string; verified: boolean; enabled: boolean; totpEnabled: boolean }>('/me/email/verify', { email, code }),
  enable2FA: () => post<{ enabled: boolean; token?: string; refreshToken?: string }>('/me/email-2fa/enable', {}),
  disable2FA: (password: string) => post<{ enabled: boolean }>('/me/email-2fa/disable', { password })
}

// C1 S3 兼容网关：每用户一组 SigV4 凭据；明文 secret 只在创建/轮换响应里出现一次
export const s3Api = {
  status: () => get<{ configured: boolean; accessKey?: string; scope?: string; createdAt?: string }>('/me/s3'),
  create: (scope: 'rw' | 'ro') => post<{ accessKey: string; secret: string; scope: string }>('/me/s3/create', { scope }),
  reset: (scope: 'rw' | 'ro') => post<{ accessKey: string; secret: string; scope: string }>('/me/s3/reset', { scope }),
  remove: () => post('/me/s3/delete', {})
}

// Web Push（B9）：VAPID 公钥 + 订阅管理（订阅本身走浏览器 PushManager，这里只上报/查询）
export const pushApi = {
  vapid: () => get<{ publicKey: string }>('/push/vapid'),
  subscribe: (d: { endpoint: string; p256dh: string; auth: string }) => put('/push/subscribe', d),
  unsubscribe: (endpoint: string) => del('/push/subscribe?endpoint=' + encodeURIComponent(endpoint)),
  subs: () => get<{ subs: { id: number; host: string; endpoint: string; createdAt: string }[] }>('/push/subs')
}

// C2 图片 OCR：识别在前端 tesseract.js 完成，这里只回传文本入全文索引
export const ocrApi = {
  save: (policyId: number, path: string, text: string) => post('/fs/ocr', { policyId, path, text })
}

// C4 网页剪藏：服务端代抓 + 正文抽取（SSRF 防护同离线下载），返回落盘路径
export const clipApi = {
  clip: (d: { url: string; policyId: number; dir: string; snapshot: boolean }) =>
    post<{ path: string; title: string }>('/clip', d, { timeout: 45000 })
}

export const siteApi = {
  publicInfo: () => get<{ siteName: string; registerOpen: boolean; needInviteCode: boolean; officeConfigured: boolean; announcement: string; guestLogin: boolean; theme: string; demoShare: string; standaloneApps: boolean; totpEnforce?: boolean; s3Enabled?: boolean; registerEmailVerify?: boolean; email2faEnabled?: boolean; smtpReady?: boolean; wallpaperCatalog: { name: string; url: string }[]; brandLogo?: string; edition?: string; version?: string }>('/site/public')
}

// 在线 Office：实时协作「正在编辑」状态
export const officeApi = {
  // 编辑器心跳（登录态；公开分享端点 /s/:token/office/status 为匿名同款）
  status: (qs: string) => get<OfficeStatus>(`/office/status?${qs}`),
  // 文件列表批量只读查询：不把查看者登记为编辑者
  statusBatch: (items: { key: string; policyId?: number; path?: string; shareId?: number; rel?: string }[]) =>
    post<Record<string, { editors: { name: string; mode: string }[]; modTime: number }>>('/office/status-batch', items)
}

// B16 文件事件 Webhook（用户级；管理员可建 global 全局钩子）
export const webhookApi = {
  list: (scope?: string) => get<any[]>('/webhooks' + (scope ? '?scope=' + scope : '')),
  events: () => get<string[]>('/webhooks/events'),
  create: (d: any) => post('/webhooks', d),
  update: (id: number, d: any) => put(`/webhooks?id=${id}`, d),
  remove: (id: number) => del(`/webhooks?id=${id}`),
  test: (id: number) => post(`/webhooks/test?id=${id}`),
  deliveries: () => get<any[]>('/webhooks/deliveries'),
}

export const notifyApi = {
  list: (limit = 50) => get<NotifyItem[]>(`/notify?limit=${limit}`),
  unread: () => get<{ count: number }>('/notify/unread'),
  read: (id: number) => post('/notify/read', { id }),
  readAll: () => post('/notify/read', { all: true }),
  clear: () => post<{ cleared: number }>('/notify/clear', {})
}

export const fsApi = {
  /** 文件内联原流地址（图片/视频/音频/PDF 预览用，支持 Range 与 inline 展示） */
  rawUrl: (policyId: number, path: string, params: Record<string, string> = {}) => {
    const q = new URLSearchParams({ policyId: String(policyId), path, t: getToken() || '' })
    for (const [k, v] of Object.entries(params)) q.set(k, v)
    return `/api/fs/raw?${q.toString()}`
  },
  thumbUrl: (policyId: number, path: string) => fsApi.rawUrl(policyId, path, { thumb: '1' }),
  coverUrl: (policyId: number, path: string) => fsApi.rawUrl(policyId, path, { cover: '1' }),
  policies: (refresh = false) => get<Policy[]>(refresh ? '/policies?refresh=1' : '/policies'),
  list: (policyId: number, path: string) => get<{ policy: Policy; path: string; items: FileItem[] }>(`/fs/list?policyId=${policyId}&path=${encodeURIComponent(path)}`),
  mkdir: (policyId: number, path: string, name: string) => post('/fs/mkdir', { policyId, path, name }),
  rename: (policyId: number, path: string, newName: string) => post('/fs/rename', { policyId, path, newName }),
  move: (policyId: number, paths: string[], dstDir: string, overwrite = false) => post('/fs/move', { policyId, paths, dstDir, overwrite }),
  copy: (policyId: number, paths: string[], dstDir: string) => post('/fs/copy', { policyId, paths, dstDir }),
  crossCopy: (dstPolicyId: number, dstDir: string, items: { policyId: number; path: string }[]) => post('/fs/cross-copy', { dstPolicyId, dstDir, items }),
  crossMove: (dstPolicyId: number, dstDir: string, items: { policyId: number; path: string }[]) => post('/fs/cross-move', { dstPolicyId, dstDir, items }),
  createFsJob: (in_: any) => post<FsJob>('/fs/jobs', in_),
  fsJobs: () => get<FsJob[]>('/fs/jobs'),
  fsJob: (id: string) => get<FsJob>(`/fs/jobs/${encodeURIComponent(id)}`),
  cancelFsJob: (id: string) => post<FsJob>(`/fs/jobs/${encodeURIComponent(id)}/cancel`),
  remove: async (policyId: number, paths: string[]) => {
    const r = await post('/fs/delete', { policyId, paths })
    notifyRecycleChanged()
    return r
  },
  search: (policyId: number, keyword: string, path = '/') => get<FileItem[]>(`/fs/search?policyId=${policyId}&keyword=${encodeURIComponent(keyword)}&path=${encodeURIComponent(path)}`),
  globalSearch: (q: string, kind?: string) => get<SearchHit[]>(`/fs/global-search?q=${encodeURIComponent(q)}${kind ? `&kind=${kind}` : ''}`),
  properties: (policyId: number, path: string) => get<FileProps>(`/fs/properties?policyId=${policyId}&path=${encodeURIComponent(path)}`),
  // 存储分析（只读）：按类型/顶层目录/大文件聚合，并列出同内容多副本
  analysis: (policyId: number) => get<StorageAnalysis>(`/fs/analysis?policyId=${policyId}`),
  dlink: (policyId: number, path: string, expireHours: number) => get<{ url: string; expireAt: number; permanent: boolean; name: string; size: number }>(`/fs/dlink?policyId=${policyId}&path=${encodeURIComponent(path)}&expireHours=${expireHours}`),
  readText: (policyId: number, path: string) => get<{ content: string }>(`/fs/text?policyId=${policyId}&path=${encodeURIComponent(path)}`),
  writeText: (policyId: number, path: string, content: string) => post('/fs/text', { policyId, path, content }),
  archive: (policyId: number, paths: string[], name: string, extract = false, opts: { password?: string; encoding?: string; mask?: string; dst?: string } = {}) =>
    post('/fs/archive', { policyId, paths, name, extract, password: opts.password || '', encoding: opts.encoding || '', mask: opts.mask || '', dst: opts.dst || '' }),
  // 压缩包在线浏览：列出归档内容（扁平条目）
  archiveList: (policyId: number, path: string, encoding = '', password = '') =>
    get<{ meta: { format: string; compress: string }; entries: { name: string; size: number; mtime: number; isDir: boolean }[] }>(
      `/fs/archive/list?policyId=${policyId}&path=${encodeURIComponent(path)}&encoding=${encodeURIComponent(encoding)}&password=${encodeURIComponent(password)}`),
  // 压缩包内单条目直链（?t= 令牌，供 img/iframe/下载）
  archiveRawUrl: (policyId: number, path: string, entry: string, encoding = '', password = '') =>
    `/api/fs/archive/raw?policyId=${policyId}&path=${encodeURIComponent(path)}&entry=${encodeURIComponent(entry)}&encoding=${encodeURIComponent(encoding)}&password=${encodeURIComponent(password)}&t=${getToken()}`,
  tasks: () => get<TaskItem[]>('/tasks'),
  starList: () => get<StarItem[]>('/stars'),
  starAdd: (policyId: number, path: string, name: string, isDir = true) => post('/stars', { policyId, path, name, isDir }),
  starRemove: (policyId: number, path: string) => del('/stars', { policyId, path }),
  // 重复文件清理（存储分析「同内容多副本」行动入口）：指定路径批量移入回收站
  dupPurge: async (policyId: number, paths: string[]) => {
    const r = await post('/fs/dup-purge', { policyId, paths })
    notifyRecycleChanged()
    return r
  },
  // 标签体系（整组替换语义：tagSet 传入该路径的最终标签集）
  tagList: () => get<TagItem[]>('/tags'),
  tagCreate: (name: string, color: string) => post<TagItem>('/tags', { name, color }),
  tagUpdate: (id: number, name: string, color: string) => put('/tags/' + id, { name, color }),
  tagDelete: (id: number) => del('/tags/' + id),
  tagObjects: (id: number) => get<TagObject[]>(`/tags/${id}/objects`),
  tagSet: (policyId: number, path: string, name: string, isDir: boolean, tagIds: number[]) =>
    post('/tags/set', { policyId, path, name, isDir, tagIds }),
  pathTags: (policyId: number, path: string) => get<number[]>(`/fs/path-tags?policyId=${policyId}&path=${encodeURIComponent(path)}`),
  // 最近打开（文件打开时上报；资源管理器侧栏聚合视图）
  recentList: () => get<RecentItem[]>('/recent'),
  recentRecord: (policyId: number, path: string, name: string, isDir: boolean) => post('/recent', { policyId, path, name, isDir }),
  fileVersions: (policyId: number, path: string) => get<FileVersionItem[]>(`/fileversions?policyId=${policyId}&path=${encodeURIComponent(path)}`),
  fileVersionRestore: (policyId: number, path: string, version: number) => post('/fileversions/restore', { policyId, path, version }),
  fileVersionDownloadUrl: (policyId: number, path: string, version: number) =>
    `/api/fileversions/download?policyId=${policyId}&path=${encodeURIComponent(path)}&version=${version}&t=${getToken()}`,
  recycleList: () => get<RecycleItem[]>('/recycle'),
  recycleRestore: async (ids: number[]) => {
    const r = await post('/recycle/restore', { ids })
    notifyRecycleChanged()
    return r
  },
  recyclePurge: async (ids: number[], all = false) => {
    const r = await post('/recycle/purge', { ids, all })
    notifyRecycleChanged()
    return r
  },
  // 内容全文检索（懒索引：仅本地盘文本文件；返回包装体带 partial/note）
  searchContent: (q: string) => get<ContentSearchResult>(`/fs/global-search?q=${encodeURIComponent(q)}&kind=content`),
  // PDF 工具箱（pdfcpu 云端处理）
  pdfInfo: (policyId: number, path: string) => get<{ pages: number }>(`/fs/pdf/info?policyId=${policyId}&path=${encodeURIComponent(path)}`),
  pdfMerge: (policyId: number, paths: string[], name?: string) => post<{ path: string; name: string }>('/fs/pdf/merge', { policyId, paths, name }),
  pdfSplit: (policyId: number, path: string, span: number) => post<{ dir: string; count: number }>('/fs/pdf/split', { policyId, path, span })
}

export const shareApi = {
  create: (d: ShareCreateIn) => post<ShareCreated>('/shares', d),
  mine: () => get<ShareItem[]>('/shares'),
  cancel: (id: number) => del(`/shares/${id}`),
  // 转存：把公开分享内容一键保存到自己账号（登录态；带提取码需 st）
  save: (token: string, d: { policyId: number; path: string }, st?: string) =>
    post<{ saved: boolean; bytes: number }>(`/s/${token}/save?st=${encodeURIComponent(st || '')}`, d)
}

// 系统功能（应用中心）
export interface SysApp { key: string; name: string; icon: string; desc: string; version: string; enabled: boolean; allowed: boolean }

// 统一权限（v2.6.7）：桌面/手机/应用中心与后端共用同一判定结果
export interface AccessMe { coreFeatures: string[]; allowedApps: string[]; allowedPolicies: number[]; permVersion: string; isAdmin: boolean }
export interface AccessCoreItem { key: string; name: string; icon: string; desc: string; version: string; enabled: boolean }
export interface AccessPluginItem {
  appId: string; name: string; summary?: string; icon?: string; iconUrl?: string; version: string;
  installed: boolean; installedVersion: string; enabled: boolean; status: string; statusMessage?: string;
  ready: boolean; permissions?: string[]; featureKey?: string; devices?: string[]; mobilePortrait?: boolean
}
export interface AccessPolicyItem { id: number; name: string; letter: string; type: string; status: string; readOnly: boolean; isolated: boolean }
export interface AccessGroupItem { id: number; name: string; isDefault: boolean; remark?: string; core: string[]; plugins: string[]; policyIds: number[]; policyQuotas?: GroupPolicyQuota[] }
export interface AccessUserDetail {
  userId: number; username: string; groupId: number; role: string;
  groupCore: string[]; groupApps: string[]; groupPolicyIds: number[];
  denies: string[]; grants: string[]; effective: AccessMe
}
export interface AccessMatrix { core: AccessCoreItem[]; plugins: AccessPluginItem[]; policies: AccessPolicyItem[]; groups: AccessGroupItem[]; users: AccessUserDetail[] }
export const accessApi = {
  me: () => get<AccessMe>('/access/me'),
  setDenied: (appId: string, denied: boolean) => post<AccessMe>('/me/apps/deny', { appId, denied })
}

export const appsApi = {
  list: () => get<SysApp[]>('/apps')
}

// ---- 应用商店与应用包（宿主动态注册表 / 沙箱运行器 / 管理端商店）----
export interface PackageWindow { width: number; height: number; multi?: boolean; heavy?: boolean; desktop?: boolean; pinned?: boolean; unmountOnMinimize?: boolean }
export interface PackageFileHandler { ext: string[]; action: string }
export interface ConfigField {
  key: string; label: string; type: string; required?: boolean; secret?: boolean; help?: string; placeholder?: string
  default?: any; options?: string[]; fields?: ConfigField[]
}
export interface ConfigSchema { version: number; activation: 'auto' | 'config_required'; fields: ConfigField[] }
export interface PackageManifest {
  schemaVersion: number; id: string; name: string; summary?: string; version: string; hostApi: string; minCore?: string
  runtime: 'web' | 'binary'; entry: string; icon?: string; iconKey?: string; featureKey?: string; window: PackageWindow
  permissions: string[]; fileHandlers?: PackageFileHandler[]; privileged?: boolean; changelog?: string; platform?: string
  devices?: ('desktop' | 'mobile')[]; mobileEntry?: string
  /** 已完成手机竖屏适配验收，可进入手机应用中心 */
  mobilePortrait?: boolean
  configSchema?: ConfigSchema
}
export interface InstalledPackage { appId: string; version: string; enabled: boolean; manifest: PackageManifest; privileged: boolean; allowed: boolean }
export interface StoreCatalogEntry extends PackageManifest {
  packageUrl: string; size: number; sha256: string; signature: string; publishedAt?: string
  /** 商业插件售价（分）；0/缺省 = 免费 */
  priceCents?: number
}
/** 本站商业插件授权状态（仅 priceCents>0 的条目下发） */
export interface SiteLicenseInfo {
  status: 'unlicensed' | 'valid' | 'grace' | 'expired' | 'invalid' | string
  required?: boolean; domain?: string; ip?: string; exp?: number; graceUntil?: number
  lastVerifiedAt?: number; lastError?: string
}
export interface StoreCatalogRow { entry: StoreCatalogEntry; installed: boolean; installedVersion: string; enabled: boolean; status?: string; statusMessage?: string; updateAvailable: boolean; installedVersions: string[]; license?: SiteLicenseInfo }
/** 站点插件授权客户端接口（管理端；每个商业插件独立激活） */
export const siteLicenseApi = {
  status: () => get<{ server: string; licenses: { pluginId: string; codeMasked: string; domain?: string; ip?: string; status: string; exp: number; graceUntil: number; lastVerifiedAt?: number; lastError?: string; activatedAt?: number }[] }>('/admin/site-license/status'),
  activate: (pluginId: string, code: string, domain?: string) => post<{ pluginId: string; status: string; domain?: string; ip?: string; exp: number; graceUntil: number; codeMasked: string }>('/admin/site-license/activate', { pluginId, code, domain }),
  deactivate: (pluginId: string) => post<{ pluginId: string; deactivated: boolean }>('/admin/site-license/deactivate', { pluginId })
}
export interface PluginConfigView { appId: string; status: string; lastError?: string; schema: ConfigSchema | null; values: Record<string, any>; hasSaved: boolean; schemaVersion: number; lastTestAt?: string }
export interface StoreCatalogResult { url: string; fromCache: boolean; generatedAt: string; apps: StoreCatalogRow[]; canInstall?: boolean }
export const appStoreApi = {
  installed: (device: 'desktop' | 'mobile' = 'desktop') => get<InstalledPackage[]>('/appstore/apps' + (device === 'mobile' ? '?device=mobile' : '')),
  mobileCatalog: (refresh = false) => get<StoreCatalogResult>('/mobile/appstore/catalog' + (refresh ? '?refresh=1' : '')),
  meta: () => get<{ url: string; coreVersion: string }>('/appstore/meta'),
  createSession: (id: string) => post<{ sid: string; expiresAt: string; version: string; manifest: PackageManifest }>(`/appstore/apps/${id}/session`),
  adminCatalog: (refresh = false) => get<StoreCatalogResult>('/admin/appstore/catalog' + (refresh ? '?refresh=1' : '')),
  install: (id: string, version = '') => post<InstalledPackage>('/admin/appstore/install', { id, version }),
  rollback: (id: string, version = '') => post<InstalledPackage>('/admin/appstore/rollback', { id, version }),
  toggle: (id: string, enabled: boolean) => post('/admin/appstore/toggle', { id, enabled }),
  uninstall: (id: string) => del(`/admin/appstore/install/${id}`),
  pluginConfig: (id: string) => get<PluginConfigView>(`/admin/extensions/${id}/config`),
  pluginConfigTest: (id: string, values: Record<string, any>) => post<{ ok: boolean; message: string; results?: any[] }>(`/admin/extensions/${id}/test`, { values }),
  pluginConfigSave: (id: string, values: Record<string, any>) => put<PluginConfigView>(`/admin/extensions/${id}/config`, { values })
}

// 网络测速（内置应用；流式接口走 ?t= 令牌直连，避免 Bearer 头）
export const speedtestApi = {
  pingUrl: () => `/api/speedtest/ping?t=${getToken()}`,
  downloadUrl: (size: number) => `/api/speedtest/download?size=${size}&t=${getToken()}`,
  uploadUrl: () => `/api/speedtest/upload?t=${getToken()}`
}

// 内置浏览器：签发票据（iframe 子资源凭 ?pt= 走代理，避免真实 JWT 进资源 URL）
export const browserApi = {
  session: () => get<{ pt: string }>('/browser/session')
}

// API 令牌（可撤销第三方凭据；明文 token 仅创建响应返回一次，丢失只能重建）
export const tokenApi = {
  list: () => get<ApiTokenItem[]>('/tokens'),
  create: (name: string, scopes: 'rw' | 'ro', expireDays: number) =>
    post<{ id: number; token: string }>('/tokens', { name, scopes, expireDays }),
  remove: (id: number) => del(`/tokens/${id}`)
}

// 用户设置 KV（播放列表 / 观看进度 / 已安装应用等 JSON）
export const settingsApi = {
  get: (keys?: string[]) => get<Record<string, string>>('/settings' + (keys && keys.length ? `?keys=${keys.join(',')}` : '')),
  set: (key: string, value: string) => put('/settings', { key, value })
}

export interface AuditItem {
  id: number
  userId?: number
  username: string
  category?: string
  action: string
  detail: string
  targetType?: string
  policyId?: number
  policyName?: string
  path?: string
  destPolicyId?: number
  destPolicyName?: string
  destPath?: string
  itemCount?: number
  sizeBytes?: number
  status?: string
  error?: string
  durationMs?: number
  taskId?: string
  taskKind?: string
  source?: string
  meta?: string
  ip: string
  createdAt: string
}

// 本人操作记录（只读，后端按 user_id 严格过滤；管理员查全量走 adminApi.logs）
export const auditApi = {
  mine: (page = 1, size = 20, keyword = '', extra: Record<string, string | number> = {}) => {
    const q = new URLSearchParams({ page: String(page), size: String(size), keyword })
    for (const [k, v] of Object.entries(extra)) {
      if (v !== '' && v != null && v !== 'all') q.set(k, String(v))
    }
    return get<{ total: number; items: AuditItem[] }>(`/audit/mine?${q.toString()}`)
  }
}

/** 管理端分页（后端 dto.PageOut）：统一 { total, items } */
export interface PageOut<T> { total: number; items: T[] }
/** 总览（GET /admin/dashboard） */
export interface AdminDashboard {
  users: number; shares: number; policies: number; recycle: number
  usedBytes: number; logicalBytes?: number; physicalBytes?: number; cloudBytes?: number
  serverTime: number; weekUsers?: number; edition?: string; version?: string
}
/** 管理端近 7 天聚合趋势（GET /admin/activity；不含日志详情） */
export interface AdminActivityDay { date: string; operations: number; activeUsers: number; newUsers: number }
export interface AdminActivity { days: AdminActivityDay[]; truncated: boolean }
/** 存储内核 / Blob 管理（仅统计本地策略的不可变去重对象） */
export interface BlobPolicyStats {
  policyId: number; name: string; letter: string; rootPath: string; quotaBytes: number
  objectCount: number; objectBytes: number; physicalBytes: number; stagingBytes: number
  activeCount: number; pendingCount: number; pendingBytes: number
  zeroRefCount: number; zeroRefBytes: number; refCount: number
  logicalRefBytes: number; dedupSavedBytes: number
}
export interface BlobOverview {
  localPolicies: BlobPolicyStats[]
  objectCount: number; objectBytes: number; physicalBytes: number; stagingBytes: number
  activeCount: number; pendingCount: number; pendingBytes: number
  zeroRefCount: number; zeroRefBytes: number; refCount: number
  logicalRefBytes: number; dedupSavedBytes: number; dedupRate: number; scannedAt: string
}
export interface BlobObjectRow {
  policyId: number; policyName: string; letter: string; hash: string; size: number
  storedRefCount: number; refCount: number; nodeRefs: number; versionRefs: number; ownerCount: number
  state: string; gcAfter?: string; createdAt: string; updatedAt: string
}
export interface BlobRefRow {
  refType: string; refId: number; ownerId: number; owner: string; path: string
  version?: number; size: number; trashed: boolean; exists: boolean; note?: string; createdAt: string
}
export interface BlobDetail extends BlobObjectRow {
  actualRefCount: number; refCountMismatch: boolean
  physicalExists: boolean; physicalSize: number; sizeMismatch: boolean
  refs: BlobRefRow[]
}
export interface BlobVerifyIssue {
  policyId: number; policyName: string; type: string; hash: string; size?: number; detail: string
}
export interface BlobVerifyReport {
  total: number; byType: Record<string, number>; issues: BlobVerifyIssue[]
  truncated: boolean; policies: number; scannedAt: string
}
export interface BlobGCResult { mode: string; policyId?: number; policies: number; objects: number; freedBytes: number }

/** 系统信息（GET /admin/system；注意 CPU 逐核字段名是 perCore） */
export interface AdminSystem {
  at: number; hostname: string; os: string; platform: string; kernel: string; uptime: number
  goVersion: string; perCore: number[]; cpuPct: number; cores: number; model: string
  memTotal: number; memUsed: number; memPct: number; swapTotal: number; swapUsed: number
  disks: { mount: string; fstype: string; total: number; used: number; free: number; pct: number }[]
  nets: { name: string; rxRate: number; txRate: number; rxTotal: number; txTotal: number }[]
}
/** 用户行（GET /admin/users；appPerms 被后端覆盖成了对象，无需再解析） */
export interface AdminUser {
  id: number; username: string; nickname: string; avatar: number; role: string
  groupId: number; disabled: boolean; quotaMB: number; usedBytes: number
  email?: string; emailVerified?: boolean; email2faEnabled?: boolean
  appPerms: Record<string, boolean>; createdAt: string; lastLoginAt: string | null
}
/** 通知记录行（GET /admin/notifications；audience=user 仅接收者本人 / admin 管理员专属） */
export interface AdminNotification {
  id: number; userId: number; username: string; audience: 'user' | 'admin' | string
  type: string; title: string; content: string
  read: boolean; cleared: boolean; createdAt: string
}
/** 分享行（GET /admin/shares；手工 gin.H，owner=昵称、ownerName=用户名） */
export interface AdminShare {
  id: number; name: string; isDir: boolean; owner: string; ownerName: string
  hasPassword: boolean; views: number; downloads: number
  allowDownload: boolean; expiresAt: string | null; createdAt: string
}
/** 站内共享行（GET /admin/usershares） */
export interface AdminUserShare {
  id: number; name: string; path: string; perm: string; policy: string
  owner: string; ownerName: string; targetType: string; targetName: string
  views: number; downloads: number; createdAt: string
}
/** 更新检查（GET /admin/update/check；仅公开免费版） */
export interface UpdateCheck {
  current: string; latest: string; hasUpdate: boolean
  checkedAt: number; busy: boolean; mode: 'binary' | 'source'
  release: { tag: string; version: string; name: string; notes: string; url: string; size: number; asset: string }
}
/** 更新进度（GET /admin/update/status） */
export interface UpdateStatus {
  current: string; status: string; progress: number; received: number; total: number
  speed: number; target: string; msg: string; error?: string; started: number; finished?: number
  from?: string; mode?: string; busy?: boolean
}
/** 更新历史（GET /admin/update/history） */
export interface UpdateLog {
  id: number; from: string; to: string; url: string; mode?: string; bytes: number
  status: string; error: string; createdAt: string
}
/** 管理端站点设置视图：values 只含公开可编辑项；secrets 只标记敏感项是否已保存 */
export interface AdminSettingsView {
  values: Record<string, string>
  secrets: Record<string, boolean>
}
/** 转码能力探测（GET /admin/transcode/probe） */
export interface TranscodeProbe { ffmpeg: boolean; version: string; hw: string; working: string[] }

export const adminApi = {
  dashboard: () => get<AdminDashboard>('/admin/dashboard'),
  activity: () => get<AdminActivity>('/admin/activity'),
  system: () => get<AdminSystem>('/admin/system'),
  users: (page = 1, size = 20, keyword = '') => get<PageOut<AdminUser>>(`/admin/users?page=${page}&size=${size}&keyword=${encodeURIComponent(keyword)}`),
  userCreate: (d: AdminUserCreateIn) => post('/admin/users', d),
  userUpdate: (id: number, d: AdminUserUpdateIn) => put(`/admin/users/${id}`, d),
  userResetPwd: (id: number, password: string) => put(`/admin/users/${id}/password`, { password }),
  userDelete: (id: number) => del(`/admin/users/${id}`),
  groups: () => get<UserGroup[]>('/admin/groups'),
  groupSave: (d: UserGroup) => post('/admin/groups', d),
  groupDelete: (id: number) => del(`/admin/groups/${id}`),
  policies: () => get<AdminPolicyRow[]>('/admin/policies'),
  storagePaths: (letter: string) => get<StoragePathInfo>(`/admin/storage-paths?letter=${encodeURIComponent(letter)}`),
  policyCreate: (d: PolicyIn) => post<Policy>('/admin/policies', d),
  policyUpdate: (id: number, d: PolicyIn) => put<Policy>(`/admin/policies/${id}`, d),
  policyToggle: (id: number, status: string) => put(`/admin/policies/${id}/status`, { status }),
  policyDelete: (id: number) => del(`/admin/policies/${id}`),
  settings: () => get<AdminSettingsView>('/admin/settings'),
  settingsSet: (d: Record<string, string>) => put<AdminSettingsView>('/admin/settings', d),
  smtpTest: (to: string) => post<{ sent: boolean; to: string; message: string }>('/admin/settings/smtp/test', to ? { to } : {}),
  logs: (page = 1, size = 20, keyword = '') => get<PageOut<AuditItem>>(`/admin/logs?page=${page}&size=${size}&keyword=${encodeURIComponent(keyword)}`),
  logsExport: (keyword = '') => `/api/admin/logs/export?keyword=${encodeURIComponent(keyword)}&t=${getToken()}`,
  notifications: (page = 1, size = 20, keyword = '', clearedOnly = false, audience = '') =>
    get<PageOut<AdminNotification>>(`/admin/notifications?page=${page}&size=${size}&keyword=${encodeURIComponent(keyword)}&cleared=${clearedOnly}${audience ? `&audience=${encodeURIComponent(audience)}` : ''}`),
  tasks: () => get<TaskItem[]>('/admin/tasks'),
  shares: (page = 1, size = 50, keyword = '') => get<PageOut<AdminShare>>(`/admin/shares?page=${page}&size=${size}&keyword=${encodeURIComponent(keyword)}`),
  shareDelete: (id: number) => del(`/admin/shares/${id}`),
  userShares: (page = 1, size = 100, keyword = '') => get<PageOut<AdminUserShare>>(`/admin/usershares?page=${page}&size=${size}&keyword=${encodeURIComponent(keyword)}`),
  userShareDelete: (id: number) => del(`/admin/usershares/${id}`),
  appToggle: (key: string, enabled: boolean) => post(`/admin/apps/${key}/toggle`, { enabled }),
  accessMatrix: () => get<AccessMatrix>('/admin/access/matrix'),
  groupAccessSave: (id: number, d: { core: string[]; plugins: string[]; policyIds: number[]; policyQuotas?: GroupPolicyQuota[] }) => put(`/admin/groups/${id}/access`, d),
  userAccessSave: (id: number, d: { grants: string[]; denies: string[] }) => put<AccessUserDetail>(`/admin/users/${id}/access`, d),
  userAccessDetail: (id: number) => get<AccessUserDetail>(`/admin/users/${id}/access`),
  // 系统更新
  updateCheck: () => get<UpdateCheck>('/admin/update/check'),
  updateStart: (version?: string) => post<{ started: boolean; target: string; mode: string }>('/admin/update/start', version ? { version } : {}),
  updateStatus: () => get<UpdateStatus>('/admin/update/status'),
  updateHistory: () => get<UpdateLog[]>('/admin/update/history'),
  transcodeProbe: () => get<TranscodeProbe>('/admin/transcode/probe'),
  // 存储内核 / Blob 管理
  blobOverview: () => get<BlobOverview>('/admin/blobs/overview'),
  blobList: (p: { policyId?: number; state?: string; keyword?: string; page?: number; size?: number }) => {
    const q = new URLSearchParams()
    if (p.policyId) q.set('policyId', String(p.policyId))
    if (p.state) q.set('state', p.state)
    if (p.keyword) q.set('keyword', p.keyword)
    q.set('page', String(p.page || 1))
    q.set('size', String(p.size || 20))
    return get<PageOut<BlobObjectRow>>(`/admin/blobs?${q.toString()}`)
  },
  blobDetail: (policyId: number, hash: string) => get<BlobDetail>(`/admin/blobs/detail?policyId=${policyId}&hash=${encodeURIComponent(hash)}`),
  blobVerify: (policyId?: number) => get<BlobVerifyReport>(`/admin/blobs/verify${policyId ? `?policyId=${policyId}` : ''}`),
  blobGC: (mode: 'due' | 'zero', policyId?: number) => post<BlobGCResult>('/admin/blobs/gc', policyId ? { mode, policyId } : { mode }),
}

// 分块上传
export const uploadApi = {
  init: (d: { policyId: number; parent: string; name: string; size: number; chunkSize: number; hash: string; strategy?: string }) =>
    post<UploadInit>('/upload/init', d),
  chunk: (sid: string, idx: number, data: ArrayBuffer | Blob) =>
    // 大分片在慢速网络下可能超过全局 60s 超时，分片请求不设超时
    api('PUT', `/upload/chunk/${sid}/${idx}`, data, { headers: { 'Content-Type': 'application/octet-stream' }, timeout: 0 }),
  complete: (sessionId: string) =>
    // 服务端异步合并：complete 只做状态跃迁立即返回，但远端 DB 慢时跃迁链路本身也可能超过 60s
    post<{ status: string; sessionId: string }>('/upload/complete', { sessionId }, { timeout: 180000 }),
  abort: (sid: string) => api('DELETE', `/upload/${sid}`),
  status: (sid: string) => get<UploadStatus>(`/upload/${sid}/status`)
}

// 站内用户共享
export const userShareApi = {
  users: () => get<User[]>('/users'),
  groups: () => get<{ id: number; name: string }[]>('/groups'),
  // targetType: user=指定用户 / group=用户组 / all=所有人（all 时 targetId=0）
  create: (d: { policyId: number; path: string; targetType: 'user' | 'group' | 'all'; targetId: number; perm: string }) => post<UserShareItem>('/usershares', d),
  mine: () => get<UserShareItem[]>('/usershares'),
  cancel: (id: number) => del(`/usershares/${id}`),
  withMe: () => get<UserShareItem[]>('/usershares/with-me'),
  info: (id: number) => get<UserShareInfo>(`/shared/${id}/info`),
  list: (id: number, rel: string) => get<{ items: SharedEntry[]; perm: string; name: string; rel: string }>(`/shared/${id}/list?rel=${encodeURIComponent(rel)}`),
  mkdir: (id: number, rel: string, name: string) => post(`/shared/${id}/mkdir`, { rel, name }),
  del: (id: number, rels: string[]) => post(`/shared/${id}/delete`, { rels }),
  // 小文件直传（单次 FormData）：无需分片、无需秒传判定的场景（如共享盘拖入小文件）
  upload: (id: number, rel: string, file: File) => {
    const fd = new FormData()
    fd.append('file', file)
    fd.append('rel', rel)
    return post('/shared/' + id + '/upload', fd)
  },
  // 共享盘分片上传：只有 init 需要共享上下文（rel = 共享内相对目录）；
  // 分片/完成/状态/取消复用 /upload/*（见 stores/transfer 的上传泵）
  uploadInit: (id: number, d: { rel: string; name: string; size: number; chunkSize: number; hash: string; strategy?: string; blockMd5s?: string[] }) =>
    post<{ instant: boolean; path?: string; skipped?: boolean; name?: string; sessionId?: string; chunkSize?: number; totalChunks?: number; received?: number[] }>(`/shared/${id}/upload/init`, d),
  rawUrl: (id: number, rel: string) => `/api/shared/${id}/raw?rel=${encodeURIComponent(rel)}&t=${getToken()}`,
  dlUrl: (id: number, rel: string) => `/api/shared/${id}/download?rel=${encodeURIComponent(rel)}&t=${getToken()}`
}

// img/video/iframe/a 标签无法带 Authorization 头，改用 ?t= 查询令牌
export function rawUrl(policyId: number, path: string) {
  return `/api/fs/raw?policyId=${policyId}&path=${encodeURIComponent(path)}&t=${getToken()}`
}
// 媒体内嵌封面（mp3/flac/ogg）：无封面时 404，由调用方 onerror 回退
export function coverUrl(policyId: number, path: string) {
  return `/api/fs/raw?policyId=${policyId}&path=${encodeURIComponent(path)}&cover=1&t=${getToken()}`
}
// B7 媒体预览边车（浏览器端上传时回填）：pvUrl 读取（不存在 404 由调用方降级），
// previewUpload 上传（video: sprite PNG + 元数据；audio: 波形 peaks）
export function pvUrl(policyId: number, path: string, want: 'json' | 'png') {
  return `/api/fs/raw?policyId=${policyId}&path=${encodeURIComponent(path)}&pv=${want}&t=${getToken()}`
}
export function previewUpload(policyId: number, path: string, meta: unknown, sprite?: Blob) {
  const fd = new FormData()
  fd.append('policyId', String(policyId))
  fd.append('path', path)
  fd.append('meta', JSON.stringify(meta))
  if (sprite) fd.append('sprite', sprite, 'sprite.png')
  return post('/fs/preview', fd)
}
export function downloadUrl(policyId: number, paths: string[]) {
  const q = paths.map(p => 'path=' + encodeURIComponent(p)).join('&')
  return `/api/fs/download?policyId=${policyId}&${q}&t=${getToken()}`
}

// ---- 终端（本地真实 shell / 远程 SSH + SFTP）----

export interface SshConnView {
  id: number; name: string; host: string; port: number
  username: string; authType: 'password' | 'key'
}
export interface SshConnInput {
  name: string; host: string; port: number; username: string
  authType: 'password' | 'key'; password?: string; privateKey?: string
}
export interface SftpEntry {
  name: string; type: 'dir' | 'file'; size: number; modTime: string; perm: string
}

export const termApi = {
  platform: () => get<{ os: string; shells: string[]; defaultShell: string }>('/terminal/platform'),
  conns: () => get<SshConnView[]>('/terminal/conns'),
  connSave: (d: SshConnInput) => post<SshConnView>('/terminal/conns', d),
  connUpdate: (id: number, d: SshConnInput) => put<SshConnView>(`/terminal/conns/${id}`, d),
  connDelete: (id: number) => del(`/terminal/conns/${id}`),
  connTest: (id: number) => post<{ ok: boolean; latencyMs: number; os: string }>(`/terminal/conns/${id}/test`),
  fsList: (connId: number, p: string) =>
    get<{ path: string; parent: string; entries: SftpEntry[] }>(
      `/terminal/fs/list?connId=${connId}&path=${encodeURIComponent(p)}`),
  fsOp: (d: { connId: number; op: 'mkdir' | 'delete' | 'rename' | 'move'; path: string; target?: string }) =>
    post('/terminal/fs/op', d),
  fsDownloadUrl: (connId: number, p: string) =>
    `/api/terminal/fs/download?connId=${connId}&path=${encodeURIComponent(p)}&t=${getToken()}`,
  // 原始字节流上传（XHR 以便上报进度）
  fsUpload: (connId: number, dir: string, name: string, data: Blob,
    overwrite: boolean, onProgress?: (pct: number) => void) =>
    new Promise<void>((resolve, reject) => {
      const xhr = new XMLHttpRequest()
      const url = `/api/terminal/fs/upload?connId=${connId}&path=${encodeURIComponent(dir)}` +
        `&name=${encodeURIComponent(name)}${overwrite ? '&overwrite=1' : ''}&t=${getToken()}`
      xhr.open('POST', url)
      xhr.setRequestHeader('Authorization', 'Bearer ' + (getToken() || ''))
      xhr.responseType = 'text'
      xhr.upload.onprogress = e => {
        if (e.lengthComputable && onProgress) onProgress(Math.round((e.loaded / e.total) * 100))
      }
      xhr.onload = () => {
        if (xhr.status === 401) { clearToken(); if (location.hash !== '#/login') location.hash = '#/login'; return reject(new Error('未登录')) }
        if (xhr.status >= 200 && xhr.status < 300) {
          try { const r = JSON.parse(xhr.responseText); if (r.code !== 0) return reject(new Error(r.msg)) } catch { /* ok */ }
          return resolve()
        }
        reject(new Error('上传失败（HTTP ' + xhr.status + '）'))
      }
      xhr.onerror = () => reject(new Error('网络错误'))
      xhr.send(data)
    })
}

/** 终端 WebSocket 地址（浏览器 WS 无法自定义头，令牌走 ?t=） */
export function termWsUrl(mode: 'local' | 'ssh', params: Record<string, string | number> = {}): string {
  const qs = new URLSearchParams({ mode, t: getToken() || '' })
  for (const [k, v] of Object.entries(params)) qs.set(k, String(v))
  const proto = location.protocol === 'https:' ? 'wss' : 'ws'
  return `${proto}://${location.host}/api/terminal/ws?${qs.toString()}`
}
