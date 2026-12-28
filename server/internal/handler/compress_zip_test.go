package handler

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cloudpan/internal/fscore"
	"cloudpan/internal/model"

	"github.com/gin-gonic/gin"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// 回归：任务中心“压缩为 ZIP”也必须沿用客户端的 ZIP 文件名兼容偏好，
// 中文 Windows 生成 GBK，Linux/macOS 等保持标准 UTF-8。
func TestRunCompressHonorsLegacyChineseNames(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("CP_DB", "sqlite")
	t.Setenv("CP_EDITION", "community")
	t.Setenv("CP_ADMIN_USER", "admin")
	t.Setenv("CP_ADMIN_PASSWORD", "AdminPass12345")
	fscore.RegisterDriver("local", func(p *model.Policy, u *model.User) (fscore.Driver, error) {
		return fscore.NewMetaLocalView(p, u)
	})

	longDir := strings.Repeat("副本", 30)
	longName := strings.Repeat("中文文件名", 10) + ".txt"
	wantPath := "我的文档/资料/" + longDir + "/" + longName
	if got := len([]byte(wantPath)); got <= 260 {
		t.Fatalf("fixture path should exceed 260 UTF-8 bytes, got %d", got)
	}

	for _, tc := range []struct {
		name    string
		ua      string
		lang    string
		wantGBK bool
	}{
		{"windows-zh-gbk", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Edg/140", "zh-CN,zh;q=0.9", true},
		{"linux-zh-utf8", "Mozilla/5.0 (X11; Linux x86_64) Firefox/140", "zh-CN,zh;q=0.9", false},
		{"mac-zh-utf8", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Safari/605", "zh-CN,zh;q=0.9", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dataDir := t.TempDir()
			model.InitDB(dataDir)
			model.LoadAppCache()
			var admin model.User
			if err := model.DB.Where("username = ?", "admin").First(&admin).Error; err != nil {
				t.Fatalf("find admin: %v", err)
			}
			admin.Role = "admin"
			var policy model.Policy
			if err := model.DB.Where("type = ?", "local").First(&policy).Error; err != nil {
				t.Fatalf("find local policy: %v", err)
			}
			svc := fscore.NewService(filepath.Join(dataDir, "tmp"), filepath.Join(dataDir, "recycle"), filepath.Join(dataDir, "thumbs"), filepath.Join(dataDir, "zip"))
			d, err := svc.DriverFor(&policy, &admin)
			if err != nil {
				t.Fatalf("DriverFor: %v", err)
			}
			if err := d.CreateFile("/"+wantPath, strings.NewReader("compress payload")); err != nil {
				t.Fatalf("CreateFile: %v", err)
			}

			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("POST", "/api/fs/archive", nil)
			c.Request.Header.Set("User-Agent", tc.ua)
			c.Request.Header.Set("Accept-Language", tc.lang)
			task := model.Task{
				UserID: admin.ID,
				Type:   "compress",
				Status: "running",
				Props:  compressTaskProps(c, policy.ID, []string{"/我的文档"}, "out.zip"),
			}
			if err := model.DB.Create(&task).Error; err != nil {
				t.Fatalf("create task: %v", err)
			}
			zipsDir := filepath.Join(dataDir, "zip")
			if err := os.MkdirAll(zipsDir, 0o755); err != nil {
				t.Fatalf("MkdirAll zip tmp: %v", err)
			}
			pool := &TaskPool{Svc: svc, Zips: zipsDir}
			if err := pool.runCompress(&task); err != nil {
				t.Fatalf("runCompress: %v", err)
			}

			rc, err := d.Open("/out.zip")
			if err != nil {
				t.Fatalf("open result zip: %v", err)
			}
			raw, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				t.Fatalf("read result zip: %v", err)
			}
			zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
			if err != nil {
				t.Fatalf("open zip: %v", err)
			}
			var target *zip.File
			for _, f := range zr.File {
				if strings.HasSuffix(f.Name, "/") {
					continue
				}
				decoded := f.Name
				if f.Flags&0x800 == 0 {
					decoded, err = simplifiedchinese.GBK.NewDecoder().String(f.Name)
					if err != nil {
						t.Fatalf("decode GBK entry: %v", err)
					}
				}
				if decoded == wantPath {
					target = f
				}
			}
			if target == nil {
				t.Fatalf("long Chinese entry not found in result zip (%d entries)", len(zr.File))
			}
			hasUTF8Flag := target.Flags&0x800 != 0
			if tc.wantGBK && hasUTF8Flag {
				t.Errorf("Windows zh zip entry unexpectedly has UTF-8 flag")
			}
			if !tc.wantGBK && !hasUTF8Flag {
				t.Errorf("non-Windows zip entry missing UTF-8 flag")
			}
			fr, err := target.Open()
			if err != nil {
				t.Fatalf("open entry: %v", err)
			}
			body, err := io.ReadAll(fr)
			fr.Close()
			if err != nil {
				t.Fatalf("read entry: %v", err)
			}
			if string(body) != "compress payload" {
				t.Errorf("payload = %q", string(body))
			}
		})
	}
}
