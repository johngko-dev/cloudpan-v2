package handler

import (
	"os"
	"path/filepath"
	"testing"

	"cloudpan/internal/fscore"
	"cloudpan/internal/model"
)

func TestValidateLocalRootPathDefaultsAndRejections(t *testing.T) {
	projectRoot := t.TempDir()
	dataDir := filepath.Join(projectRoot, "server", "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	programDir, installDir := serverInstallDirs()
	// 默认路径允许并自动准备对象存储结构：项目根目录 storage/c，而不是 dataDir/storage
	def := filepath.Join(projectRoot, "storage", "c")
	got, err := validateLocalRootPath(def, dataDir, 0)
	if err != nil || got != def {
		t.Fatalf("默认绝对路径应合法: got=%q err=%v", got, err)
	}
	if _, err := os.Stat(filepath.Join(def, "objects")); err != nil {
		t.Fatalf("应已初始化对象存储目录: %v", err)
	}
	if _, err := validateLocalRootPath("relative/storage", dataDir, 0); err == nil {
		t.Fatal("相对路径必须拒绝")
	}
	if _, err := validateLocalRootPath("/", dataDir, 0); err == nil {
		t.Fatal("磁盘根目录必须拒绝")
	}
	if _, err := validateLocalRootPath(filepath.Join(dataDir, "other"), dataDir, 0); err == nil {
		t.Fatal("程序数据目录内非 storage 路径必须拒绝，避免误覆盖数据库/回收站")
	}
	if _, err := validateLocalRootPath(filepath.Join(dataDir, "storage", "c"), dataDir, 0); err == nil {
		t.Fatal("新挂载不允许使用 server/data 下的 storage 路径")
	}
	if programDir != "" {
		if _, err := validateLocalRootPath(programDir, dataDir, 0); err == nil {
			t.Fatalf("程序运行目录必须拒绝: %s", programDir)
		}
	}
	if installDir != "" {
		if _, err := validateLocalRootPath(filepath.Join(installDir, "server"), dataDir, 0); err == nil {
			t.Fatalf("程序 server 目录必须拒绝: %s", installDir)
		}
	}
	// 指定其他真实绝对目录（如 install/storage）应允许
	alt := filepath.Join(t.TempDir(), "custom-storage")
	if got, err := validateLocalRootPath(alt, dataDir, 0); err != nil || got != alt {
		t.Fatalf("自定义绝对目录应允许: got=%q err=%v", got, err)
	}

	// 已有策略根目录及其嵌套/父目录必须拒绝，兄弟目录允许
	base := t.TempDir()
	existing := filepath.Join(base, "disk1")
	if err := os.MkdirAll(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := fscore.InitBlobStore(existing); err != nil {
		t.Fatalf("init existing blob store: %v", err)
	}
	p := model.Policy{Name: "现有本地盘", Letter: "Z", Type: "local", RootPath: existing, Status: "active"}
	if err := model.DB.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{existing, filepath.Join(existing, "sub"), base} {
		if _, err := validateLocalRootPath(bad, dataDir, 0); err == nil {
			t.Fatalf("与已有策略根目录相同/嵌套/包含应拒绝: %s", bad)
		}
	}
	// 当前编辑自己的策略允许保持原路径
	if got, err := validateLocalRootPath(existing, dataDir, p.ID); err != nil || got != existing {
		t.Fatalf("编辑当前策略应允许原根目录: got=%q err=%v", got, err)
	}
	sibling := filepath.Join(base, "disk2")
	if got, err := validateLocalRootPath(sibling, dataDir, 0); err != nil || got != sibling {
		t.Fatalf("兄弟绝对目录应允许: got=%q err=%v", got, err)
	}
	// 非空且不是 CloudPan 对象根目录的现有目录拒绝，避免污染用户数据
	foreign := filepath.Join(base, "foreign")
	if err := os.MkdirAll(foreign, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(foreign, "important.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := validateLocalRootPath(foreign, dataDir, 0); err == nil {
		t.Fatal("非空非 CloudPan 目录必须拒绝")
	}
}

func TestValidateLocalRootPathAllowsLegacyDataStorageOnlyWhenEditing(t *testing.T) {
	projectRoot := t.TempDir()
	dataDir := filepath.Join(projectRoot, "server", "data")
	legacy := filepath.Join(dataDir, "storage", "y")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := fscore.InitBlobStore(legacy); err != nil {
		t.Fatalf("init legacy blob store: %v", err)
	}
	p := model.Policy{Name: "旧版默认盘", Letter: "Y", Type: "local", RootPath: legacy, Status: "active"}
	if err := model.DB.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := validateLocalRootPath(legacy, dataDir, 0); err == nil {
		t.Fatal("新策略仍不应允许 server/data/storage 路径")
	}
	if got, err := validateLocalRootPath(legacy, dataDir, p.ID); err != nil || got != legacy {
		t.Fatalf("编辑存量旧策略应兼容原路径: got=%q err=%v", got, err)
	}
}
