package fscore

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"cloudpan/internal/model"
)

const defaultIsolationRoot = "/CloudPanUsers"

// CloudTrashDirName 应用级云盘回收目录名（位于每个用户隔离目录内，对普通用户隐藏且禁止直接访问）。
const CloudTrashDirName = ".cloudpan_trash"

// CloudVersionDirName 应用级云盘版本目录名（位于隔离根下，按用户/文件Key/版本号存放 Office 在线编辑历史版本，
// 对普通用户与管理员文件列表均隐藏，只能由版本归档/下载/恢复/清理内部逻辑访问）。
const CloudVersionDirName = ".cloudpan_versions"

// CloudUserScopeDriver 把普通用户限制在其云盘个人目录中的驱动级沙箱。
// 虚拟 "/" = 云盘真实 "<isolationRoot>/<uid>_<username>/"；所有 Driver 方法统一走 physical 映射，
// 上层（列表、上传、删除、跨盘、任务、压缩、预览、插件 RPC、分享等）无需各自打补丁。
type CloudUserScopeDriver struct {
	base     Driver
	scopeDir string // 真实个人目录（绝对虚拟路径，不带尾斜杠）
	mu       sync.Mutex
	ensured  atomic.Bool
}

// CloudUserDirName 计算用户隔离目录名：<uid>_<安全用户名>；中文等特殊字符用 u<uid> 兜底。
// 用 uid 保证唯一，用户名变更不丢目录。
func CloudUserDirName(u *model.User) string {
	if u == nil || u.ID == 0 {
		return "u0"
	}
	name := strings.TrimSpace(u.Username)
	ok := name != "" && name != "." && name != ".."
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.' {
			continue
		}
		ok = false
		break
	}
	if !ok || len(name) > 48 || strings.Contains(name, "..") {
		return fmt.Sprintf("u%d", u.ID)
	}
	return fmt.Sprintf("%d_%s", u.ID, name)
}

// IsolationRootOf 读取策略配置的隔离根（Options.isolation_root），默认 /CloudPanUsers。
func IsolationRootOf(p *model.Policy) string {
	root := defaultIsolationRoot
	if p != nil {
		if v := strings.TrimSpace(p.Opts()["isolation_root"]); v != "" {
			if c, err := strictScopePath(v); err == nil && c != "/" {
				root = c
			}
		}
	}
	return root
}

// NewCloudUserScopeDriver 为普通用户构造云盘个人目录沙箱；管理员不调用此包装，保持全盘视图。
func NewCloudUserScopeDriver(base Driver, p *model.Policy, u *model.User) *CloudUserScopeDriver {
	root := IsolationRootOf(p)
	return &CloudUserScopeDriver{base: base, scopeDir: path.Join(root, CloudUserDirName(u))}
}

// ScopeDir 返回隔离目录（供测试/诊断，不返回给普通用户）。
func (d *CloudUserScopeDriver) ScopeDir() string { return d.scopeDir }

// BaseDriver 返回被包装的底层云盘驱动（仅供云端版本归档/清理等内部逻辑使用）。
func (d *CloudUserScopeDriver) BaseDriver() Driver { return d.base }

// RealPath 把用户虚拟路径映射为云盘真实物理路径（仅供云端版本内部逻辑使用）。
func (d *CloudUserScopeDriver) RealPath(vp string) (string, error) { return d.physical(vp) }

// strictScopePath 严格校验并规整用户传入的虚拟路径：拒绝反斜杠、NUL、..、URL 二次编码穿越。
func strictScopePath(p string) (string, error) {
	if p == "" {
		return "/", nil
	}
	if strings.ContainsAny(p, "\\\x00") || !strings.HasPrefix(p, "/") {
		return "", ErrBadPath
	}
	check := p
	for i := 0; i < 3; i++ {
		dec, err := url.PathUnescape(check)
		if err != nil {
			if strings.Contains(err.Error(), "invalid URL escape") {
				// 文件名中的普通百分号不是合法转义时按字面处理，但不能因此放宽 .. 检查
				break
			}
			return "", ErrBadPath
		}
		if dec == check {
			break
		}
		if strings.ContainsAny(dec, "\\\x00") {
			return "", ErrBadPath
		}
		for _, seg := range strings.Split(dec, "/") {
			if seg == ".." {
				return "", ErrBadPath
			}
		}
		check = dec
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return "", ErrBadPath
		}
	}
	c := path.Clean(p)
	if c == "." || !strings.HasPrefix(c, "/") {
		return "", ErrBadPath
	}
	return c, nil
}

func (d *CloudUserScopeDriver) physical(vp string) (string, error) {
	c, err := strictScopePath(vp)
	if err != nil {
		return "", err
	}
	if c == "/" {
		return d.scopeDir, nil
	}
	// 禁止普通用户通过路径拼接直接访问/操作隐藏回收目录、版本目录，只能走应用级接口。
	for _, seg := range strings.Split(c, "/") {
		if seg == CloudTrashDirName || seg == CloudVersionDirName {
			return "", errors.New("禁止访问系统保留目录")
		}
	}
	return path.Join(d.scopeDir, strings.TrimPrefix(c, "/")), nil
}

// ensure 首次访问时懒创建个人目录；创建失败返回明确错误并 fail-closed，绝不回退到云盘根目录。
func (d *CloudUserScopeDriver) ensure() error {
	if d.ensured.Load() {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ensured.Load() {
		return nil
	}
	if st, err := d.base.Stat(d.scopeDir); err == nil && st != nil && st.IsDir {
		d.ensured.Store(true)
		return nil
	}
	parent := path.Dir(d.scopeDir)
	if parent != "/" && parent != "." {
		_ = d.base.Mkdir(parent) // 已存在时驱动可能报错，忽略，随后以 Stat/Mkdir 结果为准
	}
	if err := d.base.Mkdir(d.scopeDir); err != nil {
		// 并发创建/部分驱动已存在报错：复查，确实存在才视为成功
		if st, serr := d.base.Stat(d.scopeDir); serr != nil || st == nil || !st.IsDir {
			return fmt.Errorf("无法创建云盘个人目录，请联系管理员检查云盘读写授权: %w", err)
		}
	}
	if st, err := d.base.Stat(d.scopeDir); err != nil || st == nil || !st.IsDir {
		return errors.New("无法创建云盘个人目录，请检查云盘授权或稍后重试")
	}
	d.ensured.Store(true)
	return nil
}

func (d *CloudUserScopeDriver) userViewEntry(e Entry) Entry {
	if e.Path != "" {
		if e.Path == d.scopeDir {
			e.Path = "/"
		} else if strings.HasPrefix(e.Path, d.scopeDir+"/") {
			e.Path = strings.TrimPrefix(e.Path, d.scopeDir)
		} else {
			// 不把物理/其他目录前缀泄漏给普通用户
			e.Path = ""
		}
	}
	return e
}

func (d *CloudUserScopeDriver) List(dir string) ([]Entry, error) {
	if _, err := d.physical(dir); err != nil {
		return nil, err
	}
	if err := d.ensure(); err != nil {
		return nil, err
	}
	dirP, _ := d.physical(dir)
	items, err := d.base.List(dirP)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(items))
	for _, it := range items {
		if it.Name == CloudTrashDirName || it.Name == CloudVersionDirName {
			continue
		}
		out = append(out, d.userViewEntry(it))
	}
	return out, nil
}

func (d *CloudUserScopeDriver) Stat(p string) (*Entry, error) {
	p, err := d.physical(p)
	if err != nil {
		return nil, err
	}
	if err := d.ensure(); err != nil {
		return nil, err
	}
	if p == d.scopeDir {
		st, e := d.base.Stat(p)
		if e != nil {
			return nil, e
		}
		if st == nil || !st.IsDir {
			return nil, errors.New("云盘个人目录状态异常")
		}
		return &Entry{Name: "/", IsDir: true, ModTime: st.ModTime}, nil
	}
	st, e := d.base.Stat(p)
	if e != nil {
		return nil, e
	}
	v := d.userViewEntry(*st)
	return &v, nil
}

func (d *CloudUserScopeDriver) Mkdir(dir string) error {
	if _, err := d.physical(dir); err != nil {
		return err
	}
	if err := d.ensure(); err != nil {
		return err
	}
	dp, _ := d.physical(dir)
	return d.base.Mkdir(dp)
}

func validLeafName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "\\/\x00")
}

func (d *CloudUserScopeDriver) Rename(p, newName string) error {
	if _, err := d.physical(p); err != nil {
		return err
	}
	if !validLeafName(newName) {
		return ErrBadPath
	}
	if err := d.ensure(); err != nil {
		return err
	}
	pp, _ := d.physical(p)
	if pp == d.scopeDir {
		return errors.New("不能重命名个人目录根")
	}
	return d.base.Rename(pp, newName)
}

func (d *CloudUserScopeDriver) Move(src, dstDir string) error {
	srcP, err := d.physical(src)
	if err != nil {
		return err
	}
	dstP, err := d.physical(dstDir)
	if err != nil {
		return err
	}
	if err := d.ensure(); err != nil {
		return err
	}
	if srcP == d.scopeDir {
		return errors.New("不能移动个人目录根")
	}
	return d.base.Move(srcP, dstP)
}

func (d *CloudUserScopeDriver) Copy(src, dstDir string) error {
	srcP, err := d.physical(src)
	if err != nil {
		return err
	}
	dstP, err := d.physical(dstDir)
	if err != nil {
		return err
	}
	if err := d.ensure(); err != nil {
		return err
	}
	if srcP == d.scopeDir {
		return errors.New("不能复制个人目录根")
	}
	return d.base.Copy(srcP, dstP)
}

func (d *CloudUserScopeDriver) Delete(p string) error {
	pp, err := d.physical(p)
	if err != nil {
		return err
	}
	if err := d.ensure(); err != nil {
		return err
	}
	if pp == d.scopeDir {
		return errors.New("不能删除个人目录根")
	}
	return d.base.Delete(pp)
}

func (d *CloudUserScopeDriver) Open(p string) (ReadSeekCloser, error) {
	pp, err := d.physical(p)
	if err != nil {
		return nil, err
	}
	if err := d.ensure(); err != nil {
		return nil, err
	}
	if pp == d.scopeDir {
		return nil, errors.New("不能打开目录根")
	}
	return d.base.Open(pp)
}

func (d *CloudUserScopeDriver) CreateFile(p string, r io.Reader) error {
	pp, err := d.physical(p)
	if err != nil {
		return err
	}
	if pp == d.scopeDir {
		return errors.New("不能覆盖个人目录根")
	}
	if err := d.ensure(); err != nil {
		return err
	}
	return d.base.CreateFile(pp, r)
}

func (d *CloudUserScopeDriver) DirectURL(p string) (string, error) {
	pp, err := d.physical(p)
	if err != nil {
		return "", err
	}
	if err := d.ensure(); err != nil {
		return "", err
	}
	if pp == d.scopeDir {
		return "", errors.New("目录不支持直链")
	}
	return d.base.DirectURL(pp)
}

// ---- 应用级隐藏回收目录（仅回收站内部调用，绕过 public 路径访问保护） ----

var cloudTrashSeq atomic.Uint64

func cloudTrashRelPath(trashPath string) (string, error) {
	c, err := strictScopePath(trashPath)
	if err != nil {
		return "", err
	}
	prefix := "/" + CloudTrashDirName + "/"
	if !strings.HasPrefix(c, prefix) {
		return "", errors.New("非法回收站路径")
	}
	token := strings.TrimPrefix(c, prefix)
	if token == "" || strings.Contains(token, "/") || token == "." || token == ".." {
		return "", errors.New("非法回收站路径")
	}
	return token, nil
}

// CloudTrashMove 把用户文件/目录移到其个人目录内的隐藏回收目录，返回相对用户视图的回收路径。
func (d *CloudUserScopeDriver) CloudTrashMove(src string) (string, error) {
	srcP, err := d.physical(src)
	if err != nil {
		return "", err
	}
	if err := d.ensure(); err != nil {
		return "", err
	}
	if srcP == d.scopeDir {
		return "", errors.New("不能删除个人目录根")
	}
	trashDirP := path.Join(d.scopeDir, CloudTrashDirName)
	if st, serr := d.base.Stat(trashDirP); serr != nil || st == nil || !st.IsDir {
		if merr := d.base.Mkdir(trashDirP); merr != nil {
			if st2, serr2 := d.base.Stat(trashDirP); serr2 != nil || st2 == nil || !st2.IsDir {
				return "", fmt.Errorf("创建云盘回收目录失败: %w", merr)
			}
		}
	}
	origName := path.Base(srcP)
	token := fmt.Sprintf("%d_%d", time.Now().UnixNano(), cloudTrashSeq.Add(1))
	parentP := path.Dir(srcP)
	if err := d.base.Rename(srcP, token); err != nil {
		return "", err
	}
	renamedP := path.Join(parentP, token)
	if err := d.base.Move(renamedP, trashDirP); err != nil {
		_ = d.base.Rename(renamedP, origName)
		return "", err
	}
	return "/" + CloudTrashDirName + "/" + token, nil
}

// CloudTrashRestore 从隐藏回收目录恢复到原父目录（父目录丢失时回退根目录，重名自动改名）。
func (d *CloudUserScopeDriver) CloudTrashRestore(trashPath, origDir, name string) (string, error) {
	token, err := cloudTrashRelPath(trashPath)
	if err != nil {
		return "", err
	}
	if err := d.ensure(); err != nil {
		return "", err
	}
	trashDirP := path.Join(d.scopeDir, CloudTrashDirName)
	srcP := path.Join(trashDirP, token)
	if st, serr := d.base.Stat(srcP); serr != nil || st == nil {
		return "", errors.New("回收站文件不存在")
	}
	parentRel, _ := strictScopePath(origDir)
	if parentRel == "" {
		parentRel = "/"
	}
	parentP, perr := d.physical(parentRel)
	if perr != nil || parentRel == "/"+CloudTrashDirName {
		parentRel, parentP = "/", d.scopeDir
	}
	if st, serr := d.base.Stat(parentP); serr != nil || st == nil || !st.IsDir {
		parentRel, parentP = "/", d.scopeDir
	}
	if !validLeafName(name) {
		name = "恢复文件"
	}
	targetName := uniqueCloudRestoreName(d.base, parentP, name)
	if err := d.base.Rename(srcP, targetName); err != nil {
		return "", err
	}
	movedP := path.Join(trashDirP, targetName)
	if err := d.base.Move(movedP, parentP); err != nil {
		_ = d.base.Rename(movedP, token)
		return "", err
	}
	if parentRel == "/" {
		return "/" + targetName, nil
	}
	return parentRel + "/" + targetName, nil
}

// CloudTrashDelete 永久删除隐藏回收目录中的条目。
func (d *CloudUserScopeDriver) CloudTrashDelete(trashPath string) error {
	token, err := cloudTrashRelPath(trashPath)
	if err != nil {
		return err
	}
	if err := d.ensure(); err != nil {
		return err
	}
	srcP := path.Join(d.scopeDir, CloudTrashDirName, token)
	if err := d.base.Delete(srcP); err != nil {
		return err
	}
	return nil
}

func uniqueCloudRestoreName(base Driver, parentP, name string) string {
	baseName, ext := name, ""
	if i := strings.LastIndex(name, "."); i > 0 && i < len(name)-1 {
		baseName, ext = name[:i], name[i:]
	}
	cand := name
	for i := 1; i <= 9999; i++ {
		if st, err := base.Stat(path.Join(parentP, cand)); err != nil || st == nil {
			return cand
		}
		cand = fmt.Sprintf("%s (%d)%s", baseName, i, ext)
	}
	return name
}

func (d *CloudUserScopeDriver) Capabilities() Cap { return d.base.Capabilities() }

// Quota 普通用户不暴露云盘整盘容量/他人用量：返回本人目录占用，total=0（不限）。
func (d *CloudUserScopeDriver) Quota() (int64, int64, error) {
	if err := d.ensure(); err != nil {
		return 0, 0, err
	}
	var used int64
	var walk func(p string, depth int)
	walk = func(p string, depth int) {
		if depth > 32 {
			return
		}
		items, err := d.base.List(p)
		if err != nil {
			return
		}
		for _, it := range items {
			cp := path.Join(p, it.Name)
			if it.IsDir {
				walk(cp, depth+1)
			} else if it.Size > 0 {
				used += it.Size
			}
		}
	}
	walk(d.scopeDir, 0)
	return used, 0, nil
}

// RapidUploadDriver 支持“云端秒传预检”的云盘驱动（目前百度网盘）。
type RapidUploadDriver interface {
	RapidUpload(path string, size int64, blockMD5s []string) (bool, error)
}

// TryRapidUpload 在按用户隔离的驱动上执行云端秒传预检；驱动不支持或预检失败返回 (false, err)。
// 调用方应把预检失败视为非致命，继续普通上传。
func TryRapidUpload(d Driver, p string, size int64, blockMD5s []string) (bool, error) {
	if sc, ok := d.(*CloudUserScopeDriver); ok {
		pp, err := sc.physical(p)
		if err != nil {
			return false, err
		}
		if pp == sc.scopeDir {
			return false, errors.New("不能覆盖个人目录根")
		}
		if err := sc.ensure(); err != nil {
			return false, err
		}
		if rd, ok := sc.base.(RapidUploadDriver); ok {
			return rd.RapidUpload(pp, size, blockMD5s)
		}
		return false, nil
	}
	if rd, ok := d.(RapidUploadDriver); ok {
		return rd.RapidUpload(p, size, blockMD5s)
	}
	return false, nil
}
