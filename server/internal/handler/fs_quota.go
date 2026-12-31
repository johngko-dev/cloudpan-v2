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
	"log"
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

// policyUploadCapable 该存储策略是否支持由本系统写入（新建/上传/在线编辑/跨盘复制/离线下载）。
// 本地盘恒可写；百度盘由 allow_upload 选项控制；阿里云盘支持流式分片上传。
// 未验证写入能力的其他云盘维持不可写，避免前端/任务误以为可以写入。
func policyUploadCapable(p *model.Policy) bool {
	if p == nil {
		return false
	}
	switch p.Type {
	case "local", "aliyun":
		return true
	case "baidu":
		return p.Opts()["allow_upload"] == "true"
	default:
		return false
	}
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
				// 云盘策略：调用驱动的 Quota() 方法获取实际容量；失败时保留既有展示值，不能用 0 覆盖
				if d, derr := h.Fs.DriverFor(&p, nil); derr == nil {
					used, total, qerr := d.Quota()
					if qerr != nil {
						log.Printf("[policies] 云盘容量查询失败 policy=%d type=%s: %v", p.ID, p.Type, qerr)
					} else {
						p.UsageBytes = used
						p.TotalBytes = total
						if used == 0 && total == 0 {
							log.Printf("[policies] 云盘容量返回 0 policy=%d type=%s", p.ID, p.Type)
						}
					}
				} else {
					log.Printf("[policies] 云盘驱动不可用 policy=%d type=%s: %v", p.ID, p.Type, derr)
				}
			}
		} else {
			// 普通用户按当前存储盘自己的逻辑用量与分盘上限展示，不再整账复用总用量。
			p.UsageBytes = policyUsedBytes(x.user.ID, p.ID)
			if q, limited := effectivePolicyQuota(x.user, x.group, p.ID); limited {
				p.TotalBytes = q
			}
		}
		// 信息泄露防护：非管理员不暴露服务器物理根路径与驱动状态明细（可能含路径/凭据错误上下文）
		if x.user.Role != "admin" {
			p.RootPath = ""
			p.StatusMsg = ""
		}
		// uploadCapable: 前端按此字段门控上传按钮（local/aliyun 可写；baidu 看 allow_upload 选项）
		uploadCapable := policyUploadCapable(&p)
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

// effectiveDefaultQuotaBytes 用户未对具体盘单独配置时的默认单盘配额（每个存储独立计算）。
func effectiveDefaultQuotaBytes(u *model.User, g *model.UserGroup) (int64, bool) {
	if u != nil && u.Role == "admin" {
		return 0, false
	}
	// 个人覆盖保持最高优先级：<0 跟随组；0 不限；>0 该用户每个存储的默认上限。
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

// effectivePolicyQuota 用户在某存储盘上的生效上限（字节, 是否受限）。
// 优先级：个人覆盖 > 用户组-该存储盘显式模式 > 用户组默认单盘配额 > 不限。
// 管理员不限制；每个存储策略独立计量，不做跨盘总额封顶。
func effectivePolicyQuota(u *model.User, g *model.UserGroup, policyID uint) (int64, bool) {
	if u != nil && u.Role == "admin" {
		return 0, false
	}
	if u != nil && u.QuotaMB >= 0 {
		if u.QuotaMB == 0 {
			return 0, false
		}
		return u.QuotaMB << 20, true
	}
	gid := uint(0)
	if g != nil {
		gid = g.ID
	} else if u != nil {
		gid = u.GroupID
	}
	if gid > 0 && policyID > 0 && model.DB != nil {
		var row model.GroupPolicyAccess
		if err := model.DB.Where("group_id = ? AND policy_id = ?", gid, policyID).First(&row).Error; err == nil {
			mode, qb, ok := model.NormalizeGroupQuotaMode(row.QuotaMode, row.QuotaBytes)
			if ok {
				switch mode {
				case "unlimited":
					return 0, false
				case "limited":
					return qb, true
				}
			}
		}
	}
	return effectiveDefaultQuotaBytes(u, g)
}

// accountQuotaSummary 账号页/桌面小组件显示用的总额度摘要：
// 各授权盘全部受限时返回限额合计；任一盘不限（或管理员）则不显示固定总上限。
func accountQuotaSummary(u *model.User, g *model.UserGroup) (int64, bool) {
	if u == nil || u.Role == "admin" || model.DB == nil {
		return 0, false
	}
	var list []model.Policy
	model.DB.Where("status != ? AND type != ?", "disabled", "builtin").Find(&list)
	var sum int64
	count := 0
	for i := range list {
		p := &list[i]
		if !policyUsable(u, g, p) {
			continue
		}
		limit, limited := effectivePolicyQuota(u, g, p.ID)
		if !limited {
			return 0, false
		}
		sum += limit
		count++
	}
	if count == 0 {
		return 0, false
	}
	return sum, true
}

// policyUsedBytes 读取用户在指定存储盘上的逻辑用量（台账缺行时本地盘可按元数据懒初始化）。
func policyUsedBytes(userID, policyID uint) int64 {
	if userID == 0 || policyID == 0 || model.DB == nil {
		return 0
	}
	var row model.PolicyUsage
	if err := model.DB.Where("user_id = ? AND policy_id = ?", userID, policyID).First(&row).Error; err == nil {
		return row.UsedBytes
	}
	// 新用户/新授权盘没有台账行 = 0；历史本地盘数据由启动对账建立。
	return 0
}

// ensurePolicyUsageRow 保证台账行存在（并发安全）。
func ensurePolicyUsageRow(tx *gorm.DB, userID, policyID uint) error {
	if tx == nil || userID == 0 || policyID == 0 {
		return fmt.Errorf("无效的配额台账键")
	}
	return tx.Clauses(clause.OnConflict{DoNothing: true}).
		Create(&model.PolicyUsage{UserID: userID, PolicyID: policyID, UsedBytes: 0, UpdatedAt: time.Now()}).Error
}

// adjustPolicyUsage 增减用户在指定存储盘的逻辑用量，并同步 users 汇总字段。
// 本地盘同时由元数据对账修正；云盘分量 cloud_used_bytes 同步维护，避免旧页面/迁移统计漂移。
func adjustPolicyUsage(userID, policyID uint, delta int64) {
	if userID == 0 || policyID == 0 || delta == 0 || model.DB == nil {
		return
	}
	var p model.Policy
	isCloud := model.DB.Select("id", "type").First(&p, policyID).Error == nil && p.Type != "local" && p.Type != "builtin"
	_ = model.DB.Transaction(func(tx *gorm.DB) error {
		if err := ensurePolicyUsageRow(tx, userID, policyID); err != nil {
			return err
		}
		if err := tx.Model(&model.PolicyUsage{}).
			Where("user_id = ? AND policy_id = ?", userID, policyID).
			UpdateColumn("used_bytes", quotaExpr(delta)).Error; err != nil {
			return err
		}
		updates := map[string]interface{}{"used_bytes": quotaExpr(delta)}
		if isCloud {
			updates["cloud_used_bytes"] = gorm.Expr("CASE WHEN cloud_used_bytes + ? < 0 THEN 0 ELSE cloud_used_bytes + ? END", delta, delta)
		}
		return tx.Model(&model.User{}).Where("id = ?", userID).UpdateColumns(updates).Error
	})
}

// addQuota 兼容旧记账入口（仅用于没有策略维度的极端兜底，不用于正常文件配额）。
func addQuota(userID uint, delta int64) {
	if delta == 0 || model.DB == nil {
		return
	}
	model.DB.Model(&model.User{}).Where("id = ?", userID).UpdateColumn("used_bytes", quotaExpr(delta))
}

// adjustCloudUsedOnly 仅维护旧云盘汇总分量；分盘台账的增减由调用方用 adjustPolicyUsage 完成。
func adjustCloudUsedOnly(userID uint, delta int64) {
	if delta == 0 || model.DB == nil {
		return
	}
	model.DB.Model(&model.User{}).Where("id = ?", userID).
		UpdateColumn("cloud_used_bytes", gorm.Expr("CASE WHEN cloud_used_bytes + ? < 0 THEN 0 ELSE cloud_used_bytes + ? END", delta, delta))
}

// addQuotaForPolicy 按存储盘记账（唯一正常记账入口）。
func addQuotaForPolicy(policyID, userID uint, delta int64) {
	adjustPolicyUsage(userID, policyID, delta)
}

// refundRecycleQuota 回收站永久删除后按原所属存储盘退回配额。
func refundRecycleQuota(item *model.RecycleItem, size int64) {
	if item == nil || size <= 0 {
		return
	}
	adjustPolicyUsage(recycleRefundID(item), item.PolicyID, -size)
}

// quotaExceeded 分盘配额唯一判定式：受上限限制且「该盘已用 + 本次增量 > 上限」才算超限。
func quotaExceeded(u *model.User, g *model.UserGroup, policyID uint, add int64) bool {
	if add <= 0 || u == nil {
		return false
	}
	limit, limited := effectivePolicyQuota(u, g, policyID)
	if !limited {
		return false
	}
	return policyUsedBytes(u.ID, policyID)+add > limit
}

// quotaOwnerStateForPolicy 加载属主最新状态与分盘上限：属主无组不借用操作者组。
func quotaOwnerStateForPolicy(ownerID, policyID uint) (u *model.User, limit int64, limited, ok bool) {
	var uu model.User
	if model.DB.First(&uu, ownerID).Error != nil {
		return nil, 0, false, false
	}
	var group *model.UserGroup
	if uu.GroupID > 0 {
		var g model.UserGroup
		if model.DB.First(&g, uu.GroupID).Error == nil {
			group = &g
		}
	}
	limit, limited = effectivePolicyQuota(&uu, group, policyID)
	return &uu, limit, limited, true
}

// checkQuota 增容操作前的分盘配额预检（未限制配额时直接放行），不通过时写 403 响应。
func checkQuota(c *gin.Context, x ctx3, policyID uint, add int64) bool {
	if add <= 0 {
		return true
	}
	var u model.User
	if err := model.DB.First(&u, x.user.ID).Error; err != nil {
		return true
	}
	if !quotaExceeded(&u, x.group, policyID, add) {
		return true
	}
	limit, _ := effectivePolicyQuota(&u, x.group, policyID)
	used := policyUsedBytes(u.ID, policyID)
	dto.Fail(c, 403, fmt.Sprintf("超出该存储配额：已用 %dMB / 上限 %dMB", used>>20, limit>>20))
	return false
}

// quotaWouldExceed 配额 dry-run（上传预检），与 commitQuotaCore 同口径。
func quotaWouldExceed(x ctx3, owner *model.User, policyID uint, add int64) (bool, int64, int64) {
	if add <= 0 {
		return false, 0, 0
	}
	if owner == nil {
		owner = x.user
	}
	_, limit, limited, ok := quotaOwnerStateForPolicy(owner.ID, policyID)
	if !ok || !limited {
		return false, 0, 0
	}
	used := policyUsedBytes(owner.ID, policyID)
	return used+add > limit, used, limit
}

// quotaExpr 用量增减表达式（跨方言）：`used_bytes + delta`，下限钳到 0。
func quotaExpr(delta int64) clause.Expr {
	return gorm.Expr("CASE WHEN used_bytes + ? < 0 THEN 0 ELSE used_bytes + ? END", delta, delta)
}

// quotaAccountOwner 上传落盘文件的配额属主：本地盘按物理路径一级目录定位。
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

// commitQuotaCore 原子提交分盘配额：
// 正增量用条件 UPDATE 校验「该盘台账 used + delta <= limit」，并发下后到者失败；
// 不限量/管理员也写入台账（仅不做上限拒绝），保证用量展示与对账一致。
func commitQuotaCore(x ctx3, owner *model.User, policyID uint, delta int64) (bool, string) {
	if owner == nil {
		owner = x.user
	}
	if owner == nil || policyID == 0 {
		return false, "无效的配额提交参数"
	}
	if delta <= 0 {
		adjustPolicyUsage(owner.ID, policyID, delta)
		return true, ""
	}
	_, limit, limited, ok := quotaOwnerStateForPolicy(owner.ID, policyID)
	if !ok {
		return false, "用户不存在"
	}
	var p model.Policy
	isCloud := model.DB.Select("id", "type").First(&p, policyID).Error == nil && p.Type != "local" && p.Type != "builtin"
	var usedBefore int64
	err := model.DB.Transaction(func(tx *gorm.DB) error {
		if err := ensurePolicyUsageRow(tx, owner.ID, policyID); err != nil {
			return err
		}
		if limited {
			_ = tx.Model(&model.PolicyUsage{}).Select("used_bytes").
				Where("user_id = ? AND policy_id = ?", owner.ID, policyID).Scan(&usedBefore)
			res := tx.Model(&model.PolicyUsage{}).
				Where("user_id = ? AND policy_id = ? AND used_bytes + ? <= ?", owner.ID, policyID, delta, limit).
				UpdateColumn("used_bytes", gorm.Expr("used_bytes + ?", delta))
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return errQuotaExceeded
			}
		} else {
			if err := tx.Model(&model.PolicyUsage{}).
				Where("user_id = ? AND policy_id = ?", owner.ID, policyID).
				UpdateColumn("used_bytes", gorm.Expr("used_bytes + ?", delta)).Error; err != nil {
				return err
			}
		}
		updates := map[string]interface{}{"used_bytes": gorm.Expr("used_bytes + ?", delta)}
		if isCloud {
			updates["cloud_used_bytes"] = gorm.Expr("cloud_used_bytes + ?", delta)
		}
		return tx.Model(&model.User{}).Where("id = ?", owner.ID).UpdateColumns(updates).Error
	})
	if err == errQuotaExceeded {
		NotifyQuotaExceeded(owner.ID, limit>>20, usedBefore)
		return false, fmt.Sprintf("超出该存储配额：已用 %dMB / 上限 %dMB", usedBefore>>20, limit>>20)
	}
	if err != nil {
		// 数据库错误 fail-closed，避免元数据落盘后配额没记上。
		return false, "配额记账失败，请稍后重试"
	}
	return true, ""
}

var errQuotaExceeded = fmt.Errorf("quota exceeded")

// commitQuotaUpload 同步上传接口的配额提交包装：超限写 403 响应并返回 false。
func commitQuotaUpload(c *gin.Context, x ctx3, owner *model.User, policyID uint, delta int64) bool {
	ok, msg := commitQuotaCore(x, owner, policyID, delta)
	if !ok {
		dto.Fail(c, 403, msg)
		return false
	}
	return true
}
