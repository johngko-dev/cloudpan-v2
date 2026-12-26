//go:build !windows

package updater

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// SpawnRunner 把当前可执行文件复制为独立 runner 副本并以脱离服务 cgroup 的方式启动。
// systemd 宿主机优先用 systemd-run 临时单元，避免 systemctl stop cloudpan.service 杀死 runner；
// 非 systemd / macOS / 普通用户回退为 setsid 新会话进程。
func SpawnRunner(exePath, dataDir string, job *Job) error {
	updDir := UpdateDir(dataDir)
	_ = os.MkdirAll(filepath.Join(updDir, "logs"), 0o755)
	// 清理旧 runner 副本（正在运行的副本在 Unix 可继续执行，删除目录项无影响）
	if old, err := filepath.Glob(filepath.Join(updDir, "runner-*")); err == nil {
		for _, p := range old {
			if p != filepath.Join(updDir, "runner-"+job.ID) {
				_ = os.Remove(p)
			}
		}
	}
	runnerPath := filepath.Join(updDir, "runner-"+job.ID)
	if err := copyFile(exePath, runnerPath, 0o755); err != nil {
		return fmt.Errorf("准备独立更新进程失败: %w", err)
	}
	_ = os.Chmod(runnerPath, 0o755)
	jobPath := JobPath(dataDir, job.ID)
	jobFile, err := os.Create(jobPath)
	if err != nil {
		return err
	}
	data, _ := jsonMarshal(job)
	if _, err := jobFile.Write(data); err != nil {
		_ = jobFile.Close()
		return err
	}
	_ = jobFile.Close()

	if os.Geteuid() == 0 && fileExists("/run/systemd/system") {
		if sr, err := exec.LookPath("systemd-run"); err == nil {
			unit := "cloudpan-update-" + job.ID
			cmd := exec.Command(sr, "--unit="+unit, "--collect", "--quiet", "--property=Type=exec", runnerPath, "update-run", jobPath)
			if out, err := cmd.CombinedOutput(); err == nil {
				return nil
			} else {
				_ = os.Remove(jobPath)
				return fmt.Errorf("启动独立更新进程（systemd-run）失败: %v %s", err, string(out))
			}
		}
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
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		_ = os.Remove(jobPath)
		return fmt.Errorf("启动独立更新进程失败: %w", err)
	}
	_ = cmd.Process.Release()
	return nil
}
