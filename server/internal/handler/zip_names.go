package handler

import (
	"encoding/json"
	"strconv"
	"strings"

	"cloudpan/internal/fscore"

	"github.com/gin-gonic/gin"
)

// wantsLegacyWindowsZipNames 判断是否应为下载 ZIP 使用 CP936（GBK）文件名编码。
// 中文 Windows 自带的资源管理器解压器（zipfldr）会把 ZIP 内原始文件名按字节数
// 限制在 260 字节内；UTF-8 中文每字 3 字节，长路径会超过上限并导致整包被判损坏。
// GBK 每字 2 字节可避开该限制，且中文 Windows 的 ANSI 代码页会按 GBK 正确还原。
// 仅对 Windows 客户端且首选中文语言时启用；其他客户端继续使用标准 UTF-8 文件名。
func wantsLegacyWindowsZipNames(c *gin.Context) bool {
	if c == nil {
		return false
	}
	ua := strings.ToLower(c.GetHeader("User-Agent"))
	if !strings.Contains(ua, "windows") {
		return false
	}
	for _, part := range strings.Split(c.GetHeader("Accept-Language"), ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		lang := part
		q := 1.0
		if i := strings.Index(part, ";"); i >= 0 {
			lang = strings.TrimSpace(part[:i])
			for _, kv := range strings.Split(part[i+1:], ";") {
				kv = strings.TrimSpace(kv)
				if strings.HasPrefix(strings.ToLower(kv), "q=") {
					if v, err := strconv.ParseFloat(strings.TrimSpace(kv[2:]), 64); err == nil {
						q = v
					}
				}
			}
		}
		if q <= 0 {
			continue
		}
		lang = strings.ToLower(lang)
		if lang == "zh" || strings.HasPrefix(lang, "zh-") || strings.HasPrefix(lang, "zh_") {
			return true
		}
	}
	return false
}

// buildDownloadZip 统一入口：按客户端能力选择 ZIP 文件名编码（默认 UTF-8）。
func buildDownloadZip(c *gin.Context, svc *fscore.Service, d fscore.Driver, items []fscore.ZipItem, outPath string) (int64, error) {
	return svc.BuildZipWithOptions(d, items, outPath, nil, fscore.ZipOptions{
		LegacyChineseNames: wantsLegacyWindowsZipNames(c),
	})
}

// compressTaskProps 构造异步压缩任务参数，并把请求客户端的 ZIP 文件名兼容偏好
// 固化到任务里：中文 Windows 生成 GBK，其他系统保持标准 UTF-8。
func compressTaskProps(c *gin.Context, policyID uint, paths []string, name string) string {
	props := map[string]interface{}{
		"policyId": policyID,
		"paths":    paths,
		"name":     name,
	}
	if wantsLegacyWindowsZipNames(c) {
		props["legacyChineseNames"] = true
	}
	b, _ := json.Marshal(props)
	return string(b)
}
