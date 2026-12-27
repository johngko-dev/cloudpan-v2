// fs_quota.go — 存储策略解析、可写性校验、配额记账（从 fs.go 拆出，纯移动）。
// resolve/resolveByID 是全部 fs 操作的入口；commitQuota* 是配额原子提交核心。
package handler

import (
	"cloudpan/internal/authz"
	"cloudpan/internal/dto"
	"cloudpan/internal/fscore"
	"cloudpan/internal/middleware"
	"cloudpan/internal/model"
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"sync"
	"time"
)

var policyUsageLocks sync.Map // policyID -> *sync.Mutex，合并并发强制重算

// recalcLocalPolicyUsage 立即重算本地策略整盘用量并写回数据库与内存对象。
func recalcLocalPolicyUsage(svc *fscore.Service, p *model.Policy) bool {
	if p == nil || p.Type != "local" {
		return false
	}
	muAny, _ := policyUsageLocks.LoadOrStore(p.ID, &sync.Mutex{})
	mu := muAny.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()
	d, err := svc.DriverFor(p, nil)
	if err != nil {
		return false
	}
	used, _, err := d.Quota()
	if err != nil {
		return false
	}
	now := time.Now()
	p.UsageBytes = used
	p.UsageAt = &now
	model.DB.Model(&model.Policy{}).Where("id = ?", p.ID).
		Updates(map[string]interface{}{"usage_bytes": used, "usage_at": &now})
	return true
}

// Policies 用户可见的存储策略列表（含用量，10 分钟缓存；?refresh=1 强制重算本地盘）
func (h *SiteHandler) Policies(c *gin.Context) {
	x := ctxOf(c)
	forceRefresh := c.Query("refresh") == "1" || c.Query("refresh") == "true"
	var list []model.Policy
	model.DB.Where("status != ?", "disabled").Order("letter").Find(&list)
	out := make([]gin.H, 0, len(list))
	for _, p := range list {
		// 内置资源库（builtin，如 T:）不对非管理员暴露为可浏览的盘：
		// 它是内置应用的素材来源，只应经对应应用自己的只读接口访问
		if x.user.Role != "admin" && p.Type == "builtin" {
			continue
		}
		if !policyUsable(x.user, x.group, &p) {
			continue
		}
		if p.Type == "local" && (forceRefresh || p.UsageAt == nil || time.Since(*p.UsageAt) > 10*time.Minute) {
			// 按策略根（全部用户的隔离目录）汇总整盘用量。
			// 不能按当前查看者的隔离目录算：那会把"某一个人的用量"写进策略级字段（last-viewer-wins），
			// 多人使用同一盘时显示值随最后访问者漂移。
			recalcLocalPolicyUsage(h.Fs, &p)
		}
		// 显示口径按角色分离（网盘惯例，用户权限分离）：
		// 管理员 = 「整盘已用 / 分区大小」——分区大小 = 挂载时设定的虚拟大小，未设定则取
		//   根目录所在分区的真实大小（statfs）；已用 = 全部用户隔离目录之和。
		// 非管理员 = 「本人已用 / 本人配额」——配额 = 个人覆盖 > 用户组配额（0=不限量）；
		//   不向普通用户/访客暴露整盘容量与总用量（那是分区级信息）。
		if x.user.Role == "admin" {
			if p.Type == "local" {
				if p.QuotaBytes > 0 {
					p.TotalBytes = p.QuotaBytes
				} else {
					p.TotalBytes = fscore.StatfsTotalBytes(p.RootPath)
				}
			} else {
				// 云盘策略：调用驱动的 Quota() 方法获取实际容量
				if d, err := h.Fs.DriverFor(&p, nil); err == nil {
					used, total, _ := d.Quota()
					p.UsageBytes = used
					p.TotalBytes = total
				}
			}
		} else {
			p.UsageBytes = x.user.UsedBytes
			if q, limited := effectiveQuotaBytes(x.user, x.group); limited {
				p.TotalBytes = q
			}
		}
		// 信息泄露防护：非管理员不暴露服务器物理根路径与驱动状态明细（可能含路径/凭据错误上下文）
		if x.user.Role != "admin" {
			p.RootPath = ""
			p.StatusMsg = ""
		}
		// uploadCapable: 前端按此字段门控上传按钮（local 恒 true；baidu 看 allow_upload 选项；其他云盘暂不支持）
		uploadCapable := p.Type == "local" || (p.Type == "baidu" && p.Opts()["allow_upload"] == "true")
		out = append(out, gin.H{
			"id": p.ID, "name": p.Name, "letter": p.Letter, "type": p.Type,
			"rootPath": p.RootPath, "status": p.Status, "statusMsg": p.StatusMsg,
			"usageBytes": p.UsageBytes, "quotaBytes": p.QuotaBytes, "totalBytes": p.TotalBytes,
			"uploadCapable": uploadCapable, "createdAt": p.CreatedAt,
		})
	}
	dto.OK(c, out)
}

// touchPolicyUsage 清除指定本地策略的用量缓存（usage_at=NULL）：
// 文件变更（删除/恢复/上传/复制/压缩解压等）后用量立即失效，下次 policies 请求即重算，
// 不必等 10 分钟懒重算窗口——否则"删了 790MB 文件，盘上仍显示占用 790MB"最长持续 10 分钟。
func touchPolicyUsage(ids ...uint) {
	if len(ids) == 0 {
		return
	}
	model.DB.Model(&model.Policy{}).
		Where("id IN ? AND type = ?", ids, "local").
		Updates(map[string]interface{}{"usage_at": nil})
}

// 用户上下文三元组
type ctx3 struct {
	user  *model.User
	group *model.UserGroup
}

func ctxOf(c *gin.Context) ctx3 {
	return ctx3{user: middleware.CurrentUser(c), group: middleware.GroupOf(c)}
}

// policyUsable 当前用户是否可访问该存储策略（授权判定的统一入口）。
// 除用户组授权外，游客（guest 共享账号）只能访问本地临时空间：云盘驱动忽略
// 用户维度隔离（全站共享命名空间），绝不能对匿名访客开放，否则可枚举/下载/改写
// 所有用户存放在云盘上的内容。绕过 fscore.Resolve 直接按 ID 取策略的端点必须走这里。
func policyUsable(u *model.User, g *model.UserGroup, p *model.Policy) bool {
	_ = g
	return authz.CanUsePolicy(u, p)
}

// userOfID 按 ID 加载用户（后台任务/分享等无请求上下文的场景定位数据属主）
func userOfID(id uint) *model.User {
	var u model.User
	if err := model.DB.First(&u, id).Error; err != nil {
		return nil
	}
	return &u
}

// requireWritable 只读用户组（访客组）拦截对自己盘的写操作；管理员豁免。
// 只读只约束自己的盘——他人显式授予的可写共享走 usershare 端点，不受此限
func requireWritable(c *gin.Context) bool {
	x := ctxOf(c)
	if x.user.Role == "admin" {
		return true
	}
	if x.group.ReadOnly {
		dto.Fail(c, 403, "该用户组为只读，仅可查看和下载")
		return false
	}
	return true
}

// requirePolicyWritable 只读策略（内置资源库）拦截全部写操作；管理员同样不豁免——
// 内置内容属于系统数据，误删无法从回收站以外的途径恢复（物化虽可重跑，但盘内状态不应被破坏）
func requirePolicyWritable(c *gin.Context, p *model.Policy) bool {
	if p != nil && p.ReadOnly {
		dto.Fail(c, 403, "内置资源库为只读，不可修改")
		return false
	}
	return true
}

func (h *SiteHandler) resolve(c *gin.Context) (*model.Policy, fscore.Driver, bool) {
	var in struct {
		PolicyID uint `form:"policyId"`
	}
	if err := c.ShouldBindQuery(&in); err != nil || in.PolicyID == 0 {
		dto.Fail(c, 400, "缺少 policyId")
		return nil, nil, false
	}
	return h.resolveByID(in.PolicyID, c)
}

// resolveWritableByID resolveByID + 只读策略拦截（全部写端点用这个；读端点仍用 resolveByID）
func (h *SiteHandler) resolveWritableByID(policyID uint, c *gin.Context) (*model.Policy, fscore.Driver, bool) {
	p, d, ok := h.resolveByID(policyID, c)
	if !ok {
		return nil, nil, false
	}
	if !requirePolicyWritable(c, p) {
		return nil, nil, false
	}
	return p, d, true
}

// resolveByID 不消费请求体的策略解析（POST 接口先绑 JSON 再调用）
func (h *SiteHandler) resolveByID(policyID uint, c *gin.Context) (*model.Policy, fscore.Driver, bool) {
	x := ctxOf(c)
	if policyID == 0 {
		dto.Fail(c, 400, "缺少 policyId")
		return nil, nil, false
	}
	p, d, err := h.Fs.Resolve(x.user, x.group, policyID)
	if err != nil {
		dto.Fail(c, 403, err.Error())
		return nil, nil, false
	}
	return p, d, true
}

// ---- 文件列表 ----

// entryBytes 递归计算路径占用的字节数（目录含全部子项）。
// 顶层 List 失败返回错误（fail-closed：静默返回部分和会低估配额增量，
// 曾可被「目录列举失败」绕过配额预检）；子项 Join/Stat 失败仍跳过（best-effort，
// 单个坏子项不阻塞整体）。
func entryBytes(d fscore.Driver, vp string) (int64, error) {
	e, err := d.Stat(vp)
	if err != nil {
		return 0, err
	}
	if !e.IsDir {
		return e.Size, nil
	}
	var total int64
	children, err := d.List(vp)
	if err != nil {
		return 0, err
	}
	for _, ch := range children {
		cp, jerr := fscore.Join(vp, ch.Name)
		if jerr != nil {
			continue
		}
		s, serr := entryBytes(d, cp)
		if serr != nil {
			continue
		}
		total += s
	}
	return total, nil
}

// effectiveQuotaBytes 用户生效配额（字节, 是否受限）
// 优先级：用户个人覆盖（User.QuotaMB，<0=随组 / 0=不限量 / >0=专属上限）> 用户组配额
func effectiveQuotaBytes(u *model.User, g *model.UserGroup) (int64, bool) {
	if u != nil && u.QuotaMB >= 0 {
		if u.QuotaMB == 0 {
			return 0, false
		}
		return u.QuotaMB << 20, true
	}
	if g != nil && g.QuotaMB > 0 {
		return g.QuotaMB << 20, true
	}
	return 0, false
}

// quotaExceeded 配额判定的**唯一判定式**：无增量（或负增量）直接放行；
// 受配额限制且「已用 + 本次增量 > 上限」才算超限。
// 单独抽出来的原因：同一判定原本在 checkQuota、上传预检、离线/BT 下载、压缩、解压等处各抄一份，
// 改一处就漏一处。各调用点现在只保留自己的文案/通知，判定统一走这里。
func quotaExceeded(u *model.User, g *model.UserGroup, add int64) bool {
	if add <= 0 {
		return false
	}
	limit, limited := effectiveQuotaBytes(u, g)
	return limited && u.UsedBytes+add > limit
}

// quotaOwnerState 配额判定的共享加载底座：重读属主最新用量并解析配额组——
// 属主即操作者本人时用操作者当前组（x.group），否则一律用属主自己的组
// （属主无组则为 nil，不以操作者的组顶替，避免审计/管理与写入者的组配额错配）。
// 组记录加载失败按 nil 处理（个人配额仍生效）；属主加载失败时 ok=false，由调用方决定放行语义。
// 判定式仍统一走 quotaExceeded /「used+delta<=limit」语义，调用点只保留各自文案与通知。
func quotaOwnerState(ownerID uint, x ctx3) (u *model.User, limit int64, limited, ok bool) {
	var uu model.User
	if model.DB.Select("id", "quota_mb", "group_id", "used_bytes").First(&uu, ownerID).Error != nil {
		return nil, 0, false, false
	}
	group := x.group
	if ownerID != x.user.ID {
		group = nil
		if uu.GroupID > 0 {
			var og model.UserGroup
			if model.DB.First(&og, uu.GroupID).Error == nil {
				group = &og
			}
		}
	}
	limit, limited = effectiveQuotaBytes(&uu, group)
	return &uu, limit, limited, true
}

// checkQuota 增容操作前的配额预检（未限制配额时直接放行），不通过时已写入 403 响应
func checkQuota(c *gin.Context, x ctx3, add int64) bool {
	if add <= 0 {
		return true
	}
	var u model.User
	if err := model.DB.First(&u, x.user.ID).Error; err != nil {
		return true
	}
	if !quotaExceeded(&u, x.group, add) {
		return true
	}
	limit, _ := effectiveQuotaBytes(&u, x.group)
	dto.Fail(c, 403, fmt.Sprintf("超出配额：已用 %dMB / 上限 %dMB", u.UsedBytes>>20, limit>>20))
	return false
}

// quotaExpr 用量增减表达式（跨方言）：`used_bytes + delta`，下限钳到 0。
// 不可用 MySQL 专有的 GREATEST()——SQLite（内置默认库）没有该函数，
// 会让「清空回收站退款 / 归档等落盘记账」整条 UPDATE 报错，用量只增不减。
func quotaExpr(delta int64) clause.Expr {
	return gorm.Expr("CASE WHEN used_bytes + ? < 0 THEN 0 ELSE used_bytes + ? END", delta, delta)
}

// addQuota 记录用量增减（负值下限为 0，与既有记账惯用法一致）
func addQuota(userID uint, delta int64) {
	if delta == 0 {
		return
	}
	model.DB.Model(&model.User{}).Where("id = ?", userID).
		UpdateColumn("used_bytes", quotaExpr(delta))
}

// adjustCloudQuota 同步调整用户总用量与云盘分量（云盘删除/覆盖/回收站退配额必须同时更新两者，
// 否则启动对账按“本地逻辑 + cloud_used_bytes”重算时会把已退的云盘占用又加回来）。
func adjustCloudQuota(userID uint, delta int64) {
	if delta == 0 {
		return
	}
	model.DB.Model(&model.User{}).Where("id = ?", userID).Updates(map[string]interface{}{
		"used_bytes":       quotaExpr(delta),
		"cloud_used_bytes": gorm.Expr("CASE WHEN cloud_used_bytes + ? < 0 THEN 0 ELSE cloud_used_bytes + ? END", delta, delta),
	})
}

// adjustCloudUsedOnly 只调整云盘分量（跨盘移动时总配额净变化由调用方另行记账）。
func adjustCloudUsedOnly(userID uint, delta int64) {
	if delta == 0 {
		return
	}
	model.DB.Model(&model.User{}).Where("id = ?", userID).
		UpdateColumn("cloud_used_bytes", gorm.Expr("CASE WHEN cloud_used_bytes + ? < 0 THEN 0 ELSE cloud_used_bytes + ? END", delta, delta))
}

// addQuotaForPolicy 按策略类型记账：本地盘记 used_bytes（启动对账按元数据重建），云盘同时记 cloud_used_bytes。
func addQuotaForPolicy(policyID, userID uint, delta int64) {
	if delta == 0 {
		return
	}
	var p model.Policy
	if model.DB.Select("id", "type").First(&p, policyID).Error == nil && p.Type != "local" {
		adjustCloudQuota(userID, delta)
		return
	}
	addQuota(userID, delta)
}

// refundRecycleQuota 回收站永久删除后按策略类型退回配额。
func refundRecycleQuota(item *model.RecycleItem, size int64) {
	if item == nil || size <= 0 {
		return
	}
	uid := recycleRefundID(item)
	var p model.Policy
	if model.DB.Select("id", "type").First(&p, item.PolicyID).Error == nil && p.Type != "local" {
		adjustCloudQuota(uid, -size)
		return
	}
	model.DB.Model(&model.User{}).Where("id = ?", uid).UpdateColumn("used_bytes", quotaExpr(-size))
}

// quotaAccountOwner 上传落盘文件的配额属主：本地盘按物理路径一级目录定位
// （管理员经管理视图写入他人目录时计入属主配额）；无法定位/非本地盘返回 nil=按操作者计。
func quotaAccountOwner(x ctx3, p *model.Policy, d fscore.Driver, vp string) *model.User {
	if p == nil || p.Type != "local" || d == nil {
		return nil
	}
	if md := fscore.MetaOf(d); md != nil {
		if uid, err := md.OwnerAt(vp); err == nil && uid > 0 {
			return userOfID(uid)
		}
		return nil
	}
	phys, err := fscore.PhysicalOf(d, vp)
	if err != nil {
		return nil
	}
	return fscore.OwnerOfPhys(p.RootPath, phys)
}

// commitQuotaCore 上传净增量的原子配额提交（借鉴 Cloudreve 的条件 UPDATE 原子配额）：
// 正增量用单条 SQL 原子校验「used + delta <= limit」——并发上传时后到者直接失败，
// 消除两个请求各自读请求头 UsedBytes 再写绝对值造成的超配额与丢失更新窗口；
// 非正增量（小文件覆盖大文件）直接走 addQuota 扣减。
// owner=配额记账对象（nil=操作者本人，见 quotaAccountOwner）。
// 返回 (是否成功, 失败文案)。不写 HTTP 响应——同步接口用包装 commitQuotaUpload，
// 异步合并（无请求上下文）直接调本函数。超限返回 false，调用方须回滚落盘文件。
func commitQuotaCore(x ctx3, owner *model.User, delta int64) (bool, string) {
	if owner == nil {
		owner = x.user
	}
	if delta <= 0 {
		addQuota(owner.ID, delta)
		return true, ""
	}
	u, limit, limited, ok := quotaOwnerState(owner.ID, x)
	if !ok || !limited {
		// 属主加载失败或不限量：直接放行（维持原行为，quotaExpr 下限钳到 0 防负数）
		addQuota(owner.ID, delta)
		return true, ""
	}
	res := model.DB.Model(&model.User{}).
		Where("id = ? AND used_bytes + ? <= ?", owner.ID, delta, limit).
		UpdateColumn("used_bytes", gorm.Expr("used_bytes + ?", delta))
	if res.Error != nil || res.RowsAffected == 0 {
		NotifyQuotaExceeded(owner.ID, limit>>20, u.UsedBytes)
		return false, fmt.Sprintf("超出配额：已用 %dMB / 上限 %dMB", u.UsedBytes>>20, limit>>20)
	}
	return true, ""
}

// commitQuotaUpload 同步上传接口的配额提交包装：超限写 403 响应并返回 false
func commitQuotaUpload(c *gin.Context, x ctx3, owner *model.User, delta int64) bool {
	ok, msg := commitQuotaCore(x, owner, delta)
	if !ok {
		dto.Fail(c, 403, msg)
		return false
	}
	return true
}
