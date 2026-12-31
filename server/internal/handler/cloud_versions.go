package handler

import (
	"errors"
	"fmt"
	"hash/fnv"
	"log"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"cloudpan/internal/dto"
	"cloudpan/internal/fscore"
	"cloudpan/internal/middleware"
	"cloudpan/internal/model"
)

// ---- 云盘（百度网盘 / 阿里云盘）Office 在线编辑历史版本 ----
// 服务器零副本：保存/恢复前用云盘服务端 Copy 把旧文件归档到
// <隔离根>/.cloudpan_versions/<用户ID>/<文件Key>/v<版本号>/<原文件名>；
// 本机仅保留 file_versions 元数据，不落任何版本缓存文件。
// 版本副本占用云盘账号实际容量，不计入 CloudPan 逻辑配额（与本地版本 Blob 同语义）。

var cloudVersionLockStripes [64]sync.Mutex

func cloudVersionLockKey(policyID uint, realPath string) *sync.Mutex {
	h := fnv.New32a()
	_, _ = h.Write([]byte(fmt.Sprintf("%d|%s", policyID, realPath)))
	return &cloudVersionLockStripes[h.Sum32()%uint32(len(cloudVersionLockStripes))]
}

// cloudVersionOperatorName 返回版本操作者用户名，未知时使用兜底文案。
func cloudVersionOperatorName(operatorID uint, fallback string) string {
	if operatorID != 0 {
		if u := userOfID(operatorID); u != nil && u.Username != "" {
			return u.Username
		}
	}
	if fallback != "" {
		return fallback
	}
	return "系统"
}

// ensureCloudDir 逐级确保云盘目录存在（阿里/百度 Mkdir 要求父目录已存在）。
func ensureCloudDir(raw fscore.Driver, dir string) error {
	dir = path.Clean("/" + strings.TrimPrefix(dir, "/"))
	if dir == "/" {
		return nil
	}
	cur := ""
	for _, seg := range strings.Split(strings.TrimPrefix(dir, "/"), "/") {
		if seg == "" {
			continue
		}
		cur += "/" + seg
		if st, err := raw.Stat(cur); err == nil && st != nil && st.IsDir {
			continue
		}
		if err := raw.Mkdir(cur); err != nil {
			if st, serr := raw.Stat(cur); serr == nil && st != nil && st.IsDir {
				continue
			}
			return fmt.Errorf("创建云盘目录 %s 失败: %w", cur, err)
		}
	}
	return nil
}

// waitCloudVersionVisible 等待云端复制结果可见（阿里云盘 Copy 为异步任务，可能延迟数秒）。
func waitCloudVersionVisible(raw fscore.Driver, target string, size int64) error {
	var lastErr error
	for i := 0; i < 15; i++ {
		st, err := raw.Stat(target)
		if err == nil && st != nil && !st.IsDir && (size == 0 || st.Size == size) {
			return nil
		}
		if err != nil {
			lastErr = err
		} else if st != nil {
			lastErr = fmt.Errorf("校验大小不一致（期望 %d，实际 %d）", size, st.Size)
		}
		if i < 14 {
			time.Sleep(400 * time.Millisecond)
		}
	}
	if lastErr == nil {
		lastErr = errors.New("云端文件暂不可见")
	}
	return fmt.Errorf("云盘归档文件校验失败 %s: %w", target, lastErr)
}

// cloudDeleteRemoteFile 删除云盘上的版本文件；已不存在也视为成功。
func cloudDeleteRemoteFile(raw fscore.Driver, remotePath string) error {
	if raw == nil || remotePath == "" {
		return nil
	}
	if err := raw.Delete(remotePath); err == nil {
		return nil
	} else {
		// 删除返回错误时区分“本来就不存在”与“仍存在/网络异常”：仍存在则留给下一轮重试。
		if st, serr := raw.Stat(remotePath); serr == nil && st != nil {
			return err
		}
		return nil
	}
}

// cloudRemoveVersionRow 删除一个云端版本记录及其云盘文件；远端删除失败时保留记录供巡检重试。
func cloudRemoveVersionRow(raw fscore.Driver, v *model.FileVersion) error {
	if v == nil {
		return nil
	}
	if err := cloudDeleteRemoteFile(raw, v.RemotePath); err != nil {
		return err
	}
	return model.DB.Delete(&model.FileVersion{}, v.ID).Error
}

// cloudCleanupVersionGroupDirs 当某 FileKey 下已无版本记录时，尝试删除空的 <fileKey> 目录。
func cloudCleanupVersionGroupDirs(raw fscore.Driver, policyID uint, fileKeys map[string]string) {
	for fk, remote := range fileKeys {
		if fk == "" || remote == "" {
			continue
		}
		var cnt int64
		model.DB.Model(&model.FileVersion{}).Where("policy_id = ? AND file_key = ?", policyID, fk).Count(&cnt)
		if cnt > 0 {
			continue
		}
		fkDir := fscore.CloudVersionFileKeyDir(remote)
		if fkDir != "" {
			_ = raw.Delete(fkDir)
		}
	}
}

// pruneCloudVersionsFile 按版本属主用户组的保留策略裁剪同一文件的云端历史版本（先删云盘文件，成功后再删库）。
func pruneCloudVersionsFile(raw fscore.Driver, policyID uint, fileKey string, ownerID uint) {
	if raw == nil || fileKey == "" {
		return
	}
	keep, days := fscore.VersionKeepPolicyOf(ownerID)
	if keep == -1 && days <= 0 {
		return
	}
	var rows []model.FileVersion
	if err := model.DB.Where("policy_id = ? AND file_key = ? AND remote_path <> ''", policyID, fileKey).
		Order("version ASC").Find(&rows).Error; err != nil {
		return
	}
	keys := map[string]string{}
	for i := 0; i < len(rows); i++ {
		del := false
		if keep >= 0 && len(rows)-i > keep {
			del = true
		}
		if days > 0 && time.Since(rows[i].CreatedAt) > time.Duration(days)*24*time.Hour {
			del = true
		}
		if !del {
			continue
		}
		if err := cloudRemoveVersionRow(raw, &rows[i]); err != nil {
			log.Printf("[office-version] 裁剪旧版本失败（保留待重试）policy=%d path=%s v%d: %v", policyID, rows[i].Path, rows[i].Version, err)
			continue
		}
		keys[fileKey] = rows[i].RemotePath
	}
	cloudCleanupVersionGroupDirs(raw, policyID, keys)
}

// cloudArchiveVersion 保存前归档旧文件为一个新版本，并按用户组保留策略裁剪旧版本。
func cloudArchiveVersion(d fscore.Driver, p *model.Policy, vp string, ownerID uint, operatorID uint, operatorFallback string) (*model.FileVersion, error) {
	return cloudArchiveVersionCore(d, p, vp, ownerID, operatorID, operatorFallback, true)
}

// cloudArchiveVersionCore 归档旧文件；prune=false 用于版本恢复场景（需先读取被恢复版本内容，成功后再裁剪，
// 避免保留策略仅保留少量版本时把待恢复版本提前删掉导致恢复失败）。
func cloudArchiveVersionCore(d fscore.Driver, p *model.Policy, vp string, ownerID uint, operatorID uint, operatorFallback string, prune bool) (*model.FileVersion, error) {
	if p == nil || p.Type == "local" || p.Type == "builtin" || d == nil {
		return nil, nil
	}
	raw, real, err := fscore.CloudRawAndReal(d, vp)
	if err != nil {
		return nil, err
	}
	st, serr := raw.Stat(real)
	if serr != nil || st == nil || st.IsDir {
		return nil, nil
	}
	mu := cloudVersionLockKey(p.ID, real)
	mu.Lock()
	defer mu.Unlock()

	// 加锁后重新确认当前文件
	st, serr = raw.Stat(real)
	if serr != nil || st == nil || st.IsDir {
		return nil, nil
	}
	oldSize := st.Size

	// 复用同一文件的 FileKey（重命名/移动后仍跟随）；新文件生成随机 key
	var latest model.FileVersion
	fileKey := ""
	if err := model.DB.Where("policy_id = ? AND path = ? AND remote_path <> ''", p.ID, real).
		Order("version DESC").First(&latest).Error; err == nil && latest.FileKey != "" {
		fileKey = latest.FileKey
	}
	if fileKey == "" {
		fileKey, err = fscore.NewCloudVersionFileKey()
		if err != nil {
			return nil, fmt.Errorf("生成版本标识失败: %w", err)
		}
	}
	var maxVer int
	model.DB.Model(&model.FileVersion{}).Select("COALESCE(MAX(version), 0)").
		Where("policy_id = ? AND file_key = ?", p.ID, fileKey).Scan(&maxVer)
	verNo := maxVer + 1

	if ownerID == 0 {
		ownerID = fscore.CloudVersionOwnerIDOfPath(p, real, operatorID)
	} else {
		// 管理员在用户目录下操作时，优先按真实路径归属目录解析文件属主
		ownerID = fscore.CloudVersionOwnerIDOfPath(p, real, ownerID)
	}
	if ownerID == 0 {
		ownerID = 1
	}
	versionDir := fscore.CloudVersionDirFor(p, ownerID, fileKey, verNo)
	target := path.Join(versionDir, path.Base(real))

	if err := ensureCloudDir(raw, versionDir); err != nil {
		return nil, err
	}
	if err := raw.Copy(real, versionDir); err != nil {
		return nil, fmt.Errorf("云盘服务端复制版本失败: %w", err)
	}
	if err := waitCloudVersionVisible(raw, target, oldSize); err != nil {
		// 清理可能残留的半成品目录（best-effort），避免无主文件占空间
		_ = cloudDeleteRemoteFile(raw, target)
		_ = raw.Delete(versionDir)
		return nil, err
	}

	rec := model.FileVersion{
		UserID:     ownerID,
		PolicyID:   p.ID,
		NodeID:     0,
		Path:       real,
		Version:    verNo,
		Size:       oldSize,
		RemotePath: target,
		FileKey:    fileKey,
		Ext:        strings.TrimPrefix(strings.ToLower(path.Ext(real)), "."),
		Operator:   cloudVersionOperatorName(operatorID, operatorFallback),
		CreatedAt:  time.Now(),
	}
	if err := model.DB.Create(&rec).Error; err != nil {
		// 记录写库失败：尽力删掉刚复制的云盘版本文件，避免孤儿占空间
		_ = cloudDeleteRemoteFile(raw, target)
		_ = raw.Delete(versionDir)
		return nil, fmt.Errorf("写入版本记录失败: %w", err)
	}

	// 按用户组保留策略裁剪（先删远端成功再删库；失败的记录留待巡检重试）
	if prune {
		pruneCloudVersionsFile(raw, p.ID, fileKey, ownerID)
	}
	return &rec, nil
}

// cloudArchiveBeforeOverwrite 在非本地盘覆盖写入前归档旧文件，供文本保存、云端分片上传等通用写路径复用。
// 归档失败只记录日志、不阻断保存；返回归档记录供写入失败或配额回滚时使用。
func cloudArchiveBeforeOverwrite(d fscore.Driver, p *model.Policy, vp string, ownerID, operatorID uint, operatorFallback, logTag string) *model.FileVersion {
	if p == nil || p.Type == "local" || p.Type == "builtin" || d == nil || fscore.MetaOf(d) != nil {
		return nil
	}
	rec, err := cloudArchiveVersion(d, p, vp, ownerID, operatorID, operatorFallback)
	if err != nil {
		log.Printf("[%s-version] 云盘版本归档失败（继续保存）policy=%d path=%s: %v", logTag, p.ID, vp, err)
		return nil
	}
	return rec
}

// cloudRestoreArchivedVersion 配额回滚时把刚归档的旧版本流式写回原路径，不经过本机临时文件。
func cloudRestoreArchivedVersion(d fscore.Driver, p *model.Policy, vp string, rec *model.FileVersion) bool {
	if d == nil || p == nil || rec == nil || rec.RemotePath == "" {
		return false
	}
	raw, real, err := fscore.CloudRawAndReal(d, vp)
	if err != nil {
		log.Printf("[upload-version] 回滚旧文件失败：解析云盘路径 policy=%d path=%s: %v", p.ID, vp, err)
		return false
	}
	rc, err := raw.Open(rec.RemotePath)
	if err != nil {
		log.Printf("[upload-version] 回滚旧文件失败：读取归档版本 policy=%d path=%s v%d: %v", p.ID, vp, rec.Version, err)
		return false
	}
	defer rc.Close()
	if err := raw.CreateFile(real, rc); err != nil {
		log.Printf("[upload-version] 回滚旧文件失败：写回原路径 policy=%d path=%s v%d: %v", p.ID, vp, rec.Version, err)
		return false
	}
	return true
}

// cloudDiscardVersion 丢弃刚归档的单个版本（保存/恢复写回失败时回滚用）；清理失败保留记录供巡检重试。
func cloudDiscardVersion(d fscore.Driver, p *model.Policy, vp string, rec *model.FileVersion) {
	if rec == nil || p == nil {
		return
	}
	raw, _, err := fscore.CloudRawAndReal(d, vp)
	if err != nil {
		raw = d
	}
	if err := cloudRemoveVersionRow(raw, rec); err != nil {
		log.Printf("[office-version] 回滚版本失败（保留待重试）policy=%d id=%d path=%s: %v", p.ID, rec.ID, rec.RemotePath, err)
		return
	}
	if raw != nil && rec.FileKey != "" {
		cloudCleanupVersionGroupDirs(raw, p.ID, map[string]string{rec.FileKey: rec.RemotePath})
	}
}

// cloudCleanupVersionsForPath 在云盘文件/目录被删除、移动覆盖后清理其云端历史版本（精确或目录前缀）。
// 远端删除失败时保留记录，由巡检每 10 分钟重试直到删净，服务器不保留副本。
func cloudCleanupVersionsForPath(d fscore.Driver, p *model.Policy, vp string, isDir bool) {
	if p == nil || p.Type == "local" || p.Type == "builtin" || d == nil {
		return
	}
	raw, real, err := fscore.CloudRawAndReal(d, vp)
	if err != nil {
		return
	}
	rows, err := fscore.CloudVersionsUnderPath(p.ID, real, isDir)
	if err != nil || len(rows) == 0 {
		return
	}
	keys := map[string]string{}
	for i := range rows {
		if err := cloudRemoveVersionRow(raw, &rows[i]); err != nil {
			log.Printf("[office-version] 清理云盘版本失败（保留待重试）policy=%d path=%s v%d: %v", p.ID, rows[i].Path, rows[i].Version, err)
			continue
		}
		if rows[i].FileKey != "" {
			keys[rows[i].FileKey] = rows[i].RemotePath
		}
	}
	cloudCleanupVersionGroupDirs(raw, p.ID, keys)
}

// cloudRenameVersionPaths 云盘文件/目录重命名、移动后同步版本关联路径（版本内容仍在原 FileKey 目录）。
func cloudRenameVersionPaths(d fscore.Driver, p *model.Policy, oldVP, newVP string) {
	if p == nil || p.Type == "local" || p.Type == "builtin" || d == nil {
		return
	}
	_, oldReal, err1 := fscore.CloudRawAndReal(d, oldVP)
	_, newReal, err2 := fscore.CloudRawAndReal(d, newVP)
	if err1 != nil || err2 != nil {
		return
	}
	if _, err := fscore.RenameCloudVersionPaths(p.ID, oldReal, newReal); err != nil {
		log.Printf("[office-version] 更新版本路径失败 policy=%d %s -> %s: %v", p.ID, oldReal, newReal, err)
	}
}

// cloudVersionsForFile 查询云盘文件当前可见的云端历史版本（校验文件存在且非目录）。
func cloudVersionsForFile(d fscore.Driver, policyID uint, vp string) []model.FileVersion {
	if d == nil || policyID == 0 {
		return []model.FileVersion{}
	}
	raw, real, err := fscore.CloudRawAndReal(d, vp)
	if err != nil {
		return []model.FileVersion{}
	}
	if st, serr := raw.Stat(real); serr != nil || st == nil || st.IsDir {
		return []model.FileVersion{}
	}
	vers, lerr := fscore.ListCloudVersions(policyID, real)
	if lerr != nil {
		return []model.FileVersion{}
	}
	for i := range vers {
		vers[i].Path = vp
	}
	if vers == nil {
		vers = []model.FileVersion{}
	}
	return vers
}

// sweepCloudVersions 周期巡检云端历史版本：
// 1) 按用户组保留天数裁剪过期版本；
// 2) 清理源文件已不存在的孤儿版本（例如外部在云盘里直接删除了文件）；
// 3) 重试此前远端删除失败的记录（仅删除成功或确认不存在的记录，失败保留下一轮）。
// 每次巡检只调用云盘 API + 数据库，不落任何本地持久缓存。
func (p *TaskPool) sweepCloudVersions() {
	if p == nil || p.Svc == nil || model.DB == nil {
		return
	}
	svc := p.Svc
	var policies []model.Policy
	if err := model.DB.Where("type NOT IN ?", []string{"local", "builtin"}).Find(&policies).Error; err != nil {
		return
	}
	for i := range policies {
		pol := &policies[i]
		rows, err := fscore.CloudVersionsForPolicy(pol.ID)
		if err != nil || len(rows) == 0 {
			continue
		}
		d, derr := svc.DriverFor(pol, &model.User{Role: "admin"})
		if derr != nil {
			continue
		}
		raw, _, rerr := fscore.CloudRawAndReal(d, "/")
		if rerr != nil {
			continue
		}
		// 按路径分组判断源文件是否存在（避免同文件多版本重复 Stat）
		existsCache := map[string]bool{}
		fileExists := func(p string) bool {
			if v, ok := existsCache[p]; ok {
				return v
			}
			st, serr := raw.Stat(p)
			ok := serr == nil && st != nil && !st.IsDir
			existsCache[p] = ok
			return ok
		}
		// 按文件（FileKey）分组，应用各属主用户组的「保留最近 N 版 + 保留天数」策略，并清理源文件不存在的孤儿版本
		groups := map[string][]*model.FileVersion{}
		for idx := range rows {
			v := &rows[idx]
			gk := v.FileKey
			if gk == "" {
				gk = fmt.Sprintf("row-%d", v.ID)
			}
			groups[gk] = append(groups[gk], v)
		}
		keys := map[string]string{}
		now := time.Now()
		for _, group := range groups {
			sort.Slice(group, func(a, b int) bool { return group[a].Version < group[b].Version })
			ownerID := group[0].UserID
			keep, days := fscore.VersionKeepPolicyOf(ownerID)
			var cutoff time.Time
			if days > 0 {
				cutoff = now.AddDate(0, 0, -days)
			}
			for idx, v := range group {
				del := false
				if keep >= 0 && len(group)-idx > keep {
					del = true
				}
				if days > 0 && v.CreatedAt.Before(cutoff) {
					del = true
				}
				if !del && v.NodeID == 0 && !fileExists(v.Path) {
					// 源文件已不存在（可能被外部删改或其它路径生命周期未覆盖），清理孤儿版本
					del = true
				}
				if !del {
					continue
				}
				if err := cloudRemoveVersionRow(raw, v); err != nil {
					log.Printf("[office-version] 巡检删除版本失败（下轮重试）policy=%d path=%s v%d: %v", pol.ID, v.Path, v.Version, err)
					continue
				}
				if v.FileKey != "" {
					keys[v.FileKey] = v.RemotePath
				}
			}
		}
		cloudCleanupVersionGroupDirs(raw, pol.ID, keys)
	}
}

// cloudRestoreFileVersion 恢复云盘文件到指定历史版本：
// 恢复前先校验配额，将当前文件经云盘服务端 Copy 归档为一个新版本，再把选中的历史版本流式写回原路径
// （阿里云盘读走一次性 cloud_tmp，Close 即删；百度网盘直接 HTTP Range 流，不落本机缓存）。
// 任意一步失败都会回滚已提交配额，并尽力删除刚归档的新版本记录/文件；远端清理失败保留记录供巡检重试。
func cloudRestoreFileVersion(c *gin.Context, x ctx3, pol *model.Policy, d fscore.Driver, vp string, version int) {
	raw, real, err := fscore.CloudRawAndReal(d, vp)
	if err != nil {
		dto.Fail(c, 500, "驱动错误")
		return
	}
	cur, serr := raw.Stat(real)
	if serr != nil || cur == nil || cur.IsDir {
		dto.Fail(c, 404, "文件不存在")
		return
	}
	var ver model.FileVersion
	if err := model.DB.Where("policy_id = ? AND path = ? AND remote_path <> '' AND version = ?", pol.ID, real, version).
		First(&ver).Error; err != nil || ver.RemotePath == "" {
		dto.Fail(c, 404, "版本不存在")
		return
	}
	delta := ver.Size - cur.Size
	if delta > 0 {
		if !checkQuota(c, x, pol.ID, delta) {
			return
		}
	}
	quotaCommitted := false
	if delta > 0 {
		ok, msg := commitQuotaCore(x, x.user, pol.ID, delta)
		if !ok {
			dto.Fail(c, 403, msg)
			return
		}
		quotaCommitted = true
	}
	rollbackQuota := func() {
		if quotaCommitted {
			adjustPolicyUsage(x.user.ID, pol.ID, -delta)
			quotaCommitted = false
		}
	}
	// 恢复前禁止该文件旧编辑器的延迟保存回调覆盖恢复结果
	blockOfficeActiveKeys(cbKeyLocal(pol.ID, vp), docKeyFor(pol.ID, vp, cur.ModTime))

	var beforeMax int
	model.DB.Model(&model.FileVersion{}).Select("COALESCE(MAX(version), 0)").
		Where("policy_id = ? AND path = ? AND remote_path <> ''", pol.ID, real).Scan(&beforeMax)

	// 先将当前内容归档为新版本（失败中止恢复）；此时暂不裁剪，防止待恢复版本被提前删除
	archived, aerr := cloudArchiveVersionCore(d, pol, vp, x.user.ID, x.user.ID, x.user.Username, false)
	if aerr != nil {
		rollbackQuota()
		dto.Fail(c, 400, "恢复失败：归档当前版本失败："+aerr.Error())
		return
	}
	if archived == nil {
		rollbackQuota()
		dto.Fail(c, 409, "恢复失败：当前文件状态已变化，请刷新后重试")
		return
	}

	// 流式读取历史版本并覆盖写回当前路径（不落持久本地副本）
	werr := func() error {
		rc, oerr := raw.Open(ver.RemotePath)
		if oerr != nil {
			return fmt.Errorf("历史版本文件已丢失: %w", oerr)
		}
		defer rc.Close()
		return d.CreateFile(vp, rc)
	}()
	if werr != nil {
		cloudDiscardVersion(d, pol, vp, archived)
		rollbackQuota()
		log.Printf("[office-version] 云端版本恢复写回失败 policy=%d path=%s v%d: %v", pol.ID, vp, version, werr)
		dto.Fail(c, 400, "恢复失败："+werr.Error())
		return
	}

	if delta < 0 {
		adjustPolicyUsage(x.user.ID, pol.ID, delta)
	}
	touchPolicyUsage(pol.ID)
	// 恢复成功后按用户组保留策略裁剪历史版本（先删云盘文件，成功再删库）
	if archived != nil {
		pruneCloudVersionsFile(raw, pol.ID, archived.FileKey, archived.UserID)
	}
	emitFileEvent(middleware.CurrentUser(c), "file.restore", pol.ID, vp, webhookBase(vp), map[string]interface{}{"version": ver.Version})

	versions, _ := fscore.ListCloudVersions(pol.ID, real)
	if versions == nil {
		versions = []model.FileVersion{}
	}
	archivedVersion := 0
	for i := range versions {
		versions[i].Path = vp
		if i == 0 && archived != nil && versions[i].Version > beforeMax {
			archivedVersion = versions[i].Version
		}
	}
	latest := 0
	if len(versions) > 0 {
		latest = versions[0].Version
	}
	dto.OK(c, gin.H{
		"version": ver.Version, "path": vp,
		"archivedVersion": archivedVersion,
		"latestVersion":   latest,
		"versions":        versions,
	})
}

// cloudDownloadFileVersion 下载云盘文件指定历史版本（直接从云盘流式读取，服务器不保留副本）。
func cloudDownloadFileVersion(c *gin.Context, x ctx3, pol *model.Policy, d fscore.Driver, vp string, version int) {
	raw, real, err := fscore.CloudRawAndReal(d, vp)
	if err != nil {
		dto.Fail(c, 404, "版本不存在")
		return
	}
	var ver model.FileVersion
	if err := model.DB.Where("policy_id = ? AND path = ? AND remote_path <> '' AND version = ?", pol.ID, real, version).
		First(&ver).Error; err != nil || ver.RemotePath == "" {
		dto.Fail(c, 404, "版本不存在")
		return
	}
	rc, oerr := raw.Open(ver.RemotePath)
	if oerr != nil {
		dto.Fail(c, 404, "版本文件已丢失")
		return
	}
	defer rc.Close()
	var speed int64
	if x.group != nil {
		speed = x.group.DownloadSpeedKB
	}
	serveSafeContent(c, baseOf(vp), ver.CreatedAt, wrapThrottle(rc, speed), true)
}
