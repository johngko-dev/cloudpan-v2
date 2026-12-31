package fscore

import (
	"testing"

	"cloudpan/internal/model"
)

func TestAdminGuardNotPoisonedBySystemDriverCache(t *testing.T) {
	typ := "guardtest-fakecloud"
	RegisterDriver(typ, func(p *model.Policy, u *model.User) (Driver, error) {
		return newMemCloud(), nil
	})
	p := &model.Policy{ID: 9001, Type: typ, Status: "active"}
	svc := NewService(t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir())
	// 先模拟系统内部无用户视角调用（配额探测等），会把裸驱动写进缓存
	raw, err := svc.DriverFor(p, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := raw.(*CloudAdminGuardDriver); ok {
		t.Fatal("system driver should remain raw for internal maintenance")
	}
	admin := &model.User{ID: 1, Username: "admin", Role: "admin"}
	d, err := svc.DriverFor(p, admin)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := d.(*CloudAdminGuardDriver); !ok {
		t.Fatalf("admin cloud driver must be guarded, got %T", d)
	}
	if _, err := d.Stat("/CloudPanUsers/.cloudpan_versions"); err == nil {
		t.Fatal("admin guard allowed hidden version dir via cached raw driver")
	}
}
