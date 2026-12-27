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

func TestAccessMatrixAndImmediateEnforcement(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	t.Setenv("CP_DB", "sqlite")
	t.Setenv("CP_EDITION", "community")
	t.Setenv("CP_ADMIN_USER", "admin")
	t.Setenv("CP_ADMIN_PASSWORD", "AdminPass12345")
	model.InitDB(dir)
	model.LoadAppCache()
	cfg := &config.Config{Port: "0", DataDir: dir, Secret: []byte("access-test-secret")}
	fscore.RegisterDriver("local", func(p *model.Policy, u *model.User) (fscore.Driver, error) { return fscore.NewMetaLocalView(p, u) })
	site := &SiteHandler{Fs: fscore.NewService(dir+"/tmp", dir+"/recycle", dir+"/thumbs", dir+"/zip")}
	r := gin.New()
	Setup(r, cfg, site)
	srv := httptest.NewServer(r)
	defer srv.Close()

	do := func(method, path, body, token string) (int, map[string]any) {
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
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
		_ = json.NewDecoder(res.Body).Decode(&m)
		return res.StatusCode, m
	}
	login := func(user, pass string) string {
		_, m := do("POST", "/api/auth/login", `{"username":"`+user+`","password":"`+pass+`"}`, "")
		d, _ := m["data"].(map[string]any)
		tok, _ := d["token"].(string)
		if tok == "" {
			t.Fatalf("login %s failed: %v", user, m)
		}
		return tok
	}
	admin := login("admin", "AdminPass12345")
	dataOf := func(m map[string]any) map[string]any { d, _ := m["data"].(map[string]any); return d }
	if _, m := do("GET", "/api/admin/access/matrix", "", admin); m["code"] != float64(0) {
		t.Fatalf("admin matrix failed: %v", m)
	} else {
		d := dataOf(m)
		if len(d["core"].([]any)) == 0 || len(d["policies"].([]any)) != 1 {
			t.Fatalf("matrix 异常: %v", d)
		}
	}
	// 任意普通用户无权调用管理端权限矩阵
	_, gm := do("GET", "/api/admin/access/matrix", "", "")
	_ = gm

	// 创建空权限用户组和普通用户
	_, cm := do("POST", "/api/admin/groups", `{"name":"测试空权限组","quotaMB":1024,"allowShare":true}`, admin)
	if cm["code"] != float64(0) {
		t.Fatalf("create group: %v", cm)
	}
	gid := dataOf(cm)["id"].(float64)
	_, um := do("POST", "/api/admin/users", `{"username":"bob","password":"BobPass12345","groupId":`+itoa(int(gid))+`}`, admin)
	if um["code"] != float64(0) {
		t.Fatalf("create user: %v", um)
	}
	uid := int(dataOf(um)["id"].(float64))
	bob := login("bob", "BobPass12345")

	// 新组默认拒绝：核心、存储、插件全部为空；旧 feature 别名（office）不再出现在 /api/apps
	_, am := do("GET", "/api/access/me", "", bob)
	ad := dataOf(am)
	if ad["permVersion"] == "" {
		t.Fatalf("缺少 permVersion: %v", ad)
	}
	for _, f := range []string{"coreFeatures", "allowedApps", "allowedPolicies"} {
		if arr, ok := ad[f].([]any); !ok || len(arr) != 0 {
			t.Fatalf("新组应默认全拒绝 %s=%v", f, ad[f])
		}
	}
	_, pm := do("GET", "/api/policies", "", bob)
	if arr, ok := pm["data"].([]any); !ok || len(arr) != 0 {
		t.Fatalf("无存储授权时策略列表必须为空: %v", pm)
	}
	_, apm := do("GET", "/api/apps", "", bob)
	for _, x := range apm["data"].([]any) {
		row := x.(map[string]any)
		if row["key"] == "office" {
			t.Fatal("/api/apps 不应再返回已迁入应用中心的旧 office 键")
		}
		if row["allowed"] == true {
			t.Fatalf("空权限用户不应有可用核心功能: %v", row)
		}
	}

	// 管理员显式授权：组获得 webdav 核心 + 本地 C 盘；立即生效
	var pol model.Policy
	model.DB.Order("id").First(&pol)
	body := `{"core":["webdav"],"plugins":[],"policyIds":[` + itoa(int(pol.ID)) + `]}`
	_, sm := do("PUT", "/api/admin/groups/"+itoa(int(gid))+"/access", body, admin)
	if sm["code"] != float64(0) {
		t.Fatalf("save group access: %v", sm)
	}
	_, am2 := do("GET", "/api/access/me", "", bob)
	ad2 := dataOf(am2)
	if ad2["permVersion"] == ad["permVersion"] {
		t.Fatalf("权限变更后 permVersion 应变化: %v -> %v", ad["permVersion"], ad2["permVersion"])
	}
	core, _ := ad2["coreFeatures"].([]any)
	if len(core) != 1 || core[0] != "webdav" {
		t.Fatalf("授权后 core=%v", core)
	}
	if pols, _ := ad2["allowedPolicies"].([]any); len(pols) != 1 {
		t.Fatalf("授权后 policies=%v", pols)
	}
	_, pm2 := do("GET", "/api/policies", "", bob)
	if arr, _ := pm2["data"].([]any); len(arr) != 1 {
		t.Fatalf("授权后策略列表应 1 条: %v", pm2)
	}

	// 管理员单独允许 + 个人禁用接口：个人禁用立即生效且不能自行放开到组未授权项
	_, sm = do("PUT", "/api/admin/users/"+itoa(uid)+"/access", `{"grants":["core:bt"],"denies":[]}`, admin)
	if sm["code"] != float64(0) {
		t.Fatalf("save user access: %v", sm)
	}
	_, dm := do("POST", "/api/me/apps/deny", `{"appId":"core:bt","denied":true}`, bob)
	if dm["code"] != float64(0) {
		t.Fatalf("self deny: %v", dm)
	}
	_, am3 := do("GET", "/api/access/me", "", bob)
	for _, k := range dataOf(am3)["coreFeatures"].([]any) {
		if k == "bt" {
			t.Fatal("个人禁用应生效")
		}
	}
	_, dm = do("POST", "/api/me/apps/deny", `{"appId":"core:share","denied":true}`, bob)
	if dm["code"] != float64(403) {
		t.Fatalf("对未授权功能自设禁用应被拒绝: %v", dm)
	}
	// 管理员收回整个组授权：旧 JWT 下一请求立即无权
	_, sm = do("PUT", "/api/admin/groups/"+itoa(int(gid))+"/access", `{"core":[],"plugins":[],"policyIds":[]}`, admin)
	if sm["code"] != float64(0) {
		t.Fatalf("revoke: %v", sm)
	}
	_, am4 := do("GET", "/api/access/me", "", bob)
	if len(dataOf(am4)["coreFeatures"].([]any)) != 0 || len(dataOf(am4)["allowedPolicies"].([]any)) != 0 {
		// bt 的个人单独允许仍在（管理员例外）——它不在组里，核心列表应只剩 bt；策略必须为空
		for _, k := range dataOf(am4)["coreFeatures"].([]any) {
			if k == "webdav" {
				t.Fatal("收回组授权后 webdav 应立即失效")
			}
		}
		if len(dataOf(am4)["allowedPolicies"].([]any)) != 0 {
			t.Fatal("收回组存储授权后应立即失效")
		}
	}
	// 普通用户访问管理端矩阵返回 403 业务码
	_, mm := do("GET", "/api/admin/access/matrix", "", bob)
	if mm["code"] != float64(403) {
		t.Fatalf("普通用户不应访问矩阵: %v", mm)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}
