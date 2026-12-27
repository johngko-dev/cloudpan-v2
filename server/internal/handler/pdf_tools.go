package handler

// A6 PDF 工具箱 2.1.0：在原有页数/合并/拆分之外，补充旋转、提取/删除页、
// 压缩、加密/解密、文字水印与图片转 PDF。全部基于 pdfcpu 纯 Go 实现；
// 产物落回原文件所在目录并自动避让重名。

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"cloudpan/internal/dto"
	"cloudpan/internal/fscore"
	"cloudpan/internal/middleware"

	"github.com/gin-gonic/gin"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

const (
	pdfImportMaxImages    = 20
	pdfImportMaxImageSize = 20 << 20
	pdfImportMaxTotal     = 100 << 20
)

// pdfErrorText 把 pdfcpu 常见错误翻译为面向用户的中文提示
func pdfErrorText(err error) string {
	if err == nil {
		return ""
	}
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "password"), strings.Contains(s, "encrypted"), strings.Contains(s, "decrypt"):
		return "PDF 已加密或密码错误，请先输入正确密码或使用「解密 / 去除密码」功能"
	case strings.Contains(s, "corrupt"), strings.Contains(s, "eof"), strings.Contains(s, "invalid"):
		return "PDF 文件损坏或格式不受支持：" + err.Error()
	default:
		return "处理失败：" + err.Error()
	}
}

// parsePdfPages 解析 "all"/空/“1-3,5,8” 形式的页码，返回升序去重后的 1 起始页码。
// 返回 nil 表示全部页面。
func parsePdfPages(raw string, total int) ([]int, error) {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" || s == "all" || s == "*" {
		return nil, nil
	}
	set := map[int]bool{}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.Contains(part, "-") {
			ab := strings.SplitN(part, "-", 2)
			a, err1 := strconv.Atoi(strings.TrimSpace(ab[0]))
			b, err2 := strconv.Atoi(strings.TrimSpace(ab[1]))
			if err1 != nil || err2 != nil || a <= 0 || b <= 0 || a > b {
				return nil, fmt.Errorf("页码范围格式错误：%s（示例：1-3,5）", part)
			}
			if a > total {
				return nil, fmt.Errorf("页码超出范围：PDF 共 %d 页", total)
			}
			if b > total {
				b = total
			}
			for i := a; i <= b; i++ {
				set[i] = true
			}
		} else {
			n, err := strconv.Atoi(part)
			if err != nil || n <= 0 {
				return nil, fmt.Errorf("页码格式错误：%s", part)
			}
			if n > total {
				return nil, fmt.Errorf("页码超出范围：PDF 共 %d 页", total)
			}
			set[n] = true
		}
	}
	if len(set) == 0 {
		return nil, fmt.Errorf("请填写有效页码（示例：1-3,5）")
	}
	out := make([]int, 0, len(set))
	for n := range set {
		out = append(out, n)
	}
	sort.Ints(out)
	return out, nil
}

func pdfPagesStrings(nums []int) []string {
	out := make([]string, len(nums))
	for i, n := range nums {
		out[i] = strconv.Itoa(n)
	}
	return out
}

func pdfOutputName(e *fscore.Entry, suffix, custom string) string {
	base := strings.TrimSpace(custom)
	if base == "" {
		base = strings.TrimSuffix(e.Name, filepath.Ext(e.Name)) + suffix
	}
	if !strings.EqualFold(filepath.Ext(base), ".pdf") {
		base += ".pdf"
	}
	return base
}

// uniquePdfName 为产物生成不冲突的 PDF 文件名（保留 .pdf 后缀，重名时追加 -1、-2…）。
func uniquePdfName(d fscore.Driver, dir, fullName string) string {
	stem := strings.TrimSuffix(fullName, filepath.Ext(fullName))
	exists := func(name string) bool {
		p, _ := fscore.Join(dir, name)
		_, err := d.Stat(p)
		return err == nil
	}
	if !exists(fullName) {
		return fullName
	}
	for i := 1; i < 1000; i++ {
		cand := fmt.Sprintf("%s-%d.pdf", stem, i)
		if !exists(cand) {
			return cand
		}
	}
	return fullName
}

// pdfTransform 读取源 PDF，用 fn 处理到临时文件，再把产物保存到同目录的新文件。
func pdfTransform(c *gin.Context, policyID uint, pName string, d fscore.Driver, vp, dir, outName string, fn func(rs io.ReadSeeker, w io.Writer) error, audit string, extra gin.H) {
	if _, err := checkPdfEntry(d, vp); err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	rc, err := d.Open(vp)
	if err != nil {
		dto.Fail(c, 404, "打开失败")
		return
	}
	defer rc.Close()
	tmp, err := os.CreateTemp("", "cppdf-tool-*.pdf")
	if err != nil {
		dto.Fail(c, 500, "临时文件失败")
		return
	}
	defer func() { tmp.Close(); os.Remove(tmp.Name()) }()
	if err := fn(rc, tmp); err != nil {
		dto.Fail(c, 400, pdfErrorText(err))
		return
	}
	if _, err := tmp.Seek(0, 0); err != nil {
		dto.Fail(c, 500, "产物回读失败")
		return
	}
	out := uniquePdfName(d, dir, outName)
	outVP, _ := fscore.Join(dir, out)
	st, _ := tmp.Stat()
	if !checkQuota(c, ctxOf(c), policyID, st.Size()) {
		return
	}
	if err := d.CreateFile(outVP, tmp); err != nil {
		dto.Fail(c, 500, "写入失败："+err.Error())
		return
	}
	adjustPolicyUsage(ctxOf(c).user.ID, policyID, st.Size())
	touchPolicyUsage(policyID)
	auditText := fmt.Sprintf("%s: %s → %s", pName, vp, outVP)
	middleware.Audit(c, audit, auditText)
	resp := gin.H{"path": outVP, "name": out, "size": st.Size()}
	for k, v := range extra {
		resp[k] = v
	}
	dto.OK(c, resp)
}

// PdfRotate 旋转全部或指定页
func (h *SiteHandler) PdfRotate(c *gin.Context) {
	if !requireWritable(c) {
		return
	}
	var in struct {
		PolicyID uint   `json:"policyId" binding:"required"`
		Path     string `json:"path" binding:"required"`
		Rotation int    `json:"rotation" binding:"required"`
		Pages    string `json:"pages"`
		Name     string `json:"name"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	rot := ((in.Rotation % 360) + 360) % 360
	if rot != 90 && rot != 180 && rot != 270 {
		dto.Fail(c, 400, "旋转角度仅支持 90 / 180 / 270")
		return
	}
	p, d, ok := h.resolveWritableByID(in.PolicyID, c)
	if !ok {
		return
	}
	vp, err := fscore.Clean(in.Path)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	e, err := checkPdfEntry(d, vp)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	pages, err := parsePdfPages(in.Pages, 1<<20)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	var sel []string
	if pages != nil {
		// 需要知道总页数来校验范围
		rc, err := d.Open(vp)
		if err != nil {
			dto.Fail(c, 404, "打开失败")
			return
		}
		total, err := api.PageCount(context.Background(), rc, pdfConf())
		rc.Close()
		if err != nil {
			dto.Fail(c, 400, pdfErrorText(err))
			return
		}
		pages, err = parsePdfPages(in.Pages, total)
		if err != nil {
			dto.Fail(c, 400, err.Error())
			return
		}
		if len(pages) == total {
			dto.Fail(c, 400, "已选择全部页面，无需逐页旋转，可直接旋转全部")
			return
		}
		sel = pdfPagesStrings(pages)
	}
	out := pdfOutputName(e, "-旋转.pdf", in.Name)
	pdfTransform(c, p.ID, p.Name, d, vp, filepath.Dir(vp), out, func(rs io.ReadSeeker, w io.Writer) error {
		_, _ = rs.Seek(0, 0)
		return api.Rotate(context.Background(), rs, w, rot, sel, pdfConf())
	}, "pdf_rotate", gin.H{"rotation": rot, "pages": in.Pages})
	touchPolicyUsage(p.ID)
}

// PdfExtractPages 提取指定页为新的 PDF
func (h *SiteHandler) PdfExtractPages(c *gin.Context) {
	if !requireWritable(c) {
		return
	}
	var in struct {
		PolicyID uint   `json:"policyId" binding:"required"`
		Path     string `json:"path" binding:"required"`
		Pages    string `json:"pages" binding:"required"`
		Name     string `json:"name"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || strings.TrimSpace(in.Pages) == "" {
		dto.Fail(c, 400, "请填写要提取的页码（示例：1-3,5）")
		return
	}
	p, d, ok := h.resolveWritableByID(in.PolicyID, c)
	if !ok {
		return
	}
	vp, err := fscore.Clean(in.Path)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	e, err := checkPdfEntry(d, vp)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	rc, err := d.Open(vp)
	if err != nil {
		dto.Fail(c, 404, "打开失败")
		return
	}
	total, err := api.PageCount(context.Background(), rc, pdfConf())
	rc.Close()
	if err != nil {
		dto.Fail(c, 400, pdfErrorText(err))
		return
	}
	sel, err := parsePdfPages(in.Pages, total)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	if sel == nil {
		dto.Fail(c, 400, "提取页面请指定页码（示例：1-3,5）")
		return
	}
	if len(sel) == total {
		dto.Fail(c, 400, "已选择全部页面，无需提取")
		return
	}
	keep := map[int]bool{}
	for _, n := range sel {
		keep[n] = true
	}
	drop := make([]string, 0, total-len(sel))
	for i := 1; i <= total; i++ {
		if !keep[i] {
			drop = append(drop, strconv.Itoa(i))
		}
	}
	out := pdfOutputName(e, "-提取页.pdf", in.Name)
	pdfTransform(c, p.ID, p.Name, d, vp, filepath.Dir(vp), out, func(rs io.ReadSeeker, w io.Writer) error {
		_, _ = rs.Seek(0, 0)
		return api.RemovePages(context.Background(), rs, w, drop, pdfConf())
	}, "pdf_extract", gin.H{"pages": pdfPagesStrings(sel), "count": len(sel)})
	touchPolicyUsage(p.ID)
}

// PdfDeletePages 删除指定页并生成新 PDF
func (h *SiteHandler) PdfDeletePages(c *gin.Context) {
	if !requireWritable(c) {
		return
	}
	var in struct {
		PolicyID uint   `json:"policyId" binding:"required"`
		Path     string `json:"path" binding:"required"`
		Pages    string `json:"pages" binding:"required"`
		Name     string `json:"name"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || strings.TrimSpace(in.Pages) == "" {
		dto.Fail(c, 400, "请填写要删除的页码（示例：2,5-7）")
		return
	}
	p, d, ok := h.resolveWritableByID(in.PolicyID, c)
	if !ok {
		return
	}
	vp, err := fscore.Clean(in.Path)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	e, err := checkPdfEntry(d, vp)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	rc, err := d.Open(vp)
	if err != nil {
		dto.Fail(c, 404, "打开失败")
		return
	}
	total, err := api.PageCount(context.Background(), rc, pdfConf())
	rc.Close()
	if err != nil {
		dto.Fail(c, 400, pdfErrorText(err))
		return
	}
	sel, err := parsePdfPages(in.Pages, total)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	if sel == nil || len(sel) >= total {
		dto.Fail(c, 400, "不能删除全部页面，至少保留 1 页")
		return
	}
	out := pdfOutputName(e, "-删除页.pdf", in.Name)
	pdfTransform(c, p.ID, p.Name, d, vp, filepath.Dir(vp), out, func(rs io.ReadSeeker, w io.Writer) error {
		_, _ = rs.Seek(0, 0)
		return api.RemovePages(context.Background(), rs, w, pdfPagesStrings(sel), pdfConf())
	}, "pdf_delete_pages", gin.H{"pages": pdfPagesStrings(sel), "remaining": total - len(sel)})
	touchPolicyUsage(p.ID)
}

// PdfCompress 使用 pdfcpu Optimize 压缩 PDF，返回前后体积
func (h *SiteHandler) PdfCompress(c *gin.Context) {
	if !requireWritable(c) {
		return
	}
	var in struct {
		PolicyID uint   `json:"policyId" binding:"required"`
		Path     string `json:"path" binding:"required"`
		Name     string `json:"name"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	p, d, ok := h.resolveWritableByID(in.PolicyID, c)
	if !ok {
		return
	}
	vp, err := fscore.Clean(in.Path)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	e, err := checkPdfEntry(d, vp)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	out := pdfOutputName(e, "-压缩.pdf", in.Name)
	pdfTransform(c, p.ID, p.Name, d, vp, filepath.Dir(vp), out, func(rs io.ReadSeeker, w io.Writer) error {
		_, _ = rs.Seek(0, 0)
		return api.Optimize(context.Background(), rs, w, pdfConf(), nil)
	}, "pdf_compress", gin.H{"beforeSize": e.Size})
	touchPolicyUsage(p.ID)
}

// PdfEncrypt 使用 AES-256 加密 PDF（用户密码打开，所有者密码管理权限）
func (h *SiteHandler) PdfEncrypt(c *gin.Context) {
	if !requireWritable(c) {
		return
	}
	var in struct {
		PolicyID      uint   `json:"policyId" binding:"required"`
		Path          string `json:"path" binding:"required"`
		UserPassword  string `json:"userPassword"`
		OwnerPassword string `json:"ownerPassword"`
		Name          string `json:"name"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	if strings.TrimSpace(in.UserPassword) == "" {
		dto.Fail(c, 400, "请设置打开密码（用户密码）")
		return
	}
	ownerPW := strings.TrimSpace(in.OwnerPassword)
	if ownerPW == "" {
		ownerPW = in.UserPassword
	}
	p, d, ok := h.resolveWritableByID(in.PolicyID, c)
	if !ok {
		return
	}
	vp, err := fscore.Clean(in.Path)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	e, err := checkPdfEntry(d, vp)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	out := pdfOutputName(e, "-加密.pdf", in.Name)
	pdfTransform(c, p.ID, p.Name, d, vp, filepath.Dir(vp), out, func(rs io.ReadSeeker, w io.Writer) error {
		_, _ = rs.Seek(0, 0)
		conf := pdfConf()
		// pdfcpu API.Encrypt 直接使用当前 UserPW/OwnerPW 作为加密密码；
		// 对未加密文件 OwnerPW 必须非空（未设置所有者密码时与打开密码相同）。
		conf.UserPW = in.UserPassword
		conf.OwnerPW = ownerPW
		conf.EncryptUsingAES = true
		conf.EncryptKeyLength = 256
		conf.Permissions = model.PermissionsAll
		return api.Encrypt(context.Background(), rs, w, conf)
	}, "pdf_encrypt", gin.H{"algorithm": "AES-256"})
	touchPolicyUsage(p.ID)
}

// PdfDecrypt 去除已加密 PDF 的打开密码
func (h *SiteHandler) PdfDecrypt(c *gin.Context) {
	if !requireWritable(c) {
		return
	}
	var in struct {
		PolicyID uint   `json:"policyId" binding:"required"`
		Path     string `json:"path" binding:"required"`
		Password string `json:"password"`
		Name     string `json:"name"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	p, d, ok := h.resolveWritableByID(in.PolicyID, c)
	if !ok {
		return
	}
	vp, err := fscore.Clean(in.Path)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	e, err := checkPdfEntry(d, vp)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	out := pdfOutputName(e, "-解密.pdf", in.Name)
	pdfTransform(c, p.ID, p.Name, d, vp, filepath.Dir(vp), out, func(rs io.ReadSeeker, w io.Writer) error {
		_, _ = rs.Seek(0, 0)
		conf := pdfConf()
		// pdfcpu 解密需要所有者密码（未单独设置时加密默认与打开密码相同）；
		// 同时把密码放入 UserPW，兼容仅知道打开密码的场景。
		conf.OwnerPW = in.Password
		conf.UserPW = in.Password
		return api.Decrypt(context.Background(), rs, w, conf)
	}, "pdf_decrypt", gin.H{})
	touchPolicyUsage(p.ID)
}

// PdfWatermark 为全部或指定页添加文字水印（旋转半透明居中）
func (h *SiteHandler) PdfWatermark(c *gin.Context) {
	if !requireWritable(c) {
		return
	}
	var in struct {
		PolicyID uint    `json:"policyId" binding:"required"`
		Path     string  `json:"path" binding:"required"`
		Text     string  `json:"text" binding:"required"`
		Pages    string  `json:"pages"`
		Opacity  float64 `json:"opacity"`
		Rotation float64 `json:"rotation"`
		FontSize int     `json:"fontSize"`
		Color    string  `json:"color"`
		Name     string  `json:"name"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || strings.TrimSpace(in.Text) == "" {
		dto.Fail(c, 400, "请填写水印文字")
		return
	}
	if strings.ContainsAny(in.Text, ",\n\r") {
		dto.Fail(c, 400, "水印文字不能包含逗号或换行")
		return
	}
	if len([]rune(in.Text)) > 80 {
		dto.Fail(c, 400, "水印文字过长（最多 80 字）")
		return
	}
	opacity := in.Opacity
	if opacity <= 0 || opacity > 1 {
		opacity = 0.3
	}
	rotation := in.Rotation
	if rotation == 0 {
		rotation = 45
	}
	if rotation < -180 || rotation > 180 {
		dto.Fail(c, 400, "水印角度需在 -180° ~ 180° 之间")
		return
	}
	fontSize := in.FontSize
	if fontSize <= 0 {
		fontSize = 48
	}
	if fontSize < 8 || fontSize > 200 {
		dto.Fail(c, 400, "水印字号需在 8 ~ 200 之间")
		return
	}
	color := strings.TrimSpace(in.Color)
	if color == "" {
		color = "#808080"
	}
	if !strings.HasPrefix(color, "#") || (len(color) != 7 && len(color) != 4) {
		dto.Fail(c, 400, "水印颜色需为 #RRGGBB 或 #RGB")
		return
	}
	p, d, ok := h.resolveWritableByID(in.PolicyID, c)
	if !ok {
		return
	}
	vp, err := fscore.Clean(in.Path)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	e, err := checkPdfEntry(d, vp)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	pages, err := parsePdfPages(in.Pages, 1<<20)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	var sel []string
	if pages != nil {
		rc, err := d.Open(vp)
		if err != nil {
			dto.Fail(c, 404, "打开失败")
			return
		}
		total, err := api.PageCount(context.Background(), rc, pdfConf())
		rc.Close()
		if err != nil {
			dto.Fail(c, 400, pdfErrorText(err))
			return
		}
		pages, err = parsePdfPages(in.Pages, total)
		if err != nil {
			dto.Fail(c, 400, err.Error())
			return
		}
		sel = pdfPagesStrings(pages)
	}
	desc := fmt.Sprintf("points:%d, scalefactor:0.9, rotation:%.0f, opacity:%.2f, color:%s, position:c", fontSize, rotation, opacity, color)
	out := pdfOutputName(e, "-水印.pdf", in.Name)
	pdfTransform(c, p.ID, p.Name, d, vp, filepath.Dir(vp), out, func(rs io.ReadSeeker, w io.Writer) error {
		_, _ = rs.Seek(0, 0)
		conf := pdfConf()
		wm, err := api.TextWatermark(context.Background(), in.Text, desc, true, false, 0, conf)
		if err != nil {
			return err
		}
		if sel != nil {
			_, _ = rs.Seek(0, 0)
		}
		return api.AddWatermarks(context.Background(), rs, w, sel, wm, conf)
	}, "pdf_watermark", gin.H{"text": in.Text})
	touchPolicyUsage(p.ID)
}

// PdfImagesToPDF 将上传的图片按顺序合成为新 PDF（A4 居中适配）
func (h *SiteHandler) PdfImagesToPDF(c *gin.Context) {
	if !requireWritable(c) {
		return
	}
	var in struct {
		PolicyID uint   `json:"policyId" binding:"required"`
		Dir      string `json:"dir"`
		Name     string `json:"name"`
		Images   []struct {
			Name string `json:"name"`
			Data string `json:"data"`
		} `json:"images" binding:"required"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || len(in.Images) == 0 {
		dto.Fail(c, 400, "请至少选择 1 张图片")
		return
	}
	if len(in.Images) > pdfImportMaxImages {
		dto.Fail(c, 400, fmt.Sprintf("一次最多导入 %d 张图片", pdfImportMaxImages))
		return
	}
	p, d, ok := h.resolveWritableByID(in.PolicyID, c)
	if !ok {
		return
	}
	dirRaw := strings.TrimSpace(in.Dir)
	if dirRaw == "" {
		dirRaw = "/"
	}
	dir, err := fscore.Clean(dirRaw)
	if err != nil {
		dto.Fail(c, 400, "目录无效："+err.Error())
		return
	}
	if st, err := d.Stat(dir); err != nil || !st.IsDir {
		dto.Fail(c, 400, "目标目录不存在")
		return
	}
	readers := make([]io.Reader, 0, len(in.Images))
	total := 0
	for i, img := range in.Images {
		raw := img.Data
		if idx := strings.Index(raw, ","); strings.HasPrefix(raw, "data:") && idx > 0 {
			raw = raw[idx+1:]
		}
		data, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			dto.Fail(c, 400, fmt.Sprintf("第 %d 张图片数据无效", i+1))
			return
		}
		if len(data) == 0 {
			dto.Fail(c, 400, fmt.Sprintf("第 %d 张图片为空", i+1))
			return
		}
		if len(data) > pdfImportMaxImageSize {
			dto.Fail(c, 400, fmt.Sprintf("第 %d 张图片超过 20MB 上限", i+1))
			return
		}
		total += len(data)
		if total > pdfImportMaxTotal {
			dto.Fail(c, 400, "图片总大小超过 100MB 上限")
			return
		}
		ext := strings.ToLower(filepath.Ext(strings.TrimSpace(img.Name)))
		switch ext {
		case ".jpg", ".jpeg", ".png", ".tif", ".tiff", ".webp":
		default:
			dto.Fail(c, 400, fmt.Sprintf("第 %d 张图片格式不受支持（支持 JPG/PNG/TIFF/WebP）", i+1))
			return
		}
		// pdfcpu 依据图片内容识别格式，这里直接传字节流
		readers = append(readers, bytes.NewReader(data))
	}
	var buf bytes.Buffer
	imp := pdfcpu.DefaultImportConfig()
	if err := api.ImportImages(context.Background(), nil, &buf, readers, imp, pdfConf()); err != nil {
		dto.Fail(c, 400, pdfErrorText(err))
		return
	}
	base := strings.TrimSpace(in.Name)
	if base == "" {
		base = "图片合成.pdf"
	}
	if !strings.EqualFold(filepath.Ext(base), ".pdf") {
		base += ".pdf"
	}
	out := uniquePdfName(d, dir, base)
	outVP, _ := fscore.Join(dir, out)
	if !checkQuota(c, ctxOf(c), p.ID, int64(buf.Len())) {
		return
	}
	if err := d.CreateFile(outVP, bytes.NewReader(buf.Bytes())); err != nil {
		dto.Fail(c, 500, "写入失败："+err.Error())
		return
	}
	adjustPolicyUsage(ctxOf(c).user.ID, p.ID, int64(buf.Len()))
	touchPolicyUsage(p.ID)
	middleware.Audit(c, "pdf_images_to_pdf", fmt.Sprintf("%d 张图片 → %s", len(in.Images), outVP))
	dto.OK(c, gin.H{"path": outVP, "name": out, "count": len(in.Images), "size": buf.Len()})
}
