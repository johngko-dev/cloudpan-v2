// Package updater 实现 CloudPan 公开免费版的系统更新引擎（管理台在线更新与 cloudpanctl upgrade 共用）。
//
// 设计要点：
//   - 只认公开核心仓库 johngko-dev/cloudpan-v2 的 vX.Y.Z 核心 Release，避开仓库内其它产品 Release；
//   - 从 cloudpan.meta 识别部署形态：binary（二进制包）或 source（源码包，本地构建）；
//   - 下载后必须通过 SHA256SUMS 校验；应用前停服务、备份、替换/重建、启动、健康检查，失败自动回滚；
//   - 真正执行更新的 runner 由独立进程（systemd-run / setsid / Windows 独立进程）运行，
//     不依附 cloudpan 服务 cgroup，避免 systemctl stop 把自己杀掉；
//   - 进度与结果持久化到 <CP_DATA>/update/state.json，服务重启后仍可查询与补写更新记录。
package updater

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultRepo = "johngko-dev/cloudpan-v2"

	ModeBinary = "binary"
	ModeSource = "source"

	StatusIdle        = "idle"
	StatusDownloading = "downloading"
	StatusBuilding    = "building"
	StatusApplying    = "applying"
	StatusHealthcheck = "healthcheck"
	StatusSuccess     = "success"
	StatusFailed      = "failed"
	StatusRolledBack  = "rolled_back"
)

// Active 表示更新任务尚未结束的状态
func IsActiveStatus(s string) bool {
	switch s {
	case StatusDownloading, StatusBuilding, StatusApplying, StatusHealthcheck:
		return true
	}
	return false
}

// Deployment 当前运行实例的安装信息
type Deployment struct {
	Mode       string `json:"mode"`       // binary | source
	Root       string `json:"root"`       // 安装根目录（env.local / cloudpan.meta 所在目录）
	WorkDir    string `json:"workDir"`    // 服务进程工作目录
	BinaryPath string `json:"binaryPath"` // 实际可执行文件
	CtlPath    string `json:"ctlPath"`    // cloudpanctl / cloudpanctl.ps1
	DataDir    string `json:"dataDir"`
	Port       string `json:"port"`
}

// ReleaseAsset GitHub Release 资产
type ReleaseAsset struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	URL  string `json:"browser_download_url"`
}

// ReleaseInfo 核心版本信息
type ReleaseInfo struct {
	Tag         string `json:"tag"`
	Version     string `json:"version"` // 不带 v
	Name        string `json:"name"`
	Notes       string `json:"notes"`
	PublishedAt string `json:"publishedAt"`
	HTMLURL     string `json:"htmlUrl"`
	AssetName   string `json:"assetName"`
	AssetURL    string `json:"assetUrl"`
	SumsURL     string `json:"sumsUrl"`
	Size        int64  `json:"size"`
}

// Job 交给独立 runner 执行的更新任务（落盘为 JSON）
type Job struct {
	ID         string `json:"id"`
	From       string `json:"from"`
	Tag        string `json:"tag"`
	Version    string `json:"version"`
	Mode       string `json:"mode"`
	OS         string `json:"os"`
	Arch       string `json:"arch"`
	Root       string `json:"root"`
	WorkDir    string `json:"workDir"`
	BinaryPath string `json:"binaryPath"`
	CtlPath    string `json:"ctlPath"`
	DataDir    string `json:"dataDir"`
	UpdateDir  string `json:"updateDir"`
	Port       string `json:"port"`
	AssetName  string `json:"assetName"`
	AssetURL   string `json:"assetUrl"`
	SumsURL    string `json:"sumsUrl"`
	LogPath    string `json:"logPath"`
	LogID      uint   `json:"logId"`
}

// State 持久化更新状态
type State struct {
	ID         string  `json:"id"`
	From       string  `json:"from"`
	Target     string  `json:"target"`  // 如 v2.6.1
	Version    string  `json:"version"` // 如 2.6.1
	Mode       string  `json:"mode"`
	Status     string  `json:"status"`
	Progress   float64 `json:"progress"`
	Received   int64   `json:"received"`
	Total      int64   `json:"total"`
	Speed      int64   `json:"speed"`
	Msg        string  `json:"msg"`
	Error      string  `json:"error"`
	StartedAt  int64   `json:"startedAt"`
	UpdatedAt  int64   `json:"updatedAt"`
	FinishedAt int64   `json:"finishedAt"`
	LogID      uint    `json:"logId"`
}

var semverRe = regexp.MustCompile(`^v?(\d+)\.(\d+)(?:\.(\d+))?(?:[-.]([0-9A-Za-z.-]+))?$`)

// IsCoreTag 判断是否为 CloudPan 核心发布标签 vX.Y.Z（排除 helper-v* 等其它 Release）
func IsCoreTag(tag string) bool {
	return regexp.MustCompile(`^v\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$`).MatchString(tag)
}

func stripV(v string) string { return strings.TrimPrefix(strings.TrimSpace(v), "v") }

// ParseSemver 解析语义化版本（缺省补丁位按 0）
func ParseSemver(v string) (major, minor, patch int, pre string, ok bool) {
	m := semverRe.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return 0, 0, 0, "", false
	}
	major, _ = strconv.Atoi(m[1])
	minor, _ = strconv.Atoi(m[2])
	patch, _ = strconv.Atoi(m[3])
	return major, minor, patch, m[4], true
}

// CompareVersion 返回 -1/0/1。稳定版大于同号预发布版；非语义化版本按字符串比较。
func CompareVersion(a, b string) int {
	am, an, ap, apre, aok := ParseSemver(a)
	bm, bn, bp, bpre, bok := ParseSemver(b)
	if !aok || !bok {
		if a == b {
			return 0
		}
		return strings.Compare(a, b)
	}
	if am != bm {
		return cmpInt(am, bm)
	}
	if an != bn {
		return cmpInt(an, bn)
	}
	if ap != bp {
		return cmpInt(ap, bp)
	}
	if apre == bpre {
		return 0
	}
	if apre == "" {
		return 1
	}
	if bpre == "" {
		return -1
	}
	return strings.Compare(apre, bpre)
}

func cmpInt(a, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func nowUnix() int64 { return time.Now().Unix() }

// ReadMeta 读取 cloudpan.meta（KEY=VALUE）
func ReadMeta(root string) map[string]string {
	out := map[string]string{}
	b, err := os.ReadFile(filepath.Join(root, "cloudpan.meta"))
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if i := strings.IndexByte(line, '='); i > 0 {
			out[strings.TrimSpace(line[:i])] = strings.TrimSpace(line[i+1:])
		}
	}
	return out
}

// RootForExecutable 根据可执行文件位置与 cloudpan.meta 推断安装根目录。
func RootForExecutable(exe string) string {
	exe = filepath.Clean(exe)
	dir := filepath.Dir(exe)
	if _, err := os.Stat(filepath.Join(dir, "cloudpan.meta")); err == nil {
		return dir
	}
	if _, err := os.Stat(filepath.Join(dir, "env.local")); err == nil {
		return dir
	}
	parent := filepath.Dir(dir)
	if _, err := os.Stat(filepath.Join(parent, "cloudpan.meta")); err == nil {
		return parent
	}
	if strings.EqualFold(filepath.Base(dir), "server") {
		if _, err := os.Stat(filepath.Join(parent, "web")); err == nil {
			return parent
		}
		if _, err := os.Stat(filepath.Join(parent, "env.local")); err == nil {
			return parent
		}
	}
	return dir
}

// DetectDeployment 根据可执行文件、cloudpan.meta 与环境变量推断部署形态。
func DetectDeployment(exePath, dataDir, port string) (Deployment, error) {
	if strings.TrimSpace(exePath) == "" {
		var err error
		exePath, err = os.Executable()
		if err != nil {
			return Deployment{}, fmt.Errorf("无法定位当前可执行文件: %w", err)
		}
	}
	exePath = filepath.Clean(exePath)
	root := RootForExecutable(exePath)
	meta := ReadMeta(root)
	mode := strings.ToLower(strings.TrimSpace(meta["MODE"]))
	if mode != ModeSource && mode != ModeBinary {
		if filepath.Base(filepath.Dir(exePath)) == "server" || filepath.Base(exePath) == "cloudpan" && filepath.Base(filepath.Dir(exePath)) == "server" {
			mode = ModeSource
		} else {
			mode = ModeBinary
		}
	}
	workDir := root
	binaryPath := exePath
	ctl := filepath.Join(root, "cloudpanctl")
	if mode == ModeSource {
		workDir = filepath.Join(root, "server")
		if isWindows() {
			binaryPath = filepath.Join(root, "cloudpan.exe")
			ctl = filepath.Join(root, "cloudpanctl.ps1")
		} else {
			binaryPath = filepath.Join(workDir, "cloudpan")
		}
	} else if isWindows() {
		binaryPath = filepath.Join(root, "cloudpan.exe")
		ctl = filepath.Join(root, "cloudpanctl.ps1")
	}
	if dataDir == "" {
		dataDir = strings.TrimSpace(os.Getenv("CP_DATA"))
	}
	if dataDir == "" {
		if mode == ModeSource {
			dataDir = filepath.Join(workDir, "data")
		} else {
			dataDir = filepath.Join(root, "data")
		}
	}
	if !filepath.IsAbs(dataDir) {
		dataDir = filepath.Join(workDir, dataDir)
	}
	if port == "" {
		port = strings.TrimSpace(os.Getenv("CP_PORT"))
	}
	if port == "" {
		port = "18322"
	}
	return Deployment{
		Mode:       mode,
		Root:       root,
		WorkDir:    workDir,
		BinaryPath: binaryPath,
		CtlPath:    ctl,
		DataDir:    filepath.Clean(dataDir),
		Port:       port,
	}, nil
}

// LoadEnvLocal 把安装根目录的 env.local 载入当前进程环境（不覆盖已显式设置的非空环境变量，CP_EDITION 等价保留调用方）。
// OfficialEdition 当前进程/环境是否为作者官方母程序（CP_EDITION=official）。
// 官方母程序由作者私有脚本发布，不提供系统更新（包括 CLI 与 runner 入口）。
func OfficialEdition() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("CP_EDITION")), "official")
}

func LoadEnvLocal(root string) {
	b, err := os.ReadFile(filepath.Join(root, "env.local"))
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		i := strings.IndexByte(line, '=')
		if i <= 0 {
			continue
		}
		k := strings.TrimSpace(line[:i])
		v := strings.TrimSpace(line[i+1:])
		if k == "" || os.Getenv(k) != "" {
			continue
		}
		_ = os.Setenv(k, v)
	}
}
