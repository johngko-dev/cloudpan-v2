package model

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestMigrateAccessFromLegacyAndDropColumns(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	old := DB
	DB = db
	t.Cleanup(func() { DB = old })
	if err := db.AutoMigrate(&User{}, &UserGroup{}, &Policy{}, &AppInstallation{}, &SiteSetting{}, &GroupPolicyAccess{}, &GroupAppAccess{}, &UserAppException{}); err != nil {
		t.Fatal(err)
	}
	// 模拟旧库列：struct 已移除字段，存量表仍有这三列
	for _, q := range []string{
		"ALTER TABLE users ADD COLUMN app_perms TEXT DEFAULT ''",
		"ALTER TABLE user_groups ADD COLUMN app_perms TEXT DEFAULT ''",
		"ALTER TABLE user_groups ADD COLUMN allowed_policy_ids TEXT DEFAULT ''",
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	local := Policy{Name: "C", Letter: "C", Type: "local", Status: "active"}
	cloud := Policy{Name: "百度", Letter: "B", Type: "baidu", Status: "active"}
	db.Create(&local)
	db.Create(&cloud)
	db.Create(&AppInstallation{AppID: "cadviewer", Version: "1", Enabled: true})
	db.Create(&AppInstallation{AppID: "uninstalled-ref", Version: "1", Enabled: true})
	g1 := UserGroup{Name: "默认用户组", IsDefault: true}
	db.Create(&g1)
	db.Exec("UPDATE user_groups SET app_perms = ?, allowed_policy_ids = ? WHERE id = ?", `{"terminal":false,"cad_viewer":true}`, "", g1.ID)
	g2 := UserGroup{Name: "仅C盘组", IsDefault: false}
	db.Create(&g2)
	db.Exec("UPDATE user_groups SET app_perms = ?, allowed_policy_ids = ? WHERE id = ?", `{"webdav":true}`, "["+itoa(int(cloud.ID))+","+itoa(int(local.ID))+"]", g2.ID)
	u := User{Username: "alice", Role: "user", GroupID: g1.ID, PasswordHash: "x"}
	db.Create(&u)
	db.Exec("UPDATE users SET app_perms = ? WHERE id = ?", `{"global_search":true,"cad_viewer":true}`, u.ID)

	MigrateAccess(t.TempDir())

	// 旧列已删除
	if db.Migrator().HasColumn("users", "app_perms") || db.Migrator().HasColumn("user_groups", "app_perms") || db.Migrator().HasColumn("user_groups", "allowed_policy_ids") {
		t.Fatal("旧权限字段应已清理")
	}
	// g1 空策略=>只给本地盘，云盘绝不自动授权
	var gp []GroupPolicyAccess
	db.Where("group_id = ?", g1.ID).Find(&gp)
	if len(gp) != 1 || gp[0].PolicyID != local.ID {
		t.Fatalf("g1 策略迁移错误: %+v", gp)
	}
	var ga []GroupAppAccess
	db.Where("group_id = ?", g1.ID).Find(&ga)
	got := map[string]bool{}
	for _, a := range ga {
		got[a.AppID] = a.Allow
	}
	if !got[CoreAppID("webdav")] || got[CoreAppID("terminal")] || !got["cadviewer"] {
		t.Fatalf("g1 应用权限迁移错误: %+v", got)
	}
	// g2 显式列表含云盘，只保留本地
	gp = nil
	db.Where("group_id = ?", g2.ID).Find(&gp)
	if len(gp) != 1 || gp[0].PolicyID != local.ID {
		t.Fatalf("g2 策略迁移应剔除云盘: %+v", gp)
	}
	// 用户旧 true 转为管理员单独允许（core + plugin）
	var ex []UserAppException
	db.Where("user_id = ?", u.ID).Find(&ex)
	em := map[string]bool{}
	for _, e := range ex {
		em[e.AppID] = e.Allow
	}
	if !em[CoreAppID("global_search")] || !em["cadviewer"] {
		t.Fatalf("个人例外迁移错误: %+v", em)
	}
	// 幂等：重复调用不产生重复行
	MigrateAccess(t.TempDir())
	var cnt int64
	db.Model(&GroupPolicyAccess{}).Where("group_id = ?", g1.ID).Count(&cnt)
	if cnt != 1 {
		t.Fatalf("重复迁移出现重复行: %d", cnt)
	}
}

func TestMigrateTasksAccessPreservesGroupsAndSkipsVisitor(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	old := DB
	DB = db
	t.Cleanup(func() { DB = old })
	if err := db.AutoMigrate(&UserGroup{}, &GroupAppAccess{}, &UserAppException{}, &SiteSetting{}); err != nil {
		t.Fatal(err)
	}
	def := UserGroup{Name: "默认用户组", IsDefault: true}
	other := UserGroup{Name: "设计组"}
	visitor := UserGroup{Name: "访客"}
	db.Create(&def)
	db.Create(&other)
	db.Create(&visitor)
	// 已有个人禁用例外不得被迁移覆盖或删除
	ex := UserAppException{UserID: 99, AppID: CoreAppID("tasks"), Kind: "core", Allow: false}
	db.Create(&ex)

	MigrateTasksAccess()

	hasTasks := func(gid uint) bool {
		var n int64
		db.Model(&GroupAppAccess{}).Where("group_id = ? AND app_id = ? AND kind = ? AND allow = ?", gid, CoreAppID("tasks"), "core", true).Count(&n)
		return n > 0
	}
	if !hasTasks(def.ID) || !hasTasks(other.ID) {
		t.Fatal("存量非访客用户组应保留任务中心权限")
	}
	if hasTasks(visitor.ID) {
		t.Fatal("访客组不应自动获得任务中心权限")
	}
	var got UserAppException
	if err := db.First(&got, ex.UserID).Error; err != nil || got.Allow {
		t.Fatalf("个人例外应原样保留: %+v err=%v", got, err)
	}
	// 之后新建的用户组不自动授权（依赖一次性标记幂等）
	late := UserGroup{Name: "新用户组"}
	db.Create(&late)
	MigrateTasksAccess()
	if hasTasks(late.ID) {
		t.Fatal("迁移完成后新建用户组不应自动获得任务中心权限")
	}
	var cnt int64
	db.Model(&GroupAppAccess{}).Where("app_id = ?", CoreAppID("tasks")).Count(&cnt)
	if cnt != 2 {
		t.Fatalf("任务中心授权行数应为 2，实际 %d", cnt)
	}
	var marker SiteSetting
	if err := db.Where("`key` = ?", tasksAccessMigratedKey).First(&marker).Error; err != nil || marker.Key == "" {
		t.Fatalf("缺少迁移标记: %v", err)
	}
}

func TestMigrateTasksAccessSkipsVisitorWithStaleMarker(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	old := DB
	DB = db
	t.Cleanup(func() { DB = old })
	if err := db.AutoMigrate(&UserGroup{}, &GroupAppAccess{}, &UserAppException{}, &SiteSetting{}); err != nil {
		t.Fatal(err)
	}
	def := UserGroup{Name: "注册用户组", IsDefault: true}
	db.Create(&def)
	visitor := UserGroup{Name: "游客"}
	visitor.ID = 9
	db.Create(&visitor)
	// 模拟生产库：同步标记指向已删除的旧访客组 ID，而真实游客组仍能按名称解析
	db.Create(&SiteSetting{Key: visitorGroupSyncedKey, Value: "2"})
	if got := visitorGroupID(); got != visitor.ID {
		t.Fatalf("陈旧访客组标记下应回退到名称命中的访客组 %d，实际 %d", visitor.ID, got)
	}
	MigrateTasksAccess()
	var n int64
	db.Model(&GroupAppAccess{}).Where("group_id = ? AND app_id = ? AND allow = ?", visitor.ID, CoreAppID("tasks"), true).Count(&n)
	if n != 0 {
		t.Fatal("访客组不应在陈旧同步标记下获得任务中心权限")
	}
}

func itoa(n int) string {
	b := []byte{}
	if n == 0 {
		return "0"
	}
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func TestFreshSeedSingleCInProjectStorage(t *testing.T) {
	cases := []struct {
		edition string
		quota   int64
	}{
		{"community", int64(1) << 30},
		{"official", int64(200) << 30},
	}
	for _, tc := range cases {
		t.Run(tc.edition, func(t *testing.T) {
			projectRoot := t.TempDir()
			dataDir := filepath.Join(projectRoot, "server", "data")
			if err := os.MkdirAll(dataDir, 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("CP_DB", "sqlite")
			t.Setenv("CP_EDITION", tc.edition)
			t.Setenv("CP_ADMIN_USER", "admin")
			t.Setenv("CP_ADMIN_PASSWORD", "TestPass12345")
			old := DB
			t.Cleanup(func() { DB = old })
			InitDB(dataDir)

			var ps []Policy
			DB.Order("id").Find(&ps)
			if len(ps) != 1 {
				t.Fatalf("%s 全新数据库应只有 1 个默认盘，got %d: %+v", tc.edition, len(ps), ps)
			}
			p := ps[0]
			wantRoot := filepath.Join(projectRoot, "storage", "c")
			if p.Letter != "C" || p.Type != "local" || p.QuotaBytes != tc.quota || filepath.Clean(p.RootPath) != wantRoot {
				t.Fatalf("默认盘应为 %dGB C 且路径 %s: %+v", tc.quota/(1<<30), wantRoot, p)
			}
			if _, err := os.Stat(wantRoot); err != nil {
				t.Fatalf("默认挂载目录应已创建 %s: %v", wantRoot, err)
			}
			if _, err := os.Stat(filepath.Join(dataDir, "storage")); !os.IsNotExist(err) {
				t.Fatalf("不应在数据目录下创建 storage: %s", filepath.Join(dataDir, "storage"))
			}
			for _, letter := range []string{"d", "e"} {
				if _, err := os.Stat(filepath.Join(projectRoot, "storage", letter)); !os.IsNotExist(err) {
					t.Fatalf("不应预置其他盘 storage/%s", letter)
				}
			}

			// 全新默认组：自动获得本地 C 盘授权、无终端/无隐式全盘
			var g UserGroup
			DB.Where("is_default = ?", true).First(&g)
			var gp []GroupPolicyAccess
			DB.Where("group_id = ?", g.ID).Find(&gp)
			if len(gp) != 1 || gp[0].PolicyID != p.ID {
				t.Fatalf("默认组应只授权本地 C: %+v", gp)
			}
			var n int64
			DB.Model(&GroupAppAccess{}).Where("group_id = ? AND app_id = ?", g.ID, CoreAppID("terminal")).Count(&n)
			if n != 0 {
				t.Fatal("默认组不应授予终端")
			}
			if !DB.Migrator().HasColumn("users", "perm_version") {
				t.Fatal("缺少 perm_version 列")
			}
			if DB.Migrator().HasColumn("users", "app_perms") {
				t.Fatal("新库不应创建旧 users.app_perms 列")
			}
		})
	}
}
