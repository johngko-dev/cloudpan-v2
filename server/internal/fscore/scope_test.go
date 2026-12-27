package fscore

import (
	"bytes"
	"errors"
	"io"
	"path"
	"sort"
	"strings"
	"sync"
	"testing"

	"cloudpan/internal/model"
)

// memCloud 模拟云盘根目录（以物理路径存储）；支持 Mkdir/Stat/List/文件读写/删除/移动。
type memCloud struct {
	mu    sync.Mutex
	dirs  map[string]bool
	files map[string][]byte
	fail  bool
}

func newMemCloud() *memCloud {
	return &memCloud{dirs: map[string]bool{"/": true}, files: map[string][]byte{}}
}
func (m *memCloud) parentOK(p string) bool { return m.dirs[path.Dir(p)] }
func (m *memCloud) Mkdir(p string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail {
		return errors.New("cloud readonly")
	}
	if m.dirs[p] {
		return errors.New("exists")
	}
	if !m.parentOK(p) {
		return errors.New("parent missing")
	}
	m.dirs[p] = true
	return nil
}
func (m *memCloud) Stat(p string) (*Entry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dirs[p] {
		return &Entry{Name: path.Base(p), IsDir: true}, nil
	}
	if b, ok := m.files[p]; ok {
		return &Entry{Name: path.Base(p), Size: int64(len(b))}, nil
	}
	return nil, errors.New("not found")
}
func (m *memCloud) List(dir string) ([]Entry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.dirs[dir] {
		return nil, errors.New("not found")
	}
	var out []Entry
	for d := range m.dirs {
		if d != "/" && path.Dir(d) == dir {
			out = append(out, Entry{Name: path.Base(d), IsDir: true})
		}
	}
	for f, b := range m.files {
		if path.Dir(f) == dir {
			out = append(out, Entry{Name: path.Base(f), Size: int64(len(b))})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
func (m *memCloud) Rename(p, newName string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	np := path.Join(path.Dir(p), newName)
	if b, ok := m.files[p]; ok {
		m.files[np] = b
		delete(m.files, p)
		return nil
	}
	return errors.New("not found")
}
func (m *memCloud) Move(src, dstDir string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if b, ok := m.files[src]; ok {
		np := path.Join(dstDir, path.Base(src))
		m.files[np] = b
		delete(m.files, src)
		return nil
	}
	return errors.New("not found")
}
func (m *memCloud) Copy(src, dstDir string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if b, ok := m.files[src]; ok {
		cp := append([]byte(nil), b...)
		m.files[path.Join(dstDir, path.Base(src))] = cp
		return nil
	}
	return errors.New("not found")
}
func (m *memCloud) Delete(p string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dirs[p] {
		return errors.New("dirs not tested")
	}
	if _, ok := m.files[p]; ok {
		delete(m.files, p)
		return nil
	}
	return errors.New("not found")
}
func (m *memCloud) Open(p string) (ReadSeekCloser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.files[p]
	if !ok {
		return nil, errors.New("not found")
	}
	return &nopSeek{io.NopCloser(bytes.NewReader(append([]byte(nil), b...)))}, nil
}

type nopSeek struct{ io.ReadCloser }

func (n *nopSeek) Seek(int64, int) (int64, error) { return 0, errors.New("unsupported") }
func (m *memCloud) CreateFile(p string, r io.Reader) error {
	b, _ := io.ReadAll(r)
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.parentOK(p) {
		return errors.New("parent missing")
	}
	m.files[p] = b
	return nil
}
func (m *memCloud) DirectURL(p string) (string, error) { return "https://cloud.example/raw" + p, nil }
func (m *memCloud) Quota() (int64, int64, error)       { return 0, 999 << 30, nil }
func (m *memCloud) Capabilities() Cap                  { return Cap{Upload: true} }

func cloudPolicy(id uint) *model.Policy {
	return &model.Policy{ID: id, Type: "baidu", Name: "百度云盘", Status: "active"}
}
func cloudUser(id uint, name string) *model.User {
	return &model.User{ID: id, Username: name, Role: "user"}
}

func TestCloudScopeIsolationAndTraversal(t *testing.T) {
	base := newMemCloud()
	p := cloudPolicy(7)
	u1 := cloudUser(11, "alice")
	u2 := cloudUser(22, "张三")
	d1 := NewCloudUserScopeDriver(base, p, u1)
	d2 := NewCloudUserScopeDriver(base, p, u2)
	// 懒创建：各自目录位于 CloudPanUsers/<uid>_<安全名>
	if err := d1.CreateFile("/hello.txt", strings.NewReader("u1-secret")); err != nil {
		t.Fatalf("u1 create: %v", err)
	}
	if _, err := d2.Stat("/hello.txt"); err == nil {
		t.Fatal("u2 不应看到 u1 的文件")
	}
	if err := d2.CreateFile("/hello.txt", strings.NewReader("u2-data")); err != nil {
		t.Fatalf("u2 create: %v", err)
	}
	// 删除自己的文件不影响别人
	if err := d2.Delete("/hello.txt"); err != nil {
		t.Fatalf("u2 delete: %v", err)
	}
	if st, err := d1.Stat("/hello.txt"); err != nil || st.Size != int64(len("u1-secret")) {
		t.Fatal("u2 删除影响到了 u1 文件")
	}
	// 物理隔离目录确认
	if d1.ScopeDir() != "/CloudPanUsers/11_alice" {
		t.Fatalf("scope1=%s", d1.ScopeDir())
	}
	if d2.ScopeDir() != "/CloudPanUsers/u22" {
		t.Fatalf("scope2=%s", d2.ScopeDir())
	}
	// 各种穿越尝试全部拒绝
	for _, bp := range []string{"../CloudPanUsers/11_alice/hello.txt", "/../CloudPanUsers/11_alice/hello.txt", "/a/../../CloudPanUsers/11_alice/hello.txt", `\..\x`, "/%2e%2e/11_alice/hello.txt", "/%252e%252e/11_alice/hello.txt", "/a%2f..%2f..%2fx", "relative", `/a\b`} {
		if _, err := d2.Stat(bp); err == nil {
			t.Fatalf("穿越路径未被拒绝: %q", bp)
		}
	}
	if err := d2.Delete("/"); err == nil {
		t.Fatal("不允许删除个人根目录")
	}
	for _, name := range []string{"../escape", "a/b", "a\\b", "..", ""} {
		if err := d2.Rename("/x", name); err == nil {
			t.Fatalf("非法重命名未被拒绝: %q", name)
		}
	}
	// 管理员底层驱动仍看到全盘：根目录下只有 CloudPanUsers 及各用户目录
	root, _ := base.List("/")
	if len(root) != 1 || root[0].Name != "CloudPanUsers" {
		t.Fatalf("cloud root=%+v", root)
	}
	users, _ := base.List("/CloudPanUsers")
	if len(users) < 2 {
		t.Fatalf("管理员应看到全部用户目录: %+v", users)
	}
	// 配额只统计自己目录，不暴露整盘容量
	used, total, err := d1.Quota()
	if err != nil || used != int64(len("u1-secret")) || total != 0 {
		t.Fatalf("quota used=%d total=%d err=%v", used, total, err)
	}
}

func TestCloudScopeFailClosed(t *testing.T) {
	base := newMemCloud()
	base.fail = true
	d := NewCloudUserScopeDriver(base, cloudPolicy(9), cloudUser(1, "bob"))
	if _, err := d.List("/"); err == nil || !strings.Contains(err.Error(), "无法创建") {
		t.Fatalf("无法创建个人目录时必须失败关闭并提示明确错误，err=%v", err)
	}
}

func TestScopeRootOptionValidation(t *testing.T) {
	p := &model.Policy{ID: 1, Type: "aliyun", Options: `{"isolation_root":"../../etc"}`}
	if got := IsolationRootOf(p); got != defaultIsolationRoot {
		t.Fatalf("非法隔离根应回落默认安全值，got=%s", got)
	}
	p.Options = `{"isolation_root":"/MyUsers/"}`
	if got := IsolationRootOf(p); got != "/MyUsers" {
		t.Fatalf("合法隔离根=%s", got)
	}
}
