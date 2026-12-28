package handler

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"

	"github.com/gin-gonic/gin"

	"cloudpan/internal/config"
	"cloudpan/internal/dto"
	"cloudpan/internal/fscore"
	"cloudpan/internal/model"
)

// StoragePaths GET /api/admin/storage-paths?letter=C
// 仅管理员登录后可访问：返回当前程序运行时真实的绝对目录建议，供“挂载本地存储”弹窗
// 自动预填，不再让管理员猜相对路径或服务器目录。
func (h *AdminHandler) StoragePaths(c *gin.Context) {
	storageRoot := ""
	dataDir := ""
	if h != nil && h.Site != nil && h.Site.Cfg != nil {
		dataDir = h.Site.Cfg.DataDir
	}
	if dataDir == "" {
		if wd, err := os.Getwd(); err == nil {
			dataDir = wd
		}
	}
	if abs, err := filepath.Abs(dataDir); err == nil {
		dataDir = filepath.Clean(abs)
	}
	storageRoot = config.DefaultStorageRoot(dataDir)
	programDir, installDir := serverInstallDirs()
	letter := sanitizeStorageLetter(c.Query("letter"))
	defaultRoot := config.DefaultLocalDiskRoot(dataDir, strings.ToLower(letter))
	dto.OK(c, gin.H{
		"os":          runtime.GOOS,
		"programDir":  programDir,
		"installDir":  installDir,
		"dataDir":     dataDir,
		"storageRoot": storageRoot,
		"defaultRoot": defaultRoot,
		"separator":   string(os.PathSeparator),
	})
}

func sanitizeStorageLetter(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "C"
	}
	rs := []rune(s)
	out := make([]rune, 0, len(rs))
	for _, r := range rs {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' {
			out = append(out, r)
		}
		if len(out) >= 16 {
			break
		}
	}
	if len(out) == 0 {
		return "C"
	}
	return string(out)
}

// serverInstallDirs 返回可执行文件所在目录及安装根（若程序位于 <root>/server/ 下则取上一级）。
func serverInstallDirs() (programDir, installDir string) {
	exe, err := os.Executable()
	if err != nil {
		wd, _ := os.Getwd()
		return wd, wd
	}
	if ev, e := filepath.EvalSymlinks(exe); e == nil {
		exe = ev
	}
	programDir = filepath.Dir(filepath.Clean(exe))
	installDir = programDir
	if strings.EqualFold(filepath.Base(programDir), "server") {
		installDir = filepath.Dir(programDir)
	}
	return programDir, installDir
}

func storageWithin(child, parent string) bool {
	if strings.TrimSpace(child) == "" || strings.TrimSpace(parent) == "" {
		return false
	}
	c, p := filepath.Clean(child), filepath.Clean(parent)
	if runtime.GOOS == "windows" {
		c, p = strings.ToLower(c), strings.ToLower(p)
	}
	rel, err := filepath.Rel(p, c)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)))
}

// resolveStoragePath 规范化绝对路径并解析最近已存在父目录的符号链接，防止借符号链接绕入受限目录。
func resolveStoragePath(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("根目录不能为空")
	}
	if strings.ContainsRune(raw, '\x00') {
		return "", errors.New("根目录包含非法字符")
	}
	if runtime.GOOS != "windows" && strings.Contains(raw, "\\") {
		return "", errors.New("根目录路径不合法：Linux/macOS 请使用 / 分隔的绝对路径")
	}
	if runtime.GOOS == "windows" && strings.Contains(raw, "/") && strings.Contains(raw, "\\") {
		raw = filepath.FromSlash(raw)
	}
	if !filepath.IsAbs(raw) {
		return "", errors.New("根目录必须填写服务器上的完整绝对路径（例如 /www/wwwroot/yun.johngko.com/storage/c）")
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	vol := filepath.VolumeName(abs)
	rest := strings.TrimPrefix(abs, vol)
	rest = strings.Trim(rest, `/\`)
	if vol == "" && rest == "" || vol != "" && rest == "" {
		return "", errors.New("不能使用磁盘根目录作为存储根目录")
	}
	// 解析已存在部分（含最近父目录）的符号链接
	cur := abs
	tail := []string{}
	for {
		if fi, serr := os.Lstat(cur); serr == nil {
			resolved, e := filepath.EvalSymlinks(cur)
			if e == nil {
				cur = resolved
			} else if !os.IsNotExist(e) {
				// 悬空符号链接等：拒绝
				return "", fmt.Errorf("目录路径解析失败: %v", e)
			} else if fi.Mode()&os.ModeSymlink != 0 {
				return "", errors.New("目录路径包含无法解析的符号链接")
			}
			break
		} else if !os.IsNotExist(serr) {
			return "", serr
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
	}
	for _, seg := range tail {
		cur = filepath.Join(cur, seg)
	}
	return filepath.Clean(cur), nil
}

// validateLocalRootPath 统一校验本地存储根目录：规范化、拒绝系统/程序关键目录、
// 拒绝与现有策略互相嵌套、拒绝把非空普通目录当对象存储根。返回清理后的绝对路径。
func validateLocalRootPath(raw string, dataDir string, currentID uint) (string, error) {
	root, err := resolveStoragePath(raw)
	if err != nil {
		return "", err
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	rootAbs = filepath.Clean(rootAbs)

	// 1) 禁止程序数据目录/可执行文件目录及其内部关键目录；
	// 新挂载默认统一放在项目根目录的 storage 下，不再允许写入 server/data。
	defaultStorageRoot := config.DefaultStorageRoot(dataDir)
	allowedStorages := []string{defaultStorageRoot}
	if dataDir != "" {
		if dAbs, e := filepath.Abs(dataDir); e == nil {
			dAbs = filepath.Clean(dAbs)
			if rv, e2 := resolveStoragePath(dAbs); e2 == nil {
				dAbs = rv
			}
			if storageWithin(rootAbs, dAbs) {
				// 仅为兼容存量实例：编辑已有策略且其原根目录仍在旧版 dataDir/storage 下时放行。
				legacyAllowed := currentID > 0 && storageWithin(rootAbs, filepath.Join(dAbs, "storage"))
				if !legacyAllowed {
					return "", fmt.Errorf("不能使用程序数据目录作为存储根；请使用项目根目录下的默认目录 %s", defaultStorageRoot)
				}
				allowedStorages = append(allowedStorages, filepath.Join(dAbs, "storage"))
			}
		}
	}
	programDir, installDir := serverInstallDirs()
	for _, forbidden := range []string{
		programDir,
		filepath.Join(installDir, "server"),
		filepath.Join(installDir, "private"),
		filepath.Join(installDir, "web"),
		filepath.Join(installDir, ".git"),
	} {
		if forbidden == "" || forbidden == "." {
			continue
		}
		fAbs, e := filepath.Abs(forbidden)
		if e != nil {
			continue
		}
		fRes := filepath.Clean(fAbs)
		if rv, e2 := resolveStoragePath(fRes); e2 == nil {
			fRes = rv
		}
		if storageWithin(rootAbs, fRes) {
			allowed := false
			for _, allowedRoot := range allowedStorages {
				if strings.TrimSpace(allowedRoot) == "" {
					continue
				}
				aRes := filepath.Clean(allowedRoot)
				if rv, e2 := resolveStoragePath(allowedRoot); e2 == nil {
					aRes = rv
				}
				if storageWithin(rootAbs, aRes) {
					allowed = true
					break
				}
			}
			if !allowed {
				return "", fmt.Errorf("该目录位于程序关键目录中，不能作为存储根: %s", fRes)
			}
		}
	}

	// 2) 与已有本地/内置策略根目录互相嵌套都会造成对象目录冲突或误清理
	var pols []model.Policy
	model.DB.Where("type IN ?", []string{"local", "builtin"}).Find(&pols)
	for i := range pols {
		if currentID > 0 && pols[i].ID == currentID {
			continue
		}
		other := filepath.Clean(pols[i].RootPath)
		if other == "." || other == "" {
			continue
		}
		if ov, e := resolveStoragePath(other); e == nil {
			other = ov
		}
		if storageWithin(rootAbs, other) || storageWithin(other, rootAbs) {
			return "", fmt.Errorf("目录与已有存储策略「%s」的根目录重叠或嵌套，请换一个独立目录", pols[i].Name)
		}
	}

	// 3) 已存在的目录必须是空目录或已有的 CloudPan 对象存储根
	if st, serr := os.Stat(rootAbs); serr == nil {
		if !st.IsDir() {
			return "", errors.New("该路径不是目录")
		}
		if entries, rerr := os.ReadDir(rootAbs); rerr != nil {
			return "", fmt.Errorf("无法读取目录: %v", rerr)
		} else if len(entries) > 0 {
			objects := filepath.Join(rootAbs, "objects")
			if ost, e := os.Stat(objects); e != nil || !ost.IsDir() {
				return "", errors.New("该目录已有其他文件；请选择空目录或已有的 CloudPan 对象存储目录")
			}
		}
	} else if !os.IsNotExist(serr) {
		return "", serr
	} else {
		if err := os.MkdirAll(rootAbs, 0o755); err != nil {
			return "", fmt.Errorf("无法创建目录: %v", err)
		}
	}
	if err := fscore.InitBlobStore(rootAbs); err != nil {
		return "", fmt.Errorf("目录不可写或初始化失败: %v", err)
	}
	return rootAbs, nil
}
func sameStoragePath(a, b string) bool {
	ca, cb := filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

func (h *AdminHandler) adminDataDir() string {
	if h != nil && h.Site != nil && h.Site.Cfg != nil && strings.TrimSpace(h.Site.Cfg.DataDir) != "" {
		if abs, err := filepath.Abs(h.Site.Cfg.DataDir); err == nil {
			return filepath.Clean(abs)
		}
		return filepath.Clean(h.Site.Cfg.DataDir)
	}
	if wd, err := os.Getwd(); err == nil {
		return filepath.Clean(wd)
	}
	return "."
}
