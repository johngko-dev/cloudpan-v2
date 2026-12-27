package model

import (
	"testing"
)

func TestGroupPolicyQuotaNormalizationAndPersistence(t *testing.T) {
	t.Setenv("CP_DB", "sqlite")
	t.Setenv("CP_EDITION", "community")
	t.Setenv("CP_ADMIN_USER", "admin")
	t.Setenv("CP_ADMIN_PASSWORD", "AdminPass12345")
	InitDB(t.TempDir())
	var g UserGroup
	if err := DB.Where("is_default = ?", true).First(&g).Error; err != nil {
		t.Fatalf("load default group: %v", err)
	}
	p1 := Policy{Name: "本地盘", Letter: "L", Type: "local", RootPath: t.TempDir(), Status: "active"}
	p2 := Policy{Name: "百度盘", Letter: "B", Type: "baidu", Status: "active"}
	if err := DB.Create(&p1).Error; err != nil {
		t.Fatal(err)
	}
	if err := DB.Create(&p2).Error; err != nil {
		t.Fatal(err)
	}
	// 规范化规则：空=default；limited 必须 >0；未知模式拒绝
	if m, b, ok := NormalizeGroupQuotaMode("", 10); !ok || m != "default" || b != 0 {
		t.Fatalf("default normalize: %s %d %v", m, b, ok)
	}
	if _, _, ok := NormalizeGroupQuotaMode("limited", 0); ok {
		t.Fatal("limited 0 应拒绝")
	}
	if _, _, ok := NormalizeGroupQuotaMode("weird", 1); ok {
		t.Fatal("未知模式应拒绝")
	}
	if m, b, ok := NormalizeGroupQuotaMode("limited", 100<<30); !ok || m != "limited" || b != 100<<30 {
		t.Fatalf("limited normalize: %s %d %v", m, b, ok)
	}
	// 保存：本地盘 1GB、百度盘 100GB
	err := SaveGroupAccessWithQuotas(g.ID, nil, nil, []GroupPolicyQuota{
		{PolicyID: p1.ID, Mode: "limited", Bytes: 1 << 30},
		{PolicyID: p2.ID, Mode: "limited", Bytes: 100 << 30},
	})
	if err != nil {
		t.Fatalf("保存分盘配额失败: %v", err)
	}
	got := GroupPolicyQuotasOf(g.ID)
	if len(got) != 2 || got[0].Bytes != 1<<30 || got[1].Bytes != 100<<30 {
		t.Fatalf("分盘配额持久化异常: %+v", got)
	}
	// 旧客户端不传 policyQuotas 保存权限（SaveGroupAccess 兼容入口）应保留已配置分盘配额
	if err := SaveGroupAccess(g.ID, nil, nil, []uint{p1.ID, p2.ID}); err != nil {
		t.Fatal(err)
	}
	got = GroupPolicyQuotasOf(g.ID)
	if len(got) != 2 || got[0].Bytes != 1<<30 || got[1].Bytes != 100<<30 {
		t.Fatalf("旧客户端保存不应清空分盘配额: %+v", got)
	}
	// 取消授权百度盘并只保存 p1 默认配额 → 只剩一项 default
	if err := SaveGroupAccessWithQuotas(g.ID, nil, nil, []GroupPolicyQuota{{PolicyID: p1.ID, Mode: "default"}}); err != nil {
		t.Fatal(err)
	}
	got = GroupPolicyQuotasOf(g.ID)
	if len(got) != 1 || got[0].PolicyID != p1.ID || got[0].Mode != "default" {
		t.Fatalf("取消授权后分盘配额异常: %+v", got)
	}
}
