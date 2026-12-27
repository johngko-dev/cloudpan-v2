package fscore_test

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cloudpan/internal/fscore"
	"cloudpan/internal/model"
)

func TestPurgeUserFilesDeletesOnlyThatUsersLocalAndCloudScopes(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CP_DB", "sqlite")
	t.Setenv("CP_EDITION", "community")
	t.Setenv("CP_ADMIN_USER", "admin")
	t.Setenv("CP_ADMIN_PASSWORD", "AdminPass12345")
	model.InitDB(dir)

	var admin model.User
	if err := model.DB.Where("username = ?", "admin").First(&admin).Error; err != nil {
		t.Fatal(err)
	}
	bob := model.User{Username: "bob", PasswordHash: "x", Role: "user", GroupID: 1}
	if err := model.DB.Create(&bob).Error; err != nil {
		t.Fatal(err)
	}
	alice := model.User{Username: "alice", PasswordHash: "x", Role: "user", GroupID: 1}
	if err := model.DB.Create(&alice).Error; err != nil {
		t.Fatal(err)
	}

	fakeRoot := filepath.Join(dir, "fakecloud")
	fscore.RegisterDriver("fakecloud-test", func(p *model.Policy, _ *model.User) (fscore.Driver, error) {
		return fscore.NewLocal(p.RootPath)
	})
	pol := model.Policy{Name: "测试云盘", Letter: "F", Type: "fakecloud-test", RootPath: fakeRoot,
		Options: `{"isolation_root":"/CloudPanUsers"}`, Status: "active"}
	if err := model.DB.Create(&pol).Error; err != nil {
		t.Fatal(err)
	}

	// 普通用户个人隔离目录、其他用户目录、管理员云盘数据必须互不误删
	bobCloud := filepath.Join(fakeRoot, "CloudPanUsers", fscore.CloudUserDirName(&bob))
	aliceCloud := filepath.Join(fakeRoot, "CloudPanUsers", fscore.CloudUserDirName(&alice))
	if err := os.MkdirAll(filepath.Join(bobCloud, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bobCloud, "docs", "secret.txt"), []byte("bob"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(aliceCloud, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(aliceCloud, "keep.txt"), []byte("alice"), 0o644); err != nil {
		t.Fatal(err)
	}
	adminCloud := filepath.Join(fakeRoot, "admin-own.txt")
	if err := os.WriteFile(adminCloud, []byte("admin"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 本地元数据盘：bob 与管理员各自节点；同内容共享同一个 Blob，删 bob 不能影响管理员文件。
	var local model.Policy
	if err := model.DB.Where("type = ?", "local").First(&local).Error; err != nil {
		t.Fatal(err)
	}
	adminDrv, err := fscore.NewMetaLocalView(&local, &admin)
	if err != nil {
		t.Fatal(err)
	}
	bobDrv, err := fscore.NewMetaLocalView(&local, &bob)
	if err != nil {
		t.Fatal(err)
	}
	if err := adminDrv.CreateFile("/admin.txt", strings.NewReader("shared-content")); err != nil {
		t.Fatal(err)
	}
	if err := bobDrv.CreateFile("/a/b/secret.bin", strings.NewReader("shared-content")); err != nil {
		t.Fatal(err)
	}
	if err := bobDrv.CreateFile("/bob-only.bin", strings.NewReader("bob-local")); err != nil {
		t.Fatal(err)
	}

	svc := fscore.NewService(filepath.Join(dir, "tmp"), filepath.Join(dir, "recycle"), filepath.Join(dir, "thumbs"), filepath.Join(dir, "zip"))
	res, err := svc.PurgeUserFiles(&bob)
	if err != nil {
		t.Fatalf("PurgeUserFiles failed: %v", err)
	}
	if len(res.LocalDirs) != 1 || len(res.CloudDirs) != 1 {
		t.Fatalf("unexpected purge result: %+v", res)
	}
	if _, err := os.Stat(bobCloud); !os.IsNotExist(err) {
		t.Fatalf("bob cloud scope still exists: %v", err)
	}
	if _, err := os.Stat(filepath.Join(aliceCloud, "keep.txt")); err != nil {
		t.Fatalf("alice cloud file was touched: %v", err)
	}
	if _, err := os.Stat(adminCloud); err != nil {
		t.Fatalf("admin cloud file was touched: %v", err)
	}
	// bob 的本地节点与引用全部删除，管理员节点与共享 Blob 保留。
	var bobNodes, adminNodes int64
	model.DB.Model(&model.FsNode{}).Where("policy_id = ? AND owner_id = ?", local.ID, bob.ID).Count(&bobNodes)
	model.DB.Model(&model.FsNode{}).Where("policy_id = ? AND owner_id = ?", local.ID, admin.ID).Count(&adminNodes)
	if bobNodes != 0 {
		t.Fatalf("bob local nodes left: %d", bobNodes)
	}
	if adminNodes == 0 {
		t.Fatalf("admin local nodes were touched")
	}
	rc, err := adminDrv.Open("/admin.txt")
	if err != nil {
		t.Fatalf("admin file lost after deleting bob: %v", err)
	}
	data, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(data) != "shared-content" {
		t.Fatalf("shared blob damaged: %q", data)
	}

	// 管理员账号不能走用户删除清理，避免误删管理员目录
	if _, err := svc.PurgeUserFiles(&admin); err == nil {
		t.Fatal("expected admin account purge to be rejected")
	}
	if data, err := adminDrv.Open("/admin.txt"); err != nil {
		t.Fatalf("admin file disappeared after rejected purge: %v", err)
	} else {
		_ = data.Close()
	}
}
