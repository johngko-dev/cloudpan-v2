package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"cloudpan/internal/config"
	"cloudpan/internal/fscore"
	"cloudpan/internal/model"
	"github.com/gin-gonic/gin"
)

func TestTaskCenterAndNotificationIsolation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	t.Setenv("CP_DB", "sqlite")
	t.Setenv("CP_EDITION", "community")
	t.Setenv("CP_ADMIN_USER", "admin")
	t.Setenv("CP_ADMIN_PASSWORD", "AdminPass12345")
	model.InitDB(dir)
	model.LoadAppCache()
	cfg := &config.Config{Port: "0", DataDir: dir, Secret: []byte("tasks-notify-test-secret")}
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
	dataOf := func(m map[string]any) map[string]any { d, _ := m["data"].(map[string]any); return d }
	codeOf := func(m map[string]any) int {
		v, _ := m["code"].(float64)
		return int(v)
	}
	mustOK := func(what string, m map[string]any) map[string]any {
		if codeOf(m) != 0 {
			t.Fatalf("%s failed: %v", what, m)
		}
		return dataOf(m)
	}
	mustRaw := func(what string, m map[string]any) any {
		if codeOf(m) != 0 {
			t.Fatalf("%s failed: %v", what, m)
		}
		return m["data"]
	}
	makeGroup := func(name string, core []string, adminTok string) uint {
		_, gm := do("POST", "/api/admin/groups", `{"name":"`+name+`","quotaMB":1024,"allowShare":true}`, adminTok)
		gid := int(mustOK("create group "+name, gm)["id"].(float64))
		body, _ := json.Marshal(map[string]any{"core": core, "plugins": []string{}, "policyIds": []uint{}})
		_, sm := do("PUT", "/api/admin/groups/"+strconv.Itoa(gid)+"/access", string(body), adminTok)
		mustOK("save group access "+name, sm)
		return uint(gid)
	}
	makeUser := func(username, pass string, gid uint, adminTok string) (uint, string) {
		body, _ := json.Marshal(map[string]any{"username": username, "password": pass, "groupId": gid})
		_, um := do("POST", "/api/admin/users", string(body), adminTok)
		uid := int(mustOK("create user "+username, um)["id"].(float64))
		return uint(uid), login(username, pass)
	}

	adminTok := login("admin", "AdminPass12345")
	var adminUser model.User
	if err := model.DB.Where("username = ?", "admin").First(&adminUser).Error; err != nil {
		t.Fatalf("admin user not found: %v", err)
	}
	gTasks := makeGroup("任务中心组", []string{"tasks", "offline_http", "bt", "notify"}, adminTok)
	gNone := makeGroup("无任务组", []string{}, adminTok)
	aliceID, aliceTok := makeUser("alice", "AlicePass12345", gTasks, adminTok)
	bobID, bobTok := makeUser("bob", "BobPass12345", gTasks, adminTok)
	_, carolTok := makeUser("carol", "CarolPass12345", gNone, adminTok)

	// 同组 alice/bob、管理员、其他类型/内部类型任务混在同一张表
	taBobCompress := model.Task{UserID: bobID, Type: "compress", Status: "queued", Props: `{"name":"bob.zip"}`}
	tbBobOffline := model.Task{UserID: bobID, Type: "offline", Status: "queued", Props: `{"url":"https://example.com/bob"}`}
	tAliceCompress := model.Task{UserID: aliceID, Type: "compress", Status: "queued", Props: `{"name":"alice.zip"}`}
	tAliceOffline := model.Task{UserID: aliceID, Type: "offline", Status: "queued", Props: `{"url":"https://example.com/alice"}`}
	tAliceInternal := model.Task{UserID: aliceID, Type: "internal_secret", Status: "queued"}
	tAdminUpload := model.Task{UserID: adminUser.ID, Type: "upload", Status: "finished", Progress: 100, Props: `{"name":"admin.bin"}`}
	for _, x := range []*model.Task{&taBobCompress, &tbBobOffline, &tAliceCompress, &tAliceOffline, &tAliceInternal, &tAdminUpload} {
		if err := model.DB.Create(x).Error; err != nil {
			t.Fatalf("seed task: %v", err)
		}
	}
	idSet := func(data any) map[uint]string {
		out := map[uint]string{}
		rows, _ := data.([]any)
		for _, x := range rows {
			row := x.(map[string]any)
			id := uint(row["id"].(float64))
			typ, _ := row["type"].(string)
			out[id] = typ
		}
		return out
	}

	// 普通用户只能看到本人白名单任务，同组用户互不可见
	_, tm := do("GET", "/api/tasks", "", aliceTok)
	aliceTasks := idSet(mustRaw("alice tasks", tm))
	if len(aliceTasks) != 2 || aliceTasks[tAliceCompress.ID] != "compress" || aliceTasks[tAliceOffline.ID] != "offline" {
		t.Fatalf("alice 任务视图应只含本人用户任务: %v", aliceTasks)
	}
	if _, leaked := aliceTasks[taBobCompress.ID]; leaked {
		t.Fatal("alice 不应看到同组 bob 的任务")
	}
	if _, leaked := aliceTasks[tAliceInternal.ID]; leaked {
		t.Fatal("内部类型任务不应出现在任务中心")
	}
	_, tm = do("GET", "/api/tasks", "", bobTok)
	bobTasks := idSet(mustRaw("bob tasks", tm))
	if len(bobTasks) != 2 || bobTasks[taBobCompress.ID] != "compress" || bobTasks[tbBobOffline.ID] != "offline" {
		t.Fatalf("bob 任务视图应只含本人任务: %v", bobTasks)
	}

	// 离线列表也只看本人
	_, om := do("GET", "/api/offline", "", aliceTok)
	aliceOff := idSet(mustRaw("alice offline", om))
	if len(aliceOff) != 1 || aliceOff[tAliceOffline.ID] != "offline" {
		t.Fatalf("alice 离线列表应只含本人离线任务: %v", aliceOff)
	}

	// 无任务权限普通用户：门禁拒绝
	_, nm := do("GET", "/api/tasks", "", carolTok)
	if codeOf(nm) != 403 {
		t.Fatalf("无任务权限用户访问 /api/tasks 应 403: %v", nm)
	}
	_, nm = do("GET", "/api/offline", "", carolTok)
	if codeOf(nm) != 403 {
		t.Fatalf("无离线权限用户访问 /api/offline 应 403: %v", nm)
	}

	// 取消：不能取消他人任务，也不能借 /offline 取消文件任务；任务中心专用取消端点按类型放行
	_, cm := do("DELETE", "/api/tasks/"+strconv.Itoa(int(taBobCompress.ID)), "", aliceTok)
	if codeOf(cm) != 404 {
		t.Fatalf("alice 取消 bob 任务应 404: %v", cm)
	}
	var chkBob model.Task
	model.DB.First(&chkBob, taBobCompress.ID)
	if chkBob.Status != "queued" {
		t.Fatalf("他人任务状态不应被修改: %s", chkBob.Status)
	}
	_, cm = do("DELETE", "/api/offline/"+strconv.Itoa(int(tAliceCompress.ID)), "", aliceTok)
	if codeOf(cm) != 404 {
		t.Fatalf("/offline/:id 不应允许取消压缩任务: %v", cm)
	}
	_, cm = do("DELETE", "/api/tasks/"+strconv.Itoa(int(tAliceCompress.ID)), "", aliceTok)
	mustOK("alice cancel own compress", cm)
	_, cm = do("DELETE", "/api/tasks/"+strconv.Itoa(int(tbBobOffline.ID)), "", bobTok)
	mustOK("bob cancel own offline", cm)
	var chkAlice model.Task
	model.DB.First(&chkAlice, tAliceCompress.ID)
	if chkAlice.Status != "canceled" {
		t.Fatalf("本人压缩任务应已取消: %s", chkAlice.Status)
	}

	// 全局开关关闭：普通用户 403，管理员全通；重新开启后恢复
	if err := model.SetAppEnabled("tasks", false); err != nil {
		t.Fatalf("disable tasks: %v", err)
	}
	_, gm := do("GET", "/api/tasks", "", aliceTok)
	if codeOf(gm) != 403 {
		t.Fatalf("任务中心全局关闭后普通用户应 403: %v", gm)
	}
	_, gm = do("GET", "/api/tasks", "", adminTok)
	mustRaw("admin tasks despite global off", gm)
	_, gm = do("GET", "/api/admin/tasks", "", adminTok)
	allData := mustRaw("admin all tasks", gm)
	if rows, _ := allData.([]any); len(rows) < 5 {
		t.Fatalf("管理员全站任务应包含所有用户任务: %v", allData)
	}
	if err := model.SetAppEnabled("tasks", true); err != nil {
		t.Fatalf("enable tasks: %v", err)
	}

	// 管理员全站任务带归属用户名，普通用户不可访问管理端
	_, gm = do("GET", "/api/admin/tasks", "", adminTok)
	rows, _ := mustRaw("admin all tasks", gm).([]any)
	userByTask := map[uint]string{}
	for _, x := range rows {
		row := x.(map[string]any)
		userByTask[uint(row["id"].(float64))] = row["username"].(string)
	}
	if userByTask[taBobCompress.ID] != "bob" || userByTask[tAliceCompress.ID] != "alice" || userByTask[tAdminUpload.ID] != "admin" {
		t.Fatalf("全站任务用户名映射错误: %v", userByTask)
	}
	_, gm = do("GET", "/api/admin/tasks", "", aliceTok)
	if codeOf(gm) != 403 {
		t.Fatalf("普通用户访问 /api/admin/tasks 应 403: %v", gm)
	}

	// 操作记录：普通用户排除 admin 分类；管理员全站日志仍包含
	model.DB.Create(&model.AuditLog{UserID: aliceID, Username: "alice", Category: "file", Action: "file.copy", Detail: "复制文件", Status: "success"})
	model.DB.Create(&model.AuditLog{UserID: aliceID, Username: "alice", Category: "admin", Action: "admin.settings", Detail: "修改站点设置", Status: "success"})
	_, lm := do("GET", "/api/audit/mine?size=50", "", aliceTok)
	logData := mustOK("alice audit mine", lm)
	logRows, _ := logData["items"].([]any)
	seenAdmin := false
	for _, x := range logRows {
		if c, _ := x.(map[string]any)["category"].(string); c == "admin" {
			seenAdmin = true
		}
	}
	if seenAdmin {
		t.Fatal("普通用户操作记录不应包含 admin 分类")
	}

	// ---- 通知受众与隔离 ----
	// 开放注册并通过真实注册接口触发“新用户注册”管理员专属通知
	model.DB.Save(&model.SiteSetting{Key: "register_open", Value: "true"})
	InvalidateSiteSettings()
	_, rm := do("POST", "/api/auth/register", `{"username":"dave","password":"DavePass12345"}`, "")
	daveData := mustOK("register dave", rm)
	daveTok := daveData["token"].(string)

	Notify(aliceID, "task", "Alice任务通知", "仅alice本人可见", tAliceOffline.ID)
	Notify(bobID, "task", "Bob任务通知", "仅bob本人可见", tbBobOffline.ID)
	NotifyAdmins("system", "管理员公告", "仅管理员可见", 0)

	_, am := do("GET", "/api/notify?limit=50", "", aliceTok)
	aliceList, _ := mustRaw("alice notify list", am).([]any)
	if len(aliceList) != 1 {
		t.Fatalf("alice 通知数应为 1: %v", aliceList)
	}
	aliceNotice := aliceList[0].(map[string]any)
	if aliceNotice["title"] != "Alice任务通知" || aliceNotice["audience"] != "user" {
		t.Fatalf("alice 通知内容/受众错误: %v", aliceNotice)
	}
	aliceNoticeID := uint(aliceNotice["id"].(float64))

	_, bm := do("GET", "/api/notify?limit=50", "", bobTok)
	bobList, _ := mustRaw("bob notify list", bm).([]any)
	if len(bobList) != 1 || bobList[0].(map[string]any)["title"] != "Bob任务通知" {
		t.Fatalf("bob 不应看到 alice/管理员通知: %v", bobList)
	}
	bobNoticeID := uint(bobList[0].(map[string]any)["id"].(float64))

	_, dm := do("GET", "/api/notify?limit=50", "", daveTok)
	daveList, _ := mustRaw("dave notify list", dm).([]any)
	if len(daveList) != 0 {
		t.Fatalf("普通注册用户不应看到任何管理员专属通知: %v", daveList)
	}

	_, adm := do("GET", "/api/notify?limit=50", "", adminTok)
	adminListRaw, _ := mustRaw("admin personal notify list", adm).([]any)
	adminTitles := map[string]string{}
	var adminAudienceID uint
	for _, x := range adminListRaw {
		row := x.(map[string]any)
		title, _ := row["title"].(string)
		aud, _ := row["audience"].(string)
		adminTitles[title] = aud
		if title == "管理员公告" {
			adminAudienceID = uint(row["id"].(float64))
		}
	}
	if adminTitles["新用户注册"] != "admin" || adminTitles["管理员公告"] != "admin" {
		t.Fatalf("管理员个人通知应包含管理员专属通知: %v", adminTitles)
	}
	if _, leaked := adminTitles["Alice任务通知"]; leaked {
		t.Fatal("管理员个人铃铛不应混入他人通知（全站审计走管理台）")
	}

	// 单条已读：他人通知/管理员专属通知对普通用户一律 404，不泄露存在性
	for _, target := range []uint{bobNoticeID, adminAudienceID} {
		_, rdm := do("POST", "/api/notify/read", `{"id":`+strconv.Itoa(int(target))+`}`, aliceTok)
		if codeOf(rdm) != 404 {
			t.Fatalf("alice 标记不可见通知 %d 应 404: %v", target, rdm)
		}
	}
	var bn model.Notification
	model.DB.First(&bn, bobNoticeID)
	if bn.Read {
		t.Fatal("alice 不应把 bob 的通知标为已读")
	}
	var an model.Notification
	model.DB.First(&an, adminAudienceID)
	if an.Read {
		t.Fatal("普通用户不应修改管理员通知的已读状态")
	}
	// 本人通知可幂等标记已读
	for i := 0; i < 2; i++ {
		_, rdm := do("POST", "/api/notify/read", `{"id":`+strconv.Itoa(int(aliceNoticeID))+`}`, aliceTok)
		mustOK("alice mark own read", rdm)
	}
	_, um := do("GET", "/api/notify/unread", "", aliceTok)
	if cnt, _ := mustOK("alice unread", um)["count"].(float64); cnt != 0 {
		t.Fatalf("alice 已读后未读应为 0: %v", cnt)
	}
	// alice 一键清除只影响自己
	_, clm := do("POST", "/api/notify/clear", `{}`, aliceTok)
	if cleared, _ := mustOK("alice clear", clm)["cleared"].(float64); cleared != 1 {
		t.Fatalf("alice 清除条数应为 1: %v", cleared)
	}
	var bn2 model.Notification
	model.DB.First(&bn2, bobNoticeID)
	if bn2.Cleared {
		t.Fatal("alice 清除不应影响 bob 通知")
	}
	var an2 model.Notification
	model.DB.First(&an2, adminAudienceID)
	if an2.Cleared {
		t.Fatal("普通用户清除不应影响管理员通知")
	}

	// 管理台全站通知审计：包含所有用户通知与管理员专属通知，并支持 audience 过滤
	_, anm := do("GET", "/api/admin/notifications?page=1&size=50", "", adminTok)
	allNotif, _ := mustOK("admin notifications all", anm)["items"].([]any)
	titles := map[string]string{}
	for _, x := range allNotif {
		row := x.(map[string]any)
		title, _ := row["title"].(string)
		aud, _ := row["audience"].(string)
		titles[title] = aud
		if row["userId"] == nil || row["username"] == "" {
			t.Fatalf("管理台通知记录应带 userId/username: %v", row)
		}
	}
	if titles["Alice任务通知"] != "user" || titles["Bob任务通知"] != "user" || titles["管理员公告"] != "admin" || titles["新用户注册"] != "admin" {
		t.Fatalf("管理台全站通知记录不完整: %v", titles)
	}
	_, admFiltered := do("GET", "/api/admin/notifications?page=1&size=50&audience=admin", "", adminTok)
	adminItems, _ := mustOK("admin notifications admin filter", admFiltered)["items"].([]any)
	if len(adminItems) < 2 {
		t.Fatalf("audience=admin 应至少包含注册通知与管理员公告: %v", adminItems)
	}
	for _, x := range adminItems {
		if x.(map[string]any)["audience"] != "admin" {
			t.Fatalf("audience=admin 混入非管理员通知: %v", x)
		}
	}
	_, usrFiltered := do("GET", "/api/admin/notifications?page=1&size=50&audience=user", "", adminTok)
	userItems, _ := mustOK("admin notifications user filter", usrFiltered)["items"].([]any)
	if len(userItems) != 2 {
		t.Fatalf("audience=user 应只含两条普通用户通知: %v", userItems)
	}
	for _, x := range userItems {
		if x.(map[string]any)["audience"] != "user" {
			t.Fatalf("audience=user 混入管理员通知: %v", x)
		}
	}
	// 管理台通知接口仍为管理员专属
	_, anm = do("GET", "/api/admin/notifications?page=1&size=50", "", aliceTok)
	if codeOf(anm) != 403 {
		t.Fatalf("普通用户访问管理台通知记录应 403: %v", anm)
	}
}