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

// 管理端 Blob 管理接口端到端：官方母程序下 Blob 管理可用，同时公开版专属系统更新端点仍不注册。
func TestAdminBlobManagementEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	t.Setenv("CP_DB", "sqlite")
	t.Setenv("CP_EDITION", "official")
	t.Setenv("CP_ADMIN_USER", "admin")
	t.Setenv("CP_ADMIN_PASSWORD", "AdminPass12345")
	model.InitDB(dir)
	model.LoadAppCache()
	cfg := &config.Config{Port: "0", DataDir: dir, Secret: []byte("blob-admin-test-secret"), Edition: "official"}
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

	// 未登录不可访问 Blob 管理接口
	if code, _ := do("GET", "/api/admin/blobs/overview", "", ""); code != http.StatusUnauthorized {
		t.Fatalf("未登录应返回 401，实际 %d", code)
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
	drv, err := fscore.NewMetaLocalView(&p, &admin)
	if err != nil {
		t.Fatal(err)
	}
	const content = "same-content-handler-blob-admin"
	const sz = int64(len(content))
	if err := drv.CreateFile("/a.txt", strings.NewReader(content)); err != nil {
		t.Fatal(err)
	}
	if err := drv.CreateFile("/copy.txt", strings.NewReader(content)); err != nil {
		t.Fatal(err)
	}

	// 总览
	code, resp := do("GET", "/api/admin/blobs/overview", "", token)
	if code != 200 || resp["code"] != float64(0) {
		t.Fatalf("overview failed: %d %v", code, resp)
	}
	ov, _ := resp["data"].(map[string]any)
	if ov["objectCount"] != float64(1) || ov["refCount"] != float64(2) || ov["logicalRefBytes"] != float64(2*sz) || ov["dedupSavedBytes"] != float64(sz) {
		t.Fatalf("overview 数据异常: %v", ov)
	}
	// 列表
	path := "/api/admin/blobs?policyId=" + itoa(int(p.ID)) + "&state=active&page=1&size=10"
	code, resp = do("GET", path, "", token)
	if code != 200 {
		t.Fatalf("list failed: %d %v", code, resp)
	}
	data, _ := resp["data"].(map[string]any)
	items, _ := data["items"].([]any)
	if data["total"] != float64(1) || len(items) != 1 {
		t.Fatalf("列表结果异常: %v", data)
	}
	item, _ := items[0].(map[string]any)
	hash, _ := item["hash"].(string)
	if len(hash) != 64 || item["refCount"] != float64(2) || item["ownerCount"] != float64(1) {
		t.Fatalf("列表项异常: %v", item)
	}
	// 详情
	code, resp = do("GET", "/api/admin/blobs/detail?policyId="+itoa(int(p.ID))+"&hash="+hash, "", token)
	if code != 200 {
		t.Fatalf("detail failed: %d %v", code, resp)
	}
	detail, _ := resp["data"].(map[string]any)
	refs, _ := detail["refs"].([]any)
	if detail["actualRefCount"] != float64(2) || detail["physicalExists"] != true || detail["refCountMismatch"] != false || len(refs) != 2 {
		t.Fatalf("详情异常: %v", detail)
	}
	// 校验
	code, resp = do("GET", "/api/admin/blobs/verify", "", token)
	if code != 200 {
		t.Fatalf("verify failed: %d %v", code, resp)
	}
	rep, _ := resp["data"].(map[string]any)
	if rep["total"] != float64(0) {
		t.Fatalf("健康存储校验应无问题: %v", rep)
	}
	// 删除两个逻辑引用后，立即清理零引用对象
	if err := drv.Delete("/a.txt"); err != nil {
		t.Fatal(err)
	}
	if err := drv.Delete("/copy.txt"); err != nil {
		t.Fatal(err)
	}
	code, resp = do("POST", "/api/admin/blobs/gc", `{"mode":"zero","policyId":`+itoa(int(p.ID))+`}`, token)
	if code != 200 || resp["code"] != float64(0) {
		t.Fatalf("gc failed: %d %v", code, resp)
	}
	gc, _ := resp["data"].(map[string]any)
	if gc["objects"] != float64(1) || gc["freedBytes"] != float64(sz) {
		t.Fatalf("GC 结果异常: %v", gc)
	}
	code, resp = do("GET", "/api/admin/blobs/overview", "", token)
	if code != 200 {
		t.Fatalf("overview after gc failed: %d", code)
	}
	ov2, _ := resp["data"].(map[string]any)
	if ov2["objectCount"] != float64(0) || ov2["physicalBytes"] != float64(0) {
		t.Fatalf("GC 后总览未归零: %v", ov2)
	}
	// 官方母程序差异：Blob 管理可用，但公开版专属系统更新端点不注册
	req, _ := http.NewRequest("GET", srv.URL+"/api/admin/update/check", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("官方版不应注册系统更新端点，实际 HTTP %d", res.StatusCode)
	}
}

// 公开版边界：Blob 管理作为核心存储能力照常可用，同时公开版专属系统更新端点保持注册。
func TestAdminBlobManagementPublicEditionBoundary(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	t.Setenv("CP_DB", "sqlite")
	t.Setenv("CP_EDITION", "community")
	t.Setenv("CP_ADMIN_USER", "admin")
	t.Setenv("CP_ADMIN_PASSWORD", "AdminPass12345")
	model.InitDB(dir)
	model.LoadAppCache()
	cfg := &config.Config{Port: "0", DataDir: dir, Secret: []byte("blob-admin-public-secret"), Edition: "community"}
	fscore.RegisterDriver("local", func(p *model.Policy, u *model.User) (fscore.Driver, error) {
		return fscore.NewMetaLocalView(p, u)
	})
	site := &SiteHandler{Fs: fscore.NewService(dir+"/tmp", dir+"/recycle", dir+"/thumbs", dir+"/zip")}
	r := gin.New()
	Setup(r, cfg, site)
	srv := httptest.NewServer(r)
	defer srv.Close()

	hasUpdateRoute := false
	for _, rt := range r.Routes() {
		if rt.Method == http.MethodGet && rt.Path == "/api/admin/update/check" {
			hasUpdateRoute = true
		}
	}
	if !hasUpdateRoute {
		t.Fatal("公开版应注册系统更新端点")
	}
	// 公开版默认仅一个 1GB 本地 C 盘，Blob 管理总览只列本地策略。
	var localCount int64
	model.DB.Model(&model.Policy{}).Where("type = ?", "local").Count(&localCount)
	if localCount != 1 {
		t.Fatalf("公开版应仅有 1 个本地策略，实际 %d", localCount)
	}
	req, _ := http.NewRequest("POST", srv.URL+"/api/auth/login", strings.NewReader(`{"username":"admin","password":"AdminPass12345"}`))
	req.Header.Set("Content-Type", "application/json")
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var login map[string]any
	_ = json.NewDecoder(res.Body).Decode(&login)
	res.Body.Close()
	loginData, _ := login["data"].(map[string]any)
	token, _ := loginData["token"].(string)
	if token == "" {
		t.Fatalf("admin login failed: %v", login)
	}
	req, _ = http.NewRequest("GET", srv.URL+"/api/admin/blobs/overview", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err = srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var ov map[string]any
	_ = json.NewDecoder(res.Body).Decode(&ov)
	res.Body.Close()
	if res.StatusCode != 200 || ov["code"] != float64(0) {
		t.Fatalf("公开版 Blob 管理总览不可用: HTTP %d %v", res.StatusCode, ov)
	}
	if len(ov["data"].(map[string]any)["localPolicies"].([]any)) != 1 {
		t.Fatalf("公开版应仅展示 1 个本地策略: %v", ov["data"])
	}
}
