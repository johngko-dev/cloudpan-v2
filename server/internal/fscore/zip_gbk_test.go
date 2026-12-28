package fscore

import (
	"archive/zip"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// 回归：中文 Windows 自带解压器按字节数限制 ZIP 原始文件名（260 字节），
// UTF-8 长中文路径超过限制会导致整包被判损坏；LegacyChineseNames 应改用 GBK
// 原始名（不附加 0x7075，否则 Windows 自带解压会跳过该条目），且内容、目录、时间保持正常。
func TestBuildZipLegacyChineseNamesGBK(t *testing.T) {
	root := t.TempDir()
	longDir := strings.Repeat("副本", 30) // 组合后 UTF-8 超过 260 字节，GBK 在 260 字节内
	dir := filepath.Join(root, "我的文档", "资料", longDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	longName := strings.Repeat("中文文件名", 10) + ".txt"
	file := filepath.Join(dir, longName)
	if err := os.WriteFile(file, []byte("gbk zip payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := NewLocal(root)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir())
	out := filepath.Join(t.TempDir(), "legacy.zip")
	if _, err := svc.BuildZipWithOptions(d, []ZipItem{{Path: "/我的文档"}}, out, nil, ZipOptions{LegacyChineseNames: true}); err != nil {
		t.Fatalf("BuildZipWithOptions: %v", err)
	}

	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatalf("OpenReader: %v", err)
	}
	defer zr.Close()
	dec := simplifiedchinese.GBK.NewDecoder()
	var fileEntry *zip.File
	foundUTF8Long := false
	for _, f := range zr.File {
		if f.Flags&0x800 != 0 {
			t.Errorf("entry %q unexpectedly has UTF-8 flag", f.Name)
		}
		if len(f.Name) > 260 {
			t.Errorf("raw GBK name too long: %d bytes", len(f.Name))
		}
		decoded, err := dec.String(f.Name)
		if err != nil {
			t.Fatalf("decode GBK name: %v", err)
		}
		if !strings.Contains(decoded, "我的文档") {
			t.Errorf("decoded name missing Chinese prefix: %q", decoded)
		}
		if strings.HasSuffix(decoded, longName) {
			foundUTF8Long = true
			fileEntry = f
			if len([]byte(decoded)) <= 260 {
				t.Errorf("test fixture should exceed 260 UTF-8 bytes, got %d", len([]byte(decoded)))
			}
		}
		extra := f.Extra
		for len(extra) >= 4 {
			id := binary.LittleEndian.Uint16(extra[0:2])
			size := int(binary.LittleEndian.Uint16(extra[2:4]))
			if len(extra) < 4+size {
				break
			}
			if id == 0x7075 {
				t.Errorf("entry %q must not carry 0x7075 extra: Windows zipfldr skips such entries", f.Name)
			}
			extra = extra[4+size:]
		}
	}
	if !foundUTF8Long || fileEntry == nil {
		t.Fatal("long Chinese file entry not found")
	}
	rc, err := fileEntry.Open()
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(rc)
	rc.Close()
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "gbk zip payload" {
		t.Fatalf("content = %q", string(b))
	}
}

// 非 Windows 客户端（默认路径）必须继续输出标准 UTF-8 ZIP：
// 中文条目带 UTF-8 标志位、不附加 0x7075，长中文路径和内容完整可还原。
func TestBuildZipDefaultUTF8LongChinesePath(t *testing.T) {
	root := t.TempDir()
	longDir := strings.Repeat("副本", 30)
	relDir := "我的文档/资料/" + longDir
	dir := filepath.Join(root, filepath.FromSlash(relDir))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "我的文档", "空目录"), 0o755); err != nil {
		t.Fatal(err)
	}
	longName := strings.Repeat("中文文件名", 10) + ".txt"
	file := filepath.Join(dir, longName)
	if err := os.WriteFile(file, []byte("utf8 zip payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := NewLocal(root)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir())
	out := filepath.Join(t.TempDir(), "utf8.zip")
	if _, err := svc.BuildZip(d, []ZipItem{{Path: "/我的文档"}}, out, nil); err != nil {
		t.Fatalf("BuildZip: %v", err)
	}

	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatalf("OpenReader: %v", err)
	}
	defer zr.Close()
	wantLong := relDir + "/" + longName
	if len([]byte(wantLong)) <= 260 {
		t.Fatalf("test fixture should exceed 260 UTF-8 bytes, got %d", len([]byte(wantLong)))
	}
	seen := map[string]bool{}
	var longEntry *zip.File
	for _, f := range zr.File {
		seen[f.Name] = true
		if f.Flags&0x800 == 0 {
			t.Errorf("UTF-8 entry %q missing UTF-8 flag", f.Name)
		}
		if f.NonUTF8 {
			t.Errorf("UTF-8 entry %q unexpectedly marked NonUTF8", f.Name)
		}
		extra := f.Extra
		for len(extra) >= 4 {
			id := binary.LittleEndian.Uint16(extra[0:2])
			size := int(binary.LittleEndian.Uint16(extra[2:4]))
			if len(extra) < 4+size {
				break
			}
			if id == 0x7075 {
				t.Errorf("entry %q must not carry 0x7075 extra", f.Name)
			}
			extra = extra[4+size:]
		}
		if f.Name == wantLong {
			longEntry = f
		}
	}
	for _, name := range []string{"我的文档/", "我的文档/空目录/", wantLong} {
		if !seen[name] {
			t.Errorf("missing UTF-8 entry %q", name)
		}
	}
	if longEntry == nil {
		t.Fatal("long Chinese file entry not found")
	}
	if longEntry.Modified.IsZero() || longEntry.Modified.Year() < 1980 {
		t.Errorf("long entry has invalid Modified: %v", longEntry.Modified)
	}
	rc, err := longEntry.Open()
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(rc)
	rc.Close()
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "utf8 zip payload" {
		t.Fatalf("content = %q", string(b))
	}
}

// 无法用 GBK 表示的字符（如 emoji）应整体回退 UTF-8，而不是写出混合编码。
func TestBuildZipLegacyChineseNamesFallbackToUTF8(t *testing.T) {
	root := t.TempDir()
	name := "中文长文件名😀.txt"
	if err := os.WriteFile(filepath.Join(root, name), []byte("utf8 payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := NewLocal(root)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir())
	out := filepath.Join(t.TempDir(), "fallback.zip")
	if _, err := svc.BuildZipWithOptions(d, []ZipItem{{Path: "/" + name}}, out, nil, ZipOptions{LegacyChineseNames: true}); err != nil {
		t.Fatalf("BuildZipWithOptions: %v", err)
	}
	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	if len(zr.File) != 1 {
		t.Fatalf("entries = %d", len(zr.File))
	}
	f := zr.File[0]
	if f.Flags&0x800 == 0 {
		t.Errorf("fallback entry missing UTF-8 flag")
	}
	if f.Name != name {
		t.Errorf("fallback name = %q, want %q", f.Name, name)
	}
}
