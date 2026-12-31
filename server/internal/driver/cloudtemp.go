package driver

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"cloudpan/internal/fscore"
)

// 云盘读取/上传/Office 保存等临时文件统一落到数据盘（由 main 在启动时通过
// SetCloudTempDir 指向 data/cloud_tmp），避免落到可能为 tmpfs 的 /tmp；
// 所有临时文件必须在本次操作结束前立即删除，不保留路径缓存。
var (
	cloudTempDirMu sync.RWMutex
	cloudTempDir   string
)

// SetCloudTempDir 设置云盘临时文件根目录。
func SetCloudTempDir(dir string) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return
	}
	cloudTempDirMu.Lock()
	cloudTempDir = dir
	cloudTempDirMu.Unlock()
	_ = os.MkdirAll(dir, 0o755)
}

// CloudTempDir 返回云盘临时文件根目录（未设置时兼容回退系统临时目录）。
func CloudTempDir() string {
	cloudTempDirMu.RLock()
	dir := cloudTempDir
	cloudTempDirMu.RUnlock()
	if dir != "" {
		return dir
	}
	return os.TempDir()
}

// CreateCloudTemp 在云盘临时目录创建唯一临时文件（调用方负责关闭并删除）。
func CreateCloudTemp(pattern string) (*os.File, error) {
	dir := CloudTempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return os.CreateTemp(dir, pattern)
}

// cloudTempReader 包装一次性下载临时文件：Close 时同时关闭并立即删除，避免缓存无限堆积。
type cloudTempReader struct {
	*os.File
	path string
	once sync.Once
}

func (c *cloudTempReader) Close() error {
	err := c.File.Close()
	c.once.Do(func() { _ = os.Remove(c.path) })
	return err
}

// downloadToTemp 把云盘文件下载到一次性临时文件（支持 Seek），Close 即删除。
// 不再按路径做永久磁盘缓存，避免同路径重开读到旧内容、跨策略串内容及临时文件堆积。
func downloadToTemp(hc *http.Client, rawURL string) (fscore.ReadSeekCloser, error) {
	resp, err := hc.Get(rawURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("云盘下载失败 HTTP %d", resp.StatusCode)
	}
	f, err := CreateCloudTemp("cloudpan-read-*.part")
	if err != nil {
		return nil, err
	}
	path := f.Name()
	if _, err := io.Copy(f, resp.Body); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return nil, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return nil, err
	}
	return &cloudTempReader{File: f, path: path}, nil
}

// CleanupLegacyCloudCache 清理旧版本遗留在 /tmp 等目录的永久 cloudpan_cache_*.part 缓存。
func CleanupLegacyCloudCache(dirs ...string) int {
	seen := map[string]bool{}
	removed := 0
	for _, dir := range dirs {
		dir = strings.TrimSpace(dir)
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if strings.HasPrefix(name, "cloudpan_cache_") && strings.HasSuffix(name, ".part") {
				if os.Remove(filepath.Join(dir, name)) == nil {
					removed++
				}
			}
		}
	}
	return removed
}

// staleCloudTempPrefixes 是各类瞬时临时文件前缀；只回收超过 maxAge 的孤儿文件，
// 不碰上传会话目录（sweepUploads 负责）与本地盘不可变 Blob。
var staleCloudTempPrefixes = []string{
	"cloudpan-read-",
	"cloudpan-spool-",
	"office-save-",
	"baidu-upload-",
	"cp_offline_",
}

// CleanupStaleCloudTemp 回收目录中超过 maxAge 的孤儿云盘临时文件。
func CleanupStaleCloudTemp(maxAge time.Duration, dirs ...string) int {
	if maxAge <= 0 {
		maxAge = time.Hour
	}
	cutoff := time.Now().Add(-maxAge)
	seen := map[string]bool{}
	removed := 0
	for _, dir := range dirs {
		dir = strings.TrimSpace(dir)
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			matched := false
			for _, p := range staleCloudTempPrefixes {
				if strings.HasPrefix(name, p) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
			info, ierr := e.Info()
			if ierr != nil || info.ModTime().After(cutoff) {
				continue
			}
			if os.Remove(filepath.Join(dir, name)) == nil {
				removed++
			}
		}
	}
	return removed
}
