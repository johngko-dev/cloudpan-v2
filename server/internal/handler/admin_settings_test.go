package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	fscore "cloudpan/internal/fscore"
	"cloudpan/internal/model"
	"github.com/gin-gonic/gin"
)

func TestAdminSettingsRoundTripAndSecrets(t *testing.T) {
	gin.SetMode(gin.TestMode)
	model.InitDB(t.TempDir())
	NewTerminalHandler([]byte("0123456789abcdef0123456789abcdef"))
	InvalidateSiteSettings()

	// 历史明文 VAPID 私钥：启动迁移后应密封，且不再出现在站点设置缓存
	model.DB.Save(&model.SiteSetting{Key: "vapid_keys", Value: `{"public":"pub","private":"sec"}`})
	model.DB.Save(&model.SiteSetting{Key: "notify_webhook_token", Value: "legacy-hook-token"})
	model.DB.Save(&model.SiteSetting{Key: "update_proxy", Value: "http://legacy-user:legacy-pass@proxy.example.com:8080"})
	migrateSiteSecrets()
	var vk model.SiteSetting
	model.DB.Where("`key` = ?", "vapid_keys").First(&vk)
	if !strings.HasPrefix(vk.Value, secretEncPrefix) || strings.Contains(vk.Value, "sec") {
		t.Fatalf("vapid_keys 应为密文，实际 %q", vk.Value)
	}
	if _, leaked := GetSiteSettings()["vapid_keys"]; leaked {
		t.Fatal("GetSiteSettings 不应暴露 vapid_keys")
	}

	h := &AdminHandler{Site: &SiteHandler{}}
	call := func(method string, body any) map[string]any {
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req := httptest.NewRequest(method, "/api/admin/settings", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = req
		if method == http.MethodGet {
			h.SettingsGet(c)
		} else {
			h.SettingsSet(c)
		}
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}

	// 读：公开值 + 敏感标记；绝不含敏感值
	got := call(http.MethodGet, nil)
	data := got["data"].(map[string]any)
	values := data["values"].(map[string]any)
	secrets := data["secrets"].(map[string]any)
	if _, ok := values["notify_webhook_token"]; ok {
		t.Fatal("settings 响应不应包含 webhook token")
	}
	if _, ok := values["vapid_keys"]; ok {
		t.Fatal("settings 响应不应包含 vapid_keys")
	}
	if secrets["notify_webhook_token"] != true || secrets["notify_email_pass"] != false || secrets["update_proxy"] != true {
		t.Fatalf("secrets 标记异常: %v", secrets)
	}

	// 写：开放注册开 + 设置两个敏感项 + 更新代理；整批成功
	resp := call(http.MethodPut, map[string]string{
		"register_open": "true", "notify_email_pass": "mail-pass",
		"notify_webhook_token": "wh-token", "update_proxy": "https://proxy.example/",
	})
	if resp["code"].(float64) != 0 {
		t.Fatalf("保存失败: %v", resp)
	}
	InvalidateSiteSettings()
	if GetSiteSettings()["register_open"] != "true" {
		t.Fatal("register_open 未生效")
	}
	if openSecret(GetSiteSettings()["notify_email_pass"]) != "mail-pass" {
		t.Fatal("email pass 应加密保存并可解密")
	}
	if openSecret(GetSiteSettings()["notify_webhook_token"]) != "wh-token" {
		t.Fatal("webhook token 应加密保存并可解密")
	}
	if openSecret(GetSiteSettings()["update_proxy"]) != "https://proxy.example/" {
		t.Fatal("update_proxy 应加密保存并可解密")
	}
	if _, ok := values["update_proxy"]; ok {
		t.Fatal("settings 响应不应回显 update_proxy")
	}

	// 只改注册开关：敏感项保持原值（前端留空不发）
	resp = call(http.MethodPut, map[string]string{"register_open": "false"})
	if resp["code"].(float64) != 0 {
		t.Fatalf("保存失败: %v", resp)
	}
	InvalidateSiteSettings()
	if GetSiteSettings()["register_open"] != "false" {
		t.Fatal("register_open 未更新")
	}
	if openSecret(GetSiteSettings()["notify_webhook_token"]) != "wh-token" {
		t.Fatal("未提交的 webhook token 不应被清空")
	}

	// 显式空串 = 清除
	call(http.MethodPut, map[string]string{"notify_email_pass": ""})
	InvalidateSiteSettings()
	if GetSiteSettings()["notify_email_pass"] != "" {
		t.Fatal("空串应清除敏感项")
	}

	// 未知键整批拒绝，不产生半写入
	resp = call(http.MethodPut, map[string]string{"register_open": "true", "vapid_keys": "x"})
	if resp["code"].(float64) == 0 {
		t.Fatal("未知键应被拒绝")
	}
	InvalidateSiteSettings()
	if GetSiteSettings()["register_open"] != "false" {
		t.Fatal("未知键批次不应部分写入")
	}
}

func TestPolicyOptionsRedactedAndPreserved(t *testing.T) {
	gin.SetMode(gin.TestMode)
	model.InitDB(t.TempDir())

	p := model.Policy{Name: "阿里", Letter: "A", Type: "local", RootPath: t.TempDir(), Status: "active",
		Options: `{"client_id":"cid","client_secret":"sec-old","refresh_token":"rt-old","access_token":"at-old"}`}
	if err := model.DB.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	h := &AdminHandler{Site: &SiteHandler{Fs: &fscore.Service{}}}
	// 列表：敏感值不回显，仅给 secretOptions 标记
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/admin/policies", nil)
	h.PolicyList(c)
	var got struct {
		Code int              `json:"code"`
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got.Data) < 1 {
		t.Fatalf("列表响应异常: %s", w.Body.String())
	}
	raw := w.Body.String()
	var row map[string]any
	for _, it := range got.Data {
		if it["name"] == "阿里" {
			row = it
		}
	}
	if row == nil {
		t.Fatalf("列表缺少目标策略: %s", raw)
	}
	for _, secret := range []string{"sec-old", "rt-old", "at-old"} {
		if strings.Contains(raw, secret) {
			t.Fatalf("列表泄露敏感选项 %q: %s", secret, raw)
		}
	}
	opts := row["options"].(map[string]any)
	if opts["client_id"] != "cid" {
		t.Fatalf("非敏感选项应保留: %v", opts)
	}
	if _, leaked := opts["client_secret"]; leaked {
		t.Fatal("options 不应含 client_secret")
	}
	setRaw, _ := json.Marshal(row["secretOptions"])
	if !strings.Contains(string(setRaw), "client_secret") || !strings.Contains(string(setRaw), "refresh_token") || !strings.Contains(string(setRaw), "access_token") {
		t.Fatalf("secretOptions 标记缺失: %s", setRaw)
	}

	// 更新：留空敏感项保持原值，非敏感项更新；再提交新敏感值覆盖
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Params = gin.Params{{Key: "id", Value: fmt.Sprintf("%d", p.ID)}}
	c2.Request = httptest.NewRequest(http.MethodPut, "/api/admin/policies/1", strings.NewReader(`{
		"name":"阿里新","letter":"A","type":"local","options":{"client_id":"cid2","client_secret":"","refresh_token":"rt-new"}}`))
	c2.Request.Header.Set("Content-Type", "application/json")
	h.PolicyUpdate(c2)
	if w2.Code != 200 || !strings.Contains(w2.Body.String(), `"code":0`) {
		t.Fatalf("更新失败: %s", w2.Body.String())
	}
	var after model.Policy
	model.DB.First(&after, p.ID)
	merged := map[string]string{}
	_ = json.Unmarshal([]byte(after.Options), &merged)
	if merged["client_secret"] != "sec-old" || merged["access_token"] != "at-old" || merged["refresh_token"] != "rt-new" || merged["client_id"] != "cid2" || after.Name != "阿里新" {
		t.Fatalf("选项合并异常: %+v", merged)
	}
}
