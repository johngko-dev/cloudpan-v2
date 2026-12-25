//go:build !windows

package appstore

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

func pluginExecutableName() string { return "plugin" }

func pluginProcessEnv(dataDir string) []string {
	return []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "HOME=" + dataDir, "TMPDIR=" + dataDir}
}

func pluginProbeEnv(tmpDir string) []string {
	return []string{"PATH=/usr/bin:/bin", "HOME=" + tmpDir, "TMPDIR=" + tmpDir}
}

func pluginSysProcAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }

// stalePluginCommandMatches 校验 PID 对应的进程确为目标插件（Linux 读 /proc，macOS 无 /proc 时回退 ps）。
func stalePluginCommandMatches(pid int, id string) bool {
	line := ""
	if raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid)); err == nil {
		line = strings.ReplaceAll(string(raw), "\x00", " ")
	} else {
		out, perr := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "command=").Output()
		if perr != nil {
			return false
		}
		line = string(out)
	}
	return strings.Contains(line, "/apps/"+id+"/") && strings.Contains(line, "--app-id "+id)
}

func pluginKillProc(p *pluginProc) {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return
	}
	if err := syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL); err != nil {
		_ = p.cmd.Process.Kill()
	}
}
