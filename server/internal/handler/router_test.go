package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cloudpan/internal/config"
	"cloudpan/internal/model"
	"github.com/gin-gonic/gin"
)

// 路由级安全网：完整路由表挂起后 httptest 探测关键链路——防「路由表漂移」类回归
// （handler 改了签名但路由漏挂/漏 middleware 而编译与单文件测试都发现不了的那类问题；
// AppGate 六键漂移 manifest 的事故 2026-12-22 已发生过一次，构建期对账只覆盖 manifest 侧）。
func TestRouterWiring(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dataDir := t.TempDir()
	model.InitDB(dataDir)
	model.LoadAppCache()
	cfg := &config.Config{Port: "0", DataDir: dataDir, Secret: []byte("router-test-secret")}
	site := &SiteHandler{}
	r := gin.New()
	Setup(r, cfg, site)
	srv := httptest.NewServer(r)
	defer srv.Close()

	do := func(method, path, body, token string) (int, map[string]any) {
		req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatalf("build %s: %v", path, err)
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
		_ = json.NewDecoder(res.Body).Decode(&m)
		return res.StatusCode, m
	}

	// 公开读：站点信息
	code, m := do("GET", "/api/site/public", "", "")
	if code != 200 || m["code"] != float64(0) {
		t.Fatalf("site/public: code=%d body=%v", code, m)
	}
	// 受保护路由未带令牌必须 401（Auth middleware 在位）
	if code, _ = do("GET", "/api/weather/locate", "", ""); code != 401 {
		t.Fatalf("weather/locate 未鉴权应 401，实际 %d", code)
	}
	// 未知路由 404（gin 默认行为，确认没被 SPA fallback 吞掉）
	if code, _ = do("GET", "/api/definitely-not-a-route", "", ""); code != 404 {
		t.Fatalf("未知路由应 404，实际 %d", code)
	}
	// ONLYOFFICE Document Server 从服务端拉取文件/回调时没有登录态（凭签名 token 自授权），
	// 不得再被用户级 AppGate 拦截成 403「当前账号无权使用此应用」。
	// 测试环境插件运行时未初始化应返回 503；若后续注入运行时，也应由 token 校验拒绝非法 token。
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/office/file?token=bad"},
		{"POST", "/api/office/callback?token=bad"},
	} {
		code, m = do(tc.method, tc.path, "{}", "")
		if m["msg"] == "当前账号无权使用此应用" {
			t.Fatalf("%s %s 被用户级 AppGate 拦截：%v", tc.method, tc.path, m)
		}
		if code == 200 && m["code"] == float64(0) {
			t.Fatalf("%s %s 非法 token 不应放行：%v", tc.method, tc.path, m)
		}
	}
	// 游客登录发 token；游客读放行 / 写 default-deny（guest 白名单语义）
	code, m = do("POST", "/api/auth/guest", "{}", "")
	if code != 200 || m["code"] != float64(0) {
		t.Fatalf("guest 登录: code=%d body=%v", code, m)
	}
	data, _ := m["data"].(map[string]any)
	token, _ := data["token"].(string)
	if token == "" {
		t.Fatal("guest 登录未返回 token")
	}
	if code, _ = do("GET", "/api/settings", "", token); code != 200 {
		t.Fatalf("guest 读 settings 应 200，实际 %d", code)
	}
	// 注意：dto.Fail 是 HTTP 200 + 业务码（前端 http.ts 按 body code 判失败），
	// 故游客写被拒的断言看 body code 而非 HTTP 状态
	code, m = do("PUT", "/api/settings", `{"key":"k","value":"v"}`, token)
	if code != 200 || m["code"] != float64(403) {
		t.Fatalf("guest 写 settings 应业务码 403（default-deny），实际 http=%d body=%v", code, m)
	}
}
