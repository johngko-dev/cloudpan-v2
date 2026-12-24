# fscore 包完整重读报告（2026-12-14）

依据：本地镜像磁盘文件逐行阅读（15 个文件全部读完）。行数以磁盘为准，均比任务书约数偏大（文档滞后）。
包路径：`server/internal/fscore/`，package 名 `fscore`。

## 0. 文件清单与实际行数

| 文件 | 实际行数 | 任务书约数 |
|---|---|---|
| service.go | **1331** | ~1199 |
| registry.go | **86** | ~69 |
| path.go | **86** | ~73 |
| sanitize.go | **94** | ~79 |
| local.go | **461** | ~411 |
| statfs_unix.go | 15 | ~10 |
| statfs_windows.go | 6 | ~3 |
| archive.go | **648** | ~607 |
| versions.go | **214** | ~189 |
| analysis.go | **208** | ~170 |
| adminview.go | **236** | ~191 |
| hash_test.go | **325** | ~274 |
| analysis_test.go | **177** | ~159 |
| adminview_test.go | **89** | ~75 |
| service_chunk_test.go | **79** | ~70 |

---

## 1. path.go（86 行）——Driver 接口与虚拟路径

### 职责
定义核心抽象 `Driver` 接口、统一条目 `Entry`、能力标记 `Cap`、`ReadSeekCloser`，以及虚拟路径规整三函数。

### 对外接口
```go
type Entry struct {
    Name string; IsDir bool; Size int64
    ModTime int64 // unix 毫秒
    Ext string
    Path string `json:"path,omitempty"` // 搜索结果用：策略内绝对虚拟路径
}
type Cap struct { DirectDownload, Upload, StructureList bool }

type Driver interface {                                    // path.go:28-41
    List(dir string) ([]Entry, error)
    Stat(p string) (*Entry, error)
    Mkdir(dir string) error
    Rename(p, newName string) error
    Move(src, dstDir string) error
    Copy(src, dstDir string) error
    Delete(p string) error // 物理删除（回收站逻辑在 Service 层）
    Open(p string) (ReadSeekCloser, error)
    CreateFile(p string, r io.Reader) error
    DirectURL(p string) (string, error) // 不支持返回 ""
    Quota() (used, total int64, err error)
    Capabilities() Cap
}
type ReadSeekCloser interface { Read([]byte)(int,error); Seek(int64,int)(int64,error); Close() error }

var ErrBadPath = errors.New("非法路径")
func Clean(p string) (string, error)          // path.go:54
func Join(dir, name string) (string, error)   // path.go:70
func RelTo(base, child string) (string, error)// path.go:78
```

### 关键逻辑
- `Clean`：空串→"/"；拒绝 NUL；`\`→`/`；**子串级**拒绝 `../` 与 `/..`；最后 `path.Clean("/"+p)`。注意 `p==".."` 不含上述子串，`path.Clean("/..")` 归为 "/"，不逃逸但被静默接受为根。
- `Join`：name 拒绝空/`.`/`..`/含 `\/`/NUL（因此**不能**用于多段名，handler 多处注释确认此约束，share.go:853）。
- `RelTo`：base="/" 时直接去前导斜杠；否则要求 child 以 `base+"/"` 开头。

### 依赖
仅标准库。被包内所有文件及 handler/driver 层广泛使用（`fscore.Clean/Join/RelTo` 在 handler 中出现 60+ 次）。

---

## 2. registry.go（86 行）——驱动注册表与 cachedDriver

### 对外接口
```go
type DriverFactory func(p *model.Policy, user *model.User) (Driver, error) // registry.go:13
func RegisterDriver(policyType string, f DriverFactory)                    // registry.go:21
func (s *Service) DriverFor(p *model.Policy, user *model.User) (Driver, error)      // registry.go:45
func (s *Service) DriverForShare(p *model.Policy, user *model.User) (Driver, error) // registry.go:72
```

### cachedDriver 机制（重点核实）
- 包级 `registry map[string]DriverFactory` + `regMu sync.RWMutex`（registry.go:15-18）；`factoryOf` 未注册报「暂不支持的存储类型」。
- `cachedDriver{drv Driver; expires time.Time}`（registry.go:38-41），实例存在 `Service.drivers`（受 `s.mu` 保护）。
- **缓存键**（`driverCacheKey`，registry.go:81-86）：local 策略按 `u<policyID>:<userID>`（每用户隔离实例各自缓存）；云盘策略 `p<policyID>` 共享。
- **TTL**：local 1 小时；非 local 10 分钟（注释：云盘 token 可能刷新，缓存短一些）。registry.go:62-65。
- 命中未过期直接返回；否则调工厂重建并覆盖缓存。
- `DriverForShare` = DriverFor 之上套 `ForShareResolution`（adminview.go:58），防止管理员跨用户视图经共享泄露他人目录。
- `Service.Invalidate(policyID)`（service.go:49-57）按前缀 `p<id>` / `u<id>:` 删除该策略全部缓存（admin.go 改策略后调用 3 处）。

### 疑点
`DriverFor` 持有 `s.mu` 全程（含工厂构造 `f(p,user)`）。本地工厂做 `MkdirAll`，云盘工厂可能做网络/token 初始化——构造期间全局互斥，阻塞所有会话的 DriverFor/Invalidate。service.go:38-41 的 chunkLocks 注释正是为绕开「mu 把上传变成全局串行」而设，但工厂慢构造仍会复现同类问题（低频，属疑点非缺陷）。

---

## 3. sanitize.go（94 行）——Windows 名净化

### 对外接口
```go
func SanitizeSegments(vp string) (string, error) // 无条件版（SFTP 目标机 OS 未知），sanitize.go:53
func SanitizeNewPath(vp string) (string, error)  // 仅 runtime.GOOS=="windows" 生效，:76
func SanitizeName(name string) (string, error)   // 单名，仅 Windows 生效，:84
func SanitizeNameStrict(name string) (string, error) // 无条件，:92
```

### 规则（sanitizeWinSegment，sanitize.go:37-49）
1. 拒绝 `<>:"/\|?*` 与 NUL；2. `TrimRight(seg, " .")` 去尾部空格/点（Windows 会静默截断，导致后续 ERROR_DIR_NOT_FOUND 267，注释见文件头）；3. 纯空格/点名拒绝；4. 保留设备名拒绝：`con/prn/aux/nul`（含扩展名形式如 CON.txt，winIsReserved 取点前缀判断）+ `COM1-9`/`LPT1-9`（len==4 且第 4 字符 '1'-'9'）。

调用方：handler/fs.go（新建/重命名）、handler/collect.go、handler/sshfs.go（SanitizeSegments/SanitizeNameStrict）。

---

## 4. statfs_unix.go / statfs_windows.go

- unix（`//go:build !windows`）：`StatfsTotalBytes(path) int64` = `Blocks*Bsize`，失败返 0。本地策略「分区大小」据此（local.go:371 Quota 使用）。
- windows：恒返 0（前端按"总容量未知"中性显示）。
- 调用方：local.go Quota、handler/fs.go:188、handler/admin.go:313。

---

## 5. local.go（461 行）——LocalDriver 与用户隔离

### 对外接口
```go
type LocalDriver struct { Root string; ReadOnly bool }
var ErrReadOnly = errors.New("内置资源库为只读，不可修改")
func NewLocal(root string) (*LocalDriver, error)   // local.go:29，Abs+MkdirAll
func UserDirOf(u *model.User) string               // local.go:384
func OwnerOfPhys(rootPath, phys string) *model.User// local.go:418
// Driver 实现：List/Stat/Mkdir/Rename/Move/Copy/Delete/Open/CreateFile/DirectURL/Quota/Capabilities
func (d *LocalDriver) Physical(vp string) (string, error) // local.go:49 导出
func (d *LocalDriver) WalkAll(fn func(vp string, e Entry)) // local.go:443
```

### 关键逻辑
- `Physical`：Clean 后 Join(Root)，再 `filepath.Rel` 复核不得出根（双保险防穿越）。
- `List`：**隐藏 `.versions` 目录**（local.go:92）；目录在前、名称升序。
- `Rename/Move`：成功后 `unlinkHashMoved`→`HashPathRenamed` 同步台账；重命名为原名=无操作（Windows 语义）。
- `Copy`：`uniqueVirtual` 生成 "name (n).ext"（最多试到 9999），`copyTree` 递归流式复制，成功后 `HashPathCopied`。
- `Delete`：拒绝根目录；**先 `HashPathGone(phys)` 再 `os.RemoveAll`**（local.go:281，注释说明顺序：最后副本消失时索引随之删除）。
- `CreateFile`（local.go:293-341，核心写路径）：
  1. `checkWritable`（ReadOnly 拒写）；
  2. **先 `HashPathGone(phys)` 摘旧记录**——注释明确：不摘则旧哈希指向新内容，等长内容时秒传发错字节（解压覆盖同名文件可触发）；
  3. rename-in 原子替换：写 `phys+".cp-part"` 临时文件 → Remove 旧 → Rename（Windows 不能覆盖故先删，存在极短空窗，注释承认）；
  4. 边写边 sha256（`countingReader` 计实际字节，注释解释 size 不符会被对账当悬空清掉）；
  5. 成功后 `RegisterHash(hex, cr.n, phys)` 经 `logLedgerErr` 入账。注释：台账只在「本地落盘 / 分块合并 / 秒传落盘」三处写入。
- `Quota`：WalkDir 全量累加 used；total=StatfsTotalBytes（注释：此前恒 0 前端瞎猜）。
- `UserDirOf`（local.go:384-398）：先查 `UserSetting(key=local_dir)` 固化值；否则纯 ASCII 安全名（`safeDirName`：2–32 位 `[A-Za-z0-9_-]`）直接用用户名，否则 `user_<id>`；**首次生成即写 UserSetting 固化**，此后改名不影响目录。
- `OwnerOfPhys`（local.go:418-440）：物理路径→属主用户（配额退款按属主）。一级目录名先按 `username` 查（**local.go:429**），再按 `UserSetting(local_dir)` 查。

### 任务书问题 7 核实：local.go:429 硬编码 admin 日志？
**不存在。** local.go:429 是 `model.DB.Where("username = ?", seg).First(&u)` ——按目录名查用户的**数据库查询**，非日志、非硬编码 'admin'。全包 grep "admin" 仅命中 service.go:68 的角色判断（`user.Role != "admin"`）与 adminview 的 adminDir 参数/测试。旧记录不实（或已修复）。

---

## 6. service.go（1331 行）——核心 Service

### 结构（service.go:31-46）
```go
type Service struct {
    TmpDir, RecycleDir, ThumbDir, ZipTmp string // 导出字段
    mu sync.Mutex
    drivers map[string]*cachedDriver
    chunkLocks sync.Map // sid → *sync.Mutex，分片记账按会话加锁
}
func NewService(tmpDir, recycleDir, thumbDir, zipTmp string) *Service
```
chunkLocks 注释（service.go:38-41）：不能复用 mu（mu 守驱动缓存，任一会话记账会阻塞所有会话 DriverFor/Invalidate，把上传变成全局串行）——历史修复痕迹（对应 service_chunk_test 的 P2.3 回归）。

### 6.1 Resolve（service.go:60-82）
查 Policy→拒 disabled→非 admin 需 `group.CanUsePolicy`→**游客只能 local**（`model.IsGuestUser(user) && p.Type != "local"` 拒绝；注释：云盘驱动无用户隔离，开放给访客可枚举全站云盘内容）→DriverFor。

### 6.2 秒传台账（service.go:84-410）——逐函数核实

模型：`model.FileHash`（hash/size/SourcePath/RefCount 索引）+ `model.FileHashCopy`（每物理副本一行，含回收站与版本文件副本）。语义对齐百度网盘（注释 service.go:150-156）。

- **`lookupHash(hash, size)`**（:89，导出包装 `LookupHash` :87）：查 hash+size；`os.Stat(SourcePath)` 必须成功、`IsRegular`（防目录被硬链接成文件）、大小一致，否则 nil（自愈走正常上传）。
- **`InstantPut(fh, physTarget, userID, policyID, vp)`**（:113）：MkdirAll；源=目标同文件（SameFile）直接 nil；`SaveVersion` 存旧版；`ensureFileTarget`（目标为目录时报错/空目录删除）；**优先 `os.Link` 硬链接**，失败降级 `io.Copy`；成功后 `RegisterCopy`（logLedgerErr 包裹）。
- **`RegisterHash(hash, size, phys)`**（:162，包级函数——LocalDriver.CreateFile 也要调，不能挂 Service）：单事务内 ① 无索引→Create `FileHash{RefCount:1}`；② 有索引但源损坏/消失（stat 失败或大小不符）→更新 source_path/size；③ `upsertHashCopyTx`（`clause.OnConflict{DoNothing}` 幂等，靠唯一索引吞并发冲突）。事务后 `reconcileHash`。
- **`RegisterCopy(hash, phys)`**（:188）：单条 upsert + reconcile。
- **`reconcileHash(hash)`**（:207）：无索引→删孤儿副本行；遍历副本，stat 失败/非 regular/大小不符→收集 dangling 并删；**RefCount 用 DB 侧子查询原子重算**（`gorm.Expr("(SELECT COUNT(*) FROM file_hash_copies WHERE hash=?)")`，注释：先查后写会并发覆盖成过期值，例「50 路并发登记后只剩 30」）；**aliveCnt==0 → 删除整条索引**（:239-241，即"最后一个物理副本消失时索引才删除"的代码位置）；源失效→改指 id 最小的存活副本。
- **`HashPathGone(phys)`**（:280）：目录→WalkDir 逐文件 `removeHashCopy`；单文件直接。`removeHashCopy`（:297）：删副本行；若剩余副本>0 且被删的恰是当前源→**立即改指**（注释：可能先记账后 RemoveAll，此刻 stat 仍成功，不能靠 reconcile 的源失效探测）；最后 reconcile。
- **`HashPathRenamed(old, new)`**（:326）：目录→**先全部迁移（renameHashCopyNoReconcile）再逐 hash 对账**；注释解释不能边迁边对账——reconcile 按 stat 判悬空，目录改名后旧路径整体不存在，未迁移行会被误删（hash_test.go:213 的目录改名用例即此回归）。单文件→rename+reconcile。`renameHashCopyNoReconcile`（:360）：目的地已有同内容记录则删旧行（防御），否则 Update phys_path；源指向 old 的索引改指 new。
- **`HashPathCopied(src, dst)`**（:384）：目录遍历，`addHashCopyFrom`（:401）——源未登记过索引则**不补登记**；否则 upsert 新副本 + reconcile。
- **`HashOfPhys(phys, wantSize)`**（:264）：物理路径反查 sha256（属性面板免重读大文件；wantSize>0 时要求索引大小一致）。
- **`logLedgerErr`**（:254）：台账失败不阻断主流程但必须留痕。

### 6.3 分片上传（service.go:412-637）

- **`InitUpload(uid, ownerID, policyID, parent, name, size, chunkSize, hash)`**（:418）：
  - chunkSize<=0 → 默认 **8MB（`8<<20`）**（:420，魔法数字即此）；total=ceil(size/chunkSize)，最少 1。
  - 秒传判定：`lookupHash` 命中→返回 `(nil, nil, true, nil)`。
  - 续传：同 `user_id+owner_id+policy_id+parent_path+name+size(+hash)` 且 status=uploading 的活跃会话→返回旧会话与 ReceivedList。注释强调必须带 owner_id（传自己盘 vs 传到共享创建者的盘不能互认）。
  - 新会话：`genID()`（crypto/rand 16 字节 hex，:1327，**error 被忽略**）、MkdirAll tmp、落库 status=uploading。
- **`SaveChunk(sid, idx, r)`**（:456）：会话须 uploading；idx 越界拒绝；写 `TmpDir/sid/%06d.part`（`chunkPath` :414）；`io.LimitReader(r, ChunkSize+4096)` 限读，写后 `n > ChunkSize+1024` → 删分片报「分片过大」（:478）；**按会话锁**（`chunkLock` sync.Map LoadOrStore，:511）；**锁内重读最新 Received**（:485-489，注释：防并发分片基于过期值互相覆盖）；去重、排序、JSON 落库；返回已收分片数。
- **`CompleteUpload(sess, physResolver)`**（:519）：分片完整性校验→`Join` 目标→physResolver 解析物理路径→组装到 `phys+".assembling"`，`io.MultiWriter(out, sha256)` 边组装边算哈希→`written != sess.Size` 拒绝→`sess.Hash` 非空且不符拒绝（「SHA-256 校验失败，文件已损坏」）→`SaveVersion`→`ensureFileTarget`→`HashPathGone(physTarget)`+`os.Remove`→Rename→`RegisterHash(actualHash, written, physTarget)`→status=completed→RemoveAll 临时目录→`releaseChunkLock`（:517，防 sync.Map 无限增长）。
- **`AbortUpload(sid, uid)`**（:598）：`sess.UserID != uid` → 「无权操作」（注意：共享场景 owner 是别人时上传者本人也无法 abort，语义见疑点）；status=aborted、清临时目录、释放锁、`removeAssembling`（:615，经 DriverFor+PhysicalOf 清理残留 .assembling）。
- **service_chunk_test.go 覆盖**：8 会话 × 16 分片全并发 SaveChunk，断言每会话 ReceivedList 完整 16 条（P2.3 回归：按会话加锁后既不全局串行也不丢记账）。用 glebarez sqlite 文件库（WAL+busy_timeout）。

### 6.4 zip 打包（service.go:639-775）
`ZipItem{Path, Name}`（Name 覆盖条目名，缺省=Path 去前导斜杠）；`ZipFileProgress func(done, total int64) error`（返回 error 可中止，如任务取消）。`countZipFiles` 先数文件做进度分母，**depth>12 报「目录层级过深」**（:656）；`BuildZip` 写临时文件（zip.NewWriter），`zipWalk` 递归（同样 depth>12 拦截 :734）。

### 6.5 搜索/属性（service.go:777-854）
- `Search(d, root, keyword, limit)`：递归（**depth>8 停**，:784），大小写不敏感 Contains，命中填 `Entry.Path`。
- `Properties(d, vp)`：`Properties{Count, DirCount, Size}`，递归 **depth>10 停**（:832）。

### 6.6 解压（service.go:856-1031）——zip-bomb 防护实际位置

**常量（service.go:863-867）**：
```go
extractInputCap   = int64(20) << 30 // 压缩文件本身 ≤ 20GB
extractTotalCap   = int64(20) << 30 // 解压产物总量 ≤ 20GB
extractMaxEntries = 100000          // 条目数 ≤ 10 万
```
- `copyArchiveInput`（:870）：`io.LimitReader(rc, cap+1)`，n>cap 报「归档文件过大（超过 20GB），已拒绝解压」。zip/tar/7z/rar 四条解压路径共用（ExtractZip :911、ExtractTar :1178、archive.go copyToTmp :137）。
- `ExtractZip(d, zipVP, encodingName, mask, dst, onFile, precheck)`（:888）：流式——先整包复制到 ZipTmp 临时文件再解析（不 OOM）；`len(zr.File) > extractMaxEntries` 拒绝（:926）；逐条目路径校验（前导 `/`、NUL、反斜杠、`..` 段→「zip 内包含非法路径」，:941-954）；**加密条目（Flags bit0）整体拒绝**（:951）；预扫描累计 `totalUncompressed`（中心目录 UncompressedSize64），>extractTotalCap 拒绝（:977）；`precheck(totalUncompressed)` 配额预检在写任何文件前（:980）；mask 语义：尾 "/"=目录子树保留层级，否则单文件平铺（flatMask）；写入走 `d.CreateFile`（本地驱动自动入账台账）。
- **深度 ≤12 的实际实现位置**：只在**打包侧**（countZipFiles/zipWalk/tarWalk，depth>12）与 analysis.WalkEntries（maxDepth 默认 12）。**ExtractZip/ExtractTar/Extract7zOrRar 对解压条目的路径深度没有 ≤12 校验**——与 AGENTS.md「解压上限：…深度 ≤12」表述不完全一致（见疑点列表）。
- **tar 族**（service.go:1033-1270）：`BuildTar` 支持 ""/gzip（**bzip2 只能解不能打**，标准库无压缩实现，注释 :1062 称调用方已拦截）；纯 tar 时用 `os.Stat(outPath)` 取大小（注释 :1086：对已关闭 *os.File 调 Stat 会失败返 0 导致配额漏记）。`ExtractTar`（:1163）：`openTarReader` 魔数识别（archive.go:225，gzip 1f8b / bzip2 "BZh" / xz fd377a585800）；流式校验条目数（:1243）与 `written+hdr.Size > extractTotalCap`（:1246）；**符号链接/硬链接/设备一律跳过**（:1261-1263，防链接逃逸）；无中央目录故无 precheck（记账在解压后）。注意 :1157-1162 有**重复的文档注释**（ExtractTar 说明写了两遍，编辑残留）。
- **7z/rar**（archive.go:550-648 `Extract7zOrRar`）：用 **`github.com/mholt/archives` 纯 Go 库**（Identify+Extractor），支持密码（SevenZip/Rar 接口断言注入）；同一套上限（extractMaxEntries :595、extractTotalCap :629）、`ArchiveCheckPath` 校验、`strings.HasPrefix(vp, rootVP+"/")` 路径逃逸兜底（:621）。**全部格式均为库实现，无外部命令**：zip=标准库 archive/zip；tar=archive/tar+compress/gzip+compress/bzip2+`github.com/ulikunitz/xz`；7z 列表=`github.com/bodgit/sevenzip`；7z/rar 解压=mholt/archives。

### 6.7 工具（service.go:1272-1331）
- `ensureFileTarget`（:1278）：目标为已存在目录→空目录删除放行，非空报错「已存在同名目录，无法用文件覆盖」（Windows 267 语义）。
- `PhysicalOf(d, vp)`（:1296）：类型断言 `*LocalDriver`→Physical；`*AdminLocalDriver`→`ld.route(vp).Physical(vp)`；否则「非本地存储」。
- `LocalRoot(d, vp)`（:1309）：返回具体底层 LocalDriver（AdminLocalDriver 经 RouteFor）；版本迁移/归档需要。

---

## 7. archive.go（648 行）——归档列表/预览/7z-rar 解压

### 对外接口
```go
type ArchEntry struct { Name; Size; Mtime(unix秒); IsDir }
type ArchMeta struct { Format string; Compress string } // zip|7z|tar; ""|gzip|bzip2|xz
var ZipEncodings = map[string]encoding.Encoding{...}    // archive.go:44
func ArchiveKindOf(vp string) string                    // :56 zip|7z|rar|tar|""
func ArchiveCheckPath(name string) error                // :75
func (s *Service) ListArchive(d, vp, encodingName, password) (*ArchMeta, []ArchEntry, error) // :257
func (s *Service) OpenArchiveEntry(d, vp, entryName, encodingName, password) (ReadSeekCloser, string, int64, error) // :409
func (s *Service) Extract7zOrRar(d, arcVP, mask, dst, password, onFile) (int64, error) // :552
```
内部：`normalizeArchiveName`（:88）、`matchMask`（:96）、`extractRootOf`（:107，默认解压根=归档同目录同名文件夹，剥离全部归档后缀，空名兜底 "extracted"）、`copyToTmp`（:123）、`decodeZipName`（:150，NonUTF8 按所选编码解码，失败保留原名）、`openZipReader`/`open7zReader`（经临时区，zip.Reader/sevenzip.Reader）、`openTarReader`（魔数分派）。

ZipEncodings 支持：gbk、gb18030、big5、shiftjis、euckr、cp936(=GBK)、windows-1252、iso-8859-1。

- `ListArchive` 按扩展名分派 listZip/list7z/listTar；zip 条目数上限 10 万（:283）；7z 经 fs.FS 递归遍历（**无深度限制**，:315-359，条目数在 append 后检查）；tar 流式（只数 TypeReg，目录不计）。非法路径条目**列出时跳过**（:294 注释：解压时整体拒绝）。
- `OpenArchiveEntry`：单条目流式打开（在线预览/单文件下载），三种格式各返回包装 reader（zipEntryReader/sevenzipEntryReader/tarEntryReader，均 Seek 报错「不支持定位」，Close 连带关底层归档）。
- 疑点：list7z 的递归无深度上限（恶意深层 7z 可致深递归，但受条目数 10 万约束间接封顶）。

---

## 8. versions.go（214 行）——版本管理

### 对外接口
```go
func SaveVersion(policyID, userID uint, vp, physTarget string) bool              // versions.go:24
func MigrateVersions(d *LocalDriver, policyID uint, oldVP, newVP string, isDir bool) // :56
func DeleteVersions(policyID uint, vp string)                                    // :105
func PurgeDirVersions(policyID uint, dirVP string)                               // :115
func PruneAll()                                                                  // :126
```

### 关键逻辑
- **SaveVersion**：目标须为普通文件；`versionAllocMu sync.Mutex` 进程内串行化版本号分配（注释 :18-20：MAX+1 是先查后写，并发覆盖同文件会算出相同版本号；低频路径用互斥即可，不引入 DB 唯一约束避免存量迁移风险）；**版本号 = `COALESCE(MAX(version),0)+1`**（:33-35，按 path+policy_id）；版本文件 = 目标同目录 `.versions/v{N}_{原文件名}`（:36-37，**与 AGENTS.md 约定一致**）；`os.Rename` 移入后 `HashPathRenamed`（版本文件也是存活副本）；创建 `model.FileVersion` 记录（Operator=userName(userID)）；`pruneVersions` 按组策略清理。
- **MigrateVersions**：注意签名收 `*LocalDriver`（管理员视图需先经 `LocalRoot` 取得，handler/fs.go:443 即此用法）。目录：版本记录路径前缀替换+物理随目录迁移；文件：显式搬移 .versions 下文件并 HashPathRenamed。搬移失败保留原记录。**效率疑点**：`Where("policy_id = ?")` 加载该策略**全部**版本记录再内存过滤（:70），未按 path 过滤。
- DeleteVersions：删记录+removeVersionFile；PurgeDirVersions：只删记录（物理随目录整体删除）；PruneAll：按各组 VersionRetentionDays>0 清过期版本（tasks.go:54/66 周期调用）。
- pruneVersions（:151）：keep=-1 且 days<=0 直接返回（不限不删）；keep>=0 时只留最新 keep 个；days>0 时超龄删。
- **versionPolicyOf**（:174）：默认 keep=10, days=0；查用户组失败也回落默认；**`g.KeepVersions != 0` 才覆盖**——即组配置 0 被视为"未设置"回落 10，无法显式配 0（疑点）。
- removeVersionFile（:200）：先 `HashPathGone` 再 os.Remove，最后清理空的 .versions 目录。

---

## 9. analysis.go（208 行）——存储分析（纯函数可单测）

```go
type AnalysisEntry struct { Path; Name; Size; ModTime; Ext }
type TypeBucket struct { Key; Label; Bytes; Count }
type DirBucket struct { Path; Bytes; Count }
type Analysis struct { TotalBytes; TotalFiles; ByType; ByTopDir; Largest; Truncated bool }
func TypeCategory(ext string) (key, label string)                          // :67
func BuildAnalysis(entries []AnalysisEntry, largestN int) Analysis         // :81（largestN<=0→50）
func WalkEntries(d Driver, root string, maxEntries, maxDepth int) ([]AnalysisEntry, bool, error) // :162
```
- typeCats 六类：system（iso/img/exe/apk…）、archive、doc、image、media、data（源码/备份），未知归 other「其它」。
- BuildAnalysis：按类型（Bytes 降序、同值 Count 降序）、按顶层目录（`topDirOf` 取所在目录第一段，根下散文件归 ""）、Largest 排序截断。输出切片保证非 nil（JSON 不出 null，测试覆盖）。
- WalkEntries：maxEntries<=0→**200000**、maxDepth<=0→**12**（默认值即魔法数字所在）；子目录 List 失败**跳过不整体失败**（:176-178）；条目上限用哨兵 `errStopWalk` 快速退出并置 truncated。
- 调用方：handler/storage.go:61-66（anaMaxEntries/anaMaxDepth/anaLargestN 由 handler 定义）。

---

## 10. adminview.go（236 行）——管理员本地盘视图

```go
type AdminLocalDriver struct { own, full *LocalDriver; adminDir string; noMerge bool }
func NewAdminLocalView(rootPath, adminDir string) (Driver, error) // :28，adminDir 空→退化普通全盘
func ForShareResolution(d Driver) Driver                          // :58
// 实现完整 Driver 接口；另导出 RouteFor(vp) *LocalDriver（:88）
```

### 与 local 的关系（任务书问题 8）
AdminLocalDriver **包裹两个 LocalDriver**：`own` = RootPath/<adminDir>（管理员本人隔离目录），`full` = RootPath（策略根，可见全部用户目录）。`route(vp)`（:91）按虚拟路径第一段路由：空段或 adminDir→own；own 下有同名实体→own（本人优先）；是其他用户目录（`isUserDir`：full.Root 下存在且为目录、非 . 开头）→full；否则 own。**main.go:27-37 注册 local 驱动时**：admin 用户→NewAdminLocalView，普通用户→RootPath/UserDirOf(u) 的 NewLocal，多用户无隔离时→NewLocal(rootPath)。

- `List("/")` 且 !noMerge：把其他用户目录合并为一级目录（本人同名优先），重排序。
- **ShareView/noMerge**（:52）：共享解析专用，只关闭"根目录合并"。注释记录线上实测缺陷：游客在共享盘看到了用户 `13519160136` 的目录。`ForShareResolution` 只包装 AdminLocalDriver，其余原样返回；registry.go DriverForShare 调用它。adminview_test.go 三条断言：管理员视图合并能力不被误删、共享视图不泄露他人目录、显式共享用户目录内部路径仍可访问。
- `guardUserDir`（:106）：禁止重命名一级用户目录（目录名固化在 UserSetting，重命名会打断该用户访问）。
- `Quota` 按整盘口径（full.Quota，:180）；`Delete` 透明（回收站逻辑在 handler）。
- `Move/Copy` 跨根（route 不同）→ `xfer`（:215）流式复制：**目录跨根移动/复制不支持**（:221 明确报错）；单文件经 CreateFile 落目标（台账由 LocalDriver.CreateFile 自动登记）；Move 跨根=复制后删除，**非原子**。
- `PhysicalOf`/`LocalRoot`（service.go:1296/1309）对其特判，避免管理员操作误报「非本地存储」。

---

## 11. 测试文件

### hash_test.go（325 行）——秒传台账回归（任务书问题 7）
**被测函数全部定义在 service.go（:84-410 台账段）与 local.go（CreateFile），fscore 内没有 hash.go，也没有独立的"哈希计算"源文件**——sha256 计算内联在 local.go:320（CreateFile）与 service.go:541（CompleteUpload）。hash_test 测的是：`RegisterHash`/`RegisterCopy`/`HashPathGone`/`HashPathRenamed`/`reconcileHash`/`LookupHash`/`LocalDriver.CreateFile`。
8 个用例（内存 SQLite glebarez，并发用例用文件库 WAL+busy_timeout）：
1. 最后副本消失才删索引 + 源改指存活副本（:95）；2. 悬空副本行清理（:131）；3. 副本全消失索引删除（:154）；4. 大小篡改→LookupHash 失效（:172）；5. 文件改名副本随动（:193）；6. **目录改名多副本全随动**（:216，旧"边迁边对账"实现会得到 1/1/1）；7. **CreateFile 落盘入账 + 等长覆盖不留旧行**（:249）；8. **50 路并发 RegisterCopy 不丢行、RefCount 一致**（:290，P1.2 事务化+原子重算护栏）。

### analysis_test.go（177 行）
TypeCategory 映射、BuildAnalysis 聚合/排序/空输入非 nil/同值稳定排序、WalkEntries 用 stubDriver 验证递归/上限截断/深度/子目录失败跳过。

### adminview_test.go（89 行）
ShareView 泄露回归（见上）+ ForShareResolution 对非管理员驱动透传。

### service_chunk_test.go（79 行）
8 会话×16 分片并发 SaveChunk 记账完整性（P2.3 回归）。

---

## 12. 组内调用关系与对外接口面

### 组内依赖图
```
main.go ──RegisterDriver("local"/pan123/aliyun/baidu/tianyi)──> registry.go
registry.DriverFor ──> factoryOf；DriverForShare ──> adminview.ForShareResolution
service.Instantiate/CompleteUpload ──> versions.SaveVersion ──> HashPathRenamed
local.CreateFile ──> RegisterHash + logLedgerErr（service.go）
local.Rename/Move ──> HashPathRenamed；local.Copy ──> HashPathCopied；local.Delete/CreateFile ──> HashPathGone
service.ExtractZip/ExtractTar ──> archive.go 的 copyArchiveInput?（copyArchiveInput 在 service.go:870）
                                 normalizeArchiveName/matchMask/extractRootOf/decodeZipName/openTarReader（archive.go）
service.PhysicalOf/LocalRoot ──类型断言──> local.LocalDriver / adminview.AdminLocalDriver
versions.MigrateVersions 签名依赖 local.LocalDriver；handler 经 LocalRoot 适配 AdminLocalDriver
```
注意：`copyArchiveInput`/`extractInputCap` 等定义在 **service.go**（:863-879），archive.go 的 copyToTmp 反向调用它——两文件互有依赖，同包内无环问题但阅读时易找错位置。

### Service/包 对外暴露面（handler 层实际使用，经 grep 核实）
**Service 方法**：`Resolve`、`DriverFor`、`DriverForShare`、`Invalidate`、`LookupHash`、`InstantPut`、`InitUpload`、`SaveChunk`、`CompleteUpload`、`AbortUpload`、`BuildZip`、`BuildTar`、`Search`、`Properties`、`ListArchive`、`OpenArchiveEntry`、`ExtractZip`、`ExtractTar`、`Extract7zOrRar`、`NewService`。
**包级函数**：`RegisterDriver`、`RegisterHash`、`RegisterCopy`、`HashOfPhys`、`HashPathGone`、`HashPathRenamed`、`HashPathCopied`、`PhysicalOf`、`LocalRoot`、`SaveVersion`、`MigrateVersions`、`DeleteVersions`、`PurgeDirVersions`、`PruneAll`、`UserDirOf`、`OwnerOfPhys`、`NewLocal`、`NewAdminLocalView`、`ForShareResolution`、`Clean`、`Join`、`RelTo`、`SanitizeSegments/SanitizeNewPath/SanitizeName/SanitizeNameStrict`、`StatfsTotalBytes`、`ArchiveKindOf`、`ArchiveCheckPath`、`TypeCategory`、`BuildAnalysis`、`WalkEntries`。
**导出类型/变量**：`Service`、`Driver`、`Entry`、`Cap`、`ReadSeekCloser`、`LocalDriver`、`AdminLocalDriver`、`DriverFactory`、`ZipItem`、`ZipFileProgress`、`ZipEntryProgress`、`Properties`、`AnalysisEntry/TypeBucket/DirBucket/Analysis`、`ArchEntry/ArchMeta`、`ZipEncodings`、`ErrBadPath`、`ErrReadOnly`。
主要消费方：handler/fs.go、upload.go、share.go、usershare.go、office.go、tasks.go、collect.go、bt.go、dlink.go、admin.go、storage.go、contentsearch.go、s3*.go、webdav.go、sshfs.go、pdf.go、preview.go、exif.go、clip.go、filelock.go；driver/{pan123,aliyun,baidu,tianyi}.go（实现 Driver + 用 Clean/Entry）。

---

## 13. 改动痕迹（代码内证据）

- service.go:38-41 chunkLocks 注释：修复"分片记账复用 mu 导致全局串行"（P2.3）。
- service.go:159-161 RegisterHash 事务化注释：修复台账漂移（P1.2，hash_test.go:288 回归）。
- service.go:228-229 RefCount 子查询原子重算：修复并发覆盖（例"50 路并发登记后只剩 30"）。
- service.go:331-333 目录改名"先迁完再对账"：修复边迁边对账误删悬空（hash_test.go:213 注释直指"旧实现"）。
- local.go:304-319 CreateFile 先摘旧记录+rename-in：修复"旧哈希指向新内容"与就地截断问题；注释提及解压/压缩/离线下载/Office 回写曾漏登记。
- adminview.go:43-51 ShareView：修复游客看到用户 13519160136 目录的线上泄露。
- versions.go:18-21 versionAllocMu：版本号并发分配修复。
- local.go:370 Quota total 注释「此前恒为 0，前端只能瞎猜」。
- service.go:1086-1087 BuildTar 用 os.Stat 修复"对已关闭文件 Stat 返 0 漏记账"。
- 无 TODO/FIXME/XXX/HACK（grep 零命中）。

## 14. 疑点列表（按严重度）

1. **解压深度 ≤12 未在解压侧实现**：AGENTS.md §3 写"解压上限：…深度 ≤12"，但 ExtractZip/ExtractTar/Extract7zOrRar 均无条目路径深度校验；≤12 只存在于打包侧（zipWalk/tarWalk/countZipFiles）与 WalkEntries 默认值。恶意深嵌套 zip 可解压出超深目录树（受条目数/总量上限间接约束）。**文档与代码不符**。
2. **versionPolicyOf 无法配置 keep=0**：`g.KeepVersions != 0` 才生效，0 被当"未设置"回落默认 10；且用户/组查询失败也静默回落 10。若管理端允许填 0 会有语义歧义。
3. **MigrateVersions 全表扫描**：按 policy_id 加载全部 FileVersion 再内存过滤（versions.go:70），版本记录多时每次重命名都全量拉取。
4. **DriverFor 持锁构造**：s.mu 覆盖工厂调用（可能含 I/O），慢构造阻塞全局（见 §2）。
5. **AdminLocalDriver.Move 跨根非原子**：复制成功后删除，删除失败会留下双副本（台账上表现为两个存活副本，秒传语义仍正确，但用户看到重复文件）。xfer 目录不支持有明确报错，算半实现。
6. **local.go CreateFile 临时名固定** `phys+".cp-part"`：同目标并发写会共用同一临时文件互相踩踏（写一半被对方覆盖/Remove）。概率低但存在。
7. **SaveChunk 容差不对称**：LimitReader 用 ChunkSize+4096，拒绝阈值 ChunkSize+1024（service.go:470/478）——+1024~+4096 区间数据已写入再删除，逻辑正确但两个数字关系易误导；+4096 上限实际是冗余的。
8. **AbortUpload 只认 sess.UserID**：共享上传场景（owner_id≠user_id，usershare.go:603 用 OwnerID 建会话）中实际上传者无法取消自己的会话。
9. **list7z 递归无深度限制**（archive.go:315）；listTar 目录条目不计入 10 万上限（只数 TypeReg）。
10. **genID 忽略 crypto/rand 错误**（service.go:1329 `_`）：极端情况下 sid 可能全零/碰撞（实际概率可忽略）。
11. **service.go:1157-1162 ExtractTar 文档注释重复两遍**（编辑残留，无害）。
12. **Quota 全量 WalkDir**：每次调用遍历整棵用户目录树，大用户下代价高；AdminLocalDriver.Quota 更是整盘口径。
13. 行数普遍高于任务书约数（service.go 1331 vs ~1199 等），提示既有文档/记录基于旧版本代码，重读结论以本报告为准。
14. **local.go:429 硬编码 admin 日志的旧记录不成立**（现为按目录名查用户的 DB 查询；全包无硬编码 'admin' 日志）。