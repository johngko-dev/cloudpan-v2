package fscore

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 回归：Go archive/zip 的零值 Modified 会写出非法的 DOS 日期 1980-00-00，
// 部分解压器会因此判定压缩包损坏；目录条目也需要写入明确的修改时间与目录权限。
func TestBuildZipWritesValidDatesAndDirectories(t *testing.T) {
	root := t.TempDir()
	doc := filepath.Join(root, "我的文档")
	sub := filepath.Join(doc, "子目录")
	empty := filepath.Join(doc, "空目录")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(sub, "测试文件.txt")
	if err := os.WriteFile(file, []byte("hello cloudpan"), 0o644); err != nil {
		t.Fatal(err)
	}
	wantTime := time.Date(2025, 3, 18, 10, 20, 30, 0, time.Local)
	if err := os.Chtimes(file, wantTime, wantTime); err != nil {
		t.Fatal(err)
	}

	d, err := NewLocal(root)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir())
	out := filepath.Join(t.TempDir(), "download.zip")
	size, err := svc.BuildZip(d, []ZipItem{{Path: "/我的文档"}}, out, nil)
	if err != nil {
		t.Fatalf("BuildZip: %v", err)
	}
	if size <= 0 {
		t.Fatalf("size = %d", size)
	}

	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatalf("OpenReader: %v", err)
	}
	defer zr.Close()
	seen := map[string]*zip.File{}
	for _, f := range zr.File {
		seen[f.Name] = f
		if f.Modified.IsZero() || f.Modified.Year() < 1980 || f.Modified.Month() < 1 || f.Modified.Day() < 1 {
			t.Errorf("entry %q has invalid Modified: %v (dos date=%#x time=%#x)", f.Name, f.Modified, f.ModifiedDate, f.ModifiedTime)
		}
		if f.Modified.Year() > 2107 {
			t.Errorf("entry %q year out of ZIP range: %v", f.Name, f.Modified)
		}
	}
	for _, name := range []string{"我的文档/", "我的文档/子目录/", "我的文档/空目录/"} {
		f := seen[name]
		if f == nil {
			t.Errorf("missing directory entry %q", name)
			continue
		}
		if f.FileInfo().Mode()&os.ModeDir == 0 {
			t.Errorf("entry %q should be a directory, mode=%v", name, f.FileInfo().Mode())
		}
	}
	var got string
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		b, rerr := io.ReadAll(rc)
		rc.Close()
		if rerr != nil {
			t.Fatalf("read %s: %v", f.Name, rerr)
		}
		if f.Name == "我的文档/子目录/测试文件.txt" {
			got = string(b)
		}
	}
	if got != "hello cloudpan" {
		t.Fatalf("file content = %q", got)
	}
}

func TestZipModTimeFallback(t *testing.T) {
	for _, ms := range []int64{0, -1, time.Date(1979, 12, 31, 0, 0, 0, 0, time.Local).UnixMilli()} {
		if got := zipModTime(ms); got.Year() < 1980 || got.Year() > 2107 {
			t.Errorf("zipModTime(%d) = %v, want valid DOS year", ms, got)
		}
	}
}
