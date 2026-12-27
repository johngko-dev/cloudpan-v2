package handler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/net/webdav"

	"cloudpan/internal/fscore"
	"cloudpan/internal/middleware"
	"cloudpan/internal/model"
)

// DavFS 把本地存储策略映射为 WebDAV 文件系统：/{盘符}/...
// 所有操作统一经 fscore.Driver 走元数据文件树 + Blob 对象存储，不再直接触碰 POSIX 用户目录。
type DavFS struct {
	Svc *fscore.Service
}

func (d *DavFS) resolve(name string) (*model.Policy, string, error) {
	name = strings.TrimPrefix(name, "/")
	if name == "" {
		return nil, "", os.ErrNotExist
	}
	parts := strings.SplitN(name, "/", 2)
	letter := parts[0]
	rest := "/"
	if len(parts) > 1 {
		rest = "/" + parts[1]
	}
	var p model.Policy
	if err := model.DB.Where("letter = ? AND type = 'local'", strings.ToUpper(letter)).First(&p).Error; err != nil {
		return nil, "", os.ErrNotExist
	}
	return &p, rest, nil
}

// davUserKey 请求上下文中的 WebDAV 登录用户（DavAuth 写入）
type davUserKey struct{}

func davUserOf(ctx context.Context) *model.User {
	if v := ctx.Value(davUserKey{}); v != nil {
		if u, ok := v.(*model.User); ok {
			return u
		}
	}
	return nil
}

func (d *DavFS) driver(ctx context.Context, name string) (*model.Policy, *model.User, string, fscore.Driver, error) {
	p, rest, err := d.resolve(name)
	if err != nil {
		return nil, nil, "", nil, err
	}
	u := davUserOf(ctx)
	if u == nil || u.ID == 0 {
		return nil, nil, "", nil, os.ErrPermission
	}
	drv, err := d.Svc.DriverFor(p, u)
	if err != nil {
		return nil, nil, "", nil, err
	}
	return p, u, rest, drv, nil
}

// davRejectIfEditLocked B13：WebDAV 写路径被他人编辑锁持有则拒绝
func (d *DavFS) davRejectIfEditLocked(ctx context.Context, name string) error {
	p, rest, err := d.resolve(name)
	if err != nil || rest == "/" {
		return nil
	}
	u := davUserOf(ctx)
	var uid uint
	if u != nil {
		uid = u.ID
	}
	if vp, ok := cleanLockPath(rest); ok {
		if en := editLockHeldByOther(p.ID, vp, uid); en != nil {
			return fmt.Errorf("423 locked: 文件正被 %s 编辑，请关闭编辑器后再写入", en.Name)
		}
	}
	return nil
}

func (d *DavFS) Mkdir(ctx context.Context, name string, perm os.FileMode) error {
	p, _, rest, drv, err := d.driver(ctx, name)
	if err != nil {
		return err
	}
	if err := drv.Mkdir(rest); err != nil {
		return err
	}
	touchPolicyUsage(p.ID)
	return nil
}

// davFile 同时用于普通文件与目录的 webdav.File 实现。
// 写入文件时先写同卷临时文件，Close 时才走 driver.CreateFile 原子提交，避免对共享 Blob 原地写入。
type davFile struct {
	drv        fscore.Driver
	pol        *model.Policy
	user       *model.User
	vp         string
	name       string
	info       os.FileInfo
	f          *os.File
	tempPath   string
	writable   bool
	dirEntries []fs.FileInfo
	dirOff     int
	closed     bool
}

func entryInfo(name string, e fscore.Entry) os.FileInfo {
	nm := name
	if nm == "" {
		nm = e.Name
	}
	if nm == "" {
		nm = "/"
	}
	return &davFileInfo{name: nm, dir: e.IsDir, size: e.Size, mtime: time.UnixMilli(e.ModTime)}
}

func (f *davFile) Read(p []byte) (int, error) {
	if f.f == nil {
		return 0, errors.New("目录不支持读取")
	}
	return f.f.Read(p)
}
func (f *davFile) Write(p []byte) (int, error) {
	if f.f == nil || !f.writable {
		return 0, errors.New("文件不可写")
	}
	return f.f.Write(p)
}
func (f *davFile) Seek(offset int64, whence int) (int64, error) {
	if f.f == nil {
		return 0, errors.New("目录不支持定位")
	}
	return f.f.Seek(offset, whence)
}
func (f *davFile) Readdir(count int) ([]fs.FileInfo, error) {
	if f.dirEntries == nil {
		return nil, errors.New("不是目录")
	}
	if f.dirOff >= len(f.dirEntries) {
		if count > 0 {
			return nil, io.EOF
		}
		return []fs.FileInfo{}, nil
	}
	end := len(f.dirEntries)
	if count > 0 && f.dirOff+count < end {
		end = f.dirOff + count
	}
	out := f.dirEntries[f.dirOff:end]
	f.dirOff = end
	return out, nil
}
func (f *davFile) Stat() (fs.FileInfo, error) { return f.info, nil }

func (f *davFile) Close() error {
	if f.closed {
		return nil
	}
	f.closed = true
	if f.f != nil {
		_ = f.f.Close()
	}
	if !f.writable {
		return nil
	}
	defer func() {
		if f.tempPath != "" {
			_ = os.Remove(f.tempPath)
		}
	}()
	// 配额检查（按最新属主用量）：WebDAV 写入同样受配额约束
	var u model.User
	if f.user != nil && model.DB.First(&u, f.user.ID).Error == nil {
		var g model.UserGroup
		model.DB.First(&g, u.GroupID)
		var newSize int64
		if fi, err := os.Stat(f.tempPath); err == nil {
			newSize = fi.Size()
		}
		oldSize := int64(0)
		if e, err := f.drv.Stat(f.vp); err == nil && !e.IsDir {
			oldSize = e.Size
		}
		pid := uint(0)
		if f.pol != nil {
			pid = f.pol.ID
		}
		if pid == 0 {
			return fmt.Errorf("存储策略不存在")
		}
		if quotaExceeded(&u, &g, pid, newSize-oldSize) {
			limit, _ := effectivePolicyQuota(&u, &g, pid)
			return fmt.Errorf("超出该存储配额：已用 %dMB / 上限 %dMB", policyUsedBytes(u.ID, pid)>>20, limit>>20)
		}
		tf, err := os.Open(f.tempPath)
		if err != nil {
			return err
		}
		cerr := f.drv.CreateFile(f.vp, tf)
		_ = tf.Close()
		if cerr != nil {
			return cerr
		}
		delta := newSize - oldSize
		if delta != 0 {
			adjustPolicyUsage(u.ID, pid, delta)
		}
	}
	if f.pol != nil {
		touchPolicyUsage(f.pol.ID)
	}
	return nil
}

func (d *DavFS) OpenFile(ctx context.Context, name string, flag int, perm os.FileMode) (webdav.File, error) {
	writing := flag&(os.O_WRONLY|os.O_RDWR|os.O_APPEND|os.O_CREATE|os.O_TRUNC) != 0
	if writing {
		if err := d.davRejectIfEditLocked(ctx, name); err != nil {
			return nil, err
		}
	}
	p, u, rest, drv, err := d.driver(ctx, name)
	if err != nil {
		return nil, err
	}
	e, serr := drv.Stat(rest)
	exists := serr == nil
	if exists && e.IsDir {
		if writing {
			return nil, errors.New("不能以文件方式打开目录")
		}
		children, lerr := drv.List(rest)
		if lerr != nil {
			return nil, lerr
		}
		entries := make([]fs.FileInfo, 0, len(children))
		for _, ch := range children {
			entries = append(entries, entryInfo(ch.Name, ch))
		}
		nm := path.Base(strings.TrimSuffix(name, "/"))
		if nm == "." || nm == "/" {
			nm = "/"
		}
		return &davFile{drv: drv, pol: p, user: u, vp: rest, name: nm,
			info: &davFileInfo{name: nm, dir: true, mtime: time.Now()}, dirEntries: entries}, nil
	}
	if !exists && !writing {
		return nil, os.ErrNotExist
	}
	nm := path.Base(rest)
	if rest == "/" {
		nm = path.Base(strings.TrimSuffix(name, "/"))
	}
	if !writing {
		rc, oerr := drv.Open(rest)
		if oerr != nil {
			return nil, oerr
		}
		var info os.FileInfo
		if exists {
			info = entryInfo(nm, *e)
		} else {
			info = &davFileInfo{name: nm, mtime: time.Now()}
		}
		return &davFile{drv: drv, pol: p, user: u, vp: rest, name: nm, info: info, f: rc.(*os.File)}, nil
	}
	// 写打开：现有内容复制到临时文件，Close 时原子提交为 Blob
	if err := os.MkdirAll(d.Svc.TmpDir, 0o755); err != nil {
		return nil, err
	}
	tf, err := os.CreateTemp(d.Svc.TmpDir, "dav-*")
	if err != nil {
		return nil, err
	}
	tmpPath := tf.Name()
	_ = tf.Close()
	if exists && flag&os.O_TRUNC == 0 {
		rc, oerr := drv.Open(rest)
		if oerr != nil {
			_ = os.Remove(tmpPath)
			return nil, oerr
		}
		out, cerr := os.OpenFile(tmpPath, os.O_WRONLY|os.O_TRUNC, 0o600)
		if cerr != nil {
			_ = rc.Close()
			_ = os.Remove(tmpPath)
			return nil, cerr
		}
		_, _ = io.Copy(out, rc)
		_ = out.Close()
		_ = rc.Close()
	}
	ff, ferr := os.OpenFile(tmpPath, flag, 0o600)
	if ferr != nil {
		_ = os.Remove(tmpPath)
		return nil, ferr
	}
	var info os.FileInfo
	if exists {
		info = entryInfo(nm, *e)
	} else {
		info = &davFileInfo{name: nm, mtime: time.Now()}
	}
	return &davFile{drv: drv, pol: p, user: u, vp: rest, name: nm, info: info, f: ff, tempPath: tmpPath, writable: true}, nil
}

func (d *DavFS) RemoveAll(ctx context.Context, name string) error {
	if err := d.davRejectIfEditLocked(ctx, name); err != nil {
		return err
	}
	if strings.HasSuffix(name, "/") || name == "" {
		return os.ErrInvalid
	}
	p, u, rest, drv, err := d.driver(ctx, name)
	if err != nil {
		return err
	}
	if rest == "/" {
		return os.ErrPermission
	}
	if _, serr := drv.Stat(rest); serr != nil {
		return serr
	}
	if md := fscore.MetaOf(drv); md != nil {
		if _, terr := md.TrashEntry(rest, u.ID); terr != nil {
			return terr
		}
	} else if derr := drv.Delete(rest); derr != nil {
		return derr
	}
	touchPolicyUsage(p.ID)
	return nil
}

func (d *DavFS) Rename(ctx context.Context, oldName, newName string) error {
	if err := d.davRejectIfEditLocked(ctx, oldName); err != nil {
		return err
	}
	op, _, orest, odrv, err := d.driver(ctx, oldName)
	if err != nil {
		return err
	}
	np, _, nrest, _, err := d.driver(ctx, newName)
	if err != nil {
		return err
	}
	if op.ID != np.ID || orest == "/" || nrest == "/" {
		return errors.New("WebDAV 仅支持同一存储盘内重命名/移动")
	}
	if err := d.davRejectIfEditLocked(ctx, newName); err != nil {
		return err
	}
	oldBase, newBase := path.Base(orest), path.Base(nrest)
	newDir := path.Dir(nrest)
	if oldBase == newBase && path.Dir(orest) != newDir {
		if err := odrv.Move(orest, newDir); err != nil {
			return err
		}
	} else {
		if err := odrv.Rename(orest, newBase); err != nil {
			return err
		}
		if path.Dir(orest) != newDir {
			moved := path.Join(path.Dir(orest), newBase)
			if err := odrv.Move(moved, newDir); err != nil {
				return err
			}
		}
	}
	syncPathReferences(op.ID, orest, nrest)
	touchPolicyUsage(op.ID)
	return nil
}

func (d *DavFS) Stat(ctx context.Context, name string) (os.FileInfo, error) {
	// 根 / 的盘符目录由 DavHandler 提前拦截；这里处理 /C 及以下
	_, _, rest, drv, err := d.driver(ctx, name)
	if err != nil {
		return nil, err
	}
	e, serr := drv.Stat(rest)
	if serr != nil {
		return nil, serr
	}
	nm := path.Base(strings.TrimSuffix(name, "/"))
	if rest == "/" || nm == "." || nm == "/" || nm == "" {
		if rest == "/" {
			// 盘符名如 C
			parts := strings.Split(strings.TrimPrefix(name, "/"), "/")
			if len(parts) > 0 && parts[0] != "" {
				nm = parts[0]
			} else {
				nm = "/"
			}
		} else {
			nm = "/"
		}
	}
	fi := entryInfo(nm, *e)
	return fi, nil
}

// davFileInfo 用于根目录与盘符目录
type davFileInfo struct {
	name  string
	dir   bool
	size  int64
	mtime time.Time
}

func (f *davFileInfo) Name() string { return f.name }
func (f *davFileInfo) Size() int64  { return f.size }
func (f *davFileInfo) Mode() fs.FileMode {
	if f.dir {
		return fs.ModeDir | 0o755
	}
	return 0o644
}
func (f *davFileInfo) ModTime() time.Time { return f.mtime }
func (f *davFileInfo) IsDir() bool        { return f.dir }
func (f *davFileInfo) Sys() interface{}   { return nil }

// DavAuth Basic Auth：用户名 + 独立 WebDAV 密码，路径前缀 /dav/{username}/
func DavAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		settings := GetSiteSettings()
		if settings["webdav_enabled"] != "true" {
			c.String(http.StatusForbidden, "WebDAV 未启用")
			c.Abort()
			return
		}
		user, pass, ok := c.Request.BasicAuth()
		if !ok {
			c.Header("WWW-Authenticate", `Basic realm="CloudPan WebDAV"`)
			c.String(http.StatusUnauthorized, "需要认证")
			c.Abort()
			return
		}
		// 与 Web 登录同一套失败锁定（IP+用户名，5 次失败锁 15 分钟），防 WebDAV 密码暴破
		// 用户名规范化（大小写不敏感，见 Login 中的说明），避免轮换大小写绕过锁定
		lockKey := c.ClientIP() + "|" + strings.ToLower(strings.TrimSpace(user))
		if loginLocked(lockKey) {
			c.String(http.StatusTooManyRequests, "失败次数过多，已临时锁定，请 15 分钟后再试")
			c.Abort()
			return
		}
		var u model.User
		if err := model.DB.Where("username = ? AND disabled = false", user).First(&u).Error; err != nil {
			dummyCompare(pass) // 抹平与密码错误路径的耗时差，防时序枚举
			loginFail(lockKey)
			c.String(http.StatusUnauthorized, "用户名或密码错误")
			c.Abort()
			return
		}
		if u.WebdavPasswordHash == "" || bcryptCompare(u.WebdavPasswordHash, pass) != nil {
			loginFail(lockKey)
			c.String(http.StatusUnauthorized, "用户名或密码错误")
			c.Abort()
			return
		}
		loginFails.Delete(lockKey)
		var g model.UserGroup
		model.DB.First(&g, u.GroupID)
		if !g.AllowWebdav {
			c.String(http.StatusForbidden, "当前用户组未启用 WebDAV")
			c.Abort()
			return
		}
		// 只读用户组：WebDAV 只放行读操作，拒绝一切变更请求
		if g.ReadOnly {
			switch c.Request.Method {
			case http.MethodPut, http.MethodDelete, http.MethodPost, "MKCOL", "COPY", "MOVE", "PROPPATCH":
				c.String(http.StatusForbidden, "当前用户组为只读")
				c.Abort()
				return
			}
		}
		// /dav/{username}/... 校验用户名一致
		rest := strings.TrimPrefix(c.Request.URL.Path, "/dav/")
		if rest != "" && !strings.HasPrefix(rest, user+"/") && rest != user {
			c.String(http.StatusForbidden, "只能访问自己的目录空间")
			c.Abort()
			return
		}
		c.Request.URL.Path = strings.TrimPrefix("/"+rest, "/"+user)
		if c.Request.URL.Path == "" || c.Request.URL.Path == "/" {
			c.Request.URL.Path = "/"
		}
		c.Set("davUser", &u)
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), davUserKey{}, &u))
		c.Next()
	}
}

func DavHandler(svc *fscore.Service) http.Handler {
	davFS := &DavFS{Svc: svc}
	// 根路径（/）自定义为盘符列表：借 webdav.Handler 处理其余
	h := webdav.Handler{
		FileSystem: davFS,
		LockSystem: webdav.NewMemLS(),
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "" {
			// PROPFIND 根：仅返回 200，客户端再进入具体盘符
			w.WriteHeader(http.StatusOK)
			return
		}
		letter := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 2)[0]
		var cnt int64
		model.DB.Model(&model.Policy{}).Where("letter = ? AND type='local' AND status != 'disabled'", strings.ToUpper(letter)).Count(&cnt)
		if cnt == 0 {
			http.Error(w, fmt.Sprintf("盘符 %s 不存在", letter), http.StatusNotFound)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// RegisterDav 挂到 gin（非 /api 前缀）。WebDAV 方法多为非标准动词，需逐个注册
func RegisterDav(r *gin.Engine, svc *fscore.Service) {
	handler := DavHandler(svc)
	limiter := middleware.NewIPRateLimiter(30, 10) // /dav 独立 IP 限流（30 次/分钟），防批量探测与口令爆破
	dav := func(c *gin.Context) {
		// 功能门控：WebDAV 被管理员停用时拒绝挂载
		if !model.AppEnabled("webdav") {
			c.String(http.StatusForbidden, "WebDAV 已被管理员停用")
			return
		}
		if !limiter.Allow(c.ClientIP()) {
			c.String(http.StatusTooManyRequests, "请求过于频繁，请稍后再试")
			return
		}
		DavAuth()(c)
		if c.IsAborted() {
			return
		}
		handler.ServeHTTP(c.Writer, c.Request)
	}
	methods := []string{"GET", "HEAD", "POST", "PUT", "DELETE", "OPTIONS", "PROPFIND", "PROPPATCH", "MKCOL", "COPY", "MOVE", "LOCK", "UNLOCK"}
	for _, m := range methods {
		r.Handle(m, "/dav/*rest", dav)
	}
	r.Handle("GET", "/dav", func(c *gin.Context) {
		c.String(http.StatusOK, "CloudPan WebDAV: /dav/{username}/{盘符}/...")
	})
}
