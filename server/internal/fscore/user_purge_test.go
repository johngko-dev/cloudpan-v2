package fscore_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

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
	// 本地盘 bob 目录与管理员目录
	var local model.Policy
	if err := model.DB.Where("type = ?", "local").First(&local).Error; err != nil {
		t.Fatal(err)
	}
	bobLocal := filepath.Join(local.RootPath, "bob")
	adminLocal := filepath.Join(local.RootPath, "admin")
	for _, p := range []string{filepath.Join(bobLocal, "a", "b"), adminLocal} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(bobLocal, "a", "b", "secret.bin"), []byte("bob-local"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(adminLocal, "admin.txt"), []byte("admin-local"), 0o644); err != nil {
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
	if _, err := os.Stat(bobLocal); !os.IsNotExist(err) {
		t.Fatalf("bob local dir still exists: %v", err)
	}
	if _, err := os.Stat(bobCloud); !os.IsNotExist(err) {
		t.Fatalf("bob cloud scope still exists: %v", err)
	}
	if _, err := os.Stat(filepath.Join(adminLocal, "admin.txt")); err != nil {
		t.Fatalf("admin local file was touched: %v", err)
	}
	if _, err := os.Stat(filepath.Join(aliceCloud, "keep.txt")); err != nil {
		t.Fatalf("alice cloud file was touched: %v", err)
	}
	if _, err := os.Stat(adminCloud); err != nil {
		t.Fatalf("admin cloud file was touched: %v", err)
	}

	// 管理员账号不能走用户删除清理，避免误删管理员目录
	if _, err := svc.PurgeUserFiles(&admin); err == nil {
		t.Fatal("expected admin account purge to be rejected")
	}
	if _, err := os.Stat(filepath.Join(adminLocal, "admin.txt")); err != nil {
		t.Fatalf("admin file disappeared after rejected purge: %v", err)
	}
	_ = time.Now
}
