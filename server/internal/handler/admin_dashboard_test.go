package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cloudpan/internal/config"
	"cloudpan/internal/fscore"
	"cloudpan/internal/model"
	"github.com/gin-gonic/gin"
)

// 仪表盘“全站用量”必须以存储策略真实占用为准，而不是 users.used_bytes。
// 回归场景：管理员 C 盘已有 100+GB 历史文件，但用户表记账还停留在 1.4GB；
// 修复后即使 users.used_bytes 明显偏小，仪表盘也应返回策略目录的实际字节数。
func TestAdminDashboardUsesActualPolicyUsage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	t.Setenv("CP_DB", "sqlite")
	t.Setenv("CP_EDITION", "community")
	t.Setenv("CP_ADMIN_USER", "admin")
	t.Setenv("CP_ADMIN_PASSWORD", "AdminPass12345")
	model.InitDB(dir)
	model.LoadAppCache()
	cfg := &config.Config{Port: "0", DataDir: dir, Secret: []byte("dash-test-secret")}
	fscore.RegisterDriver("local", func(p *model.Policy, _ *model.User) (fscore.Driver, error) {
		return fscore.NewLocal(p.RootPath)
	})
	site := &SiteHandler{Fs: fscore.NewService(dir+"/tmp", dir+"/recycle", dir+"/thumbs", dir+"/zip")}
	r := gin.New()
	Setup(r, cfg, site)
	srv := httptest.NewServer(r)
	defer srv.Close()

	do := func(method, path, body, token string) (int, map[string]any) {
		req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer res.Body.Close()
		var m map[string]any
		if err := json.NewDecoder(res.Body).Decode(&m); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
		return res.StatusCode, m
	}

	_, login := do("POST", "/api/auth/login", `{"username":"admin","password":"AdminPass12345"}`, "")
	loginData, _ := login["data"].(map[string]any)
	token, _ := loginData["token"].(string)
	if token == "" {
		t.Fatalf("admin login failed: %v", login)
	}

	var p model.Policy
	if err := model.DB.Where("letter = ?", "C").First(&p).Error; err != nil {
		t.Fatalf("seed local policy missing: %v", err)
	}
	adminDir := filepath.Join(p.RootPath, "admin")
	const wantUsed int64 = 3*1024*1024 + 512*1024
	if err := os.MkdirAll(adminDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(adminDir, "big.bin"), make([]byte, 3*1024*1024), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(adminDir, "small.bin"), make([]byte, 512*1024), 0o644); err != nil {
		t.Fatal(err)
	}
	// 模拟线上偏旧的增量记账与过期策略缓存。
	model.DB.Model(&model.User{}).Where("username = ?", "admin").UpdateColumn("used_bytes", int64(1500))
	model.DB.Model(&model.Policy{}).Where("id = ?", p.ID).Updates(map[string]any{
		"usage_bytes": int64(1500), "usage_at": nil,
	})

	code, resp := do("GET", "/api/admin/dashboard", "", token)
	if code != 200 || resp["code"] != float64(0) {
		t.Fatalf("dashboard failed: http=%d body=%v", code, resp)
	}
	data, _ := resp["data"].(map[string]any)
	got, _ := data["usedBytes"].(float64)
	if int64(got) != wantUsed {
		t.Fatalf("dashboard usedBytes = %d, want %d（应取策略真实占用，而非 users.used_bytes=1500）", int64(got), wantUsed)
	}
	var refreshed model.Policy
	if err := model.DB.First(&refreshed, p.ID).Error; err != nil {
		t.Fatal(err)
	}
	if refreshed.UsageBytes != wantUsed || refreshed.UsageAt == nil {
		t.Fatalf("策略用量缓存未刷新: usage=%d at=%v", refreshed.UsageBytes, refreshed.UsageAt)
	}
}
