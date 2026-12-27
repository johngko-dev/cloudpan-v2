package fscore

import (
	"fmt"
	"sync"
	"time"

	"cloudpan/internal/authz"
	"cloudpan/internal/model"
)

// DriverFactory 由策略+用户构造驱动实例
// 本地策略：user 决定按用户隔离的根目录（RootPath/<用户目录>/）；云盘原始驱动忽略 user，
// 普通用户的云盘访问由 DriverFor 再套 CloudUserScopeDriver 个人目录沙箱。
type DriverFactory func(p *model.Policy, user *model.User) (Driver, error)

var (
	regMu    sync.RWMutex
	registry = map[string]DriverFactory{}
)

// RegisterDriver 注册存储驱动（main 包启动时注册本地与各云盘驱动）
func RegisterDriver(policyType string, f DriverFactory) {
	regMu.Lock()
	registry[policyType] = f
	regMu.Unlock()
}

func factoryOf(policyType string) (DriverFactory, error) {
	regMu.RLock()
	f, ok := registry[policyType]
	regMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("暂不支持的存储类型: %s", policyType)
	}
	return f, nil
}

// cachedDriver 带过期缓存的驱动实例（云盘驱动有 token 与目录缓存）
type cachedDriver struct {
	drv     Driver
	expires time.Time
}

// DriverFor 返回指定用户视角下的驱动。
// 本地策略 = 该用户自己的隔离目录；云盘策略 = 普通用户个人目录沙箱（/CloudPanUsers/<uid>_<user>），
// 管理员 = 全盘视图。所有业务入口都经此解析，拒绝任何绕过授权的 DriverFor 调用。
func (s *Service) DriverFor(p *model.Policy, user *model.User) (Driver, error) {
	if s == nil {
		return nil, fmt.Errorf("文件服务未初始化")
	}
	if p == nil {
		return nil, fmt.Errorf("存储策略不存在")
	}
	if user != nil && user.Role != "admin" && !authz.CanUsePolicy(user, p) {
		return nil, fmt.Errorf("无权访问该存储")
	}
	scoped := p.Type != "local" && p.Type != "builtin" && user != nil && user.Role != "admin"
	key := driverCacheKey(p, user)
	s.mu.Lock()
	if s.drivers == nil {
		s.drivers = make(map[string]*cachedDriver)
	}
	defer s.mu.Unlock()
	if cd, ok := s.drivers[key]; ok {
		if time.Now().Before(cd.expires) {
			return cd.drv, nil
		}
	}
	f, err := factoryOf(p.Type)
	if err != nil {
		return nil, err
	}
	d, err := f(p, user)
	if err != nil {
		return nil, err
	}
	if scoped {
		d = NewCloudUserScopeDriver(d, p, user)
	}
	ttl := time.Hour
	if p.Type != "local" {
		ttl = 10 * time.Minute // 云盘 token 可能刷新，缓存短一些
	}
	s.drivers[key] = &cachedDriver{drv: d, expires: time.Now().Add(ttl)}
	return d, nil
}

// DriverForShare 解析"他人共享内容"专用的驱动：在 DriverFor 之上套 ShareView，
// 使管理员的跨用户可见视图不会把其他用户目录一并暴露给被共享者（详见 ForShareResolution）。
func (s *Service) DriverForShare(p *model.Policy, user *model.User) (Driver, error) {
	d, err := s.DriverFor(p, user)
	if err != nil {
		return nil, err
	}
	return ForShareResolution(d), nil
}

// driverCacheKey 本地盘与云盘个人沙箱均按用户维度缓存，绝不能跨用户复用包装实例。
func driverCacheKey(p *model.Policy, user *model.User) string {
	if user != nil && (p.Type == "local" || (user.Role != "admin" && p.Type != "builtin")) {
		root := ""
		if p.Type != "local" {
			root = IsolationRootOf(p)
		}
		return fmt.Sprintf("u%d:%s:%d", user.ID, root, p.ID)
	}
	return fmt.Sprintf("p%d", p.ID)
}
