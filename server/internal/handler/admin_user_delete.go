package handler

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"cloudpan/internal/fscore"
	"cloudpan/internal/model"
	"gorm.io/gorm"
)

// safeSubPath 把数据库中的相对存储路径安全拼到指定根下，禁止 .. 或绝对路径穿越。
func safeSubPath(base, relSlash string) (string, bool) {
	if base == "" {
		return "", false
	}
	baseAbs, err := filepath.Abs(base)
	if err != nil {
		return "", false
	}
	full := filepath.Join(baseAbs, filepath.FromSlash(relSlash))
	rel, err := filepath.Rel(baseAbs, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return full, true
}

// purgeUserAccountData 删除用户前清理其名下全部文件与关联数据。
// 先做不可回滚的物理清理（本地隔离目录、云盘个人隔离目录、回收站、上传临时分片、加密分享目录），
// 任一物理清理失败都返回错误且不删账号，管理员可重试；全部成功后再在事务里删数据库记录。
func (h *AdminHandler) purgeUserAccountData(u *model.User) error {
	if h == nil || h.Site == nil || h.Site.Fs == nil {
		return fmt.Errorf("文件服务未初始化")
	}
	uid := u.ID

	// 进行中的后台任务先发取消信号，避免继续往已删除目录写文件
	if pool != nil {
		var active []model.Task
		model.DB.Where("user_id = ? AND status IN ?", uid, []string{"queued", "processing"}).Find(&active)
		for i := range active {
			pool.cancel(active[i].ID)
		}
	}

	// 1. 本地用户目录 + 云盘个人隔离目录（含版本历史与秒传副本台账）
	res, err := h.Site.Fs.PurgeUserFiles(u)
	if err != nil {
		return err
	}

	// 2. 回收站：本人回收目录 + 管理员代删后暂存在别人回收目录里的该用户文件
	var recycleItems []model.RecycleItem
	if err := model.DB.Where("user_id = ? OR owner_id = ?", uid, uid).Find(&recycleItems).Error; err != nil {
		return fmt.Errorf("读取回收站记录失败: %w", err)
	}
	for _, item := range recycleItems {
		deleterDir := filepath.Join(h.Site.Fs.RecycleDir, fmt.Sprint(item.UserID))
		phys, ok := safeSubPath(deleterDir, item.TrashPath)
		if !ok {
			return fmt.Errorf("回收站记录 #%d 路径非法", item.ID)
		}
		fscore.HashPathGone(phys)
		if rerr := os.RemoveAll(phys); rerr != nil {
			return fmt.Errorf("清理回收站文件 %s 失败: %w", item.Name, rerr)
		}
	}
	userRecycleDir := filepath.Join(h.Site.Fs.RecycleDir, fmt.Sprint(uid))
	if rerr := os.RemoveAll(userRecycleDir); rerr != nil {
		return fmt.Errorf("清理用户回收站目录失败: %w", rerr)
	}

	// 3. 分块上传临时分片：本人发起的会话 + 写入本人目录的会话
	var sessions []model.UploadSession
	if err := model.DB.Where("user_id = ? OR owner_id = ?", uid, uid).Find(&sessions).Error; err != nil {
		return fmt.Errorf("读取上传会话失败: %w", err)
	}
	for _, sess := range sessions {
		if sess.ID == "" {
			continue
		}
		tmpDir, ok := safeSubPath(h.Site.Fs.TmpDir, filepath.Base(sess.ID))
		if !ok {
			continue
		}
		if rerr := os.RemoveAll(tmpDir); rerr != nil {
			return fmt.Errorf("清理上传临时分片 %s 失败: %w", sess.Name, rerr)
		}
	}

	// 4. 端到端加密分享密文目录
	var shares []model.Share
	if err := model.DB.Where("user_id = ?", uid).Find(&shares).Error; err != nil {
		return fmt.Errorf("读取分享记录失败: %w", err)
	}
	if h.Site.Cfg != nil {
		shareRoot := h.Site.Cfg.Sub("sharedata")
		for _, sh := range shares {
			phys, ok := safeSubPath(shareRoot, filepath.Base(sh.Token))
			if !ok {
				continue
			}
			if rerr := os.RemoveAll(phys); rerr != nil {
				return fmt.Errorf("清理加密分享目录失败: %w", rerr)
			}
		}
	}

	// 5. 文件版本数据行：本人创建的版本 + 物理文件位于被删用户目录内的版本（如管理员操作产生的版本）
	versionIDs := map[uint]bool{}
	var ownVersions []model.FileVersion
	model.DB.Where("user_id = ?", uid).Find(&ownVersions)
	for _, v := range ownVersions {
		versionIDs[v.ID] = true
	}
	if len(res.LocalDirs) > 0 {
		var all []model.FileVersion
		model.DB.Find(&all)
		for _, v := range all {
			for _, dir := range res.LocalDirs {
				if v.PhysicalPath == dir || strings.HasPrefix(v.PhysicalPath, dir+string(filepath.Separator)) {
					versionIDs[v.ID] = true
					break
				}
			}
		}
	}

	// 6. 数据库关联记录 + 用户行同一事务删除，避免删一半留下孤儿数据
	var hookIDs []uint
	model.DB.Model(&model.Webhook{}).Where("user_id = ?", uid).Pluck("id", &hookIDs)
	recycleIDs := make([]uint, 0, len(recycleItems))
	for _, it := range recycleItems {
		recycleIDs = append(recycleIDs, it.ID)
	}
	versionIDList := make([]uint, 0, len(versionIDs))
	for id := range versionIDs {
		versionIDList = append(versionIDList, id)
	}
	sessionIDs := make([]string, 0, len(sessions))
	for _, s := range sessions {
		if s.ID != "" {
			sessionIDs = append(sessionIDs, s.ID)
		}
	}
	shareIDs := make([]uint, 0, len(shares))
	for _, sh := range shares {
		shareIDs = append(shareIDs, sh.ID)
	}

	err = model.DB.Transaction(func(tx *gorm.DB) error {
		if len(hookIDs) > 0 {
			if e := tx.Where("hook_id IN ?", hookIDs).Delete(&model.WebhookDelivery{}).Error; e != nil {
				return e
			}
		}
		for _, m := range []interface{}{
			&model.AppSession{},
			&model.UserAppException{},
			&model.UserStar{},
			&model.RecentOpen{},
			&model.ApiToken{},
			&model.RefreshToken{},
			&model.FileText{},
			&model.Task{},
			&model.Notification{},
			&model.PushSub{},
			&model.PhotoExif{},
		} {
			if e := tx.Where("user_id = ?", uid).Delete(m).Error; e != nil {
				return e
			}
		}
		if e := tx.Where("user_id = ?", uid).Delete(&model.UserSetting{}).Error; e != nil {
			return e
		}
		if len(sessionIDs) > 0 {
			if e := tx.Where("id IN ?", sessionIDs).Delete(&model.UploadSession{}).Error; e != nil {
				return e
			}
		}
		if len(recycleIDs) > 0 {
			if e := tx.Where("id IN ?", recycleIDs).Delete(&model.RecycleItem{}).Error; e != nil {
				return e
			}
		}
		if len(versionIDList) > 0 {
			if e := tx.Where("id IN ?", versionIDList).Delete(&model.FileVersion{}).Error; e != nil {
				return e
			}
		}
		if len(shareIDs) > 0 {
			if e := tx.Where("id IN ?", shareIDs).Delete(&model.Share{}).Error; e != nil {
				return e
			}
		}
		// 站内共享：自己是分享者，或作为被指定的接收用户（TargetType=user & TargetID=uid）
		if e := tx.Where("owner_id = ? OR (target_type = ? AND target_id = ?)", uid, "user", uid).Delete(&model.UserShare{}).Error; e != nil {
			return e
		}
		// 标签：先删本人打标关系（含给他人文件打的标），再删本人创建的标签
		if e := tx.Where("user_id = ?", uid).Delete(&model.FileTagging{}).Error; e != nil {
			return e
		}
		if e := tx.Where("user_id = ?", uid).Delete(&model.FileTag{}).Error; e != nil {
			return e
		}
		if len(hookIDs) > 0 {
			if e := tx.Where("id IN ?", hookIDs).Delete(&model.Webhook{}).Error; e != nil {
				return e
			}
		}
		if e := tx.Delete(u).Error; e != nil {
			return e
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("清理用户关联数据失败: %w", err)
	}
	// 刷新策略用量缓存，仪表盘/存储管理立即反映清理结果
	for _, pid := range res.PolicyIDs {
		touchPolicyUsage(pid)
	}
	return nil
}
