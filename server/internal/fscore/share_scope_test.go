package fscore

import (
	"bytes"
	"testing"

	"cloudpan/internal/model"
)

// 整盘共享时管理员 MetaDriver 只能解析管理员自己的命名空间；
// 显式共享某个用户子目录时仍保留跨用户路径访问能力。
func TestMetaShareViewWholeDiskAndExplicitSubdir(t *testing.T) {
	e := newCommercialEnv(t)
	var admin model.User
	if err := model.DB.Where("role = ?", "admin").First(&admin).Error; err != nil {
		t.Fatalf("find admin: %v", err)
	}
	adminDrv := &MetaDriver{PolicyID: e.policy.ID, Root: e.policy.RootPath, OwnerID: admin.ID, Admin: true, AdminName: UserDirOf(&admin)}
	if err := adminDrv.CreateFile("/管理员文件.txt", bytes.NewBufferString("admin-only")); err != nil {
		t.Fatal(err)
	}
	if err := e.aDrv.CreateFile("/alice-secret.txt", bytes.NewBufferString("alice-only")); err != nil {
		t.Fatal(err)
	}
	// 先确认管理员全盘视图本来可以跨用户看到 alice 目录（原功能存在）
	if _, err := adminDrv.Stat("/alice/alice-secret.txt"); err != nil {
		t.Fatalf("管理员全盘视图应能访问其他用户目录: %v", err)
	}

	whole := ForSharePath(adminDrv, "/")
	if _, err := whole.Stat("/管理员文件.txt"); err != nil {
		t.Fatalf("整盘共享应能看到管理员自己的文件: %v", err)
	}
	if _, err := whole.Stat("/alice/alice-secret.txt"); err == nil {
		t.Error("整盘共享不应对被共享者暴露其他用户目录（/alice/alice-secret.txt）")
	}
	if _, err := whole.Stat("/alice-secret.txt"); err == nil {
		t.Error("整盘共享不应把 /alice-secret.txt 解析到其他用户命名空间")
	}

	explicit := ForSharePath(adminDrv, "/alice")
	if _, err := explicit.Stat("/alice/alice-secret.txt"); err != nil {
		t.Errorf("显式共享 /alice 时仍应可访问该目录: %v", err)
	}
}
