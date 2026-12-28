package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"cloudpan/internal/handler"
	"cloudpan/internal/model"
	"cloudpan/internal/updater"
)

// runUpgradeCLI 是 cloudpanctl upgrade / upgrade.sh / upgrade.ps1 的统一入口：
// 与管理台在线更新共用 updater 引擎（版本筛选、SHA256 校验、二进制/源码模式、回滚、健康检查）。
func runUpgradeCLI(args []string) int {
	version := ""
	proxy := strings.TrimSpace(os.Getenv("CP_UPDATE_PROXY"))
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--version":
			if i+1 < len(args) {
				version = args[i+1]
				i++
			}
		case "--proxy":
			if i+1 < len(args) {
				proxy = args[i+1]
				i++
			}
		case "-h", "--help":
			fmt.Println("用法: cloudpan upgrade [--version vX.Y.Z] [--proxy <下载代理前缀>]")
			return 0
		default:
			if strings.HasPrefix(args[i], "--version=") {
				version = strings.TrimPrefix(args[i], "--version=")
			} else if strings.HasPrefix(args[i], "--proxy=") {
				proxy = strings.TrimPrefix(args[i], "--proxy=")
			}
		}
	}
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "无法定位当前程序:", err)
		return 1
	}
	root := updater.RootForExecutable(exe)
	updater.LoadEnvLocal(root)
	if updater.OfficialEdition() {
		fmt.Fprintln(os.Stderr, "[upgrade] 官方母程序（CP_EDITION=official）不提供系统更新，请由作者使用私有 ./start.sh build && ./start.sh restart 发布")
		return 1
	}
	dep, err := updater.DetectDeployment(exe, "", "")
	if err != nil {
		fmt.Fprintln(os.Stderr, "识别部署形态失败:", err)
		return 1
	}
	if err := updater.Preflight(dep); err != nil {
		fmt.Fprintln(os.Stderr, "[upgrade] 更新前预检失败:", err)
		return 1
	}
	// 复用管理台保存的 update_proxy（下载代理前缀）；命令行参数/环境变量优先
	if proxy == "" {
		model.InitDB(dep.DataDir)
		var row model.SiteSetting
		if err := model.DB.Where("`key` = ?", "update_proxy").First(&row).Error; err == nil {
			proxy = strings.TrimSpace(handler.OpenSecretSetting(row.Value))
		}
	}
	current := handler.Version
	rel, err := updater.ResolveRelease(context.Background(), current, version, dep.Mode, runtime.GOOS, runtime.GOARCH, proxy)
	if errors.Is(err, updater.ErrNoUpdate) {
		fmt.Printf("[upgrade] 当前 %s 已是最新版本，无需更新\n", current)
		return 0
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "[upgrade] 检查更新失败:", err)
		return 1
	}
	dataDir := dep.DataDir
	if err := updater.ReleaseLockIfIdle(dataDir); err != nil {
		fmt.Fprintln(os.Stderr, "[upgrade] 更新失败:", err)
		return 1
	}
	jobID := fmt.Sprintf("cli-%d", time.Now().UnixNano())
	if err := updater.AcquireLock(dataDir, jobID); err != nil {
		fmt.Fprintln(os.Stderr, "[upgrade] 更新失败:", err)
		return 1
	}
	logRow := model.UpdateLog{From: current, To: rel.Tag, URL: rel.HTMLURL, Mode: dep.Mode, Status: "running"}
	if err := model.DB.Create(&logRow).Error; err != nil {
		updater.ReleaseLock(dataDir, jobID)
		fmt.Fprintln(os.Stderr, "[upgrade] 写入更新记录失败")
		return 1
	}
	job := &updater.Job{
		ID: jobID, From: current, Tag: rel.Tag, Version: rel.Version, Mode: dep.Mode,
		OS: runtime.GOOS, Arch: runtime.GOARCH,
		Root: dep.Root, WorkDir: dep.WorkDir, BinaryPath: dep.BinaryPath, CtlPath: dep.CtlPath,
		DataDir: dataDir, UpdateDir: updater.UpdateDir(dataDir), Port: dep.Port,
		AssetName: rel.AssetName, AssetURL: rel.AssetURL, SumsURL: rel.SumsURL,
		LogPath: updater.UpdateDir(dataDir) + "/logs/update-" + jobID + ".log",
		LogID:   logRow.ID,
	}
	st := updater.StateFromJob(job)
	if err := updater.SaveState(dataDir, &st); err != nil {
		updater.ReleaseLock(dataDir, jobID)
		fmt.Fprintln(os.Stderr, "[upgrade] 写入更新状态失败:", err)
		return 1
	}
	fmt.Printf("[upgrade] 开始更新：%s → %s（模式：%s）\n", current, rel.Tag, dep.Mode)
	if err := updater.SpawnRunner(exe, dataDir, job); err != nil {
		updater.ReleaseLock(dataDir, jobID)
		_ = model.DB.Model(&model.UpdateLog{}).Where("id = ?", logRow.ID).Updates(map[string]any{"status": "failed", "error": err.Error()}).Error
		fmt.Fprintln(os.Stderr, "[upgrade] 启动更新进程失败:", err)
		return 1
	}
	if runtime.GOOS == "windows" {
		fmt.Printf("[upgrade] 后台更新已启动，稍后可用 cloudpanctl status 或管理台查看进度；日志：%s\n", job.LogPath)
		return 0
	}
	// Unix：等待 runner 完成并打印进度（runner 独立会话，不会因服务停止被终止）
	lastMsg := ""
	deadline := time.Now().Add(30 * time.Minute)
	for time.Now().Before(deadline) {
		cur := updater.LoadState(dataDir)
		if cur.ID == jobID && cur.Status != "" {
			if cur.Msg != lastMsg && cur.Msg != "" {
				fmt.Printf("[upgrade] %s\n", cur.Msg)
				lastMsg = cur.Msg
			}
			if !updater.IsActiveStatus(cur.Status) {
				switch cur.Status {
				case updater.StatusSuccess:
					updater.SyncLogFromState(dataDir)
					fmt.Printf("[upgrade] 已升级到 %s\n", cur.Target)
					_ = os.Remove(updater.JobPath(dataDir, jobID))
					return 0
				default:
					updater.SyncLogFromState(dataDir)
					fmt.Fprintf(os.Stderr, "[upgrade] 更新未成功（%s）：%s\n日志：%s\n", cur.Status, cur.Error, job.LogPath)
					return 1
				}
			}
		}
		time.Sleep(time.Second)
	}
	fmt.Fprintln(os.Stderr, "[upgrade] 等待更新完成超时，请查看日志：", job.LogPath)
	return 1
}
