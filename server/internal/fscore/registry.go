package fscore

import (
	"crypto/sha256"
	"encoding/hex"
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
	drv      Driver
	expires  time.Time
	policyID uint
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
	} else if p.Type != "local" && p.Type != "builtin" && user != nil && user.Role == "admin" {
		// 管理员全盘云盘视图：隐藏版本目录列表过滤，同时拒绝通过文件接口直接拼路径访问 .cloudpan_versions
		d = NewCloudAdminGuardDriver(d)
	}
	ttl := time.Hour
	if p.Type != "local" {
		ttl = 10 * time.Minute // 云盘 token 可能刷新，缓存短一些
	}
	s.drivers[key] = &cachedDriver{drv: d, expires: time.Now().Add(ttl), policyID: p.ID}
	return d, nil
}

// DriverForSharePath 解析"他人共享内容"专用的驱动：在 DriverFor 之上按共享根路径
// 套共享安全视图。整盘共享时管理员也只能解析自己命名空间，显式共享他人子目录时
// 保留管理员视图的显式路径访问能力（详见 ForSharePath）。
func (s *Service) DriverForSharePath(p *model.Policy, user *model.User, sharePath string) (Driver, error) {
	d, err := s.DriverFor(p, user)
	if err != nil {
		return nil, err
	}
	return ForSharePath(d, sharePath), nil
}

// DriverForShare 兼容旧调用，按最严格的整盘共享场景解析。
func (s *Service) DriverForShare(p *model.Policy, user *model.User) (Driver, error) {
	return s.DriverForSharePath(p, user, "/")
}

// driverCacheKey 本地盘与云盘个人沙箱均按用户维度缓存，绝不能跨用户复用包装实例。
// 同时纳入策略配置指纹（根路径/只读/云盘凭据/状态）：管理员修改策略后即使没来得及
// 调用 Invalidate（或跨进程更新），旧驱动也不会继续被命中，避免读写越权/读写到旧目录。
func driverCacheKey(p *model.Policy, user *model.User) string {
	fp := policyFingerprint(p)
	// 系统内部无用户视角（配额探测、用户清理等）使用独立缓存键，绝不能与管理员全盘视图共享：
	// 否则无用户裸驱动被缓存后，管理员请求会直接拿到未套隐藏目录保护的底层驱动。
	if user == nil {
		return fmt.Sprintf("sys%d:%s", p.ID, fp)
	}
	if p.Type == "local" || (user.Role != "admin" && p.Type != "builtin") {
		root := ""
		if p.Type != "local" {
			root = IsolationRootOf(p)
		}
		return fmt.Sprintf("u%d:%s:%d:%s", user.ID, root, p.ID, fp)
	}
	return fmt.Sprintf("p%d:%s", p.ID, fp)
}

// policyFingerprint 计算影响驱动构造结果的策略字段摘要（不含 Name/UsageBytes 等展示字段）。
func policyFingerprint(p *model.Policy) string {
	h := sha256.New()
	for _, s := range []string{p.Type, p.RootPath, p.Options, p.Status, IsolationRootOf(p)} {
		_, _ = h.Write([]byte(s))
		_, _ = h.Write([]byte{0})
	}
	if p.ReadOnly {
		_, _ = h.Write([]byte{1})
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}
