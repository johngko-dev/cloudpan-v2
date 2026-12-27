package handler

import (
	"testing"

	"cloudpan/internal/model"
)

func TestEffectivePolicyQuotaPerDisk(t *testing.T) {
	t.Setenv("CP_DB", "sqlite")
	t.Setenv("CP_EDITION", "community")
	t.Setenv("CP_ADMIN_USER", "admin")
	t.Setenv("CP_ADMIN_PASSWORD", "AdminPass12345")
	model.InitDB(t.TempDir())
	var u model.User
	model.DB.Where("username = ?", "admin").First(&u)
	u.Role = "user"
	u.QuotaMB = -1 // 跟随用户组
	model.DB.Save(&u)
	var g model.UserGroup
	if err := model.DB.Where("is_default = ?", true).First(&g).Error; err != nil {
		t.Fatal(err)
	}
	pLocal := model.Policy{Name: "本地盘", Letter: "L", Type: "local", RootPath: t.TempDir(), Status: "active"}
	pBaidu := model.Policy{Name: "百度盘", Letter: "B", Type: "baidu", Status: "active"}
	model.DB.Create(&pLocal)
	model.DB.Create(&pBaidu)
	if err := model.SaveGroupAccessWithQuotas(g.ID, nil, nil, []model.GroupPolicyQuota{
		{PolicyID: pLocal.ID, Mode: "limited", Bytes: 1 << 30},   // 本地盘 1GB
		{PolicyID: pBaidu.ID, Mode: "limited", Bytes: 100 << 30}, // 百度盘 100GB
	}); err != nil {
		t.Fatal(err)
	}
	if q, ok := effectivePolicyQuota(&u, &g, pLocal.ID); !ok || q != 1<<30 {
		t.Fatalf("本地盘配额应为 1GB, got %d limited=%v", q, ok)
	}
	if q, ok := effectivePolicyQuota(&u, &g, pBaidu.ID); !ok || q != 100<<30 {
		t.Fatalf("百度盘配额应为 100GB, got %d limited=%v", q, ok)
	}
	model.DB.Create(&model.PolicyUsage{UserID: u.ID, PolicyID: pLocal.ID, UsedBytes: 900 << 20})
	model.DB.Create(&model.PolicyUsage{UserID: u.ID, PolicyID: pBaidu.ID, UsedBytes: 90 << 30})
	if !quotaExceeded(&u, &g, pLocal.ID, 200<<20) {
		t.Fatal("本地盘 900MB+200MB 应超 1GB 上限")
	}
	if quotaExceeded(&u, &g, pBaidu.ID, 5<<30) {
		t.Fatal("百度盘 90GB+5GB 不应超 100GB 上限（分盘独立）")
	}
	// 优先级：个人覆盖 > 用户组-该盘配置
	u.QuotaMB = 2048
	if q, ok := effectivePolicyQuota(&u, &g, pLocal.ID); !ok || q != 2048<<20 {
		t.Fatalf("个人覆盖应优先: %d %v", q, ok)
	}
	// 不限覆盖
	u.QuotaMB = 0
	if _, ok := effectivePolicyQuota(&u, &g, pLocal.ID); ok {
		t.Fatal("个人不限应生效")
	}
}
