package handler

import (
	"encoding/json"
	"fmt"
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

func TestAdminDeleteUserPurgesAllFilesAndRelatedData(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	t.Setenv("CP_DB", "sqlite")
	t.Setenv("CP_EDITION", "community")
	t.Setenv("CP_ADMIN_USER", "admin")
	t.Setenv("CP_ADMIN_PASSWORD", "AdminPass12345")
	model.InitDB(dir)
	model.LoadAppCache()
	cfg := &config.Config{Port: "0", DataDir: dir, Secret: []byte("user-delete-test-secret")}
	fscore.RegisterDriver("local", func(p *model.Policy, _ *model.User) (fscore.Driver, error) {
		return fscore.NewLocal(p.RootPath)
	})
	site := &SiteHandler{Cfg: cfg, Fs: fscore.NewService(filepath.Join(dir, "tmp"), filepath.Join(dir, "recycle"), filepath.Join(dir, "thumbs"), filepath.Join(dir, "zip"))}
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
		_ = json.NewDecoder(res.Body).Decode(&m)
		return res.StatusCode, m
	}
	_, lm := do("POST", "/api/auth/login", `{"username":"admin","password":"AdminPass12345"}`, "")
	adminTok, _ := lm["data"].(map[string]any)["token"].(string)
	if adminTok == "" {
		t.Fatalf("admin login failed: %v", lm)
	}
	_, um := do("POST", "/api/admin/users", `{"username":"bob","password":"BobPass12345","groupId":1}`, adminTok)
	if um["code"] != float64(0) {
		t.Fatalf("create bob failed: %v", um)
	}
	uid := uint(um["data"].(map[string]any)["id"].(float64))
	var bob, admin model.User
	model.DB.First(&bob, uid)
	model.DB.Where("username = ?", "admin").First(&admin)
	var local model.Policy
	model.DB.Where("type = ?", "local").First(&local)
	bobDir := filepath.Join(local.RootPath, fscore.UserDirOf(&bob))
	adminDir := filepath.Join(local.RootPath, fscore.UserDirOf(&admin))
	if err := os.MkdirAll(adminDir, 0o755); err != nil {
		t.Fatal(err)
	}
	adminKeep := filepath.Join(adminDir, "keep-admin.txt")
	if err := os.WriteFile(adminKeep, []byte("admin-keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 用真实本地驱动写文件，顺带登记秒传哈希副本台账
	ld, err := fscore.NewLocal(bobDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := ld.Mkdir("/docs"); err != nil {
		t.Fatal(err)
	}
	if err := ld.CreateFile("/docs/secret.txt", strings.NewReader("bob-secret-content")); err != nil {
		t.Fatal(err)
	}
	if err := ld.CreateFile("/root.bin", strings.NewReader("bob-root-bin")); err != nil {
		t.Fatal(err)
	}
	var hashCopiesBefore int64
	model.DB.Model(&model.FileHashCopy{}).Where("phys_path LIKE ?", filepath.Join(bobDir, "%")).Count(&hashCopiesBefore)
	if hashCopiesBefore == 0 {
		t.Fatal("expected hash ledger entries for bob files")
	}

	// 回收站：bob 自己删的 + 管理员代删暂存在 admin 回收目录中的 bob 文件
	writeTrash := func(deleter uint, name, content string) string {
		d := filepath.Join(site.Fs.RecycleDir, fmt.Sprint(deleter))
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		rel := "20260101000000_" + name
		if err := os.WriteFile(filepath.Join(d, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return rel
	}
	trash1 := writeTrash(uid, "own.txt", "t1")
	trash2 := writeTrash(admin.ID, "borrowed.txt", "t2")
	model.DB.Create(&model.RecycleItem{UserID: uid, OwnerID: uid, PolicyID: local.ID, OrigPath: "/", TrashPath: trash1, Name: "own.txt", Size: 2})
	model.DB.Create(&model.RecycleItem{UserID: admin.ID, OwnerID: uid, PolicyID: local.ID, OrigPath: "/", TrashPath: trash2, Name: "borrowed.txt", Size: 2})

	// 上传临时分片
	sessID := "sess-bob-delete"
	if err := os.MkdirAll(filepath.Join(site.Fs.TmpDir, sessID), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(site.Fs.TmpDir, sessID, "000000.part"), []byte("part"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 加密分享密文目录
	shareToken := "shotokendelete"
	if err := os.MkdirAll(filepath.Join(dir, "sharedata", shareToken), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sharedata", shareToken, "cipher.bin"), []byte("cipher"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := model.DB.Create(&model.Share{UserID: uid, PolicyID: local.ID, Path: "/docs", Name: "docs", Token: shareToken, Encrypted: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := model.DB.Create(&model.UploadSession{ID: sessID, UserID: uid, OwnerID: uid, PolicyID: local.ID, Name: "up.bin", Status: "uploading"}).Error; err != nil {
		t.Fatal(err)
	}

	// 其余用户关联数据
	rows := []interface{}{
		&model.UserStar{UserID: uid, PolicyID: local.ID, Path: "/docs", Name: "docs"},
		&model.FileTag{UserID: uid, Name: "tag1"},
		&model.RecentOpen{UserID: uid, PolicyID: local.ID, Path: "/docs/secret.txt"},
		&model.ApiToken{UserID: uid, Name: "api", KeyHash: "kh", Prefix: "cp_test"},
		&model.RefreshToken{UserID: uid, JTI: "jti-test", ExpiresAt: admin.CreatedAt},
		&model.FileText{UserID: uid, PolicyID: local.ID, Path: "/docs/secret.txt", Name: "secret.txt", Ext: "txt", Size: 3},
		&model.UserShare{OwnerID: uid, TargetType: "all", PolicyID: local.ID, Path: "/docs", Name: "docs", Perm: "ro"},
		&model.UserShare{OwnerID: admin.ID, TargetType: "user", TargetID: uid, PolicyID: local.ID, Path: "/", Name: "/", Perm: "ro"},
		&model.FileVersion{UserID: uid, PolicyID: local.ID, Path: "/docs/secret.txt", Version: 1, Size: 3, PhysicalPath: filepath.Join(bobDir, ".versions", "v1_secret.txt")},
		&model.Task{UserID: uid, Type: "compress", Status: "finished"},
		&model.Notification{UserID: uid, Type: "system", Title: "t"},
		&model.UserSetting{UserID: uid, Key: "local_dir", Value: "bob"},
		&model.PushSub{UserID: uid, Endpoint: "https://example.invalid/push", P256dh: "p", Auth: "a"},
		&model.PhotoExif{UserID: uid, PolicyID: local.ID, Path: "/docs/secret.jpg", Size: 1, ModTime: 1},
		&model.AppSession{TokenHash: "hash-sess", UserID: uid, AppID: "notes", Version: "1.0.0", ExpiresAt: admin.CreatedAt},
		&model.UserAppException{UserID: uid, AppID: "notes", Kind: "plugin", Allow: false},
	}
	for _, row := range rows {
		if err := model.DB.Create(row).Error; err != nil {
			t.Fatalf("seed %T: %v", row, err)
		}
	}
	var tag model.FileTag
	model.DB.Where("user_id = ?", uid).First(&tag)
	model.DB.Create(&model.FileTagging{UserID: uid, TagID: tag.ID, PolicyID: local.ID, Path: "/docs/secret.txt"})
	hook := model.Webhook{UserID: uid, Name: "hook", URL: "https://example.invalid/h", Enabled: true}
	model.DB.Create(&hook)
	model.DB.Create(&model.WebhookDelivery{HookID: hook.ID, Payload: "{}", NextTry: admin.CreatedAt, Status: "pending"})

	// 执行删除
	code, resp := do("DELETE", fmt.Sprintf("/api/admin/users/%d", uid), "", adminTok)
	if code != 200 || resp["code"] != float64(0) {
		t.Fatalf("delete user failed: http=%d resp=%v", code, resp)
	}

	// 物理文件全部清除，管理员文件保留
	for _, gone := range []string{
		bobDir,
		filepath.Join(site.Fs.RecycleDir, fmt.Sprint(uid)),
		filepath.Join(site.Fs.RecycleDir, fmt.Sprint(admin.ID), trash2),
		filepath.Join(site.Fs.TmpDir, sessID),
		filepath.Join(dir, "sharedata", shareToken),
	} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Errorf("expected removed: %s, err=%v", gone, err)
		}
	}
	if data, err := os.ReadFile(adminKeep); err != nil || string(data) != "admin-keep" {
		t.Fatalf("admin file was damaged: %q err=%v", data, err)
	}
	var leftHash int64
	model.DB.Model(&model.FileHashCopy{}).Where("phys_path LIKE ?", filepath.Join(bobDir, "%")).Count(&leftHash)
	if leftHash != 0 {
		t.Fatalf("hash ledger entries left: %d", leftHash)
	}

	// 用户与全部关联数据行清除
	var n int64
	model.DB.Model(&model.User{}).Where("id = ?", uid).Count(&n)
	if n != 0 {
		t.Fatalf("user row still exists")
	}
	checks := []struct {
		name  string
		model interface{}
		where string
		args  []interface{}
	}{
		{"recycle", &model.RecycleItem{}, "user_id = ? OR owner_id = ?", []interface{}{uid, uid}},
		{"upload_session", &model.UploadSession{}, "user_id = ? OR owner_id = ?", []interface{}{uid, uid}},
		{"share", &model.Share{}, "user_id = ?", []interface{}{uid}},
		{"usershare", &model.UserShare{}, "owner_id = ? OR (target_type = ? AND target_id = ?)", []interface{}{uid, "user", uid}},
		{"star", &model.UserStar{}, "user_id = ?", []interface{}{uid}},
		{"tag", &model.FileTag{}, "user_id = ?", []interface{}{uid}},
		{"tagging", &model.FileTagging{}, "user_id = ?", []interface{}{uid}},
		{"recent", &model.RecentOpen{}, "user_id = ?", []interface{}{uid}},
		{"apitoken", &model.ApiToken{}, "user_id = ?", []interface{}{uid}},
		{"refreshtoken", &model.RefreshToken{}, "user_id = ?", []interface{}{uid}},
		{"filetext", &model.FileText{}, "user_id = ?", []interface{}{uid}},
		{"fileversion", &model.FileVersion{}, "user_id = ?", []interface{}{uid}},
		{"task", &model.Task{}, "user_id = ?", []interface{}{uid}},
		{"notification", &model.Notification{}, "user_id = ?", []interface{}{uid}},
		{"setting", &model.UserSetting{}, "user_id = ?", []interface{}{uid}},
		{"push", &model.PushSub{}, "user_id = ?", []interface{}{uid}},
		{"exif", &model.PhotoExif{}, "user_id = ?", []interface{}{uid}},
		{"appsession", &model.AppSession{}, "user_id = ?", []interface{}{uid}},
		{"appexception", &model.UserAppException{}, "user_id = ?", []interface{}{uid}},
		{"webhook", &model.Webhook{}, "user_id = ?", []interface{}{uid}},
		{"webhookdelivery", &model.WebhookDelivery{}, "hook_id = ?", []interface{}{hook.ID}},
	}
	for _, ch := range checks {
		var c int64
		model.DB.Model(ch.model).Where(ch.where, ch.args...).Count(&c)
		if c != 0 {
			t.Errorf("%s rows left: %d", ch.name, c)
		}
	}

	// 被删账号不能再登录
	_, lm2 := do("POST", "/api/auth/login", `{"username":"bob","password":"BobPass12345"}`, "")
	if lm2["code"] == float64(0) {
		t.Fatalf("deleted user can still login: %v", lm2)
	}
}
