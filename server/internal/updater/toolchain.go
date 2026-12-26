package updater

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// ToolInfo 单个构建工具的检测结果
type ToolInfo struct {
	OK      bool   `json:"ok"`
	Version string `json:"version"`
	Path    string `json:"path"`
	Min     string `json:"min"`
	Error   string `json:"error,omitempty"`
}

// Toolchain 源码版更新所需工具链检测结果
type Toolchain struct {
	OK      bool     `json:"ok"`
	Go      ToolInfo `json:"go"`
	Node    ToolInfo `json:"node"`
	Npm     ToolInfo `json:"npm"`
	Missing []string `json:"missing,omitempty"`
}

const minGoVersion = "1.27.0"
const minNodeVersion = "18.0.0"

var verNumRe = regexp.MustCompile(`(\d+)\.(\d+)(?:\.(\d+))?`)

func toolSearchDirs() []string {
	dirs := filepath.SplitList(os.Getenv("PATH"))
	if runtime.GOOS == "windows" {
		dirs = append(dirs,
			`C:\Program Files\Go\bin`,
			`C:\Program Files\nodejs`,
			filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Go", "bin"),
			filepath.Join(os.Getenv("APPDATA"), "npm"),
		)
	} else {
		home, _ := os.UserHomeDir()
		dirs = append(dirs, "/usr/local/go/bin", "/opt/go/bin", "/opt/homebrew/bin", "/usr/local/bin")
		for _, pat := range []string{"/opt/nodejs/*/bin", "/www/server/nodejs/*/bin", filepath.Join(home, ".nvm/versions/node/*/bin")} {
			if m, _ := filepath.Glob(pat); len(m) > 0 {
				dirs = append(dirs, m...)
			}
		}
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(dirs))
	for _, d := range dirs {
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	return out
}

func findTool(name string) string {
	cands := []string{name}
	if runtime.GOOS == "windows" {
		cands = []string{name + ".exe", name + ".cmd", name + ".bat", name}
	}
	for _, d := range toolSearchDirs() {
		for _, c := range cands {
			p := filepath.Join(d, c)
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				return p
			}
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return ""
}

func parseVersionParts(s string) []int {
	m := verNumRe.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	parts := make([]int, 0, 3)
	for i := 1; i <= 3; i++ {
		n := 0
		if m[i] != "" {
			n, _ = strconv.Atoi(m[i])
		}
		parts = append(parts, n)
	}
	return parts
}

func versionAtLeast(got, min string) bool {
	g := parseVersionParts(got)
	r := parseVersionParts(min)
	if g == nil || r == nil {
		return false
	}
	for i := 0; i < 3; i++ {
		if g[i] != r[i] {
			return g[i] > r[i]
		}
	}
	return true
}

func probeTool(name, versionArg, min, dir string, extraArgs ...string) ToolInfo {
	ti := ToolInfo{Min: min}
	p := findTool(name)
	if p == "" {
		ti.Error = "未找到 " + name + " 命令"
		return ti
	}
	ti.Path = p
	args := append(extraArgs, versionArg)
	cmd := exec.Command(p, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		ti.Error = fmt.Sprintf("执行 %s %s 失败: %v", name, versionArg, err)
		return ti
	}
	// 取输出中第一个版本号（go version go1.27.0 ... / v26.15.1）
	line := text
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		line = text[:i]
	}
	ti.Version = strings.TrimSpace(line)
	if min != "" {
		if !versionAtLeast(line, min) {
			ti.Error = fmt.Sprintf("%s 版本过低（当前 %s，需要 >= %s）", name, strings.TrimSpace(line), min)
			return ti
		}
	}
	ti.OK = true
	return ti
}

// CheckToolchain 检测源码版构建所需 Go / Node / npm（与管理台检查更新、CLI 升级及 runner 共用）。
// root 为安装根目录：Go 在含 go.mod 的 server/ 目录下探测，使 GOTOOLCHAIN=auto 能按 go.mod 自动切换到所需版本，
// 与 build.sh / 实际构建过程一致（避免把系统自带旧 go 误判为不满足）。
func CheckToolchain(root string) Toolchain {
	tc := Toolchain{}
	goDir := ""
	if root != "" {
		if d := filepath.Join(root, "server"); fileExists(filepath.Join(d, "go.mod")) {
			goDir = d
		}
	}
	tc.Go = probeTool("go", "version", minGoVersion, goDir)
	tc.Node = probeTool("node", "--version", minNodeVersion, "")
	tc.Npm = probeTool("npm", "--version", "", "")
	for _, item := range []struct {
		name string
		info ToolInfo
	}{{"go", tc.Go}, {"node", tc.Node}, {"npm", tc.Npm}} {
		if !item.info.OK {
			msg := item.name + ": " + item.info.Error
			tc.Missing = append(tc.Missing, msg)
		}
	}
	tc.OK = len(tc.Missing) == 0
	return tc
}

// CheckWritable 检查安装根目录与数据更新目录是否可写（更新前预检，避免下载/构建完成后才失败）。
func CheckWritable(root, dataDir string) error {
	dirs := []string{root, filepath.Join(dataDir, "update")}
	for _, d := range dirs {
		if strings.TrimSpace(d) == "" {
			continue
		}
		if err := os.MkdirAll(d, 0o755); err != nil {
			return fmt.Errorf("目录不可创建或不可写: %s（%v）", d, err)
		}
		f, err := os.CreateTemp(d, ".cp-write-test-*")
		if err != nil {
			return fmt.Errorf("目录不可写: %s（请检查运行用户权限）", d)
		}
		name := f.Name()
		_ = f.Close()
		_ = os.Remove(name)
	}
	return nil
}

// Preflight 更新前预检：可写检查 + 源码版工具链检查。
func Preflight(dep Deployment) error {
	if err := CheckWritable(dep.Root, dep.DataDir); err != nil {
		return err
	}
	if dep.Mode == ModeSource {
		tc := CheckToolchain(dep.Root)
		if !tc.OK {
			return fmt.Errorf("当前主机缺少源码版更新所需构建工具：%s。请先安装后重试（需要 Go >= %s、Node.js >= %s、npm）", strings.Join(tc.Missing, "；"), minGoVersion, minNodeVersion)
		}
	}
	return nil
}
