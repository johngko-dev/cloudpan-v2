package fscore

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	"cloudpan/internal/model"
)

// MetaDriver 本地对象存储驱动：对外实现与云盘一致的 Driver 接口，
// 内部以数据库元数据文件树（fs_nodes）+ 不可变 Blob（objects/<sha>/...）为唯一真相。
// 普通用户只能看到自己的命名空间；管理员视图额外把其他用户目录以一级「用户名文件夹」暴露。
type MetaDriver struct {
	PolicyID  uint
	Root      string
	ReadOnly  bool
	OwnerID   uint // 当前视图用户（管理员视图为管理员本人）
	Admin     bool
	System    bool // 无用户上下文（策略级统计/运维）
	AdminName string
	NoMerge   bool
}

// NewMetaLocalView 为本地策略构造元数据驱动（u=nil 为策略级系统视图）。
func NewMetaLocalView(p *model.Policy, u *model.User) (*MetaDriver, error) {
	if p == nil {
		return nil, errors.New("存储策略为空")
	}
	if p.Type != "local" {
		return nil, errors.New("非本地存储策略")
	}
	if strings.TrimSpace(p.RootPath) == "" {
		return nil, errors.New("本地存储根目录未配置")
	}
	if err := InitBlobStore(p.RootPath); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(p.RootPath)
	if err != nil {
		return nil, err
	}
	d := &MetaDriver{PolicyID: p.ID, Root: abs, ReadOnly: p.ReadOnly}
	if u == nil {
		d.System = true
		return d, nil
	}
	d.OwnerID = u.ID
	if u.Role == "admin" {
		d.Admin = true
		d.AdminName = UserDirOf(u)
	}
	return d, nil
}

// MetaOf 判断驱动是否为旧版物理本地驱动（其余云盘驱动返回 nil）。
func MetaOf(drv Driver) *MetaDriver {
	if m, ok := drv.(*MetaDriver); ok {
		return m
	}
	return nil
}

// IsMetaLocal 当前驱动是否已切换到对象存储内核（旧版 LocalDriver/云盘返回 false）。
func IsMetaLocal(drv Driver) bool { return MetaOf(drv) != nil }

// ShareView 返回不合并其他用户目录的同构管理员视图（共享解析安全）。
func (d *MetaDriver) ShareView() *MetaDriver {
	cp := *d
	cp.NoMerge = true
	return &cp
}

func (d *MetaDriver) checkWritable() error {
	if d.ReadOnly {
		return ErrReadOnly
	}
	return nil
}

// ---- 视图路由：定位节点所属用户与用户命名空间内路径 ----

func firstSegOf(vp string) string {
	seg := strings.TrimPrefix(vp, "/")
	if i := strings.IndexByte(seg, '/'); i >= 0 {
		return seg[:i]
	}
	return seg
}

func (d *MetaDriver) ownerByDirName(name string) (uint, bool) {
	if name == "" || strings.HasPrefix(name, ".") {
		return 0, false
	}
	var s model.UserSetting
	if model.DB.Where("`key` = ? AND value = ?", "local_dir", name).First(&s).Error == nil {
		var u model.User
		if model.DB.Select("id").First(&u, s.UserID).Error == nil {
			return u.ID, true
		}
	}
	var u model.User
	if safeDirName(name) && model.DB.Select("id").Where("username = ?", name).First(&u).Error == nil {
		return u.ID, true
	}
	return 0, false
}

// resolve 将视图虚拟路径解析为实际属主 + 该用户根下的内部路径。
func (d *MetaDriver) resolve(vp string) (ownerID uint, inner string, err error) {
	c, err := Clean(vp)
	if err != nil {
		return 0, "", err
	}
	if !d.Admin {
		if d.System {
			return 0, c, nil
		}
		return d.OwnerID, c, nil
	}
	if c == "/" {
		return d.OwnerID, "/", nil
	}
	seg := firstSegOf(c)
	if seg == "" || seg == d.AdminName {
		return d.OwnerID, c, nil
	}
	// 管理员本人根目录下已有同名实体时优先走本人空间（与旧 AdminLocalDriver 一致）
	if n := rootChild(d.PolicyID, d.OwnerID, seg); n != nil {
		return d.OwnerID, c, nil
	}
	if uid, ok := d.ownerByDirName(seg); ok && uid != d.OwnerID {
		rest := strings.TrimPrefix(c, "/"+seg)
		if rest == "" {
			rest = "/"
		}
		return uid, rest, nil
	}
	return d.OwnerID, c, nil
}

func rootChild(policyID, ownerID uint, name string) *model.FsNode {
	var n model.FsNode
	if err := model.DB.Where("policy_id=? AND owner_id=? AND parent_id=0 AND name=? AND trashed_at IS NULL", policyID, ownerID, name).First(&n).Error; err != nil {
		return nil
	}
	return &n
}

// findNodeTx 按用户命名空间内路径查找活动节点；根返回 (nil,nil)。
func findNodeTx(tx *gorm.DB, policyID, ownerID uint, inner string) (*model.FsNode, error) {
	c, err := Clean(inner)
	if err != nil {
		return nil, err
	}
	if c == "/" {
		return nil, nil
	}
	parentID := uint(0)
	var cur model.FsNode
	segs := strings.Split(strings.TrimPrefix(c, "/"), "/")
	for i, seg := range segs {
		var n model.FsNode
		q := tx.Where("policy_id=? AND owner_id=? AND parent_id=? AND name=? AND trashed_at IS NULL", policyID, ownerID, parentID, seg).First(&n)
		if q.Error != nil {
			if errors.Is(q.Error, gorm.ErrRecordNotFound) {
				return nil, os.ErrNotExist
			}
			return nil, q.Error
		}
		if i < len(segs)-1 && !n.IsDir {
			return nil, os.ErrNotExist
		}
		parentID = n.ID
		cur = n
	}
	return &cur, nil
}

func nodePath(tx *gorm.DB, n *model.FsNode) string {
	if n == nil {
		return "/"
	}
	parts := []string{n.Name}
	pid := n.ParentID
	for depth := 0; pid != 0 && depth < 512; depth++ {
		var p model.FsNode
		if tx.Select("id", "parent_id", "name").First(&p, pid).Error != nil {
			break
		}
		parts = append([]string{p.Name}, parts...)
		pid = p.ParentID
	}
	return "/" + strings.Join(parts, "/")
}

func nodeEntry(n *model.FsNode) Entry {
	if n == nil {
		return Entry{}
	}
	size := n.Size
	ext := n.Ext
	if n.IsDir {
		size = 0
		ext = ""
	} else if ext == "" {
		ext = extOf(n.Name)
	}
	return Entry{Name: n.Name, IsDir: n.IsDir, Size: size, ModTime: n.ModTime.UnixMilli(), Ext: ext}
}

func (d *MetaDriver) isOtherUserRoot(ownerID uint, inner string) bool {
	return d.Admin && ownerID != d.OwnerID && inner == "/"
}

// ---- Driver 基础读操作 ----

func (d *MetaDriver) List(dir string) ([]Entry, error) {
	owner, inner, err := d.resolve(dir)
	if err != nil {
		return nil, err
	}
	var out []Entry
	if inner == "/" {
		var nodes []model.FsNode
		if err := model.DB.Where("policy_id=? AND owner_id=? AND parent_id=0 AND trashed_at IS NULL", d.PolicyID, owner).
			Order("is_dir DESC, name ASC").Find(&nodes).Error; err != nil {
			return nil, err
		}
		for i := range nodes {
			out = append(out, nodeEntry(&nodes[i]))
		}
		if d.Admin && !d.System && !d.NoMerge && dir == "/" {
			exist := map[string]bool{}
			for _, e := range out {
				exist[e.Name] = true
			}
			for _, name := range d.otherOwnerDirs() {
				if exist[name] {
					continue
				}
				out = append(out, Entry{Name: name, IsDir: true, Size: 0, ModTime: time.Now().UnixMilli()})
				exist[name] = true
			}
			sort.SliceStable(out, func(i, j int) bool {
				if out[i].IsDir != out[j].IsDir {
					return out[i].IsDir
				}
				return out[i].Name < out[j].Name
			})
		}
		return out, nil
	}
	n, err := findNodeTx(model.DB, d.PolicyID, owner, inner)
	if err != nil {
		return nil, err
	}
	if !n.IsDir {
		return nil, fmt.Errorf("不是目录")
	}
	var nodes []model.FsNode
	if err := model.DB.Where("policy_id=? AND owner_id=? AND parent_id=? AND trashed_at IS NULL", d.PolicyID, owner, n.ID).
		Order("is_dir DESC, name ASC").Find(&nodes).Error; err != nil {
		return nil, err
	}
	out = make([]Entry, 0, len(nodes))
	for i := range nodes {
		out = append(out, nodeEntry(&nodes[i]))
	}
	return out, nil
}

func (d *MetaDriver) otherOwnerDirs() []string {
	var ids []uint
	model.DB.Model(&model.FsNode{}).Where("policy_id=? AND trashed_at IS NULL AND parent_id=0 AND owner_id<>?", d.PolicyID, d.OwnerID).
		Distinct("owner_id").Pluck("owner_id", &ids)
	seen := map[string]bool{d.AdminName: true}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		var u model.User
		if model.DB.First(&u, id).Error != nil || u.Role == "admin" {
			continue
		}
		name := UserDirOf(&u)
		if name == "" || strings.HasPrefix(name, ".") || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func (d *MetaDriver) Stat(p string) (*Entry, error) {
	owner, inner, err := d.resolve(p)
	if err != nil {
		return nil, err
	}
	c, _ := Clean(p)
	if inner == "/" {
		name := "/"
		if c != "/" {
			name = path.Base(c)
		}
		return &Entry{Name: name, IsDir: true, Size: 0, ModTime: time.Now().UnixMilli()}, nil
	}
	n, err := findNodeTx(model.DB, d.PolicyID, owner, inner)
	if err != nil {
		return nil, err
	}
	e := nodeEntry(n)
	if c == "/" {
		e.Name = "/"
	}
	return &e, nil
}

// NodeAt 返回视图路径对应的活动元数据节点（根返回 nil）。
func (d *MetaDriver) NodeAt(vp string) (*model.FsNode, error) {
	owner, inner, err := d.resolve(vp)
	if err != nil {
		return nil, err
	}
	if inner == "/" {
		return nil, nil
	}
	return findNodeTx(model.DB, d.PolicyID, owner, inner)
}

// HashForPath 返回当前文件节点的内容 SHA-256（非本地元数据/目录/空节点返回 false）。
func (d *MetaDriver) HashForPath(vp string) (string, bool) {
	n, err := d.NodeAt(vp)
	if err != nil || n == nil || n.IsDir || n.BlobHash == "" {
		return "", false
	}
	return n.BlobHash, true
}

// OwnerAt 返回视图路径对应的实际文件属主。
func (d *MetaDriver) OwnerAt(vp string) (uint, error) {
	owner, _, err := d.resolve(vp)
	return owner, err
}

// ---- 写入路径 ----

func (d *MetaDriver) Open(p string) (ReadSeekCloser, error) {
	owner, inner, err := d.resolve(p)
	if err != nil {
		return nil, err
	}
	if inner == "/" {
		return nil, fmt.Errorf("不能打开目录")
	}
	n, err := findNodeTx(model.DB, d.PolicyID, owner, inner)
	if err != nil {
		return nil, err
	}
	if n.IsDir || n.BlobHash == "" {
		return nil, fmt.Errorf("不能打开目录")
	}
	return OpenBlob(d.Root, n.BlobHash)
}

func (d *MetaDriver) Mkdir(dir string) error {
	if err := d.checkWritable(); err != nil {
		return err
	}
	owner, inner, err := d.resolve(dir)
	if err != nil {
		return err
	}
	if inner == "/" {
		if d.isOtherUserRoot(owner, inner) {
			return fmt.Errorf("目标已存在")
		}
		return fmt.Errorf("不能创建根目录")
	}
	lock := PolicyLock(d.PolicyID)
	lock.Lock()
	defer lock.Unlock()
	parentPath := path.Dir(inner)
	name := path.Base(inner)
	parentID := uint(0)
	if parentPath != "/" {
		parent, err := findNodeTx(model.DB, d.PolicyID, owner, parentPath)
		if err != nil {
			return err
		}
		if !parent.IsDir {
			return fmt.Errorf("父路径不是目录")
		}
		parentID = parent.ID
	}
	var cnt int64
	model.DB.Model(&model.FsNode{}).Where("policy_id=? AND owner_id=? AND parent_id=? AND name=? AND trashed_at IS NULL", d.PolicyID, owner, parentID, name).Count(&cnt)
	if cnt > 0 {
		return fmt.Errorf("目标名称已存在")
	}
	now := time.Now()
	return model.DB.Create(&model.FsNode{PolicyID: d.PolicyID, OwnerID: owner, ParentID: parentID, Name: name, IsDir: true, ModTime: now}).Error
}

func (d *MetaDriver) Rename(p, newName string) error {
	if err := d.checkWritable(); err != nil {
		return err
	}
	if newName == "" || newName == "." || newName == ".." || strings.ContainsAny(newName, "\\/\x00") {
		return ErrBadPath
	}
	owner, inner, err := d.resolve(p)
	if err != nil {
		return err
	}
	if inner == "/" {
		if d.isOtherUserRoot(owner, inner) {
			return errors.New("用户目录不能重命名")
		}
		return errors.New("不能重命名根目录")
	}
	lock := PolicyLock(d.PolicyID)
	lock.Lock()
	defer lock.Unlock()
	n, err := findNodeTx(model.DB, d.PolicyID, owner, inner)
	if err != nil {
		return err
	}
	if path.Base(inner) == newName {
		return nil
	}
	var cnt int64
	model.DB.Model(&model.FsNode{}).Where("policy_id=? AND owner_id=? AND parent_id=? AND name=? AND trashed_at IS NULL AND id<>?", d.PolicyID, owner, n.ParentID, newName, n.ID).Count(&cnt)
	if cnt > 0 {
		return errors.New("目标名称已存在")
	}
	now := time.Now()
	return model.DB.Model(&model.FsNode{}).Where("id=?", n.ID).Updates(map[string]interface{}{"name": newName, "ext": extOf(newName), "mod_time": now}).Error
}

func (d *MetaDriver) Move(src, dstDir string) error {
	if err := d.checkWritable(); err != nil {
		return err
	}
	sOwner, sInner, err := d.resolve(src)
	if err != nil {
		return err
	}
	if sInner == "/" {
		return errors.New("不能移动根目录或用户目录")
	}
	dOwner, dInner, err := d.resolve(dstDir)
	if err != nil {
		return err
	}
	lock := PolicyLock(d.PolicyID)
	lock.Lock()
	defer lock.Unlock()
	srcNode, err := findNodeTx(model.DB, d.PolicyID, sOwner, sInner)
	if err != nil {
		return err
	}
	if path.Dir(sInner) == dInner && sOwner == dOwner {
		return nil
	}
	dstParentID := uint(0)
	if dInner != "/" {
		dp, err := findNodeTx(model.DB, d.PolicyID, dOwner, dInner)
		if err != nil || !dp.IsDir {
			return errors.New("目标目录不存在")
		}
		dstParentID = dp.ID
	}
	// 禁止把目录移进自身子树
	if srcNode.IsDir && sOwner == dOwner {
		if sInner == dInner || strings.HasPrefix(dInner+"/", sInner+"/") {
			return fmt.Errorf("不能将 %s 移动到其自身内部", srcNode.Name)
		}
	}
	var cnt int64
	model.DB.Model(&model.FsNode{}).Where("policy_id=? AND owner_id=? AND parent_id=? AND name=? AND trashed_at IS NULL", d.PolicyID, dOwner, dstParentID, srcNode.Name).Count(&cnt)
	if cnt > 0 {
		return errors.New("目标已存在同名文件")
	}
	if sOwner == dOwner {
		return model.DB.Model(&model.FsNode{}).Where("id=?", srcNode.ID).Updates(map[string]interface{}{"parent_id": dstParentID, "mod_time": time.Now()}).Error
	}
	// 跨用户移动（管理员全盘视图）：保留 NodeID/版本历史，仅改属主与父目录。
	return model.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.FsNode{}).Where("id=?", srcNode.ID).Updates(map[string]interface{}{
			"parent_id": dstParentID, "owner_id": dOwner, "mod_time": time.Now(),
		}).Error; err != nil {
			return err
		}
		return reassignSubtreeOwnerTx(tx, d.PolicyID, srcNode.ID, dOwner)
	})
}

// MoveOverwrite 同盘移动并覆盖已有同名文件：保留目标旧内容为被移动节点的一条历史版本，
// 源节点（含其版本历史与 NodeID）整体迁移到目标路径，不产生任何字节复制。
func (d *MetaDriver) MoveOverwrite(src, dstDir string, operatorID uint) error {
	if err := d.checkWritable(); err != nil {
		return err
	}
	sOwner, sInner, err := d.resolve(src)
	if err != nil {
		return err
	}
	dOwner, dInner, err := d.resolve(dstDir)
	if err != nil {
		return err
	}
	if sInner == "/" {
		return errors.New("不能移动根目录或用户目录")
	}
	lock := PolicyLock(d.PolicyID)
	lock.Lock()
	defer lock.Unlock()
	return model.DB.Transaction(func(tx *gorm.DB) error {
		srcNode, err := findNodeTx(tx, d.PolicyID, sOwner, sInner)
		if err != nil {
			return err
		}
		if srcNode.IsDir {
			return errors.New("目标已存在同名目录")
		}
		dstParentID := uint(0)
		if dInner != "/" {
			dp, err := findNodeTx(tx, d.PolicyID, dOwner, dInner)
			if err != nil || !dp.IsDir {
				return errors.New("目标目录不存在")
			}
			dstParentID = dp.ID
		}
		name := srcNode.Name
		var dst model.FsNode
		derr := tx.Where("policy_id=? AND owner_id=? AND parent_id=? AND name=? AND trashed_at IS NULL", d.PolicyID, dOwner, dstParentID, name).First(&dst).Error
		now := time.Now()
		if derr == nil {
			if dst.IsDir {
				return errors.New("目标已存在同名目录")
			}
			if dst.ID != srcNode.ID {
				versionAllocMu.Lock()
				var maxVer int
				tx.Model(&model.FileVersion{}).Select("COALESCE(MAX(version), 0)").Where("node_id = ? AND policy_id = ?", srcNode.ID, d.PolicyID).Scan(&maxVer)
				destPath := path.Join(dstDir, name)
				ver := model.FileVersion{UserID: dOwner, PolicyID: d.PolicyID, NodeID: srcNode.ID, Path: destPath,
					Version: maxVer + 1, Size: dst.Size, BlobHash: dst.BlobHash, Ext: extOf(name), Operator: userName(operatorID)}
				err := tx.Create(&ver).Error
				if err == nil {
					err = BlobRefSetTx(tx, d.PolicyID, dOwner, "version", ver.ID, ver.BlobHash, ver.Size)
				}
				versionAllocMu.Unlock()
				if err != nil {
					return err
				}
				if err := pruneVersionsNodeTx(tx, dOwner, srcNode.ID); err != nil {
					return err
				}
				if err := deleteSubtreeTx(tx, d, &dst, true); err != nil {
					return err
				}
			}
		} else if !errors.Is(derr, gorm.ErrRecordNotFound) {
			return derr
		}
		if sOwner != dOwner {
			if err := tx.Model(&model.FsNode{}).Where("id=?", srcNode.ID).Updates(map[string]interface{}{
				"parent_id": dstParentID, "owner_id": dOwner, "name": name, "ext": extOf(name), "mod_time": now,
			}).Error; err != nil {
				return err
			}
			return reassignSubtreeOwnerTx(tx, d.PolicyID, srcNode.ID, dOwner)
		}
		return tx.Model(&model.FsNode{}).Where("id=?", srcNode.ID).Updates(map[string]interface{}{
			"parent_id": dstParentID, "owner_id": dOwner, "name": name, "ext": extOf(name), "mod_time": now,
		}).Error
	})
}

func (d *MetaDriver) Copy(src, dstDir string) error {
	if err := d.checkWritable(); err != nil {
		return err
	}
	sOwner, sInner, err := d.resolve(src)
	if err != nil {
		return err
	}
	if sInner == "/" {
		return errors.New("不能复制根目录或用户目录")
	}
	dOwner, dInner, err := d.resolve(dstDir)
	if err != nil {
		return err
	}
	lock := PolicyLock(d.PolicyID)
	lock.Lock()
	defer lock.Unlock()
	srcNode, err := findNodeTx(model.DB, d.PolicyID, sOwner, sInner)
	if err != nil {
		return err
	}
	// 禁止把目录复制进自身子树，否则克隆出的新节点会再次成为源目录子节点，无限递归。
	if srcNode.IsDir && sOwner == dOwner && (sInner == dInner || strings.HasPrefix(dInner+"/", sInner+"/")) {
		return fmt.Errorf("不能将 %s 复制到其自身内部", srcNode.Name)
	}
	dstParentID := uint(0)
	if dInner != "/" {
		dp, err := findNodeTx(model.DB, d.PolicyID, dOwner, dInner)
		if err != nil || !dp.IsDir {
			return errors.New("目标目录不存在")
		}
		dstParentID = dp.ID
	}
	name, err := uniqueNodeNameTx(model.DB, d.PolicyID, dOwner, dstParentID, srcNode.Name)
	if err != nil {
		return err
	}
	return model.DB.Transaction(func(tx *gorm.DB) error {
		_, err := cloneNodeTx(tx, d, srcNode, dOwner, dstParentID, name, false)
		return err
	})
}

func uniqueNodeNameTx(tx *gorm.DB, policyID, ownerID, parentID uint, name string) (string, error) {
	base, ext := name, ""
	if i := strings.LastIndex(name, "."); i > 0 && i < len(name)-1 {
		base, ext = name[:i], name[i:]
	}
	cand := name
	for i := 1; i <= 9999; i++ {
		var cnt int64
		tx.Model(&model.FsNode{}).Where("policy_id=? AND owner_id=? AND parent_id=? AND name=? AND trashed_at IS NULL", policyID, ownerID, parentID, cand).Count(&cnt)
		if cnt == 0 {
			return cand, nil
		}
		cand = fmt.Sprintf("%s (%d)%s", base, i, ext)
	}
	return "", errors.New("目标已存在同名文件")
}

// cloneNodeTx 深拷贝元数据子树；文件节点共享同一个 Blob（只增加引用，零字节物理复制）。
func cloneNodeTx(tx *gorm.DB, d *MetaDriver, src *model.FsNode, dstOwner, dstParentID uint, name string, copyVersions bool) (*model.FsNode, error) {
	return cloneNodeTxDepth(tx, d, src, dstOwner, dstParentID, name, copyVersions, 0)
}

const maxCloneDepth = 256

func cloneNodeTxDepth(tx *gorm.DB, d *MetaDriver, src *model.FsNode, dstOwner, dstParentID uint, name string, copyVersions bool, depth int) (*model.FsNode, error) {
	if depth > maxCloneDepth {
		return nil, fmt.Errorf("目录层级超过上限 %d，已中止复制", maxCloneDepth)
	}
	now := time.Now()
	n := model.FsNode{PolicyID: d.PolicyID, OwnerID: dstOwner, ParentID: dstParentID, Name: name,
		IsDir: src.IsDir, Size: src.Size, BlobHash: src.BlobHash, Ext: extOf(name), ModTime: now}
	if src.IsDir {
		n.Size = 0
		n.BlobHash = ""
	}
	if src.IsDir {
		if err := tx.Create(&n).Error; err != nil {
			return nil, err
		}
		var children []model.FsNode
		if err := tx.Where("policy_id=? AND owner_id=? AND parent_id=? AND trashed_at IS NULL", d.PolicyID, src.OwnerID, src.ID).Find(&children).Error; err != nil {
			return nil, err
		}
		for i := range children {
			if _, err := cloneNodeTxDepth(tx, d, &children[i], dstOwner, n.ID, children[i].Name, copyVersions, depth+1); err != nil {
				return nil, err
			}
		}
		return &n, nil
	}
	if err := tx.Create(&n).Error; err != nil {
		return nil, err
	}
	if err := BlobRefSetTx(tx, d.PolicyID, dstOwner, "node", n.ID, n.BlobHash, n.Size); err != nil {
		return nil, err
	}
	if copyVersions {
		// 预留：复制版本可按需扩展；当前复制只带当前文件内容。
	}
	return &n, nil
}

func (d *MetaDriver) Delete(p string) error {
	if err := d.checkWritable(); err != nil {
		return err
	}
	owner, inner, err := d.resolve(p)
	if err != nil {
		return err
	}
	if inner == "/" {
		if d.isOtherUserRoot(owner, inner) {
			return errors.New("用户目录不能直接删除")
		}
		return errors.New("不能删除根目录")
	}
	lock := PolicyLock(d.PolicyID)
	lock.Lock()
	defer lock.Unlock()
	n, err := findNodeTx(model.DB, d.PolicyID, owner, inner)
	if err != nil {
		return err
	}
	return model.DB.Transaction(func(tx *gorm.DB) error {
		return deleteSubtreeTx(tx, d, n, true)
	})
}

// CreateFile 写入文件：先把内容写成不可变 Blob，再在事务中归档旧版本、更新节点与引用。
// 覆盖同名文件不会原地修改任何 Blob，其他用户/版本共享同一内容不受影响。
func (d *MetaDriver) CreateFile(p string, r io.Reader) error {
	return d.createFileWithOperator(p, r, d.OwnerID, "", -1)
}

// CreateFileAs 与 CreateFile 相同，但历史版本操作者记为指定的真实编辑用户（ONLYOFFICE 保存回调用）。
func (d *MetaDriver) CreateFileAs(p string, r io.Reader, operatorID uint) error {
	if operatorID == 0 {
		operatorID = d.OwnerID
	}
	return d.createFileWithOperator(p, r, operatorID, "", -1)
}

func (d *MetaDriver) createFileWithOperator(p string, r io.Reader, operatorID uint, expectHash string, expectSize int64) error {
	if err := d.checkWritable(); err != nil {
		return err
	}
	owner, inner, err := d.resolve(p)
	if err != nil {
		return err
	}
	if inner == "/" {
		return errors.New("目标是目录")
	}
	// 先写临时内容并计算 SHA-256（不持策略锁，避免大文件阻塞其他操作）
	hash, size, err := PutBlob(d.Root, r)
	if err != nil {
		return err
	}
	if expectHash != "" && expectHash != hash {
		// 不删除同 hash 的物理对象：它可能正被其他用户引用；登记为孤儿由延迟 GC 安全回收。
		MarkOrphanBlob(d.PolicyID, hash, size)
		return errors.New("SHA-256 校验失败，文件已损坏")
	}
	if expectSize >= 0 && expectSize != size {
		MarkOrphanBlob(d.PolicyID, hash, size)
		return fmt.Errorf("大小校验失败: 期望 %d 实际 %d", expectSize, size)
	}
	if operatorID == 0 {
		operatorID = owner
	}
	lock := PolicyLock(d.PolicyID)
	lock.Lock()
	defer lock.Unlock()
	err = model.DB.Transaction(func(tx *gorm.DB) error {
		parentID, err := ensureParentsTx(tx, d.PolicyID, owner, path.Dir(inner), owner)
		if err != nil {
			return err
		}
		name := path.Base(inner)
		var old model.FsNode
		oldErr := tx.Where("policy_id=? AND owner_id=? AND parent_id=? AND name=? AND trashed_at IS NULL", d.PolicyID, owner, parentID, name).First(&old).Error
		now := time.Now()
		if oldErr == nil {
			if old.IsDir {
				return errors.New("目标是目录")
			}
			if old.BlobHash == hash && old.Size == size {
				return tx.Model(&model.FsNode{}).Where("id=?", old.ID).Updates(map[string]interface{}{"mod_time": now}).Error
			}
			if err := archiveNodeVersionTx(tx, d, &old, operatorID); err != nil {
				return err
			}
			if err := tx.Model(&model.FsNode{}).Where("id=?", old.ID).Updates(map[string]interface{}{
				"blob_hash": hash, "size": size, "ext": extOf(name), "mod_time": now,
			}).Error; err != nil {
				return err
			}
			return BlobRefSetTx(tx, d.PolicyID, owner, "node", old.ID, hash, size)
		}
		if !errors.Is(oldErr, gorm.ErrRecordNotFound) {
			return oldErr
		}
		n := model.FsNode{PolicyID: d.PolicyID, OwnerID: owner, ParentID: parentID, Name: name, IsDir: false,
			Size: size, BlobHash: hash, Ext: extOf(name), ModTime: now}
		if err := tx.Create(&n).Error; err != nil {
			return err
		}
		return BlobRefSetTx(tx, d.PolicyID, owner, "node", n.ID, hash, size)
	})
	if err != nil {
		MarkOrphanBlob(d.PolicyID, hash, size)
		return err
	}
	return nil
}

// CommitFile 提交已落盘并校验过的临时文件（分块上传合并用，免二次读取）。
func (d *MetaDriver) CommitFile(p, tmpPath, hash string, size int64, operatorID uint) error {
	if err := d.checkWritable(); err != nil {
		return err
	}
	owner, inner, err := d.resolve(p)
	if err != nil {
		return err
	}
	if inner == "/" {
		return errors.New("目标是目录")
	}
	if err := CommitBlobFile(d.Root, tmpPath, hash, size); err != nil {
		return err
	}
	if operatorID == 0 {
		operatorID = owner
	}
	lock := PolicyLock(d.PolicyID)
	lock.Lock()
	defer lock.Unlock()
	err = model.DB.Transaction(func(tx *gorm.DB) error {
		parentID, err := ensureParentsTx(tx, d.PolicyID, owner, path.Dir(inner), owner)
		if err != nil {
			return err
		}
		name := path.Base(inner)
		var old model.FsNode
		oldErr := tx.Where("policy_id=? AND owner_id=? AND parent_id=? AND name=? AND trashed_at IS NULL", d.PolicyID, owner, parentID, name).First(&old).Error
		now := time.Now()
		if oldErr == nil {
			if old.IsDir {
				return errors.New("目标是目录")
			}
			if old.BlobHash == hash && old.Size == size {
				return tx.Model(&model.FsNode{}).Where("id=?", old.ID).Updates(map[string]interface{}{"mod_time": now}).Error
			}
			if err := archiveNodeVersionTx(tx, d, &old, operatorID); err != nil {
				return err
			}
			if err := tx.Model(&model.FsNode{}).Where("id=?", old.ID).Updates(map[string]interface{}{
				"blob_hash": hash, "size": size, "ext": extOf(name), "mod_time": now,
			}).Error; err != nil {
				return err
			}
			return BlobRefSetTx(tx, d.PolicyID, owner, "node", old.ID, hash, size)
		}
		if !errors.Is(oldErr, gorm.ErrRecordNotFound) {
			return oldErr
		}
		n := model.FsNode{PolicyID: d.PolicyID, OwnerID: owner, ParentID: parentID, Name: name, IsDir: false,
			Size: size, BlobHash: hash, Ext: extOf(name), ModTime: now}
		if err := tx.Create(&n).Error; err != nil {
			return err
		}
		return BlobRefSetTx(tx, d.PolicyID, owner, "node", n.ID, hash, size)
	})
	if err != nil {
		MarkOrphanBlob(d.PolicyID, hash, size)
		return err
	}
	return nil
}

func ensureParentsTx(tx *gorm.DB, policyID, ownerID uint, dirInner string, operatorID uint) (uint, error) {
	c, err := Clean(dirInner)
	if err != nil {
		return 0, err
	}
	if c == "/" {
		return 0, nil
	}
	parentID := uint(0)
	for _, seg := range strings.Split(strings.TrimPrefix(c, "/"), "/") {
		var n model.FsNode
		err := tx.Where("policy_id=? AND owner_id=? AND parent_id=? AND name=? AND trashed_at IS NULL", policyID, ownerID, parentID, seg).First(&n).Error
		if err == nil {
			if !n.IsDir {
				return 0, fmt.Errorf("路径中的 %s 不是目录", seg)
			}
			parentID = n.ID
			continue
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, err
		}
		n = model.FsNode{PolicyID: policyID, OwnerID: ownerID, ParentID: parentID, Name: seg, IsDir: true, ModTime: time.Now()}
		if err := tx.Create(&n).Error; err != nil {
			return 0, err
		}
		parentID = n.ID
	}
	return parentID, nil
}

// InstantPut 同一用户已有相同内容时秒传：不重新传字节，直接建立新节点/新版本引用。
func (d *MetaDriver) InstantPut(p, hash string, size int64, operatorID uint) error {
	if err := d.checkWritable(); err != nil {
		return err
	}
	if size < 0 || !ValidateBlobHash(hash) {
		return errors.New("内容指纹非法")
	}
	if !BlobExists(d.Root, hash, size) {
		return errors.New("秒传源丢失")
	}
	owner, inner, err := d.resolve(p)
	if err != nil {
		return err
	}
	if inner == "/" {
		return errors.New("目标是目录")
	}
	if operatorID == 0 {
		operatorID = owner
	}
	lock := PolicyLock(d.PolicyID)
	lock.Lock()
	defer lock.Unlock()
	// 策略锁内二次核对对象记录与物理文件，避免与延迟 GC/其他清理并发时复活已删除对象。
	if !BlobExists(d.Root, hash, size) {
		return errors.New("秒传源丢失")
	}
	return model.DB.Transaction(func(tx *gorm.DB) error {
		var obj model.BlobObject
		if err := tx.Where("policy_id = ? AND hash = ?", d.PolicyID, hash).First(&obj).Error; err != nil {
			return errors.New("秒传源不存在")
		}
		if obj.Size != size {
			return errors.New("秒传源大小不一致")
		}
		parentID, err := ensureParentsTx(tx, d.PolicyID, owner, path.Dir(inner), owner)
		if err != nil {
			return err
		}
		name := path.Base(inner)
		var old model.FsNode
		oldErr := tx.Where("policy_id=? AND owner_id=? AND parent_id=? AND name=? AND trashed_at IS NULL", d.PolicyID, owner, parentID, name).First(&old).Error
		now := time.Now()
		if oldErr == nil {
			if old.IsDir {
				return errors.New("目标是目录")
			}
			if old.BlobHash == hash && old.Size == size {
				return tx.Model(&model.FsNode{}).Where("id=?", old.ID).Updates(map[string]interface{}{"mod_time": now}).Error
			}
			if err := archiveNodeVersionTx(tx, d, &old, operatorID); err != nil {
				return err
			}
			if err := tx.Model(&model.FsNode{}).Where("id=?", old.ID).Updates(map[string]interface{}{
				"blob_hash": hash, "size": size, "ext": extOf(name), "mod_time": now,
			}).Error; err != nil {
				return err
			}
			return BlobRefSetTx(tx, d.PolicyID, owner, "node", old.ID, hash, size)
		}
		if !errors.Is(oldErr, gorm.ErrRecordNotFound) {
			return oldErr
		}
		n := model.FsNode{PolicyID: d.PolicyID, OwnerID: owner, ParentID: parentID, Name: name, IsDir: false,
			Size: size, BlobHash: hash, Ext: extOf(name), ModTime: now}
		if err := tx.Create(&n).Error; err != nil {
			return err
		}
		return BlobRefSetTx(tx, d.PolicyID, owner, "node", n.ID, hash, size)
	})
}

// PromoteNode 把已写入目标盘的临时节点落位到最终路径（fs_jobs 复制任务专用）。
// 若目标已存在同名文件，会自动归档旧版本；内容 Blob 零拷贝复用，不二次读写磁盘。
func (d *MetaDriver) PromoteNode(srcVP, dstVP string, operatorID uint) error {
	if err := d.checkWritable(); err != nil {
		return err
	}
	sOwner, sInner, err := d.resolve(srcVP)
	if err != nil {
		return err
	}
	dOwner, dInner, err := d.resolve(dstVP)
	if err != nil {
		return err
	}
	if sInner == "/" || dInner == "/" {
		return errors.New("目标路径非法")
	}
	lock := PolicyLock(d.PolicyID)
	lock.Lock()
	defer lock.Unlock()
	return model.DB.Transaction(func(tx *gorm.DB) error {
		src, err := findNodeTx(tx, d.PolicyID, sOwner, sInner)
		if err != nil {
			return err
		}
		if src.IsDir {
			return errors.New("PromoteNode 仅支持文件")
		}
		dstParentID, err := ensureParentsTx(tx, d.PolicyID, dOwner, path.Dir(dInner), dOwner)
		if err != nil {
			return err
		}
		name := path.Base(dInner)
		var dst model.FsNode
		derr := tx.Where("policy_id=? AND owner_id=? AND parent_id=? AND name=? AND trashed_at IS NULL", d.PolicyID, dOwner, dstParentID, name).First(&dst).Error
		now := time.Now()
		if derr == nil {
			if dst.IsDir {
				return errors.New("目标是目录")
			}
			if dst.ID == src.ID {
				return nil
			}
			if dst.BlobHash != src.BlobHash || dst.Size != src.Size {
				if err := archiveNodeVersionTx(tx, d, &dst, operatorID); err != nil {
					return err
				}
				if err := tx.Model(&model.FsNode{}).Where("id=?", dst.ID).Updates(map[string]interface{}{
					"blob_hash": src.BlobHash, "size": src.Size, "ext": extOf(name), "mod_time": now,
				}).Error; err != nil {
					return err
				}
				if err := BlobRefSetTx(tx, d.PolicyID, dOwner, "node", dst.ID, src.BlobHash, src.Size); err != nil {
					return err
				}
			} else {
				if err := tx.Model(&model.FsNode{}).Where("id=?", dst.ID).Updates(map[string]interface{}{"mod_time": now}).Error; err != nil {
					return err
				}
			}
			return deleteSubtreeTx(tx, d, src, false)
		}
		if !errors.Is(derr, gorm.ErrRecordNotFound) {
			return derr
		}
		// 目标不存在：直接把临时节点移动到最终位置
		if err := tx.Model(&model.FsNode{}).Where("id=?", src.ID).Updates(map[string]interface{}{
			"parent_id": dstParentID, "owner_id": dOwner, "name": name, "ext": extOf(name), "mod_time": now,
		}).Error; err != nil {
			return err
		}
		if sOwner != dOwner {
			return reassignSubtreeOwnerTx(tx, d.PolicyID, src.ID, dOwner)
		}
		return nil
	})
}

// RestoreVersionAt 以零拷贝方式恢复历史版本：当前内容自动归档为新版本，节点重新指向历史 Blob。
func (d *MetaDriver) RestoreVersionAt(p, blobHash string, size int64, operatorID uint) error {
	if err := d.checkWritable(); err != nil {
		return err
	}
	if !BlobExists(d.Root, blobHash, size) {
		return errors.New("版本文件已丢失")
	}
	owner, inner, err := d.resolve(p)
	if err != nil {
		return err
	}
	if operatorID == 0 {
		operatorID = owner
	}
	lock := PolicyLock(d.PolicyID)
	lock.Lock()
	defer lock.Unlock()
	return model.DB.Transaction(func(tx *gorm.DB) error {
		n, err := findNodeTx(tx, d.PolicyID, owner, inner)
		if err != nil {
			return err
		}
		if n.IsDir {
			return errors.New("目标是目录")
		}
		if n.BlobHash == blobHash && n.Size == size {
			return nil
		}
		if err := archiveNodeVersionTx(tx, d, n, operatorID); err != nil {
			return err
		}
		if err := tx.Model(&model.FsNode{}).Where("id=?", n.ID).Updates(map[string]interface{}{
			"blob_hash": blobHash, "size": size, "mod_time": time.Now(),
		}).Error; err != nil {
			return err
		}
		return BlobRefSetTx(tx, d.PolicyID, owner, "node", n.ID, blobHash, size)
	})
}

// ---- 版本管理 ----

func archiveNodeVersionTx(tx *gorm.DB, d *MetaDriver, n *model.FsNode, operatorID uint) error {
	if n == nil || n.IsDir || n.BlobHash == "" {
		return nil
	}
	versionAllocMu.Lock()
	defer versionAllocMu.Unlock()
	var maxVer int
	tx.Model(&model.FileVersion{}).Select("COALESCE(MAX(version), 0)").Where("node_id = ? AND policy_id = ?", n.ID, d.PolicyID).Scan(&maxVer)
	ver := model.FileVersion{
		UserID: n.OwnerID, PolicyID: d.PolicyID, NodeID: n.ID, Path: nodePath(tx, n),
		Version: maxVer + 1, Size: n.Size, BlobHash: n.BlobHash, Ext: extOf(n.Name), Operator: userName(operatorID),
	}
	if err := tx.Create(&ver).Error; err != nil {
		return err
	}
	if err := BlobRefSetTx(tx, d.PolicyID, n.OwnerID, "version", ver.ID, ver.BlobHash, ver.Size); err != nil {
		return err
	}
	return pruneVersionsNodeTx(tx, n.OwnerID, n.ID)
}

func pruneVersionsNodeTx(tx *gorm.DB, ownerID, nodeID uint) error {
	keep, days := versionPolicyOf(ownerID)
	if keep == -1 && days <= 0 {
		return nil
	}
	var vers []model.FileVersion
	if err := tx.Where("node_id = ?", nodeID).Order("version ASC").Find(&vers).Error; err != nil {
		return err
	}
	for i := 0; i < len(vers); i++ {
		del := false
		if keep >= 0 && len(vers)-i > keep {
			del = true
		}
		if days > 0 && time.Since(vers[i].CreatedAt) > time.Duration(days)*24*time.Hour {
			del = true
		}
		if !del {
			continue
		}
		if err := BlobRefRemoveTx(tx, "version", vers[i].ID); err != nil {
			return err
		}
		if err := tx.Delete(&model.FileVersion{}, vers[i].ID).Error; err != nil {
			return err
		}
	}
	return nil
}

// RemoveNodeVersions 清理某节点（或子树）全部历史版本记录与引用。
func deleteVersionsForNodesTx(tx *gorm.DB, nodeIDs []uint) error {
	if len(nodeIDs) == 0 {
		return nil
	}
	var vers []model.FileVersion
	if err := tx.Where("node_id IN ?", nodeIDs).Find(&vers).Error; err != nil {
		return err
	}
	for _, v := range vers {
		if err := BlobRefRemoveTx(tx, "version", v.ID); err != nil {
			return err
		}
		if err := tx.Delete(&model.FileVersion{}, v.ID).Error; err != nil {
			return err
		}
	}
	return nil
}

// ---- 子树辅助 ----

func subtreeIDsTx(tx *gorm.DB, policyID, rootID uint) ([]uint, error) {
	ids := []uint{rootID}
	frontier := []uint{rootID}
	for depth := 0; depth < 512 && len(frontier) > 0; depth++ {
		var children []uint
		if err := tx.Model(&model.FsNode{}).Where("policy_id=? AND parent_id IN ?", policyID, frontier).Pluck("id", &children).Error; err != nil {
			return nil, err
		}
		if len(children) == 0 {
			break
		}
		ids = append(ids, children...)
		frontier = children
	}
	return ids, nil
}

// reassignSubtreeOwnerTx 在管理员跨用户移动后同步节点、历史版本与引用账本的属主。
func reassignSubtreeOwnerTx(tx *gorm.DB, policyID, rootID, newOwner uint) error {
	ids, err := subtreeIDsTx(tx, policyID, rootID)
	if err != nil {
		return err
	}
	if err := tx.Model(&model.FsNode{}).Where("policy_id=? AND id IN ?", policyID, ids).Update("owner_id", newOwner).Error; err != nil {
		return err
	}
	var verIDs []uint
	if err := tx.Model(&model.FileVersion{}).Where("policy_id=? AND node_id IN ?", policyID, ids).Pluck("id", &verIDs).Error; err != nil {
		return err
	}
	if len(verIDs) > 0 {
		if err := tx.Model(&model.FileVersion{}).Where("id IN ?", verIDs).Update("user_id", newOwner).Error; err != nil {
			return err
		}
	}
	if err := tx.Model(&model.BlobRef{}).Where("policy_id=? AND ref_type=? AND ref_id IN ?", policyID, "node", ids).Update("owner_id", newOwner).Error; err != nil {
		return err
	}
	if len(verIDs) > 0 {
		if err := tx.Model(&model.BlobRef{}).Where("policy_id=? AND ref_type=? AND ref_id IN ?", policyID, "version", verIDs).Update("owner_id", newOwner).Error; err != nil {
			return err
		}
	}
	return nil
}

func subtreeSizeTx(tx *gorm.DB, nodeIDs []uint) int64 {
	if len(nodeIDs) == 0 {
		return 0
	}
	var total int64
	var nodes []model.FsNode
	tx.Select("id", "is_dir", "size").Where("id IN ?", nodeIDs).Find(&nodes)
	for _, n := range nodes {
		if !n.IsDir {
			total += n.Size
		}
	}
	return total
}

func deleteSubtreeTx(tx *gorm.DB, d *MetaDriver, root *model.FsNode, removeVersions bool) error {
	ids, err := subtreeIDsTx(tx, d.PolicyID, root.ID)
	if err != nil {
		return err
	}
	if removeVersions || true { // 删除文件的任何形态都清理其历史版本
		if err := deleteVersionsForNodesTx(tx, ids); err != nil {
			return err
		}
	}
	var nodes []model.FsNode
	if err := tx.Where("id IN ?", ids).Find(&nodes).Error; err != nil {
		return err
	}
	for _, n := range nodes {
		if !n.IsDir && n.BlobHash != "" {
			if err := BlobRefRemoveTx(tx, "node", n.ID); err != nil {
				return err
			}
		}
	}
	return tx.Where("id IN ?", ids).Delete(&model.FsNode{}).Error
}

// ---- 回收站（本地元数据盘：软标记，不移动 Blob） ----

// TrashEntry 把路径移入回收站：节点打 TrashedAt 标记，保留 Blob 引用与配额，清理历史版本。
func (d *MetaDriver) TrashEntry(p string, deleterID uint) (*model.RecycleItem, error) {
	if err := d.checkWritable(); err != nil {
		return nil, err
	}
	c, err := Clean(p)
	if err != nil {
		return nil, err
	}
	if c == "/" {
		return nil, errors.New("不能删除根目录")
	}
	owner, inner, err := d.resolve(c)
	if err != nil {
		return nil, err
	}
	if inner == "/" {
		if d.isOtherUserRoot(owner, inner) {
			return nil, errors.New("不能直接删除用户目录")
		}
		return nil, errors.New("不能删除根目录")
	}
	lock := PolicyLock(d.PolicyID)
	lock.Lock()
	defer lock.Unlock()
	var item *model.RecycleItem
	err = model.DB.Transaction(func(tx *gorm.DB) error {
		n, err := findNodeTx(tx, d.PolicyID, owner, inner)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil // 不存在静默跳过（Delete 批量语义）
			}
			return err
		}
		ids, err := subtreeIDsTx(tx, d.PolicyID, n.ID)
		if err != nil {
			return err
		}
		totalSize := subtreeSizeTx(tx, ids)
		now := time.Now()
		if err := tx.Model(&model.FsNode{}).Where("id IN ?", ids).Updates(map[string]interface{}{
			"trashed_at": now, "trashed_by": deleterID,
		}).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.FsNode{}).Where("id = ?", n.ID).Update("trash_root", true).Error; err != nil {
			return err
		}
		// 回收站不保留历史版本（与既有产品语义一致）
		if err := deleteVersionsForNodesTx(tx, ids); err != nil {
			return err
		}
		it := model.RecycleItem{UserID: deleterID, OwnerID: owner, PolicyID: d.PolicyID, NodeID: n.ID,
			OrigParentID: n.ParentID, OrigPath: path.Dir(c), Name: n.Name, IsDir: n.IsDir, Size: totalSize, DeletedAt: now}
		if err := tx.Create(&it).Error; err != nil {
			return err
		}
		item = &it
		return nil
	})
	return item, err
}

// RestoreRecycleItem 恢复回收站条目（独立于操作者视图，按节点属主原空间恢复）。
func RestoreRecycleItem(item *model.RecycleItem) error {
	if item == nil || item.NodeID == 0 {
		return errors.New("回收站记录无效")
	}
	lock := PolicyLock(item.PolicyID)
	lock.Lock()
	defer lock.Unlock()
	return model.DB.Transaction(func(tx *gorm.DB) error {
		var n model.FsNode
		if err := tx.First(&n, item.NodeID).Error; err != nil {
			return err
		}
		ids, err := subtreeIDsTx(tx, item.PolicyID, n.ID)
		if err != nil {
			return err
		}
		parentID := n.ParentID
		if parentID != 0 {
			var p model.FsNode
			if err := tx.First(&p, parentID).Error; err != nil || p.TrashedAt != nil || !p.IsDir {
				parentID = 0
			}
		}
		// 同名冲突自动重命名（保持恢复不丢数据）
		name, err := uniqueNodeNameTx(tx, item.PolicyID, n.OwnerID, parentID, n.Name)
		if err != nil {
			return err
		}
		if err := tx.Model(&model.FsNode{}).Where("id IN ?", ids).Updates(map[string]interface{}{
			"trashed_at": nil, "trashed_by": 0, "trash_root": false,
		}).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.FsNode{}).Where("id = ?", n.ID).Updates(map[string]interface{}{
			"parent_id": parentID, "name": name, "ext": extOf(name), "mod_time": time.Now(),
		}).Error; err != nil {
			return err
		}
		return tx.Delete(&model.RecycleItem{}, item.ID).Error
	})
}

// PurgeRecycleItem 永久删除回收站条目的节点子树、版本引用与记录。
func PurgeRecycleItem(item *model.RecycleItem) error {
	if item == nil {
		return nil
	}
	lock := PolicyLock(item.PolicyID)
	lock.Lock()
	defer lock.Unlock()
	return model.DB.Transaction(func(tx *gorm.DB) error {
		if item.NodeID != 0 {
			var n model.FsNode
			if err := tx.First(&n, item.NodeID).Error; err == nil {
				if err := deleteSubtreeTx(tx, &MetaDriver{PolicyID: item.PolicyID}, &n, true); err != nil {
					return err
				}
			}
		}
		return tx.Delete(&model.RecycleItem{}, item.ID).Error
	})
}

// ---- 配额/统计 ----

func (d *MetaDriver) Quota() (used, total int64, err error) {
	err = model.DB.Model(&model.FsNode{}).Where("policy_id = ? AND is_dir = ?", d.PolicyID, false).
		Select("COALESCE(SUM(size), 0)").Scan(&used).Error
	if d.Admin || d.System {
		// 管理员/系统视图：策略内所有用户逻辑占用
	} else {
		var u int64
		err = model.DB.Model(&model.FsNode{}).Where("policy_id = ? AND owner_id = ? AND is_dir = ?", d.PolicyID, d.OwnerID, false).
			Select("COALESCE(SUM(size), 0)").Scan(&u).Error
		used = u
	}
	total = StatfsTotalBytes(d.Root)
	return used, total, err
}

// PhysicalUsage 策略对象存储真实物理占用（含版本对象与待 GC 对象）。
func PhysicalUsage(policyID uint) (used int64, objects int64) {
	var row struct {
		Used    int64
		Objects int64
	}
	model.DB.Model(&model.BlobObject{}).Where("policy_id = ?", policyID).
		Select("COALESCE(SUM(size), 0) AS used, COUNT(*) AS objects").Scan(&row)
	return row.Used, row.Objects
}

// PhysicalUsageWithStaging 返回策略真实物理占用：唯一 Blob 对象（含待 GC 对象）+ 对象暂存目录未提交文件。
func PhysicalUsageWithStaging(p *model.Policy) int64 {
	if p == nil {
		return 0
	}
	used, _ := PhysicalUsage(p.ID)
	if p.RootPath != "" {
		tmpDir := filepath.Join(BlobStoreRoot(p.RootPath), ".tmp")
		if entries, err := os.ReadDir(tmpDir); err == nil {
			for _, e := range entries {
				if info, ierr := e.Info(); ierr == nil && info.Mode().IsRegular() {
					used += info.Size()
				}
			}
		}
	}
	return used
}

// OwnerLogicalUsage 返回单个用户在某本地策略上的逻辑占用（活动文件 + 回收站，按文件逻辑大小，不按物理去重后大小）。
func OwnerLogicalUsage(policyID, ownerID uint) int64 {
	var used int64
	model.DB.Model(&model.FsNode{}).Where("policy_id = ? AND owner_id = ? AND is_dir = ?", policyID, ownerID, false).
		Select("COALESCE(SUM(size), 0)").Scan(&used)
	return used
}

// ReconcileLocalPolicyUsage 从元数据重建全策略逻辑用量与各用户 used_bytes，并返回物理占用。
func ReconcileLocalPolicyUsage(policy *model.Policy) (totalLogical, physical int64, perUser map[uint]int64, err error) {
	perUser = map[uint]int64{}
	if policy == nil {
		return 0, 0, perUser, errors.New("策略为空")
	}
	var rows []struct {
		OwnerID uint
		Used    int64
	}
	if e := model.DB.Model(&model.FsNode{}).Select("owner_id, COALESCE(SUM(size), 0) AS used").
		Where("policy_id = ? AND is_dir = ?", policy.ID, false).Group("owner_id").Scan(&rows).Error; e != nil {
		return 0, 0, perUser, e
	}
	for _, r := range rows {
		perUser[r.OwnerID] = r.Used
		totalLogical += r.Used
	}
	physical, _ = PhysicalUsage(policy.ID)
	return totalLogical, physical, perUser, nil
}

// ReconcileAllUserQuotas 同步本地策略台账与用户 used_bytes（由任务周期/旧数据导入调用）。
func ReconcileAllUserQuotas() error {
	return ReconcileLocalPoliciesAndUsers()
}

// PurgeUserLocalData 删除某用户在本地策略上的全部元数据节点、版本、回收站记录并释放 Blob 引用。
func PurgeUserLocalData(policyID, ownerID uint) error {
	lock := PolicyLock(policyID)
	lock.Lock()
	defer lock.Unlock()
	err := model.DB.Transaction(func(tx *gorm.DB) error {
		var nodes []model.FsNode
		if err := tx.Where("policy_id = ? AND owner_id = ?", policyID, ownerID).Find(&nodes).Error; err != nil {
			return err
		}
		nodeIDs := make([]uint, 0, len(nodes))
		for i := range nodes {
			nodeIDs = append(nodeIDs, nodes[i].ID)
		}
		// 版本行按“属于该用户”或“关联该用户节点”双条件兜底，避免孤立节点遗漏。
		var vers []model.FileVersion
		q := tx.Where("policy_id = ? AND user_id = ?", policyID, ownerID)
		if len(nodeIDs) > 0 {
			q = tx.Where("policy_id = ? AND (user_id = ? OR node_id IN ?)", policyID, ownerID, nodeIDs)
		}
		if err := q.Find(&vers).Error; err != nil {
			return err
		}
		for _, v := range vers {
			if err := BlobRefRemoveTx(tx, "version", v.ID); err != nil {
				return err
			}
			if err := tx.Delete(&model.FileVersion{}, v.ID).Error; err != nil {
				return err
			}
		}
		for _, id := range nodeIDs {
			if err := BlobRefRemoveTx(tx, "node", id); err != nil {
				return err
			}
		}
		if len(nodeIDs) > 0 {
			if err := tx.Where("policy_id = ? AND id IN ?", policyID, nodeIDs).Delete(&model.FsNode{}).Error; err != nil {
				return err
			}
		}
		// 清理仍残留的该用户引用账本与回收站记录（不触碰其他用户）。
		var refs []model.BlobRef
		if err := tx.Where("policy_id = ? AND owner_id = ?", policyID, ownerID).Find(&refs).Error; err != nil {
			return err
		}
		for _, r := range refs {
			if err := BlobRefRemoveTx(tx, r.RefType, r.RefID); err != nil {
				return err
			}
		}
		return tx.Where("policy_id = ? AND (owner_id = ? OR user_id = ?)", policyID, ownerID, ownerID).Delete(&model.RecycleItem{}).Error
	})
	if err != nil {
		return err
	}
	// 删除账号必须同步释放该用户独占的物理对象；仍被其他用户/版本引用的共享对象保留。
	var policy model.Policy
	if err := model.DB.First(&policy, policyID).Error; err != nil {
		return err
	}
	_, _, err = sweepZeroRefBlobsLocked(&policy)
	return err
}

func (d *MetaDriver) DirectURL(p string) (string, error) { return "", nil }

func (d *MetaDriver) Capabilities() Cap {
	return Cap{DirectDownload: false, Upload: !d.ReadOnly, StructureList: true}
}
