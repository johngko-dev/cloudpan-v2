package handler

import (
	"encoding/json"
	"fmt"
	"io"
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
	fscore.RegisterDriver("local", func(p *model.Policy, u *model.User) (fscore.Driver, error) {
		return fscore.NewMetaLocalView(p, u)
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
	adminDrv, err := fscore.NewMetaLocalView(&local, &admin)
	if err != nil {
		t.Fatal(err)
	}
	bobDrv, err := fscore.NewMetaLocalView(&local, &bob)
	if err != nil {
		t.Fatal(err)
	}
	// 管理员保留文件（与 bob 共享同一份不可变 Blob 内容时也不能被删用户误伤）
	if err := adminDrv.CreateFile("/keep-admin.txt", strings.NewReader("admin-keep")); err != nil {
		t.Fatal(err)
	}
	if err := adminDrv.CreateFile("/shared.bin", strings.NewReader("bob-secret-content")); err != nil {
		t.Fatal(err)
	}
	if err := bobDrv.CreateFile("/docs/secret.txt", strings.NewReader("bob-secret-content")); err != nil {
		t.Fatal(err)
	}
	if err := bobDrv.CreateFile("/root.bin", strings.NewReader("bob-root-bin")); err != nil {
		t.Fatal(err)
	}
	secretNode, err := bobDrv.NodeAt("/docs/secret.txt")
	if err != nil {
		t.Fatal(err)
	}
	trashItem, err := bobDrv.TrashEntry("/root.bin", uid)
	if err != nil || trashItem == nil {
		t.Fatalf("trash bob file: %v", err)
	}
	// 管理员代删暂存到 admin 回收列表的 bob 条目（新内核用 NodeID/RemotePath 定位，历史空节点记录仅验证行清理）
	model.DB.Create(&model.RecycleItem{UserID: admin.ID, OwnerID: uid, PolicyID: local.ID, OrigPath: "/", Name: "borrowed.txt", Size: 2, DeletedAt: trashItem.DeletedAt})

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
		&model.FileVersion{UserID: uid, PolicyID: local.ID, NodeID: secretNode.ID, Path: "/docs/secret.txt", Version: 1, Size: 3, BlobHash: secretNode.BlobHash},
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

	// 该用户的所有非共享物理数据清除，管理员文件与共享对象保留
	for _, gone := range []string{
		filepath.Join(site.Fs.RecycleDir, fmt.Sprint(uid)),
		filepath.Join(site.Fs.TmpDir, sessID),
		filepath.Join(dir, "sharedata", shareToken),
	} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Errorf("expected removed: %s, err=%v", gone, err)
		}
	}
	for _, keep := range []string{"/keep-admin.txt", "/shared.bin"} {
		rc, oerr := adminDrv.Open(keep)
		if oerr != nil {
			t.Fatalf("admin file %s was damaged: %v", keep, oerr)
		}
		_, _ = io.ReadAll(rc)
		_ = rc.Close()
	}
	var bobNodes, bobRefs, bobVersions int64
	model.DB.Model(&model.FsNode{}).Where("policy_id = ? AND owner_id = ?", local.ID, uid).Count(&bobNodes)
	model.DB.Model(&model.BlobRef{}).Where("policy_id = ? AND owner_id = ?", local.ID, uid).Count(&bobRefs)
	model.DB.Model(&model.FileVersion{}).Where("user_id = ?", uid).Count(&bobVersions)
	if bobNodes != 0 || bobRefs != 0 || bobVersions != 0 {
		t.Fatalf("bob local metadata left: nodes=%d refs=%d versions=%d", bobNodes, bobRefs, bobVersions)
	}
	var adminNodes int64
	model.DB.Model(&model.FsNode{}).Where("policy_id = ? AND owner_id = ?", local.ID, admin.ID).Count(&adminNodes)
	if adminNodes == 0 {
		t.Fatal("admin local metadata was removed")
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
