package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cloudpan/internal/config"
	"cloudpan/internal/fscore"
	"cloudpan/internal/model"
	"github.com/gin-gonic/gin"
)

// 仪表盘必须按元数据账本展示：全站逻辑用量与配额口径一致，本地物理占用按去重后 Blob 统计。
func TestAdminDashboardSplitsLogicalAndPhysicalUsage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	t.Setenv("CP_DB", "sqlite")
	t.Setenv("CP_EDITION", "community")
	t.Setenv("CP_ADMIN_USER", "admin")
	t.Setenv("CP_ADMIN_PASSWORD", "AdminPass12345")
	model.InitDB(dir)
	model.LoadAppCache()
	cfg := &config.Config{Port: "0", DataDir: dir, Secret: []byte("dash-test-secret")}
	fscore.RegisterDriver("local", func(p *model.Policy, u *model.User) (fscore.Driver, error) {
		return fscore.NewMetaLocalView(p, u)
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
	var admin model.User
	model.DB.Where("username = ?", "admin").First(&admin)
	d, err := fscore.NewMetaLocalView(&p, &admin)
	if err != nil {
		t.Fatal(err)
	}
	const bigSize = 3*1024*1024 + 512*1024
	const smallSize = 512 * 1024
	if err := d.CreateFile("/big.bin", strings.NewReader(strings.Repeat("A", bigSize))); err != nil {
		t.Fatal(err)
	}
	if err := d.CreateFile("/small.bin", strings.NewReader(strings.Repeat("B", smallSize))); err != nil {
		t.Fatal(err)
	}
	// 同内容再复制一份：逻辑用量增加一份，物理 Blob 仍只有一份。
	if err := d.Copy("/big.bin", "/"); err != nil {
		t.Fatal(err)
	}
	const wantLogical = int64(2*bigSize + smallSize)
	const wantPhysical = int64(bigSize + smallSize)

	// 模拟线上偏旧的增量记账与过期策略缓存，仪表盘应基于元数据实时口径而非旧缓存。
	model.DB.Model(&model.User{}).Where("username = ?", "admin").UpdateColumn("used_bytes", int64(1500))
	model.DB.Model(&model.Policy{}).Where("id = ?", p.ID).Updates(map[string]any{
		"usage_bytes": int64(1500), "usage_at": nil,
	})

	code, resp := do("GET", "/api/admin/dashboard", "", token)
	if code != 200 || resp["code"] != float64(0) {
		t.Fatalf("dashboard failed: http=%d body=%v", code, resp)
	}
	data, _ := resp["data"].(map[string]any)
	gotUsed, _ := data["usedBytes"].(float64)
	gotLogical, _ := data["logicalBytes"].(float64)
	gotPhysical, _ := data["physicalBytes"].(float64)
	if int64(gotUsed) != wantLogical || int64(gotLogical) != wantLogical {
		t.Fatalf("dashboard logical usedBytes=%d logicalBytes=%d, want %d", int64(gotUsed), int64(gotLogical), wantLogical)
	}
	if int64(gotPhysical) != wantPhysical {
		t.Fatalf("dashboard physicalBytes=%d, want %d（同内容只计一次物理占用）", int64(gotPhysical), wantPhysical)
	}
	var refreshed model.Policy
	if err := model.DB.First(&refreshed, p.ID).Error; err != nil {
		t.Fatal(err)
	}
	if refreshed.UsageBytes != wantLogical || refreshed.UsageAt == nil {
		t.Fatalf("策略用量缓存未刷新: usage=%d at=%v", refreshed.UsageBytes, refreshed.UsageAt)
	}
}
