package model

import (
	"os"
	"path/filepath"
	"testing"
	"time"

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

func TestFreshCommunitySeedsSingleOneGBC(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CP_DB", "sqlite")
	t.Setenv("CP_EDITION", "community")
	t.Setenv("CP_ADMIN_USER", "admin")
	t.Setenv("CP_ADMIN_PASSWORD", "TestPass12345")
	old := DB
	t.Cleanup(func() { DB = old; _ = os.RemoveAll(filepath.Join(dir, "cloudpan.db")) })
	InitDB(dir)
	var ps []Policy
	DB.Order("id").Find(&ps)
	if len(ps) != 1 {
		t.Fatalf("公开版全新部署应只有 1 个默认盘，got %d: %+v", len(ps), ps)
	}
	p := ps[0]
	if p.Letter != "C" || p.Type != "local" || p.QuotaBytes != int64(1)<<30 {
		t.Fatalf("默认盘应为 1GB C: %+v", p)
	}
	if _, err := os.Stat(filepath.Join(dir, "storage", "d")); !os.IsNotExist(err) {
		t.Fatal("不应创建 storage/d")
	}
	if _, err := os.Stat(filepath.Join(dir, "storage", "e")); !os.IsNotExist(err) {
		t.Fatal("不应创建 storage/e")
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
	_ = time.Now
}
