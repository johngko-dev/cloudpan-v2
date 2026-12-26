// fs_media.go — 原样下载分发（Raw）、缩略图生成与内存闸、
// 图片缩放与缩略图缓存修剪（从 fs.go 拆出，纯移动）。图像解码器注册（gif/png/webp）在本文件。
// 音频内嵌封面解析（ID3v2/APIC、FLAC、OGG）已抽至 internal/mediainfo（2026-12-22，纯移动 +
// parseAPIC 描述终止符缺失时误切垃圾数据的缺陷修复）。
package handler

import (
	"bytes"
	"cloudpan/internal/dto"
	"cloudpan/internal/fscore"
	"cloudpan/internal/mediainfo"
	"cloudpan/internal/model"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // 注册 webp 解码器
	"image"
	_ "image/gif" // 注册解码器
	"image/jpeg"
	_ "image/png" // 注册解码器
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

func (h *SiteHandler) Raw(c *gin.Context) {
	_, d, ok := h.resolve(c)
	if !ok {
		return
	}
	x := ctxOf(c)
	vp, err := fscore.Clean(c.Query("path"))
	if err != nil {
		dto.FailHTTP(c, 400, err.Error())
		return
	}
	rc, err := d.Open(vp)
	if err != nil {
		dto.FailHTTP(c, 404, "文件不存在")
		return
	}
	defer rc.Close()
	name := baseOf(vp)
	// ?thumb=1 图片缩略图：生成带磁盘缓存的小图（网格/预览窗格用）
	if c.Query("thumb") != "" {
		h.serveThumb(c, x, d, rc, vp, name)
		return
	}
	// ?cover=1 媒体内嵌封面：提取 ID3v2 APIC / FLAC PICTURE / OGG 注释块（音乐库卡片/播放器用）
	if c.Query("cover") != "" {
		h.serveCover(c, x, d, rc, vp, name)
		return
	}
	// ?pv=json|png 媒体预览边车（B7：浏览器端上传时回填的视频 sprite / 音频波形）
	if pv := c.Query("pv"); pv != "" {
		h.servePV(c, x, d, vp, pv)
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf(`%s; filename*=UTF-8''%s`, dispositionOf(name), urlEscape(name)))
	// no-cache 允许 304 协商缓存，但文件被在线编辑覆盖后必须重新拉取最新内容
	c.Header("Cache-Control", "no-cache")
	rc = wrapThrottle(rc, x.group.DownloadSpeedKB)
	http.ServeContent(c.Writer, c.Request, name, modTimeOf(rc), rc)
}

var thumbExts = map[string]bool{"png": true, "jpg": true, "jpeg": true, "gif": true, "webp": true, "bmp": true}

// serveThumb 生成图片缩略图（最长边 480px，JPEG q82），磁盘缓存于 ThumbDir。
// 缓存键 = 策略+路径+大小+mtime；非栅格图/超限文件(>20MB)/解码失败直接回退原流。
func (h *SiteHandler) serveThumb(c *gin.Context, x ctx3, d fscore.Driver, rc fscore.ReadSeekCloser, vp, name string) {
	// 功能门控：缩略图被停用时直接回退原图
	if !model.AppEnabled("thumbnail") {
		h.serveRawStream(c, rc, name)
		return
	}
	ext := strings.TrimPrefix(path.Ext(name), ".")
	ext = strings.ToLower(ext)
	if !thumbExts[ext] {
		h.serveRawStream(c, rc, name)
		return
	}
	e, err := d.Stat(vp)
	if err != nil || e.IsDir || e.Size <= 0 || e.Size > 20<<20 {
		h.serveRawStream(c, rc, name)
		return
	}
	sum := sha1.Sum([]byte(fmt.Sprintf("%d|%s|%d|%d", x.user.ID, vp, e.Size, e.ModTime)))
	cachePath := filepath.Join(h.Fs.ThumbDir, hex.EncodeToString(sum[:])+".jpg")
	if _, err := os.Stat(cachePath); err == nil {
		c.Header("Cache-Control", "public, max-age=86400")
		c.File(cachePath)
		return
	}
	// 内存闸前移：原先 ReadAll（单请求最高 20MB）发生在解码闸之外，网格视图并发
	// 缩略图请求会同时堆积几十份缓冲；现在「读入+解码」共占同一道闸，峰值缓冲 =
	// 闸容量 × 20MB。解码完成立即释放闸，后续回退原流/写响应不占槽。
	thumbDecodeSlots <- struct{}{}
	data, rerr := io.ReadAll(rc)
	var thumbBytes []byte
	var derr error
	if rerr == nil && len(data) > 0 {
		thumbBytes, derr = decodeScaledJPEG(data, 480) // 闸由调用方持有（见函数注释）
	}
	<-thumbDecodeSlots
	if rerr != nil || len(data) == 0 {
		h.serveRawStream(c, rc, name)
		return
	}
	if derr == errImageTooLarge {
		// 超大图：解码后位图可达数百 MB，直接回退原流、不生成缩略图
		h.serveRawStream(c, rc, name)
		return
	}
	if derr != nil {
		// 解码失败（可能是伪装扩展名）：回退原流，不落缓存
		c.Header("Content-Disposition", fmt.Sprintf(`%s; filename*=UTF-8''%s`, dispositionOf(name), urlEscape(name)))
		c.Header("Cache-Control", "no-cache")
		http.ServeContent(c.Writer, c.Request, name, time.UnixMilli(e.ModTime), bytes.NewReader(data))
		return
	}
	if err := os.WriteFile(cachePath, thumbBytes, 0o644); err != nil {
		// 落盘失败也不影响本次响应
	}
	pruneThumbs(h.Fs.ThumbDir, 5000)
	c.Header("Content-Type", "image/jpeg")
	c.Header("Cache-Control", "public, max-age=86400")
	c.Data(http.StatusOK, "image/jpeg", thumbBytes)
}

// thumbMaxPixels 缩略图解码像素上限：超过则放弃生成缩略图。
// 一个 20MB 的 JPEG 可能是 6000 万像素以上，解码后位图可达数百 MB，多请求叠加会 OOM。
const thumbMaxPixels = 60000000

// thumbDecodeSlots 同时在解码的图片数上限（内存闸）：解码→缩放→编码全程占槽
var thumbDecodeSlots = make(chan struct{}, 2)

var errImageTooLarge = errors.New("图片过大，跳过缩略图")

// decodeScaledJPEG 受限解码并缩放编码为 JPEG：先按文件头探明尺寸拒绝超大图（避免解码后才 OOM）。
// ⚠️ 并发闸不在本函数内获取——调用方必须已持有 thumbDecodeSlots（serveThumb 将闸前移到
// ReadAll 之前，让读缓冲与解码共闸；峰值内存才有上界）。
func decodeScaledJPEG(data []byte, targetW int) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if int64(cfg.Width)*int64(cfg.Height) > thumbMaxPixels {
		return nil, errImageTooLarge
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	out := &bytes.Buffer{}
	if err := jpeg.Encode(out, scaleImage(img, targetW), &jpeg.Options{Quality: 82}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// serveRawStream 无缩略图语义时的原流输出（inline + no-cache）
func (h *SiteHandler) serveRawStream(c *gin.Context, rc fscore.ReadSeekCloser, name string) {
	c.Header("Content-Disposition", fmt.Sprintf(`%s; filename*=UTF-8''%s`, dispositionOf(name), urlEscape(name)))
	c.Header("Cache-Control", "no-cache")
	http.ServeContent(c.Writer, c.Request, name, modTimeOf(rc), rc)
}

var coverExts = map[string]bool{"mp3": true, "flac": true, "ogg": true, "oga": true, "opus": true}

// serveCover 提取媒体文件内嵌封面（mp3: ID3v2 APIC；flac: PICTURE 块；ogg/opus: METADATA_BLOCK_PICTURE）。
// 三种容器的封面元数据都位于文件头部，只读前 4MB；结果按 策略+路径+大小+mtime 落盘缓存（ThumbDir）。
func (h *SiteHandler) serveCover(c *gin.Context, x ctx3, d fscore.Driver, rc fscore.ReadSeekCloser, vp, name string) {
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	if !coverExts[ext] {
		serveNoCover(c)
		return
	}
	e, err := d.Stat(vp)
	if err != nil || e.Size <= 0 {
		serveNoCover(c)
		return
	}
	// cover2| 前缀：2026-12-22 修复 mediainfo 帧头/偏移缺陷后作废旧缓存键
	// （旧实现产出的带垃圾前缀图片可能已缓存，旧条目由 pruneThumbs 按量顶出）
	sum := sha1.Sum([]byte(fmt.Sprintf("cover2|%d|%s|%d|%d", x.user.ID, vp, e.Size, e.ModTime)))
	cachePath := filepath.Join(h.Fs.ThumbDir, "cover-"+hex.EncodeToString(sum[:]))
	if b, err := os.ReadFile(cachePath); err == nil && len(b) > 0 {
		serveCoverBytes(c, b)
		return
	}
	head := make([]byte, 4<<20)
	n, _ := io.ReadFull(rc, head)
	_, data := mediainfo.Extract(head[:n]) // MIME 由 serveCoverBytes 按图片魔数重新判定
	if data == nil {
		serveNoCover(c)
		return
	}
	if err := os.WriteFile(cachePath, data, 0o644); err == nil {
		pruneThumbs(h.Fs.ThumbDir, 5000)
	}
	serveCoverBytes(c, data)
}

// 1x1 透明 PNG：媒体播放器对每个音视频都渲染封面位，无内嵌封面时返回 200 透明图，
// 避免控制台刷出大量 404（前端无需感知封面缺失）。
var transparentPNGBytes, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAAC0lEQVR4nGNgAAIAAAUAAXpeqz8AAAAASUVORK5CYII=")

func serveNoCover(c *gin.Context) {
	c.Header("Cache-Control", "no-cache")
	c.Data(http.StatusOK, "image/png", transparentPNGBytes)
}

// serveCoverBytes 按图片魔数定 MIME 输出（缓存文件不带扩展名，不能靠 c.File 推断）
func serveCoverBytes(c *gin.Context, data []byte) {
	mime := "image/jpeg"
	if len(data) > 3 && data[0] == 0x89 && data[1] == 'P' && data[2] == 'N' && data[3] == 'G' {
		mime = "image/png"
	}
	c.Header("Content-Type", mime)
	c.Header("Cache-Control", "public, max-age=86400")
	c.Data(http.StatusOK, mime, data)
}

// scaleImage 等比缩放至最长边 maxSide；已小于则原样返回
func scaleImage(src image.Image, maxSide int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxSide && h <= maxSide {
		return src
	}
	dw, dh := w, h
	if w >= h {
		dw, dh = maxSide, h*maxSide/w
	} else {
		dw, dh = w*maxSide/h, maxSide
	}
	if dw < 1 {
		dw = 1
	}
	if dh < 1 {
		dh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	return dst
}

// thumbPruneInterval 缩略图裁剪扫描的最小间隔。原先每次缓存 miss/落盘都同步全扫
// （ReadDir + 逐条 Info + 全排序，5000 条时每次几十 ms 系统调用），图片墙突发 miss
// 会反复全目录扫描；节流后 5 分钟最多一次，超量留到下次扫描补删（缓存略超无害）。
const thumbPruneInterval = 5 * time.Minute

var (
	thumbPruneMu   sync.Mutex
	lastThumbPrune time.Time
)

// pruneThumbs 缩略图缓存超限时按修改时间删除最旧文件（带节流，见 thumbPruneInterval）
func pruneThumbs(dir string, keep int) {
	thumbPruneMu.Lock()
	if time.Since(lastThumbPrune) < thumbPruneInterval {
		thumbPruneMu.Unlock()
		return
	}
	lastThumbPrune = time.Now()
	thumbPruneMu.Unlock()
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= keep {
		return
	}
	type fi struct {
		name string
		mod  time.Time
	}
	list := make([]fi, 0, len(entries))
	for _, e := range entries {
		if info, err := e.Info(); err == nil {
			list = append(list, fi{e.Name(), info.ModTime()})
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].mod.Before(list[j].mod) })
	for _, f := range list[:len(list)-keep] {
		_ = os.Remove(filepath.Join(dir, f.name))
	}
}
