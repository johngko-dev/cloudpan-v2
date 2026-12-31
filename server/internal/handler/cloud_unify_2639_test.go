package handler

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"cloudpan/internal/config"
	"cloudpan/internal/driver"
	"cloudpan/internal/fscore"
	"cloudpan/internal/model"
)

func TestPolicyUploadCapableUnified(t *testing.T) {
	cases := []struct {
		name string
		p    model.Policy
		want bool
	}{
		{"local", model.Policy{Type: "local"}, true},
		{"aliyun", model.Policy{Type: "aliyun"}, true},
		{"baidu-on", model.Policy{Type: "baidu", Options: `{"allow_upload":"true"}`}, true},
		{"baidu-off", model.Policy{Type: "baidu", Options: `{"allow_upload":"false"}`}, false},
		{"pan123-unverified", model.Policy{Type: "pan123"}, false},
	}
	for _, tc := range cases {
		if got := policyUploadCapable(&tc.p); got != tc.want {
			t.Errorf("%s: policyUploadCapable = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestCommitQuotaCloudPolicyUnified(t *testing.T) {
	t.Setenv("CP_DB", "sqlite")
	t.Setenv("CP_EDITION", "community")
	t.Setenv("CP_ADMIN_USER", "admin")
	t.Setenv("CP_ADMIN_PASSWORD", "AdminPass12345")
	model.InitDB(t.TempDir())
	var g model.UserGroup
	if err := model.DB.Where("is_default = ?", true).First(&g).Error; err != nil {
		t.Fatal(err)
	}
	u := model.User{Username: "quota-cloud-user", PasswordHash: "x", Role: "user", GroupID: g.ID, QuotaMB: -1}
	if err := model.DB.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	p := model.Policy{Name: "阿里云盘", Letter: "A", Type: "aliyun", Status: "active"}
	if err := model.DB.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	if err := model.SaveGroupAccessWithQuotas(g.ID, nil, nil, []model.GroupPolicyQuota{
		{PolicyID: p.ID, Mode: "limited", Bytes: 100},
	}); err != nil {
		t.Fatal(err)
	}
	if ok, msg := commitQuotaCore(ctx3{user: &u}, &u, p.ID, 60); !ok {
		t.Fatalf("commit 60 failed: %s", msg)
	}
	if ok, msg := commitQuotaCore(ctx3{user: &u}, &u, p.ID, 50); ok || !strings.Contains(msg, "超出该存储配额") {
		t.Fatalf("commit over limit should fail: ok=%v msg=%q", ok, msg)
	}
	model.DB.First(&u, u.ID)
	if got := policyUsedBytes(u.ID, p.ID); got != 60 {
		t.Fatalf("policy used = %d, want 60", got)
	}
	if u.CloudUsedBytes != 60 {
		t.Fatalf("cloud_used_bytes = %d, want 60", u.CloudUsedBytes)
	}
	if ok, _ := commitQuotaCore(ctx3{user: &u}, &u, p.ID, -20); !ok {
		t.Fatal("negative commit failed")
	}
	model.DB.First(&u, u.ID)
	if got := policyUsedBytes(u.ID, p.ID); got != 40 {
		t.Fatalf("policy used after refund = %d, want 40", got)
	}
	if u.CloudUsedBytes != 40 {
		t.Fatalf("cloud_used_bytes after refund = %d, want 40", u.CloudUsedBytes)
	}
}

func TestOfficeSaveQuotaAndTempCleanup(t *testing.T) {
	t.Setenv("CP_DB", "sqlite")
	t.Setenv("CP_EDITION", "community")
	t.Setenv("CP_ADMIN_USER", "admin")
	t.Setenv("CP_ADMIN_PASSWORD", "AdminPass12345")
	model.InitDB(t.TempDir())
	InvalidateSiteSettings()
	var g model.UserGroup
	if err := model.DB.Where("is_default = ?", true).First(&g).Error; err != nil {
		t.Fatal(err)
	}
	bob := model.User{Username: "office-quota-bob", PasswordHash: "x", Role: "user", GroupID: g.ID, QuotaMB: -1}
	if err := model.DB.Create(&bob).Error; err != nil {
		t.Fatal(err)
	}
	pol := model.Policy{Name: "本地配额盘", Letter: "Q", Type: "local", RootPath: t.TempDir(), Status: "active"}
	if err := model.DB.Create(&pol).Error; err != nil {
		t.Fatal(err)
	}
	if err := model.SaveGroupAccessWithQuotas(g.ID, nil, nil, []model.GroupPolicyQuota{
		{PolicyID: pol.ID, Mode: "limited", Bytes: 5},
	}); err != nil {
		t.Fatal(err)
	}

	oldTemp := driver.CloudTempDir()
	cloudTmp := t.TempDir()
	driver.SetCloudTempDir(cloudTmp)
	defer driver.SetCloudTempDir(oldTemp)

	d, err := fscore.NewMetaLocalView(&pol, &bob)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.CreateFile("/doc.docx", strings.NewReader("old")); err != nil {
		t.Fatalf("create initial doc: %v", err)
	}

	// 模拟 ONLYOFFICE Document Server 保存产物（10 bytes > 旧文件 3 bytes，净增 7 > 配额余量 5）
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "0123456789")
	}))
	defer ds.Close()
	model.DB.Where("key = ?", "onlyoffice_url").Delete(&model.SiteSetting{})
	if err := model.DB.Create(&model.SiteSetting{Key: "onlyoffice_url", Value: ds.URL}).Error; err != nil {
		t.Fatal(err)
	}
	InvalidateSiteSettings()
	defer InvalidateSiteSettings()

	h := &OfficeHandler{Site: &SiteHandler{Cfg: &config.Config{}, Fs: fscore.NewService(cloudTmp, t.TempDir(), t.TempDir(), t.TempDir())}}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "http://example.com/api/office/callback", nil)
	cbURL := ds.URL + "/save.docx"

	if _, err := h.saveCallbackBody(c, cbURL, "/doc.docx", d, bob.ID, pol.ID, bob.ID, func(string) {}, "quota-test"); err == nil || !strings.Contains(err.Error(), "超出该存储配额") {
		t.Fatalf("over-quota save should fail with quota error, got %v", err)
	}
	if got := policyUsedBytes(bob.ID, pol.ID); got != 0 {
		t.Fatalf("quota charged on rejected save: %d", got)
	}
	rc, err := d.Open("/doc.docx")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(body) != "old" {
		t.Fatalf("rejected save changed file: %q", body)
	}
	if entries, _ := os.ReadDir(cloudTmp); len(entries) != 0 {
		t.Fatalf("temp file leaked after rejected save: %v", entries)
	}

	// 放宽配额后保存成功：只按净增 7 bytes 记账，临时文件立即清空
	if err := model.SaveGroupAccessWithQuotas(g.ID, nil, nil, []model.GroupPolicyQuota{
		{PolicyID: pol.ID, Mode: "limited", Bytes: 100},
	}); err != nil {
		t.Fatal(err)
	}
	if n, err := h.saveCallbackBody(c, cbURL, "/doc.docx", d, bob.ID, pol.ID, bob.ID, func(string) {}, "quota-test"); err != nil || n != 10 {
		t.Fatalf("save under quota failed: n=%d err=%v", n, err)
	}
	if got := policyUsedBytes(bob.ID, pol.ID); got != 7 {
		t.Fatalf("policy used after save = %d, want 7", got)
	}
	rc2, err := d.Open("/doc.docx")
	if err != nil {
		t.Fatal(err)
	}
	body2, _ := io.ReadAll(rc2)
	_ = rc2.Close()
	if string(body2) != "0123456789" {
		t.Fatalf("saved content = %q", body2)
	}
	if entries, _ := os.ReadDir(cloudTmp); len(entries) != 0 {
		t.Fatalf("temp file leaked after successful save: %v", entries)
	}
}

func TestTaskTargetForOwnerRechecksOfflinePermissions(t *testing.T) {
	t.Setenv("CP_DB", "sqlite")
	t.Setenv("CP_EDITION", "community")
	t.Setenv("CP_ADMIN_USER", "admin")
	t.Setenv("CP_ADMIN_PASSWORD", "AdminPass12345")
	model.InitDB(t.TempDir())
	fscore.RegisterDriver("local", func(p *model.Policy, u *model.User) (fscore.Driver, error) {
		return fscore.NewMetaLocalView(p, u)
	})
	var g model.UserGroup
	if err := model.DB.Where("is_default = ?", true).First(&g).Error; err != nil {
		t.Fatal(err)
	}
	g.AllowOffline = true
	g.ReadOnly = false
	if err := model.DB.Save(&g).Error; err != nil {
		t.Fatal(err)
	}
	bob := model.User{Username: "offline-bob", PasswordHash: "x", Role: "user", GroupID: g.ID, QuotaMB: -1}
	if err := model.DB.Create(&bob).Error; err != nil {
		t.Fatal(err)
	}
	pol := model.Policy{Name: "离线本地盘", Letter: "O", Type: "local", RootPath: t.TempDir(), Status: "active"}
	if err := model.DB.Create(&pol).Error; err != nil {
		t.Fatal(err)
	}
	if err := model.DB.Create(&model.GroupPolicyAccess{GroupID: g.ID, PolicyID: pol.ID}).Error; err != nil {
		t.Fatal(err)
	}
	svc := fscore.NewService(t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir())
	pool := &TaskPool{Svc: svc}
	task := &model.Task{UserID: bob.ID, Type: "offline"}
	if _, _, _, _, err := pool.taskTargetForOwner(task, pol.ID, false); err != nil {
		t.Fatalf("valid offline target should pass: %v", err)
	}
	// 只读策略
	pol.ReadOnly = true
	model.DB.Save(&pol)
	if _, _, _, _, err := pool.taskTargetForOwner(task, pol.ID, false); err == nil || !strings.Contains(err.Error(), "只读") {
		t.Fatalf("readonly policy should be rejected, got %v", err)
	}
	pol.ReadOnly = false
	model.DB.Save(&pol)
	// 只读用户组
	g.ReadOnly = true
	model.DB.Save(&g)
	if _, _, _, _, err := pool.taskTargetForOwner(task, pol.ID, false); err == nil || !strings.Contains(err.Error(), "只读") {
		t.Fatalf("readonly group should be rejected, got %v", err)
	}
	g.ReadOnly = false
	g.AllowOffline = false
	model.DB.Save(&g)
	if _, _, _, _, err := pool.taskTargetForOwner(task, pol.ID, false); err == nil || !strings.Contains(err.Error(), "未启用离线下载") {
		t.Fatalf("group without offline should be rejected, got %v", err)
	}
}
