//go:build windows

package updater

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// SpawnRunner Windows 下把当前 exe 复制为独立进程副本再启动：
// 这样 cloudpanctl.ps1 stop 只会结束安装目录的 cloudpan.exe，不会误杀更新器本身。
func SpawnRunner(exePath, dataDir string, job *Job) error {
	updDir := UpdateDir(dataDir)
	_ = os.MkdirAll(filepath.Join(updDir, "logs"), 0o755)
	if old, err := filepath.Glob(filepath.Join(updDir, "cp-updater-*.exe")); err == nil {
		for _, p := range old {
			_ = os.Remove(p)
		}
	}
	runnerPath := filepath.Join(updDir, "cp-updater-"+job.ID+".exe")
	if err := copyFile(exePath, runnerPath, 0o755); err != nil {
		return fmt.Errorf("准备独立更新进程失败: %w", err)
	}
	jobPath := JobPath(dataDir, job.ID)
	data, err := json.Marshal(job)
	if err != nil {
		return err
	}
	if err := os.WriteFile(jobPath, data, 0o644); err != nil {
		return err
	}
	logPath := filepath.Join(updDir, "logs", "runner-"+job.ID+".log")
	lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer lf.Close()
	cmd := exec.Command(runnerPath, "update-run", jobPath)
	cmd.Dir = updDir
	cmd.Stdout = lf
	cmd.Stderr = lf
	cmd.Stdin = nil
	// DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP | CREATE_NO_WINDOW
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000008 | 0x00000200 | 0x08000000, HideWindow: true}
	if err := cmd.Start(); err != nil {
		_ = os.Remove(jobPath)
		return fmt.Errorf("启动独立更新进程失败: %w", err)
	}
	_ = cmd.Process.Release()
	return nil
}
