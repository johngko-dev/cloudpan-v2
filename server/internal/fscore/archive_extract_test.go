package fscore

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

type extractTestDriver struct {
	archivePath string
	files       []string
	bytes       int64
}

func (d *extractTestDriver) List(string) ([]Entry, error)        { return nil, nil }
func (d *extractTestDriver) Stat(string) (*Entry, error)         { return nil, nil }
func (d *extractTestDriver) Mkdir(string) error                  { return nil }
func (d *extractTestDriver) Rename(string, string) error         { return nil }
func (d *extractTestDriver) Move(string, string) error           { return nil }
func (d *extractTestDriver) Copy(string, string) error           { return nil }
func (d *extractTestDriver) Delete(string) error                 { return nil }
func (d *extractTestDriver) Open(string) (ReadSeekCloser, error) { return os.Open(d.archivePath) }
func (d *extractTestDriver) DirectURL(string) (string, error)    { return "", nil }
func (d *extractTestDriver) Quota() (int64, int64, error)        { return 0, 0, nil }
func (d *extractTestDriver) Capabilities() Cap                   { return Cap{} }
func (d *extractTestDriver) CreateFile(p string, r io.Reader) error {
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	d.files = append(d.files, p)
	d.bytes += int64(len(b))
	return nil
}

func buildTestTar(t *testing.T) string {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, f := range []struct {
		name string
		size int
	}{{"a.txt", 100}, {"dir/b.txt", 200}} {
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(f.size)}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(bytes.Repeat([]byte("x"), f.size)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "test.tar")
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestExtractTarPrechecksBeforeWriting(t *testing.T) {
	arc := buildTestTar(t)
	svc := NewService("", "", "", t.TempDir())

	// 配额预检拒绝：扫描到总大小 300 后直接中止，不创建/写入任何文件
	d := &extractTestDriver{archivePath: arc}
	var prechecked int64
	err := errors.New("超出配额")
	_, gotErr := svc.ExtractTar(d, "/test.tar", "", "/out", nil, func(total int64) error {
		prechecked = total
		return err
	})
	if !errors.Is(gotErr, err) {
		t.Fatalf("期望配额错误，实际 %v", gotErr)
	}
	if prechecked != 300 {
		t.Fatalf("预检总大小应为 300，实际 %d", prechecked)
	}
	if len(d.files) != 0 || d.bytes != 0 {
		t.Fatalf("预检失败后不应写入文件: files=%v bytes=%d", d.files, d.bytes)
	}

	// 预检通过：正常解压全部条目
	d2 := &extractTestDriver{archivePath: arc}
	written, err := svc.ExtractTar(d2, "/test.tar", "", "/out", nil, func(total int64) error {
		if total != 300 {
			t.Fatalf("预检总大小应为 300，实际 %d", total)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("正常解压失败: %v", err)
	}
	if written != 300 || d2.bytes != 300 || len(d2.files) != 2 {
		t.Fatalf("解压结果异常: written=%d bytes=%d files=%v", written, d2.bytes, d2.files)
	}
}

func buildTestZip(t *testing.T) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range []struct {
		name string
		size int
	}{{"a.txt", 100}, {"b.txt", 200}} {
		w, err := zw.Create(f.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(bytes.Repeat([]byte("y"), f.size)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "test.zip")
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestExtractZipPrechecksBeforeWriting(t *testing.T) {
	arc := buildTestZip(t)
	svc := NewService("", "", "", t.TempDir())
	d := &extractTestDriver{archivePath: arc}
	errQuota := errors.New("超出配额")
	_, gotErr := svc.ExtractZip(d, "/test.zip", "", "", "/out", nil, func(total int64) error {
		if total != 300 {
			t.Fatalf("预检总大小应为 300，实际 %d", total)
		}
		return errQuota
	})
	if !errors.Is(gotErr, errQuota) {
		t.Fatalf("期望配额错误，实际 %v", gotErr)
	}
	if len(d.files) != 0 || d.bytes != 0 {
		t.Fatalf("预检失败后不应写入文件: %v", d.files)
	}
}

func TestExactSizeReaderRejectsMismatch(t *testing.T) {
	// 声明 3 字节但实际 6 字节：必须报错
	if _, err := io.ReadAll(&exactSizeReader{r: bytes.NewReader([]byte("abcdef")), left: 3}); !errors.Is(err, errArchiveSizeMismatch) {
		t.Fatalf("超长流应报大小不符，实际 %v", err)
	}
	// 声明 6 字节实际 3 字节：必须报截断错误
	if _, err := io.ReadAll(&exactSizeReader{r: bytes.NewReader([]byte("abc")), left: 6}); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("截断流应报 unexpected EOF，实际 %v", err)
	}
	// 精确匹配正常读取
	b, err := io.ReadAll(&exactSizeReader{r: bytes.NewReader([]byte("abc")), left: 3})
	if err != nil || string(b) != "abc" {
		t.Fatalf("精确匹配读取失败: %q %v", b, err)
	}
}
