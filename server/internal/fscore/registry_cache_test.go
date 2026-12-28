package fscore

import (
	"testing"

	"cloudpan/internal/model"
)

func TestDriverCacheKeyTracksPolicyConfig(t *testing.T) {
	const typ = "cachetest_policy"
	regMu.Lock()
	registry[typ] = func(p *model.Policy, _ *model.User) (Driver, error) {
		return &stubDriver{}, nil
	}
	regMu.Unlock()
	t.Cleanup(func() {
		regMu.Lock()
		delete(registry, typ)
		regMu.Unlock()
	})

	svc := NewService("", "", "", "")
	p := &model.Policy{ID: 987654, Type: typ, RootPath: "/data/a", Status: "active"}
	admin := &model.User{ID: 1, Role: "admin"}

	d1, err := svc.DriverFor(p, admin)
	if err != nil {
		t.Fatal(err)
	}
	d2, err := svc.DriverFor(p, admin)
	if err != nil {
		t.Fatal(err)
	}
	if d1 != d2 {
		t.Fatal("相同策略配置应命中同一个缓存驱动")
	}

	// 修改根路径后必须换新驱动，不能继续命中旧路径驱动
	p.RootPath = "/data/b"
	d3, err := svc.DriverFor(p, admin)
	if err != nil {
		t.Fatal(err)
	}
	if d3 == d1 {
		t.Fatal("策略 RootPath 改变后仍命中旧驱动缓存")
	}

	// 只读开关变化同样必须换新驱动
	p.ReadOnly = true
	d4, err := svc.DriverFor(p, admin)
	if err != nil {
		t.Fatal(err)
	}
	if d4 == d3 {
		t.Fatal("策略 ReadOnly 改变后仍命中旧驱动缓存")
	}

	// Invalidate 仍能按策略 ID 清空
	svc.Invalidate(p.ID)
	if len(svc.drivers) != 0 {
		t.Fatalf("Invalidate 后缓存应为空，实际 %d 项", len(svc.drivers))
	}
}
