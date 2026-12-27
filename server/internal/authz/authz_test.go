package authz

import (
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"cloudpan/internal/appstore"
	"cloudpan/internal/model"
)

func setupDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.User{}, &model.UserGroup{}, &model.Policy{}, &model.SystemApp{},
		&model.AppInstallation{}, &model.GroupPolicyAccess{}, &model.GroupAppAccess{}, &model.UserAppException{}); err != nil {
		t.Fatal(err)
	}
	old := model.DB
	oldFn := PluginStatusFn
	model.DB = db
	PluginStatusFn = func(id string) (string, string) { return appstore.PluginReady, "" }
	t.Cleanup(func() { model.DB = old; PluginStatusFn = oldFn })
	return db
}

func TestDefaultDenyAndExplicitGrants(t *testing.T) {
	db := setupDB(t)
	g := model.UserGroup{Name: "默认组", IsDefault: true}
	db.Create(&g)
	u := model.User{Username: "u1", Role: "user", GroupID: g.ID, PasswordHash: "x"}
	db.Create(&u)
	local := model.Policy{Name: "C", Letter: "C", Type: "local", Status: "active"}
	cloud := model.Policy{Name: "百度", Letter: "B", Type: "baidu", Status: "active"}
	db.Create(&local)
	db.Create(&cloud)
	db.Create(&model.AppInstallation{AppID: "cadviewer", Version: "2.0.5", Enabled: true})
	db.Create(&model.SystemApp{Key: "global_search", Enabled: true})
	db.Create(&model.SystemApp{Key: "bt", Enabled: true})

	// 默认全部拒绝：无隐式“空=全部”，新插件仅管理员可用
	if CanUseApp(&u, "cadviewer") {
		t.Fatal("未授权插件应拒绝")
	}
	if CanUsePolicy(&u, &local) || CanUsePolicy(&u, &cloud) {
		t.Fatal("未授权存储盘应拒绝")
	}
	if CanUseCore(&u, "global_search") {
		t.Fatal("未授权核心功能应拒绝")
	}
	root := model.User{Username: "root", Role: "admin"}
	db.Create(&root)
	if !CanUseApp(&root, "cadviewer") || !CanUseCore(&root, "global_search") || !CanUsePolicy(&root, &cloud) {
		t.Fatal("管理员应全通")
	}
	// 管理员也不能使用未安装/未就绪插件
	db.Create(&model.AppInstallation{AppID: "disabledapp", Version: "1", Enabled: true})
	db.Model(&model.AppInstallation{}).Where("app_id = ?", "disabledapp").Update("enabled", false)
	if CanUseApp(&root, "disabledapp") {
		t.Fatal("停用插件管理员也不可用")
	}

	// 显式组授权
	db.Create(&model.GroupAppAccess{GroupID: g.ID, AppID: "cadviewer", Kind: "plugin", Allow: true})
	db.Create(&model.GroupAppAccess{GroupID: g.ID, AppID: model.CoreAppID("global_search"), Kind: "core", Allow: true})
	db.Create(&model.GroupPolicyAccess{GroupID: g.ID, PolicyID: local.ID})
	if !CanUseApp(&u, "cadviewer") || !CanLegacyFeature(&u, "cad_viewer") || !CanUseCore(&u, "global_search") {
		t.Fatal("显式授权后应放行（含旧 feature 映射）")
	}
	if CanUsePolicy(&u, &cloud) {
		t.Fatal("云盘未显式授权不应放行")
	}
	if !CanUsePolicy(&u, &local) {
		t.Fatal("本地盘已授权应放行")
	}
	// 全局关闭优先
	if err := model.SetAppEnabled("global_search", false); err != nil {
		t.Fatal(err)
	}
	if CanUseCore(&u, "global_search") {
		t.Fatal("全局停用后组授权也不可用")
	}
	if err := model.SetAppEnabled("global_search", true); err != nil {
		t.Fatal(err)
	}

	// 个人禁用只收紧、管理员单独允许可覆盖组未授权
	db.Create(&model.UserAppException{UserID: u.ID, AppID: "cadviewer", Kind: "plugin", Allow: false})
	if CanUseApp(&u, "cadviewer") {
		t.Fatal("个人禁用应生效")
	}
	db.Create(&model.UserAppException{UserID: u.ID, AppID: model.CoreAppID("bt"), Kind: "core", Allow: true})
	if !CanUseCore(&u, "bt") {
		t.Fatal("管理员单独允许应覆盖组默认拒绝")
	}

	// 插件就绪态/安装态实时生效
	db.Create(&model.UserAppException{UserID: u.ID, AppID: "cadviewer", Kind: "plugin", Allow: true})
	PluginStatusFn = func(id string) (string, string) { return appstore.PluginDisabled, "" }
	if CanUseApp(&u, "cadviewer") {
		t.Fatal("插件停用后旧授权应即时失效")
	}
	PluginStatusFn = func(id string) (string, string) { return appstore.PluginReady, "" }

	// 游客共享账号永远不能访问云盘
	guest := model.User{Username: model.GuestUsername, Role: "user", GroupID: g.ID}
	db.Create(&guest)
	db.Create(&model.GroupPolicyAccess{GroupID: g.ID, PolicyID: cloud.ID})
	if CanUsePolicy(&guest, &cloud) {
		t.Fatal("游客不能访问云盘策略")
	}
	if !CanUsePolicy(&guest, &local) {
		t.Fatal("游客可使用已获授权的本地盘")
	}

	// 权限矩阵/有效权限快照
	acc := AccessOf(&u)
	if len(acc.Plugins) != 0 {
		t.Fatalf("cadviewer 被个人/状态影响后不应在有效插件列表: %+v", acc.Plugins)
	}
	if acc.PermVersion == "" {
		t.Fatal("缺少 permVersion")
	}
}

func TestUnknownAndUnreadyFailClosed(t *testing.T) {
	db := setupDB(t)
	_ = db
	u := &model.User{ID: 1, Username: "u", Role: "user"}
	if CanUseCore(u, "does-not-exist") {
		t.Fatal("未知核心 key 应拒绝")
	}
	if CanUseApp(u, "") || CanUseApp(nil, "cadviewer") {
		t.Fatal("空用户/空 appID 应拒绝")
	}
	// 匿名公开分享仅受全局开关约束
	db.Create(&model.SystemApp{Key: "share", Enabled: true})
	if !CanUseCore(nil, "share") {
		t.Fatal("公开分享匿名入口应放行")
	}
	if err := model.SetAppEnabled("share", false); err != nil {
		t.Fatal(err)
	}
	if CanUseCore(nil, "share") {
		t.Fatal("全局关闭后匿名入口应拒绝")
	}
}
