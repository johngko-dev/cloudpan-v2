package handler

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"cloudpan/internal/dto"
	"cloudpan/internal/middleware"
	"cloudpan/internal/model"
	"cloudpan/internal/updater"
)

// Version 构建时注入：go build -ldflags "-X cloudpan/internal/handler.Version=<ver>"；
// 未注入时为 dev（本地构建）
var Version = "dev"

// ---- 系统版本更新（仅公开免费版；官方母程序 yun.johngko.com 不注册、不执行）----
//
// 更新统一由 internal/updater 引擎执行：
//   - 固定公开核心仓库 johngko-dev/cloudpan-v2 的 vX.Y.Z 核心 Release；
//   - 按 cloudpan.meta 区分二进制版（下载平台包）与源码版（下载源码包并本地构建）；
//   - 下载后校验 SHA256SUMS；独立 runner 停服务→备份→替换/重建→启动→健康检查，失败自动回滚；
//   - 状态持久化在 <CP_DATA>/update/state.json，服务重启后仍能查询与补记更新历史。

type UpdateHandler struct{ Site *SiteHandler }

func (h *UpdateHandler) guard(c *gin.Context) bool {
	if h.Site == nil || h.Site.Cfg == nil || h.Site.Cfg.IsOfficial() {
		dto.Fail(c, 403, "当前版本不提供在线系统更新，请通过官方发布渠道维护")
		return false
	}
	return true
}

func (h *UpdateHandler) deployment() (updater.Deployment, error) {
	return updater.DetectDeployment("", h.Site.Cfg.DataDir, h.Site.Cfg.Port)
}

func updateProxy() string {
	return strings.TrimSpace(openSecret(GetSiteSettings()["update_proxy"]))
}

// Check 检查可用更新（不下载）。
func (h *UpdateHandler) Check(c *gin.Context) {
	if !h.guard(c) {
		return
	}
	dep, err := h.deployment()
	if err != nil {
		dto.Fail(c, 500, "识别部署形态失败："+err.Error())
		return
	}
	st := updater.RecoverStaleState(h.Site.Cfg.DataDir)
	busy := updater.IsActiveStatus(st.Status)
	rel, err := updater.LatestInfo(c.Request.Context(), dep.Mode, runtime.GOOS, runtime.GOARCH, updateProxy())
	if err != nil {
		dto.Fail(c, 502, "检查更新失败："+err.Error())
		return
	}
	hasUpdate := updater.CompareVersion(rel.Version, Version) > 0
	canUpdate := hasUpdate
	writable := true
	var blockReasons []string
	if werr := updater.CheckWritable(dep.Root, dep.DataDir); werr != nil {
		writable = false
		canUpdate = false
		blockReasons = append(blockReasons, werr.Error())
	}
	var tc *updater.Toolchain
	if dep.Mode == updater.ModeSource {
		t := updater.CheckToolchain(dep.Root)
		tc = &t
		if !t.OK {
			canUpdate = false
			blockReasons = append(blockReasons, t.Missing...)
		}
	}
	dto.OK(c, gin.H{
		"current":      Version,
		"latest":       rel.Version,
		"hasUpdate":    hasUpdate,
		"canUpdate":    canUpdate,
		"writable":     writable,
		"root":         dep.Root,
		"toolchain":    tc,
		"blockReasons": blockReasons,
		"checkedAt":    time.Now().Unix(),
		"busy":         busy,
		"mode":         dep.Mode,
		"release": gin.H{
			"tag": rel.Tag, "version": rel.Version, "name": rel.Name, "notes": rel.Notes,
			"url": rel.HTMLURL, "size": rel.Size, "asset": rel.AssetName,
		},
	})
}

// Status 当前更新状态（前端定时轮询；状态来自持久化文件，服务重启后仍可查询）。
func (h *UpdateHandler) Status(c *gin.Context) {
	if !h.guard(c) {
		return
	}
	dataDir := h.Site.Cfg.DataDir
	st := updater.RecoverStaleState(dataDir)
	updater.SyncLogFromState(dataDir)
	target := st.Target
	if target == "" {
		target = st.Version
	}
	status := st.Status
	if status == "" {
		status = updater.StatusIdle
	}
	mode := st.Mode
	if mode == "" {
		if dep, derr := h.deployment(); derr == nil {
			mode = dep.Mode
		}
	}
	dto.OK(c, gin.H{
		"current":  Version,
		"status":   status,
		"progress": st.Progress,
		"received": st.Received,
		"total":    st.Total,
		"speed":    st.Speed,
		"target":   target,
		"msg":      st.Msg,
		"error":    st.Error,
		"started":  st.StartedAt,
		"finished": st.FinishedAt,
		"from":     st.From,
		"mode":     mode,
		"busy":     updater.IsActiveStatus(status),
	})
}

// History 更新记录
func (h *UpdateHandler) History(c *gin.Context) {
	if !h.guard(c) {
		return
	}
	updater.SyncLogFromState(h.Site.Cfg.DataDir)
	var items []model.UpdateLog
	model.DB.Order("id DESC").Limit(50).Find(&items)
	dto.OK(c, items)
}

// Start 创建持久化更新任务并拉起独立 runner，立即返回；实际下载/构建/切换由 runner 执行。
func (h *UpdateHandler) Start(c *gin.Context) {
	if !h.guard(c) {
		return
	}
	var in struct {
		Version string `json:"version"`
	}
	_ = c.ShouldBindJSON(&in)
	dataDir := h.Site.Cfg.DataDir
	if err := updater.ReleaseLockIfIdle(dataDir); err != nil {
		dto.Fail(c, 409, err.Error())
		return
	}
	if busy, _ := updater.Busy(dataDir); busy {
		dto.Fail(c, 409, "已有更新任务正在进行")
		return
	}
	dep, err := h.deployment()
	if err != nil {
		dto.Fail(c, 500, "识别部署形态失败："+err.Error())
		return
	}
	if err := updater.Preflight(dep); err != nil {
		dto.Fail(c, 400, "更新前预检失败："+err.Error())
		return
	}
	rel, err := updater.ResolveRelease(c.Request.Context(), Version, strings.TrimSpace(in.Version), dep.Mode, runtime.GOOS, runtime.GOARCH, updateProxy())
	if errors.Is(err, updater.ErrNoUpdate) {
		dto.Fail(c, 400, "当前已是最新版本")
		return
	}
	if err != nil {
		dto.Fail(c, 502, "获取更新失败："+err.Error())
		return
	}
	jobID := newUpdateJobID()
	dataDir = dep.DataDir
	if err := updater.AcquireLock(dataDir, jobID); err != nil {
		dto.Fail(c, 409, err.Error())
		return
	}
	logRow := model.UpdateLog{From: Version, To: rel.Tag, URL: rel.HTMLURL, Mode: dep.Mode, Status: "running"}
	if err := model.DB.Create(&logRow).Error; err != nil {
		updater.ReleaseLock(dataDir, jobID)
		dto.Fail(c, 500, "写入更新记录失败")
		return
	}
	job := &updater.Job{
		ID: jobID, From: Version, Tag: rel.Tag, Version: rel.Version, Mode: dep.Mode,
		OS: runtime.GOOS, Arch: runtime.GOARCH,
		Root: dep.Root, WorkDir: dep.WorkDir, BinaryPath: dep.BinaryPath, CtlPath: dep.CtlPath,
		DataDir: dataDir, UpdateDir: updater.UpdateDir(dataDir), Port: dep.Port,
		AssetName: rel.AssetName, AssetURL: rel.AssetURL, SumsURL: rel.SumsURL,
		LogPath: filepath.Join(updater.UpdateDir(dataDir), "logs", "update-"+jobID+".log"),
		LogID:   logRow.ID,
	}
	st := updater.StateFromJob(job)
	if err := updater.SaveState(dataDir, &st); err != nil {
		updater.ReleaseLock(dataDir, jobID)
		model.DB.Model(&logRow).Updates(map[string]any{"status": "failed", "error": "写入更新状态失败"})
		dto.Fail(c, 500, "写入更新状态失败")
		return
	}
	exe, err := os.Executable()
	if err != nil {
		updater.ReleaseLock(dataDir, jobID)
		model.DB.Model(&logRow).Updates(map[string]any{"status": "failed", "error": "无法定位当前程序"})
		dto.Fail(c, 500, "无法定位当前程序")
		return
	}
	if err := updater.SpawnRunner(exe, dataDir, job); err != nil {
		updater.ReleaseLock(dataDir, jobID)
		st.Status = updater.StatusFailed
		st.Error = err.Error()
		st.Msg = err.Error()
		st.FinishedAt = time.Now().Unix()
		_ = updater.SaveState(dataDir, &st)
		model.DB.Model(&logRow).Updates(map[string]any{"status": "failed", "error": truncate(err.Error(), 500)})
		dto.Fail(c, 500, "启动更新失败："+err.Error())
		return
	}
	middleware.Audit(c, "update", "开始更新 → "+rel.Tag)
	dto.OK(c, gin.H{"started": true, "target": rel.Tag, "mode": dep.Mode})
}

func newUpdateJobID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s-%s", time.Now().Format("20060102-150405"), hex.EncodeToString(b[:]))
}

// truncate 更新日志摘要截断（旧更新器沿用）
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
