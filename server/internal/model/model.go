package model

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	gomysql "github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"

	"cloudpan/internal/apps"
)

var DB *gorm.DB

// ---- 用户体系 ----

type User struct {
	ID                 uint   `gorm:"primaryKey" json:"id"`
	Username           string `gorm:"size:64;uniqueIndex" json:"username"`
	PasswordHash       string `gorm:"size:128" json:"-"`
	WebdavPasswordHash string `gorm:"size:128" json:"-"`
	Nickname           string `gorm:"size:64" json:"nickname"`
	// Email 规范化后的登录保护/激活邮箱：NULL 表示未绑定（唯一索引允许多个 NULL，避免空串冲突）
	Email           *string `gorm:"size:255;uniqueIndex" json:"email,omitempty"`
	EmailVerified   bool    `gorm:"column:email_verified;default:false" json:"emailVerified"`
	Email2FAEnabled bool    `gorm:"column:email_2fa_enabled;default:false" json:"email2faEnabled"`
	Avatar          int     `gorm:"default:0" json:"avatar"`          // 头像色板索引
	Role            string  `gorm:"size:16;default:user" json:"role"` // admin | user
	GroupID         uint    `json:"groupId"`
	Disabled        bool    `gorm:"default:false" json:"disabled"`
	// 个人配额覆盖（MB）：<0 = 跟随所在用户组；0 = 不限量；>0 = 该用户专属上限
	QuotaMB int64 `gorm:"default:-1" json:"quotaMB"`
	// 权限版本：用户组/个人权限/管理员单独授权变化时递增，用于前端刷新与旧插件会话即时失效。
	PermVersion uint  `gorm:"default:0" json:"-"`
	UsedBytes   int64 `gorm:"default:0" json:"usedBytes"`
	// CloudUsedBytes 外挂云盘（百度/阿里/123/天翼）上传计入的配额分量；本地元数据对账不覆盖它
	CloudUsedBytes int64 `gorm:"default:0" json:"-"`
	// 令牌版本：改密/重置密码时自增，使该用户旧 JWT 立即失效（旧令牌内嵌旧版本号，中间件比对拒绝）
	TokenVer uint `gorm:"default:0" json:"-"`
	// A3 两步验证：TOTPSeed 存密封后的完整 otpauth:// URI（enc:v1: 前缀，密钥同站点敏感设置）；
	// TOTPRecovery 为恢复码 sha256 十六进制哈希的 JSON 数组（一次性，用后即删）
	TOTPSeed     string `gorm:"size:512" json:"-"`
	TOTPEnabled  bool   `gorm:"default:false" json:"totpEnabled"`
	TOTPRecovery string `gorm:"type:text" json:"-"`
	// C1 S3 网关凭据（每用户一组 SigV4 密钥）：S3Secret 密封存储（enc:v1），
	// 明文只在创建/轮换时展示一次；S3Scope = rw | ro（ro 令牌拒绝一切写）
	// S3Key 用指针：未配置存 NULL（MySQL 唯一索引允许多个 NULL），非空 key 仍由唯一索引保证不重复。
	// 曾用非空 string + uniqueIndex，默认 '' 全表只能一行 → 第二个无 S3 凭据的账号（guest/新建用户）建号必撞 1062
	S3Key       *string    `gorm:"size:32;uniqueIndex" json:"-"`
	S3Secret    string     `gorm:"size:256" json:"-"`
	S3Scope     string     `gorm:"size:8" json:"-"`
	S3CreatedAt *time.Time `json:"-"`
	CreatedAt   time.Time  `json:"createdAt"`
	LastLoginAt *time.Time `json:"lastLoginAt"`
}

type UserGroup struct {
	ID                 uint   `gorm:"primaryKey" json:"id"`
	Name               string `gorm:"size:64;uniqueIndex" json:"name"`
	QuotaMB            int64  `gorm:"default:10240" json:"quotaMB"` // -1 = 不限量
	AllowShare         bool   `gorm:"default:true" json:"allowShare"`
	AllowWebdav        bool   `gorm:"default:true" json:"allowWebdav"`
	AllowArchive       bool   `gorm:"default:true" json:"allowArchive"`
	AllowOffline       bool   `gorm:"default:false" json:"allowOffline"`
	ShareAllowDownload bool   `gorm:"default:true" json:"shareAllowDownload"`
	// ReadOnly 只读用户组：成员仅可查看/下载自己的盘，不能新建/上传/移动/删除（管理员豁免；不影响他人显式授予的可写共享）
	ReadOnly             bool      `gorm:"default:false" json:"readOnly"`
	DownloadSpeedKB      int64     `gorm:"default:0" json:"downloadSpeedKB"`      // 0 = 不限速
	RecycleRetentionDays int       `gorm:"default:0" json:"recycleRetentionDays"` // 回收站保留天数，0 = 永久
	KeepVersions         int       `gorm:"default:10" json:"keepVersions"`        // 每个文件保留的历史版本数，-1 = 不限
	VersionRetentionDays int       `gorm:"default:0" json:"versionRetentionDays"` // 版本保留天数，0 = 永久
	IsDefault            bool      `gorm:"default:false" json:"isDefault"`
	Remark               string    `gorm:"size:255" json:"remark"`
	CreatedAt            time.Time `json:"createdAt"`
}

// ---- 存储策略（借鉴 Cloudreve：固定列 + Options 包） ----

type Policy struct {
	ID        uint   `gorm:"primaryKey" json:"id"`
	Name      string `gorm:"size:64" json:"name"`
	Letter    string `gorm:"size:4;uniqueIndex" json:"letter"`     // 虚拟盘符 C/D/E.../云盘名
	Type      string `gorm:"size:16" json:"type"`                  // local | builtin | pan123 | aliyun | baidu | tianyi
	RootPath  string `gorm:"size:512" json:"rootPath"`             // 本地策略的物理根目录
	Options   string `gorm:"type:text" json:"-"`                   // JSON：云盘 token/密钥等
	Status    string `gorm:"size:16;default:active" json:"status"` // active | error | disabled
	StatusMsg string `gorm:"size:255" json:"statusMsg"`
	// ReadOnly 只读策略（内置资源库）：API 层全部写端点拒绝（handler 层 requirePolicyWritable），
	// 驱动层 LocalDriver.ReadOnly 为第二道防线（API 存在回收站/版本等物理操作路径）
	ReadOnly   bool  `gorm:"default:false" json:"readOnly"`
	UsageBytes int64 `gorm:"default:0" json:"usageBytes"`
	// QuotaBytes 分区标称大小（字节）：管理员挂载/编辑时设定；0=自动
	//（本地盘取根目录所在分区的真实大小 statfs，无需人工填写）
	QuotaBytes int64 `gorm:"default:0" json:"quotaBytes"`
	// TotalBytes 展示用总容量（按请求计算，不落库）：
	// 管理员视角 = QuotaBytes>0 取之，否则 statfs 真实分区大小；
	// 非管理员视角 = 本人生效配额（0=不限量）
	TotalBytes int64      `gorm:"-" json:"totalBytes"`
	UsageAt    *time.Time `json:"-"`
	CreatedBy  uint       `json:"createdBy"`
	CreatedAt  time.Time  `json:"createdAt"`
}

type PolicyOptions map[string]string

func (p *Policy) Opts() PolicyOptions {
	m := PolicyOptions{}
	_ = json.Unmarshal([]byte(p.Options), &m)
	return m
}

// ---- 本地对象存储与元数据文件树 ----
// 本地盘的数据真相由数据库元数据文件树（fs_nodes）+ 不可变 SHA-256 Blob（blob_objects / blob_refs）构成：
// 同一策略内相同内容只存一份物理对象，所有用户节点 / 历史版本仅通过引用共享，删除最后一个引用后才延迟 GC。

// FsNode 元数据文件树节点。PolicyID + OwnerID 定义一个用户的盘面命名空间；
// ParentID=0 表示该命名空间根目录；TrashedAt 非空表示节点在回收站中（仍保留 Blob 引用与用户配额）。
type FsNode struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	PolicyID  uint       `gorm:"index:idx_fsnode_lookup;index" json:"policyId"`
	OwnerID   uint       `gorm:"index:idx_fsnode_lookup;index" json:"ownerId"`
	ParentID  uint       `gorm:"index:idx_fsnode_lookup" json:"parentId"`
	Name      string     `gorm:"size:255;index:idx_fsnode_lookup" json:"name"`
	IsDir     bool       `gorm:"index" json:"isDir"`
	Size      int64      `json:"size"`
	BlobHash  string     `gorm:"size:64;index" json:"-"`
	Ext       string     `gorm:"size:32" json:"ext"`
	ModTime   time.Time  `json:"modTime"`
	TrashedAt *time.Time `gorm:"index" json:"-"`
	TrashedBy uint       `json:"-"`
	TrashRoot bool       `gorm:"index" json:"-"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
}

// BlobObject 不可变内容对象。主键为（策略, SHA-256）；物理文件位于 <策略根>/objects/<前2位>/<sha256>。
// RefCount 为 blob_refs 中引用该对象的行数；降到 0 后进入 gc_pending，宽限期到期且二次核对无引用才删物理对象。
type BlobObject struct {
	PolicyID  uint       `gorm:"primaryKey;autoIncrement:false" json:"policyId"`
	Hash      string     `gorm:"size:64;primaryKey" json:"hash"`
	Size      int64      `json:"size"`
	RefCount  int64      `gorm:"default:0" json:"refCount"`
	State     string     `gorm:"size:16;default:active;index" json:"state"` // active | gc_pending
	GCAfter   *time.Time `gorm:"index" json:"-"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
}

// BlobRef 对象引用台账：当前节点（node）与历史版本（version）各占一行。
// 节点进入回收站仍保留引用；永久删除/清理版本时才释放引用。
type BlobRef struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	PolicyID  uint      `gorm:"index;index:idx_blobref_hash,priority:1" json:"policyId"`
	Hash      string    `gorm:"size:64;index;index:idx_blobref_hash,priority:2" json:"hash"`
	RefType   string    `gorm:"size:16;uniqueIndex:idx_blobref_target" json:"refType"` // node | version
	RefID     uint      `gorm:"uniqueIndex:idx_blobref_target" json:"refId"`
	OwnerID   uint      `gorm:"index" json:"ownerId"`
	CreatedAt time.Time `json:"createdAt"`
}

// ---- 分块上传会话（断点续传） ----

type UploadSession struct {
	ID     string `gorm:"size:40;primaryKey" json:"id"`
	UserID uint   `gorm:"index" json:"userId"` // 活跃会话计数/会话归属查询按 user_id 过滤
	// OwnerID 落盘属主：共享盘上传（写入共享创建者的目录）= 共享创建者 ID；
	// 0 = 普通上传，落盘属主就是 UserID 本人。合并时按它解析存储驱动与配额。
	OwnerID     uint   `json:"ownerId"`
	PolicyID    uint   `json:"policyId"`
	ParentPath  string `gorm:"size:512" json:"parentPath"`
	Name        string `gorm:"size:255" json:"name"`
	Size        int64  `json:"size"`
	ChunkSize   int64  `json:"chunkSize"`
	TotalChunks int    `json:"totalChunks"`
	Hash        string `gorm:"size:64" json:"hash"`                     // 客户端预计算的 sha256，可为空
	Received    string `gorm:"type:text" json:"received"`               // JSON []int 已收分片
	Status      string `gorm:"size:16;default:uploading" json:"status"` // uploading | merging | completed | aborted
	Error       string `gorm:"size:512" json:"error"`                   // 异步合并/校验失败原因
	// ShareToken：文件收集分享（CollectOnly）的匿名上传会话绑定——非空即该会话
	// 由分享链接匿名访客发起，落盘属主为分享创建者（UserID），凭 token+提取码校验
	ShareToken string    `gorm:"size:40;index" json:"shareToken"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

func (s *UploadSession) ReceivedList() []int {
	var l []int
	_ = json.Unmarshal([]byte(s.Received), &l)
	return l
}

// ---- 分享 ----

type Share struct {
	ID              uint       `gorm:"primaryKey" json:"id"`
	UserID          uint       `json:"userId"`
	PolicyID        uint       `json:"policyId"`
	Path            string     `gorm:"size:512" json:"path"`
	Name            string     `gorm:"size:255" json:"name"`
	IsDir           bool       `json:"isDir"`
	Token           string     `gorm:"size:40;uniqueIndex" json:"token"`
	PasswordHash    string     `gorm:"size:128" json:"-"` // 空 = 无密码
	ExpiresAt       *time.Time `json:"expiresAt"`
	RemainDownloads int        `gorm:"default:-1" json:"remainDownloads"` // -1 = 不限
	PreviewEnabled  bool       `gorm:"default:true" json:"previewEnabled"`
	AllowDownload   bool       `gorm:"default:true" json:"allowDownload"`
	// AllowEdit 分享访客可否在线编辑（ONLYOFFICE 编辑器 edit 权限）；默认开，
	// 与 Cloudreve 分享模式一致：任何人打开分享链接都能在线编辑，保存走创建者目录并归档旧版本
	AllowEdit bool `gorm:"default:true" json:"allowEdit"`
	// CollectOnly 文件收集模式（借鉴 Cloudreve 收集表单）：分享必须是目录。
	// 访客打开链接只能上传（匿名分片上传，落盘到创建者目录），看不到任何已有文件、
	// 不能下载/预览——"只进不出"的作业/素材收集口。
	CollectOnly bool `gorm:"default:false" json:"collectOnly"`
	// Encrypted 端到端加密分享（客户端加密，服务端只存密文）：
	// 属主在浏览器里用 PBKDF2(提取码 + EncSalt) 派生 AES 密钥，把分享文件逐个加密后
	// 上传到 DataDir/sharedata/<token>/；服务端永远接触不到明文。
	// 加密分享必须设提取码（兼作解密密钥），且强制不允许在线编辑/转存（服务端无法解密）
	Encrypted bool      `json:"encrypted"`
	EncSalt   string    `gorm:"size:64" json:"encSalt"` // base64(16B) 随机盐（可公开，仅参与密钥派生）
	Views     int64     `gorm:"default:0" json:"views"`
	Downloads int64     `gorm:"default:0" json:"downloads"`
	CreatedAt time.Time `json:"createdAt"`
}

func (s *Share) Available() bool {
	if s.ExpiresAt != nil && time.Now().After(*s.ExpiresAt) {
		return false
	}
	if s.RemainDownloads == 0 {
		return false
	}
	return true
}

// ---- 回收站 / 收藏 ----

type RecycleItem struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	UserID       uint      `gorm:"index" json:"userId"`  // 删除者（回收站归属）；RecycleList 按 user_id 查
	OwnerID      uint      `gorm:"index" json:"ownerId"` // 文件属主；0=历史记录，退款时回退 UserID
	PolicyID     uint      `json:"policyId"`
	NodeID       uint      `gorm:"index" json:"-"`     // 本地盘被删除的元数据子树根节点（恢复/永久删除按它定位）
	RemotePath   string    `gorm:"size:1024" json:"-"` // 外部云盘应用级回收目录中的真实路径（空=本地节点回收项）
	OrigParentID uint      `json:"-"`                  // 删除前所在父目录节点 ID（0=用户根目录）
	OrigPath     string    `gorm:"size:512" json:"origPath"`
	Name         string    `gorm:"size:255" json:"name"`
	IsDir        bool      `json:"isDir"`
	Size         int64     `json:"size"`
	DeletedAt    time.Time `json:"deletedAt"`
}

type UserStar struct {
	ID       uint   `gorm:"primaryKey" json:"id"`
	UserID   uint   `gorm:"index:idx_userstar_up" json:"userId"`   // /fs/list 每次列目录都查收藏标记
	PolicyID uint   `gorm:"index:idx_userstar_up" json:"policyId"` // (user_id, policy_id) 复合索引
	Path     string `gorm:"size:512" json:"path"`
	Name     string `gorm:"size:255" json:"name"`
	// IsDir 收藏对象是目录还是文件：0 存量数据全是目录；文件收藏点击后进所在目录并选中该文件
	IsDir     bool      `gorm:"default:true" json:"isDir"`
	CreatedAt time.Time `json:"createdAt"`
}

// ---- 标签（用户自定义颜色标签，跨存储策略标注目录/文件） ----

// FileTag 用户自定义标签：名称 + 颜色（#rrggbb），仅本人可见
type FileTag struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	UserID    uint      `gorm:"index" json:"userId"`
	Name      string    `gorm:"size:64" json:"name"`
	Color     string    `gorm:"size:16;default:#3b91d8" json:"color"`
	CreatedAt time.Time `json:"createdAt"`
}

// FileTagging 标签 ↔ 路径关联（Name/IsDir 冗余存储：聚合视图无需回源驱动取元数据）
type FileTagging struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	TagID     uint      `gorm:"index" json:"tagId"`
	UserID    uint      `gorm:"index:idx_tagging_obj" json:"userId"`
	PolicyID  uint      `gorm:"index:idx_tagging_obj" json:"policyId"`
	Path      string    `gorm:"size:512;index:idx_tagging_obj" json:"path"`
	Name      string    `gorm:"size:255" json:"name"`
	IsDir     bool      `json:"isDir"`
	CreatedAt time.Time `json:"createdAt"`
}

// ---- 最近打开（资源管理器「最近使用」聚合视图） ----

// RecentOpen 每用户每路径一条（重复打开刷新时间），全表按用户裁剪到最近 N 条
type RecentOpen struct {
	ID       uint      `gorm:"primaryKey" json:"id"`
	UserID   uint      `gorm:"uniqueIndex:idx_recent_obj" json:"userId"`
	PolicyID uint      `gorm:"uniqueIndex:idx_recent_obj" json:"policyId"`
	Path     string    `gorm:"size:512;uniqueIndex:idx_recent_obj" json:"path"`
	Name     string    `gorm:"size:255" json:"name"`
	IsDir    bool      `json:"isDir"`
	OpenedAt time.Time `gorm:"index" json:"openedAt"`
}

// ---- API 令牌（可撤销、带作用域与有效期的第三方访问凭据） ----

// ApiToken 应用专用令牌：库内只存 SHA-256（泄露库不泄露令牌本体），
// 明文仅在创建时返回一次。Scopes：rw=完整读写（默认）；ro=只读（拒绝写方法）。
// 与 JWT 的区别：长期有效、可单独撤销、可设过期；改密（TokenVer+1）不影响令牌。
type ApiToken struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	UserID     uint       `gorm:"index" json:"userId"`
	Name       string     `gorm:"size:64" json:"name"`
	KeyHash    string     `gorm:"size:64;uniqueIndex" json:"-"`
	Prefix     string     `gorm:"size:16" json:"prefix"`            // 展示用前缀（cpt_xxxx…）
	Scopes     string     `gorm:"size:16;default:rw" json:"scopes"` // rw | ro
	ExpiresAt  *time.Time `json:"expiresAt"`                        // nil = 永不过期
	LastUsedAt *time.Time `json:"lastUsedAt"`
	CreatedAt  time.Time  `json:"createdAt"`
}

// ---- 刷新令牌台账（单次使用轮换 + 重用检测）----

// RefreshToken 每签发一枚 refresh token 落一行：jti 放在 refresh JWT 的
// RegisteredClaims.ID（标准字段）。换新令牌时把旧行标记 UsedAt（单次使用）；
// 已用 jti 再次出现 = 令牌被盗信号，触发全量注销（TokenVer+1 + 清行）。
// 过期行在下次签发时顺带清理；单用户未用行数封顶，防共享账号高频登录膨胀。
type RefreshToken struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	UserID    uint       `gorm:"index" json:"userId"`
	JTI       string     `gorm:"size:64;uniqueIndex" json:"-"`
	ExpiresAt time.Time  `gorm:"index" json:"expiresAt"`
	UsedAt    *time.Time `json:"usedAt"`
	CreatedAt time.Time  `json:"createdAt"`
}

// FileText 文本文件内容索引（全文检索用，懒索引）：搜索「内容」时按需把本地盘的
// 文本类小文件读出来入库；命中判定靠 (hash 变、缺行) 触发重索引，查询走 LIKE
// （语料有限，够用；MySQL ngram 全文索引留作后续升级空间）。
// 只索引本地盘——云盘内容读取要走外部 API，代价不可控。
type FileText struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	UserID    uint      `gorm:"index" json:"userId"`
	PolicyID  uint      `gorm:"uniqueIndex:idx_ft_obj" json:"policyId"`
	Path      string    `gorm:"size:512;uniqueIndex:idx_ft_obj" json:"path"`
	Name      string    `gorm:"size:255" json:"name"`
	Ext       string    `gorm:"size:16" json:"ext"`
	Size      int64     `json:"size"`                   // 原文件字节数
	ModTime   int64     `json:"-"`                      // 原文件修改时间（unix ms）：size+modtime 一致即内容未变
	Text      string    `gorm:"type:longtext" json:"-"` // 截断后的正文（上限 256KB）
	IndexedAt time.Time `json:"indexedAt"`
}

// UserShare 站内用户共享：把目录共享给指定用户/用户组/所有注册用户（ro 只读 / rw 可写）
type UserShare struct {
	ID      uint `gorm:"primaryKey" json:"id"`
	OwnerID uint `gorm:"index" json:"ownerId"`
	// TargetType: user=指定用户（TargetID=用户ID）；group=用户组（TargetID=组ID）；all=所有注册账号（TargetID=0）
	TargetType string `gorm:"size:8;default:user;index" json:"targetType"`
	TargetID   uint   `gorm:"index" json:"targetId"`
	PolicyID   uint   `json:"policyId"`
	Path       string `gorm:"size:512" json:"path"`
	Name       string `gorm:"size:255" json:"name"`
	Perm       string `gorm:"size:4;default:ro" json:"perm"` // ro | rw
	// 访问计数（共享审计展示用）：List/Raw 计浏览，Download 计下载
	Views     int64     `gorm:"default:0" json:"views"`
	Downloads int64     `gorm:"default:0" json:"downloads"`
	CreatedAt time.Time `json:"createdAt"`
}

// FileVersion 文件版本管理：保存文件的每个历史版本，支持恢复
type FileVersion struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	UserID    uint      `gorm:"index" json:"userId"`
	PolicyID  uint      `gorm:"index" json:"policyId"`
	NodeID    uint      `gorm:"index" json:"-"`       // 文件元数据节点 ID：重命名/移动后版本自动跟随
	Path      string    `gorm:"size:512" json:"path"` // 创建版本时的路径（展示用）
	Version   int       `json:"version"`              // 版本号，从1开始
	Size      int64     `json:"size"`
	BlobHash  string    `gorm:"size:64;index" json:"-"` // 历史版本内容在 BlobStore 中的 SHA-256
	Ext       string    `json:"ext"`
	Operator  string    `gorm:"size:64" json:"operator"` // 操作者用户名
	CreatedAt time.Time `json:"createdAt"`
}

// ---- 任务队列 / 离线下载 ----

type Task struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	UserID    uint      `gorm:"index" json:"userId"`                  // TaskList 按 user_id 过滤
	Type      string    `gorm:"size:24" json:"type"`                  // offline | compress | decompress | transfer
	Status    string    `gorm:"size:16;default:queued" json:"status"` // queued|processing|error|canceled|finished
	Progress  int       `json:"progress"`                             // 0-100
	Error     string    `gorm:"size:512" json:"error"`
	Props     string    `gorm:"type:text" json:"props"` // JSON 各类型私有字段
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// ---- 系统版本更新记录（管理台「系统更新」）----

type UpdateLog struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	From      string    `gorm:"size:64" json:"from"`
	To        string    `gorm:"size:64" json:"to"`
	URL       string    `gorm:"size:512" json:"url"`
	Mode      string    `gorm:"size:16" json:"mode"` // binary | source
	Bytes     int64     `json:"bytes"`
	Status    string    `gorm:"size:16" json:"status"` // running | success | failed | rolled_back
	Error     string    `gorm:"size:512" json:"error"`
	CreatedAt time.Time `json:"createdAt"`
}

// ---- 站内通知（每用户最多保留 200 条，由 emitter 负责裁剪） ----

const (
	NotificationAudienceUser  = "user"  // 仅接收者本人可见
	NotificationAudienceAdmin = "admin" // 管理员专属通知（接收者仍为具体管理员账号）
)

type Notification struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	UserID    uint      `gorm:"index;not null" json:"userId"`
	Audience  string    `gorm:"size:16;index;default:user" json:"audience"` // user | admin
	Type      string    `gorm:"size:24" json:"type"`                        // task | quota | system
	Title     string    `gorm:"size:128" json:"title"`
	Content   string    `gorm:"size:512" json:"content"`
	RefID     uint      `json:"refId"` // 关联对象 ID（如任务 ID）
	Read      bool      `gorm:"default:false" json:"read"`
	Cleared   bool      `gorm:"default:false" json:"cleared"` // 软清除：从用户通知中心隐藏，数据保留供管理员审计
	CreatedAt time.Time `json:"createdAt"`
}

// ---- 站点/用户设置、审计 ----

type UserSetting struct {
	ID     uint   `gorm:"primaryKey" json:"id"`
	UserID uint   `gorm:"index" json:"userId"`
	Key    string `gorm:"size:64;index" json:"key"`
	Value  string `gorm:"type:text" json:"value"`
}

// Webhook B16 文件事件外发钩子。UserID=0 为全局钩子（管理员配置，对所有用户生效）
type Webhook struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	UserID    uint      `gorm:"index" json:"userId"`
	Name      string    `gorm:"size:100" json:"name"`
	URL       string    `gorm:"size:512" json:"url"`
	Secret    string    `gorm:"size:128" json:"secret"`
	Events    string    `gorm:"size:255" json:"events"`    // JSON 数组；空 = 全部事件
	PathRegex string    `gorm:"size:255" json:"pathRegex"` // 路径过滤正则；空 = 不过滤
	Enabled   bool      `gorm:"default:true" json:"enabled"`
	CreatedAt time.Time `json:"createdAt"`
}

// WebhookDelivery 持久化投递队列（重启续投）：pending → delivered / failed
type WebhookDelivery struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	HookID    uint      `gorm:"index" json:"hookId"`
	Payload   string    `gorm:"type:text" json:"payload"`
	Attempts  int       `json:"attempts"`
	NextTry   time.Time `gorm:"index" json:"nextTry"`
	Status    string    `gorm:"size:16;index" json:"status"` // pending | delivered | failed
	LastError string    `gorm:"size:512" json:"lastError"`
	CreatedAt time.Time `json:"createdAt"`
}

// PushSub B9 Web Push 订阅（每用户多条：手机/桌面/多浏览器）
type PushSub struct {
	ID        uint   `gorm:"primaryKey"`
	UserID    uint   `gorm:"uniqueIndex:idx_pushsub;index"`
	Endpoint  string `gorm:"uniqueIndex:idx_pushsub;size:512"`
	P256dh    string `gorm:"size:128"`
	Auth      string `gorm:"size:64"`
	CreatedAt time.Time
}

// PhotoExif C3 照片拍摄时间缓存（EXIF DateTimeOriginal，回退 DateTime）。
// ShotTime 为 EXIF 原始串；空表示无 EXIF，前端回落文件 mtime。
// 唯一键必须含 UserID：本地盘策略的虚拟路径按用户隔离，同一路径属不同用户是不同文件。
type PhotoExif struct {
	ID       uint   `gorm:"primaryKey"`
	UserID   uint   `gorm:"uniqueIndex:idx_pex;index"`
	PolicyID uint   `gorm:"uniqueIndex:idx_pex"`
	Path     string `gorm:"uniqueIndex:idx_pex;size:512"`
	Size     int64
	ModTime  int64
	ShotTime string `gorm:"size:32"`
}

type SiteSetting struct {
	Key   string `gorm:"size:64;primaryKey" json:"key"`
	Value string `gorm:"type:text" json:"value"`
}

type AuditLog struct {
	ID             uint      `gorm:"primaryKey" json:"id"`
	UserID         uint      `gorm:"index:idx_audit_user_time" json:"userId"`
	Username       string    `gorm:"size:64" json:"username"`
	Category       string    `gorm:"size:24;index" json:"category"` // file/open/app/plugin/share/auth/settings/admin/system
	Action         string    `gorm:"size:48;index" json:"action"`   // 标准动作码，如 file.open_dir / file.copy / file.delete / app.open
	Detail         string    `gorm:"size:1024" json:"detail"`
	TargetType     string    `gorm:"size:24" json:"targetType"`
	PolicyID       uint      `gorm:"index" json:"policyId"`
	PolicyName     string    `gorm:"size:128" json:"policyName"`
	Path           string    `gorm:"size:1024" json:"path"`
	DestPolicyID   uint      `json:"destPolicyId"`
	DestPolicyName string    `gorm:"size:128" json:"destPolicyName"`
	DestPath       string    `gorm:"size:1024" json:"destPath"`
	ItemCount      int       `json:"itemCount"`
	SizeBytes      int64     `json:"sizeBytes"`
	Status         string    `gorm:"size:16;index;default:success" json:"status"` // success|failed|cancelled|running
	Error          string    `gorm:"size:1024" json:"error"`
	DurationMs     int64     `json:"durationMs"`
	TaskID         string    `gorm:"size:64;index" json:"taskId"`
	TaskKind       string    `gorm:"size:24" json:"taskKind"`
	Source         string    `gorm:"size:16" json:"source"` // desktop|mobile|plugin|web|server
	Meta           string    `gorm:"type:text" json:"meta"`
	IP             string    `gorm:"size:64" json:"ip"`
	CreatedAt      time.Time `gorm:"index:idx_audit_user_time" json:"createdAt"`
}

// SystemApp 站点级功能开关（应用中心）。管理员可启停，前端入口与路由门控随之联动
type SystemApp struct {
	Key       string    `gorm:"size:64;primaryKey" json:"key"`
	Enabled   bool      `gorm:"default:true" json:"enabled"`
	Version   string    `gorm:"size:32" json:"version"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// ---- 初始化 ----

func hashPwd(pwd string) string {
	b, _ := bcrypt.GenerateFromPassword([]byte(pwd), bcrypt.DefaultCost)
	return string(b)
}

func randomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// dbType 当前数据库类型（sqlite | mysql），供启动日志与排查参考
var dbType string

// DbType 返回当前使用的数据库类型
func DbType() string { return dbType }

// openMySQL 按环境变量建立 MySQL 8 连接：
// CP_MYSQL_HOST / CP_MYSQL_PORT / CP_MYSQL_USER / CP_MYSQL_PASSWORD / CP_MYSQL_NAME，
// CP_MYSQL_DSN 提供时优先（完整 DSN 覆盖单项配置）。
// 用 go-sql-driver 的 Config 结构化构造 DSN，避免手工拼接对密码特殊字符转义出错。
func openMySQL(logCfg logger.Interface) (*gorm.DB, error) {
	if dsn := strings.TrimSpace(os.Getenv("CP_MYSQL_DSN")); dsn != "" {
		return gorm.Open(gormmysql.Open(dsn), &gorm.Config{Logger: logCfg})
	}
	host := os.Getenv("CP_MYSQL_HOST")
	if host == "" {
		host = "127.0.0.1"
	}
	port := os.Getenv("CP_MYSQL_PORT")
	if port == "" {
		port = "3306"
	}
	user := os.Getenv("CP_MYSQL_USER")
	pass := os.Getenv("CP_MYSQL_PASSWORD")
	name := os.Getenv("CP_MYSQL_NAME")
	if name == "" {
		name = "cloudpan"
	}
	cfg := gomysql.Config{
		User:                 user,
		Passwd:               pass,
		Net:                  "tcp",
		Addr:                 host + ":" + port,
		DBName:               name,
		Collation:            "utf8mb4_unicode_ci",
		Params:               map[string]string{"charset": "utf8mb4"},
		ParseTime:            true,
		Loc:                  time.Local,
		Timeout:              10 * time.Second,
		ReadTimeout:          60 * time.Second,
		WriteTimeout:         60 * time.Second,
		AllowNativePasswords: true,
	}
	return gorm.Open(gormmysql.New(gormmysql.Config{DSN: cfg.FormatDSN()}), &gorm.Config{Logger: logCfg})
}

func InitDB(dataDir string) {
	logCfg := logger.New(log.New(os.Stdout, "\r\n", log.LstdFlags), logger.Config{LogLevel: logger.Warn, IgnoreRecordNotFoundError: true})
	var db *gorm.DB
	var err error
	dbType = strings.ToLower(strings.TrimSpace(os.Getenv("CP_DB")))
	if dbType == "" {
		dbType = "sqlite"
	}
	if dbType == "mysql" {
		db, err = openMySQL(logCfg)
		if err == nil {
			// MySQL 连接池：网盘是长驻高并发 IO 型负载，池太小会排队
			if sqlDB, e := db.DB(); e == nil {
				sqlDB.SetMaxOpenConns(50)
				sqlDB.SetMaxIdleConns(10)
				sqlDB.SetConnMaxLifetime(time.Hour)
			}
		}
	} else {
		db, err = gorm.Open(sqlite.Open(filepath.Join(dataDir, "cloudpan.db")+"?_txlock=immediate&_pragma=journal_mode(WAL)&_pragma=busy_timeout(15000)"), &gorm.Config{Logger: logCfg})
	}
	if err != nil {
		log.Fatalf("打开数据库失败(db=%s): %v", dbType, err)
	}
	DB = db
	log.Printf("[CloudPan] 数据库类型: %s", dbType)
	// quota_mb 列首次新增时，SQLite 会把存量行填 0（=不限量），必须回填 -1（=随组）
	quotaColNew := !DB.Migrator().HasColumn(&User{}, "quota_mb")
	cloudUsedColNew := !DB.Migrator().HasColumn(&User{}, "cloud_used_bytes")
	policyUsageNew := !DB.Migrator().HasTable(&PolicyUsage{})
	groupPolicyQuotaNew := !DB.Migrator().HasColumn(&GroupPolicyAccess{}, "quota_mode")
	if err := DB.AutoMigrate(&User{}, &UserGroup{}, &Policy{}, &FsNode{}, &BlobObject{}, &BlobRef{}, &UploadSession{}, &Share{}, &RecycleItem{}, &UserStar{}, &UserShare{}, &FileVersion{}, &Task{}, &UpdateLog{}, &Notification{}, &UserSetting{}, &SiteSetting{}, &AuditLog{}, &SystemApp{},
		&FileTag{}, &FileTagging{}, &RecentOpen{}, &ApiToken{}, &FileText{},
		&Webhook{}, &WebhookDelivery{}, &PhotoExif{}, &PushSub{}, &RefreshToken{},
		&AppRelease{}, &AppInstallation{}, &AppSession{}, &PluginConfig{}, &GroupPolicyAccess{}, &GroupAppAccess{}, &UserAppException{}, &PolicyUsage{}, &EmailCode{}); err != nil {
		log.Fatalf("建表失败: %v", err)
	}
	if groupPolicyQuotaNew {
		// GORM 给 SQLite 新增非空字符串列时默认可能为空串，统一回填 default。
		DB.Model(&GroupPolicyAccess{}).Where("quota_mode IS NULL OR quota_mode = ''").UpdateColumn("quota_mode", "default")
	}
	// 存量通知没有受众字段：全部按「仅本人可见」的历史语义回填。
	if err := DB.Model(&Notification{}).Where("audience IS NULL OR audience = ''").UpdateColumn("audience", NotificationAudienceUser).Error; err != nil {
		log.Printf("[CloudPan] 回填通知受众失败: %v", err)
	}
	cleanupLegacySchema()
	if cloudUsedColNew {
		backfillCloudUsageOnMigration()
	}
	if quotaColNew {
		DB.Model(&User{}).Where("quota_mb IS NULL OR quota_mb = 0").UpdateColumn("quota_mb", -1)
	}
	seed(dataDir)
	MigrateAccess(dataDir)
	MigrateTasksAccess()
	if policyUsageNew {
		backfillPolicyUsageOnMigration()
	}
}

// backfillPolicyUsageOnMigration 首次建立分盘用量台账时，从 FsNode 精确回填本地策略，
// 并对只有一个外挂云盘策略的账号归集旧 cloud_used_bytes；多外挂盘由启动后的远端目录对账补齐。
func backfillPolicyUsageOnMigration() {
	type aggRow struct {
		PolicyID uint
		OwnerID  uint
		Used     int64
	}
	var rows []aggRow
	if err := DB.Model(&FsNode{}).
		Select("policy_id, owner_id, COALESCE(SUM(size),0) AS used").
		Where("is_dir = ? AND owner_id > 0", false).
		Group("policy_id, owner_id").Scan(&rows).Error; err != nil {
		log.Printf("[quota] 回填本地分盘台账失败: %v", err)
		return
	}
	for _, r := range rows {
		DB.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}, {Name: "policy_id"}},
			DoUpdates: clause.Assignments(map[string]interface{}{"used_bytes": r.Used, "updated_at": time.Now()}),
		}).Create(&PolicyUsage{UserID: r.OwnerID, PolicyID: r.PolicyID, UsedBytes: r.Used, UpdatedAt: time.Now()})
	}
	var remotePols []Policy
	DB.Where("type NOT IN ?", []string{"local", "builtin"}).Find(&remotePols)
	if len(remotePols) == 1 {
		var users []User
		DB.Where("cloud_used_bytes > 0").Find(&users)
		for _, u := range users {
			DB.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "user_id"}, {Name: "policy_id"}},
				DoUpdates: clause.Assignments(map[string]interface{}{"used_bytes": u.CloudUsedBytes, "updated_at": time.Now()}),
			}).Create(&PolicyUsage{UserID: u.ID, PolicyID: remotePols[0].ID, UsedBytes: u.CloudUsedBytes, UpdatedAt: time.Now()})
		}
	} else if len(remotePols) > 1 {
		log.Printf("[quota] 检测到 %d 个外挂云盘策略，存量云盘用量将在启动对账时按用户目录重新归集", len(remotePols))
	}
	// 重新汇总 users.used_bytes 与 cloud_used_bytes，保证台账是唯一权威口径。
	var users []User
	DB.Find(&users)
	localSet := map[uint]bool{}
	var localPols []Policy
	DB.Where("type IN ?", []string{"local", "builtin"}).Find(&localPols)
	for _, p := range localPols {
		localSet[p.ID] = true
	}
	for _, u := range users {
		var us []PolicyUsage
		DB.Where("user_id = ?", u.ID).Find(&us)
		var total, cloud int64
		for _, r := range us {
			total += r.UsedBytes
			if !localSet[r.PolicyID] {
				cloud += r.UsedBytes
			}
		}
		DB.Model(&User{}).Where("id = ?", u.ID).UpdateColumns(map[string]interface{}{"used_bytes": total, "cloud_used_bytes": cloud})
	}
}

// cleanupLegacySchema 删除旧本地存储（POSIX 目录树 + 硬链接秒传）遗留的无用表与列。
// 首次升级到 Blob 内核时，旧版本/回收站记录在旧物理目录清空/导入前已不可用，一并清理；
// 所有步骤均幂等，失败只记录日志不阻断启动（下次启动继续清理）。
// backfillCloudUsageOnMigration 首次新增 cloud_used_bytes 时，从旧 used_bytes 中拆出外挂云盘占用，
// 防止新内核本地对账（localLogical + cloud_used_bytes）把历史云盘占用覆盖为 0。
// 仅执行一次（列首次创建时），以旧本地 POSIX 目录实际计费口径（跳过 .versions/.assembling 等）反推云盘分量。
func backfillCloudUsageOnMigration() {
	var pols []Policy
	if err := DB.Where("type = ?", "local").Find(&pols).Error; err != nil || len(pols) == 0 {
		return
	}
	var users []User
	if err := DB.Find(&users).Error; err != nil {
		return
	}
	var settings []UserSetting
	DB.Where("`key` = ?", "local_dir").Find(&settings)
	dirByUser := map[uint]string{}
	for _, s := range settings {
		dirByUser[s.UserID] = strings.TrimSpace(s.Value)
	}
	for i := range users {
		u := &users[i]
		if u.CloudUsedBytes != 0 || u.UsedBytes <= 0 {
			continue
		}
		ud := dirByUser[u.ID]
		if ud == "" {
			if isSafeLegacyModelDir(u.Username) {
				ud = u.Username
			} else {
				ud = "user_" + strconv.FormatUint(uint64(u.ID), 10)
			}
		}
		if ud == "." || ud == ".." || strings.ContainsAny(ud, `/\`) {
			continue
		}
		var localBytes int64
		for j := range pols {
			if strings.TrimSpace(pols[j].RootPath) == "" {
				continue
			}
			localBytes += walkLegacyLocalUsage(filepath.Join(pols[j].RootPath, ud))
		}
		cloudUsed := u.UsedBytes - localBytes
		if cloudUsed < 0 {
			cloudUsed = 0
		}
		if cloudUsed > 0 {
			_ = DB.Model(&User{}).Where("id = ?", u.ID).UpdateColumn("cloud_used_bytes", cloudUsed).Error
		}
	}
}

func isSafeLegacyModelDir(s string) bool {
	if len(s) < 2 || len(s) > 32 {
		return false
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

func walkLegacyLocalUsage(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			n := d.Name()
			if p != root && (n == ".versions" || n == ".assembling" || n == "objects" || n == ".cloudpan_trash") {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() && !strings.HasPrefix(d.Name(), ".cloudpan-op-") {
			if fi, e := d.Info(); e == nil {
				total += fi.Size()
			}
		}
		return nil
	})
	return total
}

func cleanupLegacySchema() {
	if DB.Migrator().HasIndex(&BlobRef{}, "idx_blobref_owner") {
		_ = DB.Migrator().DropIndex(&BlobRef{}, "idx_blobref_owner")
	}
	for _, tbl := range []string{"file_hashes", "file_hash_copies"} {
		if DB.Migrator().HasTable(tbl) {
			if err := DB.Exec("DROP TABLE IF EXISTS " + tbl).Error; err != nil {
				log.Printf("[CloudPan] 清理旧表 %s 失败: %v", tbl, err)
			}
		}
	}
	// 旧版本行没有 NodeID/BlobHash，无法关联新元数据文件树
	if DB.Migrator().HasColumn(&FileVersion{}, "physical_path") {
		_ = DB.Migrator().DropColumn(&FileVersion{}, "physical_path")
	}
	_ = DB.Where("node_id = 0 OR blob_hash = ''").Delete(&FileVersion{}).Error
	if DB.Migrator().HasColumn(&RecycleItem{}, "trash_path") {
		_ = DB.Migrator().DropColumn(&RecycleItem{}, "trash_path")
	}
	// 只清理旧本地回收记录（无节点也无云盘回收路径）；保留外部云盘应用级回收项。
	_ = DB.Where("node_id = 0 AND (remote_path = '' OR remote_path IS NULL)").Delete(&RecycleItem{}).Error
}

// GuestUsername 游客共享账号的系统用户名。该账号由系统托管（随机密码不可知、
// 仅经 /auth/guest 登录、多访客共用一个身份），不允许任何自管理操作——
// 由 middleware.GuestReadOnly 统一兜底拦截（详见该文件注释）。
const GuestUsername = "guest"

// IsGuestUser 判断是否为游客共享账号
func IsGuestUser(u *User) bool { return u != nil && u.Username == GuestUsername }

// visitorGroupSyncedKey site_settings 中的标记键：访客组标准画像已同步过一次，
// 值为访客组 ID。存在且与当前访客组一致时，seed() 不再覆盖该组任何字段。
const visitorGroupSyncedKey = "visitor_group_synced"

// visitorGroupID 解析访客组 ID：优先取同步标记（稳定，组改名也不受影响），
// 无标记的存量部署回退按组名查找。找不到返回 0。
func visitorGroupID() uint {
	var m SiteSetting
	if err := DB.Where("`key` = ?", visitorGroupSyncedKey).First(&m).Error; err == nil && m.Value != "" {
		// 标记值必须是合法整数，并用显式 id 条件查询；GORM 的 First(&g, "2")
		// 会把数字字符串当作主键 IN 列表，历史上曾导致陈旧标记误判（见访问迁移）。
		if id, perr := strconv.ParseUint(strings.TrimSpace(m.Value), 10, 64); perr == nil && id != 0 {
			var g UserGroup
			if err := DB.Where("id = ?", uint(id)).First(&g).Error; err == nil {
				return g.ID
			}
		}
	}
	// 存量部署存在「访客」与「游客」两种历史组名，逐一兜底匹配。
	for _, name := range []string{"访客", "游客"} {
		var g UserGroup
		if err := DB.Where("name = ?", name).First(&g).Error; err == nil {
			return g.ID
		}
	}
	return 0
}

// visitorGroupProfile 系统托管「访客」组的标准画像（游客 = 24 小时临时工作区）：
// 可写自己盘（上传/管理/在线编辑/离线下载，文件 24h 后自动清除），
// 不可分享/不可 WebDAV/不可压缩；自管理类操作由 middleware.GuestReadOnly 账号级兜底
func visitorGroupProfile() UserGroup {
	return UserGroup{
		Name: "访客", QuotaMB: 1024,
		AllowShare: false, AllowWebdav: false, AllowArchive: false, AllowOffline: true,
		ReadOnly: false,
		Remark:   "游客：24 小时临时工作区（可上传/离线下载/在线 Office；文件 24 小时后自动清除）",
	}
}

// IsValidAdminUsername 管理员账号白名单：字母/数字/下划线/短横线，2-32 位（初始化与改名共用）
func IsValidAdminUsername(s string) bool {
	if len(s) < 2 || len(s) > 32 {
		return false
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

func seed(dataDir string) {
	var gc int64
	DB.Model(&UserGroup{}).Count(&gc)
	if gc == 0 {
		DB.Create(&UserGroup{Name: "默认用户组", QuotaMB: 10240, AllowShare: true, AllowWebdav: true, AllowArchive: true, AllowOffline: true, IsDefault: true, Remark: "系统默认"})
		vis := visitorGroupProfile()
		DB.Create(&vis)
	} else {
		// 存量部署：绝不覆盖访客组任何字段。旧版曾"每次启动幂等刷新访客组画像"，
		// 会把管理员在管理台改的访客权限在每次发版/重启后静默还原——即"访客权限改不了"的根因。
		// 这里只把组 ID 记入 visitor_group_synced 标记，供 guest 账号稳定解析
		// （组被改名后 name 查找会失配，标记不受影响）。
		// （未来需要升级默认访客画像时，请显式写一次性迁移代码，不要恢复启动期覆盖。）
		if vid := visitorGroupID(); vid != 0 {
			markerID := strconv.FormatUint(uint64(vid), 10)
			var m SiteSetting
			if err := DB.Where("`key` = ?", visitorGroupSyncedKey).First(&m).Error; err != nil || m.Key == "" {
				DB.Create(&SiteSetting{Key: visitorGroupSyncedKey, Value: markerID})
			} else if m.Value != markerID {
				DB.Model(&m).Update("value", markerID)
			}
		}
	}
	var uc int64
	DB.Model(&User{}).Count(&uc)
	if uc == 0 {
		var g UserGroup
		DB.Where("is_default = ?", true).First(&g)
		// 管理员账号初始化：优先用 CP_ADMIN_USER / CP_ADMIN_PASSWORD（start.sh 初始化向导写入），
		// 两者均未提供时账号固定 admin、密码随机生成仅启动日志打印一次。
		// 用户名做白名单校验（字母/数字/下划线/短横线，2-32 位），非法一律回落 admin
		adminUser := strings.TrimSpace(os.Getenv("CP_ADMIN_USER"))
		if !IsValidAdminUsername(adminUser) {
			if adminUser != "" {
				log.Printf("[CloudPan] CP_ADMIN_USER 含非法字符，已回落为 admin")
			}
			adminUser = "admin"
		}
		adminPwd := os.Getenv("CP_ADMIN_PASSWORD")
		pwdFromEnv := len(adminPwd) >= 8
		if !pwdFromEnv {
			adminPwd = "admin" + randomToken(8)
		}
		DB.Create(&User{Username: adminUser, PasswordHash: hashPwd(adminPwd), Nickname: "管理员", Role: "admin", GroupID: g.ID})
		if pwdFromEnv {
			log.Printf("[CloudPan] 首次部署：管理员账号 %s 已按初始化配置创建（密码来自配置，不写入日志）", adminUser)
		} else {
			log.Printf("[CloudPan] 首次部署：初始管理员账号 %s 密码为 %s（仅本次日志输出，登录请立即修改）", adminUser, adminPwd)
		}
	}
	// 游客账号：登录页「游客登录」的共享身份（密码随机不可知，仅经 /auth/guest 登录）。
	// 幂等：缺失即补建；管理员关闭游客登录用站点开关 guest_login 或禁用该账号。
	// 组按同步标记解析（组改名后 name 查找会失配，导致游客被建进不存在的组）
	if vid := visitorGroupID(); vid != 0 {
		var gn int64
		DB.Model(&User{}).Where("username = ?", GuestUsername).Count(&gn)
		if gn == 0 {
			DB.Create(&User{Username: GuestUsername, PasswordHash: hashPwd(randomToken(16)), Nickname: "游客", Role: "user", GroupID: vid, QuotaMB: -1})
		}
	}
	var sc int64
	DB.Model(&SiteSetting{}).Count(&sc)
	if sc == 0 {
		defaults := map[string]string{
			"site_name": "CloudPan 网盘", "register_open": "false", "register_invite_code": "",
			"onlyoffice_url": "", "onlyoffice_jwt": "", "webdav_enabled": "true", "announcement": "",
			"guest_login": "true", "site_theme": "win12",
		}
		for k, v := range defaults {
			DB.Create(&SiteSetting{Key: k, Value: v})
		}
	}
	// 存储策略默认预置：全新部署自动挂载本地 C/D/E 盘（标称容量 C=200G / D=1000G / E=500G）。
	// 只做一次（default_policies_seeded 标记）：此后管理员可随意增删改，重启不会复活预置盘；
	// 已有策略的存量部署不触碰，仅落标记。
	var dpMarker SiteSetting
	if err := DB.Where("`key` = ?", "default_policies_seeded").First(&dpMarker).Error; err != nil || dpMarker.Key == "" {
		var pc int64
		DB.Model(&Policy{}).Count(&pc)
		if pc == 0 {
			adminID := uint(0)
			var admin User
			if err := DB.Where("role = ?", "admin").First(&admin).Error; err == nil {
				adminID = admin.ID
			}
			gb := int64(1) << 30
			official := strings.EqualFold(strings.TrimSpace(os.Getenv("CP_EDITION")), "official")
			var defaultPolicies []Policy
			if official {
				defaultPolicies = []Policy{
					{Name: "本地磁盘", Letter: "C", Type: "local", RootPath: filepath.Join(dataDir, "storage", "c"), Options: "{}", QuotaBytes: 200 * gb, CreatedBy: adminID},
					{Name: "本地磁盘", Letter: "D", Type: "local", RootPath: filepath.Join(dataDir, "storage", "d"), Options: "{}", QuotaBytes: 1000 * gb, CreatedBy: adminID},
					{Name: "本地磁盘", Letter: "E", Type: "local", RootPath: filepath.Join(dataDir, "storage", "e"), Options: "{}", QuotaBytes: 500 * gb, CreatedBy: adminID},
				}
			} else {
				// 公开版全新部署默认仅一个 1GB C 盘，管理员可后续按需挂载更多存储。
				defaultPolicies = []Policy{
					{Name: "本地磁盘", Letter: "C", Type: "local", RootPath: filepath.Join(dataDir, "storage", "c"), Options: "{}", QuotaBytes: 1 * gb, CreatedBy: adminID},
				}
			}
			for i := range defaultPolicies {
				p := &defaultPolicies[i]
				_ = os.MkdirAll(p.RootPath, 0o755)
				DB.Create(p)
			}
			if official {
				log.Printf("[CloudPan] 已预置默认存储策略：C(200G) / D(1000G) / E(500G)，可在管理后台调整")
			} else {
				log.Printf("[CloudPan] 已预置默认存储策略：C(1G)，可在管理后台按需挂载更多存储")
			}
		}
		DB.Create(&SiteSetting{Key: "default_policies_seeded", Value: "1"})
	}

	// 系统功能应用：按清单补种（已存在的保留其启用状态）
	for _, def := range apps.Manifest {
		var row SystemApp
		if err := DB.Where("`key` = ?", def.Key).First(&row).Error; err != nil {
			DB.Create(&SystemApp{Key: def.Key, Enabled: def.DefaultEnabled, Version: def.Version, UpdatedAt: time.Now()})
		} else {
			DB.Model(&row).Update("version", def.Version)
		}
	}
}
