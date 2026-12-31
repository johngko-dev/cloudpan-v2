package handler

import (
	"bytes"
	"io"
	"net/http/httptest"
	"path"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"

	"cloudpan/internal/fscore"
	"cloudpan/internal/model"
)

type memVersionNode struct {
	data  []byte
	isDir bool
}

type memVersionDriver struct {
	mu    sync.Mutex
	nodes map[string]memVersionNode
}

func newMemVersionDriver() *memVersionDriver {
	return &memVersionDriver{nodes: map[string]memVersionNode{"/": {isDir: true}}}
}

type memSeekCloser struct{ *bytes.Reader }

func (memSeekCloser) Close() error { return nil }

func (d *memVersionDriver) ensureDirLocked(dir string) {
	dir = path.Clean("/" + strings.TrimPrefix(dir, "/"))
	if dir == "/" {
		return
	}
	parts := strings.Split(strings.TrimPrefix(dir, "/"), "/")
	cur := ""
	for _, seg := range parts {
		cur += "/" + seg
		if _, ok := d.nodes[cur]; !ok {
			d.nodes[cur] = memVersionNode{isDir: true}
		}
	}
}

func (d *memVersionDriver) List(dir string) ([]fscore.Entry, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	dir = path.Clean("/" + strings.TrimPrefix(dir, "/"))
	if n, ok := d.nodes[dir]; !ok || !n.isDir {
		return nil, io.EOF
	}
	out := []fscore.Entry{}
	prefix := dir + "/"
	if dir == "/" {
		prefix = "/"
	}
	for p, n := range d.nodes {
		if p == "/" || !strings.HasPrefix(p, prefix) {
			continue
		}
		rest := strings.TrimPrefix(p, prefix)
		if strings.Contains(rest, "/") {
			continue
		}
		out = append(out, fscore.Entry{Name: rest, IsDir: n.isDir, Size: int64(len(n.data)), ModTime: 1700000000000})
	}
	return out, nil
}

func (d *memVersionDriver) Stat(p string) (*fscore.Entry, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	p = path.Clean("/" + strings.TrimPrefix(p, "/"))
	n, ok := d.nodes[p]
	if !ok {
		return nil, io.EOF
	}
	return &fscore.Entry{Name: path.Base(p), IsDir: n.isDir, Size: int64(len(n.data)), ModTime: 1700000000000}, nil
}

func (d *memVersionDriver) Mkdir(dir string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ensureDirLocked(dir)
	return nil
}

func (d *memVersionDriver) Rename(p, newName string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	p = path.Clean("/" + strings.TrimPrefix(p, "/"))
	np := path.Join(path.Dir(p), newName)
	return d.moveLocked(p, np)
}

func (d *memVersionDriver) moveLocked(src, dst string) error {
	n, ok := d.nodes[src]
	if !ok {
		return io.EOF
	}
	prefix := src + "/"
	for k, v := range d.nodes {
		if strings.HasPrefix(k, prefix) {
			d.nodes[dst+strings.TrimPrefix(k, src)] = v
			delete(d.nodes, k)
		}
	}
	d.nodes[dst] = n
	delete(d.nodes, src)
	return nil
}

func (d *memVersionDriver) Move(src, dstDir string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	src = path.Clean("/" + strings.TrimPrefix(src, "/"))
	dstDir = path.Clean("/" + strings.TrimPrefix(dstDir, "/"))
	d.ensureDirLocked(dstDir)
	return d.moveLocked(src, path.Join(dstDir, path.Base(src)))
}

func (d *memVersionDriver) Copy(src, dstDir string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	src = path.Clean("/" + strings.TrimPrefix(src, "/"))
	dstDir = path.Clean("/" + strings.TrimPrefix(dstDir, "/"))
	n, ok := d.nodes[src]
	if !ok || n.isDir {
		return io.EOF
	}
	d.ensureDirLocked(dstDir)
	d.nodes[path.Join(dstDir, path.Base(src))] = memVersionNode{data: append([]byte(nil), n.data...)}
	return nil
}

func (d *memVersionDriver) Delete(p string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	p = path.Clean("/" + strings.TrimPrefix(p, "/"))
	if _, ok := d.nodes[p]; !ok {
		return io.EOF
	}
	prefix := p + "/"
	for k := range d.nodes {
		if k == p || strings.HasPrefix(k, prefix) {
			delete(d.nodes, k)
		}
	}
	return nil
}

func (d *memVersionDriver) Open(p string) (fscore.ReadSeekCloser, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	p = path.Clean("/" + strings.TrimPrefix(p, "/"))
	n, ok := d.nodes[p]
	if !ok || n.isDir {
		return nil, io.EOF
	}
	return memSeekCloser{bytes.NewReader(append([]byte(nil), n.data...))}, nil
}

func (d *memVersionDriver) CreateFile(p string, r io.Reader) error {
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	p = path.Clean("/" + strings.TrimPrefix(p, "/"))
	d.ensureDirLocked(path.Dir(p))
	d.nodes[p] = memVersionNode{data: b}
	return nil
}

func (d *memVersionDriver) DirectURL(string) (string, error) { return "", nil }
func (d *memVersionDriver) Quota() (int64, int64, error)     { return 0, 0, nil }
func (d *memVersionDriver) Capabilities() fscore.Cap         { return fscore.Cap{} }

func (d *memVersionDriver) hasPrefix(prefix string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	for k := range d.nodes {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	return false
}

func TestCloudOfficeVersionArchiveLifecycle(t *testing.T) {
	t.Setenv("CP_DB", "sqlite")
	t.Setenv("CP_EDITION", "community")
	t.Setenv("CP_ADMIN_USER", "admin")
	t.Setenv("CP_ADMIN_PASSWORD", "AdminPass12345")
	model.InitDB(t.TempDir())
	var g model.UserGroup
	if err := model.DB.Where("is_default = ?", true).First(&g).Error; err != nil {
		t.Fatal(err)
	}
	u := model.User{Username: "alice", PasswordHash: "x", Role: "user", GroupID: g.ID, QuotaMB: -1}
	if err := model.DB.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	p := model.Policy{Name: "百度网盘", Letter: "B", Type: "baidu", Status: "active"}
	if err := model.DB.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	fake := newMemVersionDriver()
	d := fscore.NewCloudUserScopeDriver(fake, &p, &u)
	if err := d.CreateFile("/报告.docx", strings.NewReader("v0")); err != nil {
		t.Fatal(err)
	}

	rec1, err := cloudArchiveVersion(d, &p, "/报告.docx", u.ID, u.ID, u.Username)
	if err != nil || rec1 == nil || rec1.Version != 1 {
		t.Fatalf("archive v1 failed: rec=%+v err=%v", rec1, err)
	}
	if !strings.Contains(rec1.RemotePath, "/CloudPanUsers/.cloudpan_versions/") {
		t.Fatalf("unexpected remote path: %s", rec1.RemotePath)
	}
	raw, real, err := fscore.CloudRawAndReal(d, "/报告.docx")
	if err != nil || raw != fake {
		t.Fatalf("CloudRawAndReal failed: raw=%v real=%s err=%v", raw, real, err)
	}
	if !strings.HasPrefix(real, "/CloudPanUsers/"+fscore.CloudUserDirName(&u)+"/") {
		t.Fatalf("unexpected real path: %s", real)
	}
	rc, err := raw.Open(rec1.RemotePath)
	if err != nil {
		t.Fatalf("version file missing: %v", err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(got) != "v0" {
		t.Fatalf("archived content = %q, want v0", got)
	}

	if err := d.CreateFile("/报告.docx", strings.NewReader("v1-longer")); err != nil {
		t.Fatal(err)
	}
	rec2, err := cloudArchiveVersion(d, &p, "/报告.docx", u.ID, u.ID, u.Username)
	if err != nil || rec2 == nil || rec2.Version != 2 || rec2.FileKey != rec1.FileKey {
		t.Fatalf("archive v2 failed: rec=%+v err=%v", rec2, err)
	}
	vers := cloudVersionsForFile(d, p.ID, "/报告.docx")
	if len(vers) != 2 || vers[0].Version != 2 || vers[1].Version != 1 || vers[0].Path != "/报告.docx" {
		t.Fatalf("unexpected versions: %+v", vers)
	}

	// 隐藏目录：普通用户列表不展示、路径访问被拒绝；管理员保护层同样拒绝直接访问
	if entries, _ := d.List("/"); len(entries) != 1 || entries[0].Name != "报告.docx" {
		t.Fatalf("hidden dir leaked in List: %+v", entries)
	}
	if _, err := d.Stat("/.cloudpan_versions"); err == nil {
		t.Fatal("user scope allowed .cloudpan_versions access")
	}
	guard := fscore.NewCloudAdminGuardDriver(fake)
	if _, err := guard.Stat("/CloudPanUsers/.cloudpan_versions"); err == nil {
		t.Fatal("admin guard allowed .cloudpan_versions access")
	}
	grad, greal, gerr := fscore.CloudRawAndReal(guard, "/CloudPanUsers/x")
	if gerr != nil || grad != fake || greal != "/CloudPanUsers/x" {
		t.Fatalf("admin guard raw resolution failed: raw=%v real=%s err=%v", grad, greal, gerr)
	}

	// 重命名后版本路径跟随
	if err := d.Rename("/报告.docx", "改名.docx"); err != nil {
		t.Fatal(err)
	}
	cloudRenameVersionPaths(d, &p, "/报告.docx", "/改名.docx")
	vers = cloudVersionsForFile(d, p.ID, "/改名.docx")
	if len(vers) != 2 {
		t.Fatalf("versions did not follow rename: %+v", vers)
	}
	for _, v := range vers {
		if !strings.HasSuffix(v.Path, "/改名.docx") {
			t.Fatalf("version path not updated: %+v", v)
		}
	}
	if _, err := raw.Stat(rec2.RemotePath); err != nil {
		t.Fatalf("version remote file should remain at old fileKey location: %v", err)
	}

	// 删除清理：DB 记录与云盘版本文件、fileKey 目录全部清空
	cloudCleanupVersionsForPath(d, &p, "/改名.docx", false)
	if n := len(cloudVersionsForFile(d, p.ID, "/改名.docx")); n != 0 {
		t.Fatalf("versions not cleaned after delete: %d", n)
	}
	fkDir := path.Dir(path.Dir(rec1.RemotePath))
	if _, err := raw.Stat(fkDir); err == nil {
		t.Fatalf("remote fileKey dir not cleaned: %s", fkDir)
	}
	if fake.hasPrefix(path.Join(fkDir, "v")) {
		t.Fatalf("remote version files not cleaned under %s", fkDir)
	}
}

func TestCloudOfficeVersionKeepPolicyAndRestoreSafety(t *testing.T) {
	t.Setenv("CP_DB", "sqlite")
	t.Setenv("CP_EDITION", "community")
	t.Setenv("CP_ADMIN_USER", "admin")
	t.Setenv("CP_ADMIN_PASSWORD", "AdminPass12345")
	model.InitDB(t.TempDir())
	var g model.UserGroup
	if err := model.DB.Where("is_default = ?", true).First(&g).Error; err != nil {
		t.Fatal(err)
	}
	u := model.User{Username: "bob", PasswordHash: "x", Role: "user", GroupID: g.ID, QuotaMB: -1}
	if err := model.DB.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	p := model.Policy{Name: "阿里云盘", Letter: "A", Type: "aliyun", Status: "active"}
	if err := model.DB.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	fake := newMemVersionDriver()
	d := fscore.NewCloudUserScopeDriver(fake, &p, &u)
	if err := d.CreateFile("/doc.docx", strings.NewReader("one")); err != nil {
		t.Fatal(err)
	}

	// 保留 1 版时，恢复前归档（prune=false）不得提前删掉待恢复的旧版本
	if err := model.DB.Model(&model.UserGroup{}).Where("id = ?", g.ID).Update("keep_versions", 1).Error; err != nil {
		t.Fatal(err)
	}
	r1, err := cloudArchiveVersion(d, &p, "/doc.docx", u.ID, u.ID, u.Username)
	if err != nil || r1.Version != 1 {
		t.Fatalf("archive v1: %+v %v", r1, err)
	}
	_ = d.CreateFile("/doc.docx", strings.NewReader("two"))
	r2, err := cloudArchiveVersionCore(d, &p, "/doc.docx", u.ID, u.ID, u.Username, false)
	if err != nil || r2.Version != 2 {
		t.Fatalf("restore-safe archive v2: %+v %v", r2, err)
	}
	if rows, _ := fscore.ListCloudVersions(p.ID, r1.Path); len(rows) != 2 {
		t.Fatalf("prune=false should keep old version for restore, got %d", len(rows))
	}
	pruneCloudVersionsFile(fake, p.ID, r2.FileKey, u.ID)
	rows, _ := fscore.ListCloudVersions(p.ID, r2.Path)
	if len(rows) != 1 || rows[0].Version != 2 {
		t.Fatalf("keep=1 prune result = %+v", rows)
	}
	if _, err := fake.Stat(r1.RemotePath); err == nil {
		t.Fatal("pruned version remote file should be deleted")
	}
}

func TestCloudOfficeVersionRestoreAndDownload(t *testing.T) {
	t.Setenv("CP_DB", "sqlite")
	t.Setenv("CP_EDITION", "community")
	t.Setenv("CP_ADMIN_USER", "admin")
	t.Setenv("CP_ADMIN_PASSWORD", "AdminPass12345")
	model.InitDB(t.TempDir())
	var g model.UserGroup
	if err := model.DB.Where("is_default = ?", true).First(&g).Error; err != nil {
		t.Fatal(err)
	}
	u := model.User{Username: "carol", PasswordHash: "x", Role: "user", GroupID: g.ID, QuotaMB: -1}
	if err := model.DB.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	p := model.Policy{Name: "百度网盘", Letter: "B", Type: "baidu", Status: "active"}
	if err := model.DB.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	fake := newMemVersionDriver()
	d := fscore.NewCloudUserScopeDriver(fake, &p, &u)
	if err := d.CreateFile("/doc.docx", strings.NewReader("old-content")); err != nil {
		t.Fatal(err)
	}
	rec, err := cloudArchiveVersion(d, &p, "/doc.docx", u.ID, u.ID, u.Username)
	if err != nil || rec.Version != 1 {
		t.Fatalf("archive failed: %+v %v", rec, err)
	}
	_ = d.CreateFile("/doc.docx", strings.NewReader("x"))

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "http://example.com/api/files/fileversions/restore", nil)
	cloudRestoreFileVersion(c, ctx3{user: &u, group: &g}, &p, d, "/doc.docx", 1)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"archivedVersion":2`) || !strings.Contains(w.Body.String(), `"version":1`) {
		t.Fatalf("restore response = %d %s", w.Code, w.Body.String())
	}
	rc, err := d.Open("/doc.docx")
	if err != nil {
		t.Fatal(err)
	}
	cur, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(cur) != "old-content" {
		t.Fatalf("restored content = %q", cur)
	}
	vers := cloudVersionsForFile(d, p.ID, "/doc.docx")
	if len(vers) != 2 || vers[0].Version != 2 || vers[1].Version != 1 {
		t.Fatalf("versions after restore = %+v", vers)
	}
	if vers[0].Size != int64(len("x")) {
		t.Fatalf("archived current version size = %d, want 1", vers[0].Size)
	}

	// 下载历史版本：直接流式返回，不产生任何本机临时文件（fake 驱动验证读取路径）
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest("GET", "http://example.com/api/files/fileversions/download", nil)
	cloudDownloadFileVersion(c2, ctx3{user: &u, group: &g}, &p, d, "/doc.docx", 2)
	if w2.Code != 200 || w2.Body.String() != "x" {
		t.Fatalf("download v2 response = %d %q", w2.Code, w2.Body.String())
	}
}

func TestCloudArchiveBeforeOverwriteAndRestore(t *testing.T) {
	t.Setenv("CP_DB", "sqlite")
	t.Setenv("CP_EDITION", "community")
	t.Setenv("CP_ADMIN_USER", "admin")
	t.Setenv("CP_ADMIN_PASSWORD", "AdminPass12345")
	model.InitDB(t.TempDir())
	var g model.UserGroup
	if err := model.DB.Where("is_default = ?", true).First(&g).Error; err != nil {
		t.Fatal(err)
	}
	u := model.User{Username: "dora", PasswordHash: "x", Role: "user", GroupID: g.ID, QuotaMB: -1}
	if err := model.DB.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	p := model.Policy{Name: "阿里云盘", Letter: "A", Type: "aliyun", Status: "active"}
	if err := model.DB.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	fake := newMemVersionDriver()
	d := fscore.NewCloudUserScopeDriver(fake, &p, &u)
	if err := d.CreateFile("/计划.smm", strings.NewReader("old-map")); err != nil {
		t.Fatal(err)
	}
	// 本地策略不进入云盘归档
	pl := model.Policy{Name: "本地盘", Letter: "L", Type: "local", Status: "active"}
	if rec := cloudArchiveBeforeOverwrite(fake, &pl, "/x.smm", u.ID, u.ID, u.Username, "text"); rec != nil {
		t.Fatalf("local policy should not cloud archive: %+v", rec)
	}
	// 云盘覆盖前归档旧文本，再写入新内容
	rec := cloudArchiveBeforeOverwrite(d, &p, "/计划.smm", u.ID, u.ID, u.Username, "text")
	if rec == nil || rec.Version != 1 {
		t.Fatalf("archive before overwrite failed: %+v", rec)
	}
	if err := d.CreateFile("/计划.smm", strings.NewReader("new-map")); err != nil {
		t.Fatal(err)
	}
	vers := cloudVersionsForFile(d, p.ID, "/计划.smm")
	if len(vers) != 1 || vers[0].Version != 1 || vers[0].Size != int64(len("old-map")) {
		t.Fatalf("versions after text overwrite = %+v", vers)
	}
	raw, _, _ := fscore.CloudRawAndReal(d, "/计划.smm")
	rc, err := raw.Open(rec.RemotePath)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(got) != "old-map" {
		t.Fatalf("archived content = %q", got)
	}
	// 模拟配额回滚：流式恢复旧文件并丢弃刚归档记录，不产生本机临时文件
	if !cloudRestoreArchivedVersion(d, &p, "/计划.smm", rec) {
		t.Fatal("restore archived version failed")
	}
	cur, err := d.Open("/计划.smm")
	if err != nil {
		t.Fatal(err)
	}
	curData, _ := io.ReadAll(cur)
	_ = cur.Close()
	if string(curData) != "old-map" {
		t.Fatalf("restored content = %q", curData)
	}
	cloudDiscardVersion(d, &p, "/计划.smm", rec)
	if rows := cloudVersionsForFile(d, p.ID, "/计划.smm"); len(rows) != 0 {
		t.Fatalf("discard left versions: %+v", rows)
	}
	if _, err := raw.Stat(rec.RemotePath); err == nil {
		t.Fatal("discard left remote version file")
	}
}
