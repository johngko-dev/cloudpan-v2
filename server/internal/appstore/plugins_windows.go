//go:build windows

package appstore

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

func pluginExecutableName() string { return "plugin.exe" }

func pluginProcessEnv(dataDir string) []string {
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + dataDir,
		"USERPROFILE=" + dataDir,
		"TEMP=" + dataDir,
		"TMP=" + dataDir,
	}
	if sr := os.Getenv("SystemRoot"); sr != "" {
		env = append(env, "SystemRoot="+sr)
	}
	if sc := os.Getenv("SystemDrive"); sc != "" {
		env = append(env, "SystemDrive="+sc)
	}
	return env
}

func pluginProbeEnv(tmpDir string) []string {
	return []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + tmpDir,
		"USERPROFILE=" + tmpDir,
		"TEMP=" + tmpDir,
		"TMP=" + tmpDir,
		"SystemRoot=" + os.Getenv("SystemRoot"),
		"SystemDrive=" + os.Getenv("SystemDrive"),
	}
}

func pluginSysProcAttr() *syscall.SysProcAttr { return nil }

// stalePluginCommandMatches 在 Windows 上通过进程镜像路径确认 PID 仍指向 apps/<id>/ 下的插件。
func stalePluginCommandMatches(pid int, id string) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return false
	}
	p := strings.ToLower(filepath.Clean(windows.UTF16ToString(buf[:size])))
	marker := strings.ToLower(string(filepath.Separator) + "apps" + string(filepath.Separator) + id + string(filepath.Separator))
	return strings.Contains(p, marker) && strings.HasSuffix(p, "plugin.exe")
}

func pluginKillProc(p *pluginProc) {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return
	}
	_ = p.cmd.Process.Kill()
}
