package driver

import (
	"bufio"
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"cloudpan/internal/fscore"
	"cloudpan/internal/model"
)

const apiBaidu = "https://pan.baidu.com/rest/2.0/xpan"
const apiBaiduUpload = "https://d.pcs.baidu.com/rest/2.0/pcs"

// baiduErr 百度网盘业务错误（errno 非零 = HTTP 200 但操作失败）
type baiduErr struct {
	Errno  int
	ErrMsg string
}

func (e *baiduErr) Error() string {
	if e.ErrMsg != "" {
		return fmt.Sprintf("百度网盘错误(errno=%d): %s", e.Errno, e.ErrMsg)
	}
	return fmt.Sprintf("百度网盘错误(errno=%d)", e.Errno)
}

// isBaiduErr 判断错误是否为百度网盘业务错误（供调用方按 errno 做差异化处理）
func isBaiduErr(err error) (*baiduErr, bool) {
	var be *baiduErr
	if errors.As(err, &be) {
		return be, true
	}
	return nil, false
}

// baiduCheck 检查响应中的 errno，非零则返回 baiduErr。
// 百度 API 的 HTTP 200 + errno 业务错误是最容易漏检的陷阱：
// 旧驱动从不检查 errno，导致目录不存在/配额满/权限不足等全部被当成功。
func baiduCheck(m map[string]interface{}) error {
	if m == nil {
		return fmt.Errorf("百度网盘响应为空")
	}
	// 百度 API 错误码字段不统一：errno / error_code
	errno := int(jnum(m, "errno"))
	if errno == 0 {
		errno = int(jnum(m, "error_code"))
	}
	if errno == 0 {
		return nil
	}
	// 百度 API 错误消息字段不统一：errno_name / error_msg / error_int / request_id
	errMsg := jstr(m, "errno_name")
	if errMsg == "" {
		errMsg = jstr(m, "error_msg")
	}
	if errMsg == "" {
		errMsg = jstr(m, "error_int")
	}
	return &baiduErr{Errno: errno, ErrMsg: errMsg}
}

// baiduErrMessage 把 baiduErr 转成用户可读的中文消息（供 handler 层直接展示）
func baiduErrMessage(err error) string {
	be, ok := isBaiduErr(err)
	if !ok {
		return err.Error()
	}
	switch be.Errno {
	case -1:
		return "百度网盘操作失败（未知错误）"
	case 2:
		return "百度网盘参数错误"
	case -6:
		return "百度网盘授权已过期，请重新扫码授权"
	case -7:
		return "百度网盘 token 无效，请重新扫码授权"
	case -8:
		return "百度网盘 refresh_token 无效，请重新扫码授权"
	case 31066:
		return "百度网盘文件/目录不存在"
	case 31067:
		return "百度网盘文件/目录已存在"
	case 12:
		return "百度网盘目标位置已存在同名文件"
	case 31011:
		return "百度网盘应用权限不足，请在开放平台申请上传接口白名单"
	case 31099:
		return "百度网盘上传接口需要应用白名单审批，当前为只读模式"
	case -23:
		return "百度网盘文件已存在"
	case -25:
		return "百度网盘目录不存在"
	case 40018:
		return "百度网盘空间已满，无法上传"
	default:
		if be.ErrMsg != "" {
			return fmt.Sprintf("百度网盘错误(%d): %s", be.Errno, be.ErrMsg)
		}
		return fmt.Sprintf("百度网盘错误(errno=%d)", be.Errno)
	}
}

// Baidu 百度网盘开放平台驱动（官方 API）
//
// 2026-12-22 彻底重做：
//   - errno 全面检查（HTTP 200 + 业务错误不再被当成功）
//   - List 分页循环（>1000 项不再截断）
//   - token() 互斥锁 + 刷新落库原子化（并发安全）
//   - Open 流式 Range reader（不再整文件进内存）
//   - DirectURL 正确的 URL 拼接（不假设 dlink 带 ?）
//   - Capabilities 诚实化（Upload 与 readOnly 一致）
//   - 删除死代码 idCache（百度用全路径，不需要 ID 缓存）
type Baidu struct {
	PolicyID     uint
	ClientID     string
	ClientSecret string
	RefreshToken string
	AccessToken  string
	tokenExpire  time.Time
	tokenMu      sync.Mutex
	http         *http.Client
	readOnly     bool
}

func NewBaidu(p *model.Policy) (fscore.Driver, error) {
	o := p.Opts()
	if o["access_token"] == "" && o["refresh_token"] == "" {
		return nil, fmt.Errorf("百度网盘需要 access_token 或 refresh_token（开放平台 OAuth 授权后获取）")
	}
	return &Baidu{
		PolicyID: p.ID, ClientID: o["client_id"], ClientSecret: o["client_secret"],
		RefreshToken: o["refresh_token"], AccessToken: o["access_token"],
		http:     &http.Client{Timeout: 120 * time.Second},
		readOnly: o["allow_upload"] != "true",
	}, nil
}

// BaiduAuthURL 构造授权页地址。redirectURI 传系统回调地址（扫码绑定）或 "oob"（授权码粘贴）
func BaiduAuthURL(clientID, redirectURI, state string) string {
	if redirectURI == "" {
		redirectURI = "oob"
	}
	u := "https://openapi.baidu.com/oauth/2.0/authorize?response_type=code&client_id=" + url.QueryEscape(clientID) +
		"&redirect_uri=" + url.QueryEscape(redirectURI) + "&scope=basic,netdisk"
	if state != "" {
		u += "&state=" + url.QueryEscape(state)
	}
	return u
}

// BaiduExchangeCode 授权码换 token（redirectURI 必须与授权页所用一致）
func BaiduExchangeCode(clientID, clientSecret, code, redirectURI string) (access, refresh string, err error) {
	if redirectURI == "" {
		redirectURI = "oob"
	}
	u := fmt.Sprintf("https://openapi.baidu.com/oauth/2.0/token?grant_type=authorization_code&code=%s&client_id=%s&client_secret=%s&redirect_uri=%s",
		url.QueryEscape(code), url.QueryEscape(clientID), url.QueryEscape(clientSecret), url.QueryEscape(redirectURI))
	m, err := jreq("GET", u, nil, nil)
	if err != nil {
		return "", "", err
	}
	return jstr(m, "access_token"), jstr(m, "refresh_token"), nil
}

// token 返回有效 access_token。
// 互斥锁保证并发安全；刷新后的新 token 立即落库（persistPolicyOpt），
// 否则驱动实例缓存（10 分钟）销毁后新 refresh_token 丢失 = 授权永久失效。
func (d *Baidu) token() (string, error) {
	d.tokenMu.Lock()
	defer d.tokenMu.Unlock()

	// 已有 access_token 且尚未到刷新时刻（或来自数据库、尚未知过期时间）时直接复用。
	// 百度 OAuth 对频繁 refresh 有风控（"Trigger security policy" HTTP 400），
	// 不能每次新建驱动/进程重启都强制刷新，否则会把仍然有效的 token 误判为失败。
	if d.AccessToken != "" && (d.tokenExpire.IsZero() || time.Now().Before(d.tokenExpire)) {
		return d.AccessToken, nil
	}
	if d.RefreshToken == "" {
		return "", fmt.Errorf("百度网盘授权已失效（无 refresh_token），请重新授权")
	}
	u := fmt.Sprintf("https://openapi.baidu.com/oauth/2.0/token?grant_type=refresh_token&client_id=%s&client_secret=%s&refresh_token=%s",
		url.QueryEscape(d.ClientID), url.QueryEscape(d.ClientSecret), url.QueryEscape(d.RefreshToken))
	m, err := jreq("GET", u, nil, nil)
	if err != nil {
		// 续期被风控/网络失败时，若手里还有既有 access_token 则继续尝试使用，
		// 由具体 API 的 errno 决定是否真的失效；避免额度/列表直接退化成 0。
		if d.AccessToken != "" {
			d.tokenExpire = time.Now().Add(5 * time.Minute)
			return d.AccessToken, nil
		}
		return "", fmt.Errorf("百度网盘 token 续期失败: %w", err)
	}
	d.AccessToken = jstr(m, "access_token")
	if rt := jstr(m, "refresh_token"); rt != "" {
		d.RefreshToken = rt
		// refresh_token 轮换：旧值作废，必须立即落库
		persistPolicyOpt(d.PolicyID, "refresh_token", rt)
	}
	persistPolicyOpt(d.PolicyID, "access_token", d.AccessToken)
	exp := jnum(m, "expires_in")
	if exp < 300 {
		exp = 7200
	}
	d.tokenExpire = time.Now().Add(time.Duration(exp-120) * time.Second)
	if d.AccessToken == "" {
		return "", fmt.Errorf("百度网盘未返回 token")
	}
	return d.AccessToken, nil
}

// List 列出目录内容（分页循环，>1000 项不再截断）
func (d *Baidu) List(dir string) ([]fscore.Entry, error) {
	c, err := fscore.Clean(dir)
	if err != nil {
		return nil, err
	}
	t, err := d.token()
	if err != nil {
		return nil, err
	}
	var out []fscore.Entry
	page := 1
	for {
		u := fmt.Sprintf("%s/file?method=list&access_token=%s&dir=%s&limit=1000&page=%d",
			apiBaidu, t, url.QueryEscape(c), page)
		m, err := jreq("GET", u, nil, nil)
		if err != nil {
			return nil, fmt.Errorf("百度网盘列表失败: %w", err)
		}
		if err := baiduCheck(m); err != nil {
			return nil, err
		}
		list := jarr(m, "list")
		if len(list) == 0 {
			break
		}
		for _, it := range list {
			f, ok := it.(map[string]interface{})
			if !ok {
				continue
			}
			p := jstr(f, "path")
			name := path.Base(p)
			if name == "." || name == "/" {
				continue
			}
			isDir := jnum(f, "isdir") == 1
			ext := ""
			if !isDir {
				if i := strings.LastIndex(name, "."); i > 0 {
					ext = strings.ToLower(name[i+1:])
				}
			}
			out = append(out, fscore.Entry{
				Name: name, IsDir: isDir, Size: int64(jnum(f, "size")),
				ModTime: int64(jnum(f, "server_mtime")) * 1000, Ext: ext,
			})
		}
		// 不足一页 = 最后一页
		if len(list) < 1000 {
			break
		}
		page++
	}
	sortEntries(out)
	return out, nil
}

func (d *Baidu) Stat(p string) (*fscore.Entry, error) {
	c, _ := fscore.Clean(p)
	if c == "/" {
		return &fscore.Entry{Name: "/", IsDir: true}, nil
	}
	items, err := d.List(path.Dir(p))
	if err != nil {
		return nil, err
	}
	base := path.Base(p)
	for _, it := range items {
		if it.Name == base {
			return &it, nil
		}
	}
	return nil, os.ErrNotExist
}

func (d *Baidu) Mkdir(dir string) error {
	if d.readOnly {
		return fmt.Errorf("百度网盘当前为只读模式（需在存储策略中开启「允许上传」）")
	}
	c, err := fscore.Clean(dir)
	if err != nil {
		return err
	}
	t, err := d.token()
	if err != nil {
		return err
	}
	// rtype=0: 如果目录已存在则返回错误（而不是创建带时间戳的重复目录）
	form := url.Values{"path": {c}, "isdir": {"1"}, "rtype": {"0"}, "block_list": {"[]"}}
	m, err := jreq("POST", apiBaidu+"/file?method=create&access_token="+t,
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, []byte(form.Encode()))
	if err != nil {
		return wrapBaiduErr(err)
	}
	// 如果目录已存在（errno=31065 或类似错误），视为成功（目录已存在，无需创建）
	if berr, ok := isBaiduErr(baiduCheck(m)); ok && (berr.Errno == 31065 || strings.Contains(berr.ErrMsg, "已存在")) {
		return nil
	}
	return baiduCheck(m)
}

func (d *Baidu) Rename(p, newName string) error {
	if d.readOnly {
		return fmt.Errorf("百度网盘当前为只读模式")
	}
	c, _ := fscore.Clean(p)
	t, err := d.token()
	if err != nil {
		return err
	}
	form := url.Values{"filelist": {fmt.Sprintf(`[{"path":%q,"newname":%q}]`, c, newName)}}
	m, err := jreq("POST", apiBaidu+"/filemanager?method=filemanager&opera=rename&access_token="+t,
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, []byte(form.Encode()))
	if err != nil {
		return wrapBaiduErr(err)
	}
	return baiduCheck(m)
}

func (d *Baidu) Move(src, dstDir string) error {
	return d.moveToDirWithName(src, dstDir, path.Base(src))
}

// moveToDirWithName 把 src 移动到 dstDir 并指定最终文件名（上传临时文件名与目标名可能不同）。
func (d *Baidu) moveToDirWithName(src, dstDir, newName string) error {
	if d.readOnly {
		return fmt.Errorf("百度网盘当前为只读模式")
	}
	sc, _ := fscore.Clean(src)
	dc, _ := fscore.Clean(dstDir)
	t, err := d.token()
	if err != nil {
		return err
	}
	form := url.Values{"filelist": {fmt.Sprintf(`[{"path":%q,"dest":%q,"newname":%q}]`, sc, dc, newName)}}
	m, err := jreq("POST", apiBaidu+"/filemanager?method=filemanager&opera=move&access_token="+t,
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, []byte(form.Encode()))
	if err != nil {
		return wrapBaiduErr(err)
	}
	return baiduCheck(m)
}

func (d *Baidu) Copy(src, dstDir string) error {
	if d.readOnly {
		return fmt.Errorf("百度网盘当前为只读模式")
	}
	sc, _ := fscore.Clean(src)
	dc, _ := fscore.Clean(dstDir)
	t, err := d.token()
	if err != nil {
		return err
	}
	form := url.Values{"filelist": {fmt.Sprintf(`[{"path":%q,"dest":%q,"newname":%q}]`, sc, dc, path.Base(sc))}}
	m, err := jreq("POST", apiBaidu+"/filemanager?method=filemanager&opera=copy&access_token="+t,
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, []byte(form.Encode()))
	if err != nil {
		return wrapBaiduErr(err)
	}
	return baiduCheck(m)
}

func (d *Baidu) Delete(p string) error {
	if d.readOnly {
		return fmt.Errorf("百度网盘当前为只读模式")
	}
	c, _ := fscore.Clean(p)
	t, err := d.token()
	if err != nil {
		return err
	}
	form := url.Values{"filelist": {fmt.Sprintf(`[%q]`, c)}}
	m, err := jreq("POST", apiBaidu+"/filemanager?method=filemanager&opera=delete&access_token="+t,
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, []byte(form.Encode()))
	if err != nil {
		return wrapBaiduErr(err)
	}
	return baiduCheck(m)
}

// DirectURL 获取下载直链。
// 百度 API 的 multimedia/filemetas 需要 fs_id（文件ID），不是路径。
// 所以先调用 file/list API 获取文件的 fs_id，再用 fs_id 调用 filemetas 获取 dlink。
func (d *Baidu) DirectURL(p string) (string, error) {
	c, err := fscore.Clean(p)
	if err != nil {
		return "", err
	}
	parent := path.Dir(c)
	base := path.Base(c)

	t, err := d.token()
	if err != nil {
		return "", err
	}

	// 第一步：调用 file/list 获取父目录内容，找到目标文件的 fs_id
	listURL := fmt.Sprintf("%s/file?method=list&access_token=%s&dir=%s&limit=1000", apiBaidu, t, url.QueryEscape(parent))
	m, err := jreq("GET", listURL, nil, nil)
	if err != nil {
		return "", fmt.Errorf("列出父目录失败: %w", err)
	}
	if err := baiduCheck(m); err != nil {
		return "", err
	}

	// 从列表中找目标文件
	var fsID string
	list := jarr(m, "list")
	for _, it := range list {
		f, ok := it.(map[string]interface{})
		if !ok {
			continue
		}
		filePath := jstr(f, "path")
		fileName := path.Base(filePath)
		// fs_id 可能是字符串或数字（大数在 JSON 中可能被解析为 float）
		fsID = jstr(f, "fs_id")
		if fsID == "" {
			if fsIDFloat, ok := f["fs_id"].(float64); ok {
				fsID = fmt.Sprintf("%.0f", fsIDFloat)
			}
		}
		if fileName == base && fsID != "" {
			break
		}
	}
	if fsID == "" {
		return "", fmt.Errorf("未找到文件或缺少文件ID: %s (在 %s 中)", base, parent)
	}

	// 第二步：用 fs_id 调用 filemetas 获取 dlink
	form := url.Values{"fsids": {fmt.Sprintf(`[%s]`, fsID)}}
	apiURL := fmt.Sprintf("%s/multimedia?method=filemetas&access_token=%s&dlink=1", apiBaidu, t)
	m, err = jreq("POST", apiURL,
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, []byte(form.Encode()))
	if err != nil {
		return "", err
	}
	if err := baiduCheck(m); err != nil {
		return "", err
	}
	metas := jarr(m, "list")
	if len(metas) == 0 {
		return "", fmt.Errorf("未获取到下载链接（文件可能不存在或无权限）")
	}
	f, ok := metas[0].(map[string]interface{})
	if !ok {
		return "", fmt.Errorf("下载链接响应格式异常")
	}
	dlink := jstr(f, "dlink")
	if dlink == "" {
		return "", fmt.Errorf("未获取到下载链接")
	}
	// 正确拼接 access_token：dlink 可能已含 ? 参数
	u, err := url.Parse(dlink)
	if err != nil {
		return dlink + "&access_token=" + t, nil // fallback
	}
	q := u.Query()
	q.Set("access_token", t)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// Open 流式下载：基于 HTTP Range 的 ReadSeekCloser，不再整文件进内存。
// 每次 Seek 后按需取 1MB 块，适合大文件顺序读取（跨盘拷贝场景）。
func (d *Baidu) Open(p string) (fscore.ReadSeekCloser, error) {
	dlink, err := d.DirectURL(p)
	if err != nil {
		return nil, err
	}
	entry, err := d.Stat(p)
	if err != nil {
		return nil, err
	}
	return &baiduRangeReader{
		http: d.http,
		url:  dlink,
		size: entry.Size,
	}, nil
}

// baiduRangeReader 基于 HTTP Range 的流式读取器。
// 解决旧驱动 io.ReadAll 整文件进内存的问题（跨盘拷贝大文件 = OOM）。
// Read 按需取 1MB 块；Seek 使当前缓冲失效，下次 Read 从新位置取。
type baiduRangeReader struct {
	http   *http.Client
	url    string
	size   int64
	pos    int64
	buf    []byte
	bufPos int
}

const rangeChunk = 1 << 20 // 1MB

func (r *baiduRangeReader) Read(p []byte) (int, error) {
	if r.pos >= r.size {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	if r.bufPos >= len(r.buf) {
		rangeStart := r.pos
		rangeEnd := r.pos + rangeChunk - 1
		if rangeEnd >= r.size {
			rangeEnd = r.size - 1
		}
		req, err := http.NewRequest("GET", r.url, nil)
		if err != nil {
			return 0, err
		}
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", rangeStart, rangeEnd))
		req.Header.Set("User-Agent", "pan.baidu.com;netdisk")
		resp, err := r.http.Do(req)
		if err != nil {
			return 0, fmt.Errorf("百度网盘下载失败: %w", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
			return 0, fmt.Errorf("百度网盘下载失败 HTTP %d", resp.StatusCode)
		}
		r.buf, err = io.ReadAll(resp.Body)
		if err != nil {
			return 0, err
		}
		r.bufPos = 0
		if len(r.buf) == 0 {
			return 0, io.EOF
		}
	}
	n := copy(p, r.buf[r.bufPos:])
	r.bufPos += n
	r.pos += int64(n)
	return n, nil
}

func (r *baiduRangeReader) Seek(offset int64, whence int) (int64, error) {
	var newPos int64
	switch whence {
	case io.SeekStart:
		newPos = offset
	case io.SeekCurrent:
		newPos = r.pos + offset
	case io.SeekEnd:
		newPos = r.size + offset
	}
	if newPos < 0 {
		newPos = 0
	}
	if newPos > r.size {
		newPos = r.size
	}
	r.pos = newPos
	r.buf = nil
	r.bufPos = 0
	return newPos, nil
}

func (r *baiduRangeReader) Close() error {
	r.buf = nil
	return nil
}

// baiduChunkSize 百度普通账号分片固定 4MB；小文件阈值同为 4MB。
const baiduChunkSize = 4 << 20

var baiduUploadSeq uint64

// baiduSpoolDir 不可寻址 Reader（如浏览器分片合并流）上传大文件时的临时落盘目录。
// 由 main 启动时设置为数据盘上的 upload_tmp；默认 os.TempDir() 仅作兼容，生产 /tmp 是 tmpfs 不能放 GB 级文件。
var baiduSpoolDir string

// SetBaiduSpoolDir 设置百度大文件上传的临时落盘目录（必须位于有足够空间的持久磁盘，而不是 tmpfs）。
func SetBaiduSpoolDir(dir string) {
	if strings.TrimSpace(dir) != "" {
		baiduSpoolDir = dir
	}
}

func baiduSpoolTemp() (*os.File, error) {
	dir := baiduSpoolDir
	if dir == "" {
		dir = os.TempDir()
	}
	_ = os.MkdirAll(dir, 0o755)
	return os.CreateTemp(dir, "baidu-upload-*.part")
}

// CreateFile 上传文件到百度网盘。
// 小文件（<=4MB）单步上传；大文件按 4MB 分片上传（precreate → locateupload → superfile2 → create）。
// 可寻址输入（本地文件/云盘 Range reader/跨盘任务）直接扫描计算分片 MD5 后原位分片读取，零整文件内存/不落盘；
// 不可寻址输入才在 upload_tmp 临时落盘。内存峰值约 4MB，跨盘复制 GB 级文件不 OOM。
// readOnly 模式下拒绝写入。
func (d *Baidu) CreateFile(p string, r io.Reader) error {
	if d.readOnly {
		return fmt.Errorf("百度网盘当前为只读模式（需在存储策略中开启「允许上传」）")
	}
	c, err := fscore.Clean(p)
	if err != nil {
		return err
	}
	t, err := d.token()
	if err != nil {
		return err
	}
	// 确保父目录存在
	parent := path.Dir(c)
	if parent != "/" {
		if err := d.ensureDir(parent, t); err != nil {
			return err
		}
	}
	if rs, ok := r.(io.ReadSeeker); ok {
		return d.createFileSeekable(c, rs, t)
	}
	// 不可寻址输入：先窥探 4MB+1 字节决定走小文件直传还是分片；bufio 只保留约 4MB 内存
	br := bufio.NewReaderSize(r, baiduChunkSize+1)
	head, perr := br.Peek(baiduChunkSize + 1)
	if perr != nil && perr != io.EOF && perr != bufio.ErrBufferFull {
		return perr
	}
	if len(head) <= baiduChunkSize {
		data := append([]byte(nil), head...)
		return d.singleUpload(c, data, int64(len(data)), t)
	}
	return d.chunkedUploadStream(c, br, t)
}

// createFileSeekable 面向可寻址输入的零落盘流式上传：
// 先按 4MB 分片顺序扫描一遍得到各片 MD5 与总大小，再 seek 回起点逐片上传；
// 读取器由调用方提供，不使用 /tmp，也不把整文件读入内存。
func (d *Baidu) createFileSeekable(filePath string, rs io.ReadSeeker, t string) error {
	base, err := rs.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	first := make([]byte, baiduChunkSize)
	n, rerr := io.ReadFull(rs, first)
	if rerr == io.EOF || rerr == io.ErrUnexpectedEOF {
		if _, serr := rs.Seek(base, io.SeekStart); serr != nil {
			return serr
		}
		return d.singleUpload(filePath, first[:n], int64(n), t)
	}
	if rerr != nil {
		return rerr
	}
	// 正好 4MB 的文件：再多探 1 字节确认是否已到 EOF
	var probe [1]byte
	pn, perr := rs.Read(probe[:])
	if pn == 0 && perr == io.EOF {
		if _, serr := rs.Seek(base, io.SeekStart); serr != nil {
			return serr
		}
		return d.singleUpload(filePath, first[:baiduChunkSize], baiduChunkSize, t)
	}
	if perr != nil && perr != io.EOF {
		return perr
	}
	// >4MB：从第 2 个 4MB 分片继续扫描计算 MD5（不读第 1 片，省一次拷贝）
	if _, err := rs.Seek(base+baiduChunkSize, io.SeekStart); err != nil {
		return err
	}
	h0 := md5.Sum(first[:baiduChunkSize])
	blockMD5s := []string{hex.EncodeToString(h0[:])}
	size := int64(baiduChunkSize)
	buf := make([]byte, baiduChunkSize)
	for {
		n, rerr := io.ReadFull(rs, buf)
		if n > 0 {
			sum := md5.Sum(buf[:n])
			blockMD5s = append(blockMD5s, hex.EncodeToString(sum[:]))
			size += int64(n)
		}
		if rerr == io.EOF || rerr == io.ErrUnexpectedEOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if _, err := rs.Seek(base, io.SeekStart); err != nil {
		return err
	}
	return d.chunkedUpload(filePath, rs, size, blockMD5s, base, t)
}

// ensureDir 递归确保父目录存在
func (d *Baidu) ensureDir(dir string, t string) error {
	if dir == "/" {
		return nil
	}
	_, err := d.Stat(dir)
	if err == nil {
		return nil
	}
	// 递归创建父目录
	parent := path.Dir(dir)
	if parent != dir {
		if err := d.ensureDir(parent, t); err != nil {
			return err
		}
	}
	return d.Mkdir(dir)
}

// uploadTempAppPath 为本次上传生成全局唯一的 /apps/cloudpan 临时路径。
// 直接上传到目标同名临时文件会与并发上传同名文件互相覆盖，且百度移动接口要求先落应用目录。
func uploadTempAppPath(filePath string) string {
	base := path.Base(filePath)
	if len(base) > 120 {
		ext := path.Ext(base)
		if len(ext) > 24 {
			ext = ""
		}
		base = base[:96] + ext
	}
	return fmt.Sprintf("/apps/cloudpan/cpup-%d-%d-%s", time.Now().UnixNano(), atomic.AddUint64(&baiduUploadSeq, 1), base)
}

// baiduTargetExistsErr 判断移动失败是否因为目标目录已有同名文件。
// 百度 filemanager move 不支持覆盖：目标同名时返回 errno=12（部分场景返回 -8/31063/31065/31067）。
func baiduTargetExistsErr(err error) bool {
	be, ok := isBaiduErr(err)
	if !ok {
		return false
	}
	switch be.Errno {
	case 12, -8, 31063, 31065, 31067:
		return true
	}
	return false
}

// baiduBackupName 为覆盖保存时的旧文件生成同目录唯一备份名（短文件名，避免超出百度名称限制）。
func baiduBackupName(dstName string) string {
	ext := path.Ext(dstName)
	if len(ext) > 24 {
		ext = ""
	}
	return fmt.Sprintf("cpbak-%d-%d%s", time.Now().UnixNano(), atomic.AddUint64(&baiduUploadSeq, 1), ext)
}

// moveUploadedToTarget 把上传到应用目录的临时文件移动到用户目标路径。
// 覆盖已有文件时不能直接 move（百度返回 errno=12），也不能先删旧文件再移动（移动失败会丢旧数据）：
// 先把旧文件改为同目录备份名，再把新文件移到目标名，成功后清理备份；新文件移动失败则把备份改回原名。
func (d *Baidu) moveUploadedToTarget(appPath, filePath string) error {
	sc := path.Clean(appPath)
	tc := path.Clean(filePath)
	if sc == tc {
		return nil
	}
	dstDir := path.Dir(tc)
	dstName := path.Base(tc)
	err := d.moveToDirWithName(sc, dstDir, dstName)
	if err == nil {
		return nil
	}
	if !baiduTargetExistsErr(err) {
		_ = d.Delete(sc)
		return fmt.Errorf("上传成功但移动文件失败: %w", err)
	}
	// 目标已存在：先备份旧文件
	backupName := baiduBackupName(dstName)
	backupPath := path.Join(dstDir, backupName)
	if berr := d.moveToDirWithName(tc, dstDir, backupName); berr != nil {
		_ = d.Delete(sc)
		return fmt.Errorf("上传成功但备份旧文件失败: %w", berr)
	}
	if merr := d.moveToDirWithName(sc, dstDir, dstName); merr != nil {
		if rerr := d.moveToDirWithName(backupPath, dstDir, dstName); rerr != nil {
			_ = d.Delete(sc)
			return fmt.Errorf("上传成功但替换目标文件失败: %w（旧文件备份保留在 %s，恢复失败: %v）", merr, backupPath, rerr)
		}
		_ = d.Delete(sc)
		return fmt.Errorf("上传成功但替换目标文件失败: %w", merr)
	}
	// 新文件已就位，清理旧文件备份；失败不影响本次保存结果
	_ = d.Delete(backupPath)
	return nil
}

// singleUpload 单步上传（小文件 <= 4MB）
// 百度 API 要求：先上传到 /apps/<APP_NAME>/ 目录，然后移动到目标位置
func (d *Baidu) singleUpload(filePath string, data []byte, size int64, t string) error {
	appPath := uploadTempAppPath(filePath)

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, err := w.CreateFormFile("file", path.Base(filePath))
	if err != nil {
		return err
	}
	if _, err := fw.Write(data); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}

	u := fmt.Sprintf("%s/file?method=upload&access_token=%s&path=%s&ondup=overwrite",
		apiBaiduUpload, t, url.QueryEscape(appPath))
	req, err := http.NewRequest("POST", u, &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("User-Agent", "pan.baidu.com")
	resp, err := d.http.Do(req)
	if err != nil {
		return fmt.Errorf("百度网盘上传失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var m map[string]interface{}
	if err := json.Unmarshal(body, &m); err != nil {
		return fmt.Errorf("百度网盘上传响应解析失败: %s", truncate(string(body), 200))
	}
	if err := baiduCheck(m); err != nil {
		return err
	}
	return d.moveUploadedToTarget(appPath, filePath)
}

// chunkedUploadStream 面向不可寻址输入：流式写入 upload_tmp 临时文件并计算 4MB 分片 MD5，内存峰值约 4MB。
func (d *Baidu) chunkedUploadStream(filePath string, br *bufio.Reader, t string) error {
	tmp, err := baiduSpoolTemp()
	if err != nil {
		return fmt.Errorf("创建上传临时文件失败: %w", err)
	}
	tmpName := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}()

	buf := make([]byte, baiduChunkSize)
	var blockMD5s []string
	var size int64
	for {
		n, rerr := io.ReadFull(br, buf)
		if n > 0 {
			sum := md5.Sum(buf[:n])
			blockMD5s = append(blockMD5s, hex.EncodeToString(sum[:]))
			if _, werr := tmp.Write(buf[:n]); werr != nil {
				return fmt.Errorf("写入上传临时文件失败: %w", werr)
			}
			size += int64(n)
		}
		if rerr == io.EOF || rerr == io.ErrUnexpectedEOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return d.chunkedUpload(filePath, tmp, size, blockMD5s, 0, t)
}

// RapidUpload 云端秒传预检：把浏览器算好的 4MB 分片 MD5 列表提交给百度 precreate。
// return_type=2 表示百度云端已有完全相同的内容，直接把应用目录里的临时路径移动到目标路径并返回 true；
// 未命中返回 false（调用方继续走普通上传，百度仍会按 block_list 跳过已存在的分片）。
func (d *Baidu) RapidUpload(filePath string, size int64, blockMD5s []string) (bool, error) {
	if d.readOnly {
		return false, fmt.Errorf("百度网盘当前为只读模式（需在存储策略中开启「允许上传」）")
	}
	c, err := fscore.Clean(filePath)
	if err != nil {
		return false, err
	}
	if size <= 0 || len(blockMD5s) == 0 {
		return false, nil
	}
	want := int((size + baiduChunkSize - 1) / baiduChunkSize)
	if len(blockMD5s) != want {
		return false, fmt.Errorf("分片 MD5 数量不符：%d/%d", len(blockMD5s), want)
	}
	for _, h := range blockMD5s {
		if len(h) != 32 {
			return false, fmt.Errorf("分片 MD5 格式非法")
		}
		for _, ch := range strings.ToLower(h) {
			if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
				return false, fmt.Errorf("分片 MD5 格式非法")
			}
		}
	}
	t, err := d.token()
	if err != nil {
		return false, err
	}
	parent := path.Dir(c)
	if parent != "/" {
		if err := d.ensureDir(parent, t); err != nil {
			return false, err
		}
	}
	appPath := uploadTempAppPath(c)
	blockListJSON, _ := json.Marshal(blockMD5s)
	preForm := url.Values{
		"path":       {appPath},
		"size":       {strconv.FormatInt(size, 10)},
		"isdir":      {"0"},
		"autoinit":   {"1"},
		"rtype":      {"3"},
		"block_list": {string(blockListJSON)},
	}
	preURL := fmt.Sprintf("%s/file?method=precreate&access_token=%s", apiBaidu, t)
	m, err := jreq("POST", preURL,
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
		[]byte(preForm.Encode()))
	if err != nil {
		return false, err
	}
	if err := baiduCheck(m); err != nil {
		return false, err
	}
	if int(jnum(m, "return_type")) != 2 {
		return false, nil
	}
	if err := d.moveUploadedToTarget(appPath, c); err != nil {
		return false, err
	}
	return true, nil
}

// chunkedUpload 分片上传（>4MB，xpan precreate → locateupload → superfile2 → create）。
// 所有请求参数按百度开放平台现行协议传：superfile2 必须带 type=tmpfile、path、uploadid、partseq，
// 文件字段名为 file；create 必须带完整 block_list/size/uploadid/rtype。
func (d *Baidu) chunkedUpload(filePath string, src io.ReadSeeker, size int64, blockMD5s []string, baseOffset int64, t string) error {
	appPath := uploadTempAppPath(filePath)
	blockListJSON, _ := json.Marshal(blockMD5s)

	// 1. precreate（同时触发服务端秒传）
	preForm := url.Values{
		"path":       {appPath},
		"size":       {strconv.FormatInt(size, 10)},
		"isdir":      {"0"},
		"autoinit":   {"1"},
		"rtype":      {"3"},
		"block_list": {string(blockListJSON)},
	}
	preURL := fmt.Sprintf("%s/file?method=precreate&access_token=%s", apiBaidu, t)
	m, err := jreq("POST", preURL,
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
		[]byte(preForm.Encode()))
	if err != nil {
		return fmt.Errorf("百度网盘预创建失败: %w", err)
	}
	if err := baiduCheck(m); err != nil {
		return fmt.Errorf("百度网盘预创建失败: %w", err)
	}

	returnType := int(jnum(m, "return_type"))
	// return_type=2 表示秒传成功，文件已在 appPath 生成，仍需移动到目标目录
	if returnType == 2 {
		return d.moveUploadedToTarget(appPath, filePath)
	}
	uploadID := jstr(m, "uploadid")
	if uploadID == "" {
		return fmt.Errorf("百度网盘预创建未返回 uploadid")
	}

	// 服务端可能返回仍需上传的分片序号列表；缺省按全部上传
	toUpload := make([]int, 0, len(blockMD5s))
	if raw := jarr(m, "block_list"); len(raw) > 0 {
		for _, it := range raw {
			switch v := it.(type) {
			case float64:
				toUpload = append(toUpload, int(v))
			case string:
				if n, e := strconv.Atoi(v); e == nil {
					toUpload = append(toUpload, n)
				}
			}
		}
	}
	if len(toUpload) == 0 {
		for i := range blockMD5s {
			toUpload = append(toUpload, i)
		}
	}

	// 2. locateupload 获取上传域名；失败回退 d.pcs.baidu.com
	uploadBase := "https://d.pcs.baidu.com"
	locURL := fmt.Sprintf("%s/file?method=locateupload&appid=250528&access_token=%s&path=%s&uploadid=%s&upload_version=2.0",
		apiBaiduUpload, t, url.QueryEscape(appPath), url.QueryEscape(uploadID))
	if lm, lerr := jreq("GET", locURL, nil, nil); lerr == nil && baiduCheck(lm) == nil {
		for _, it := range jarr(lm, "servers") {
			sm, ok := it.(map[string]interface{})
			if !ok {
				continue
			}
			server := strings.TrimRight(jstr(sm, "server"), "/")
			if strings.HasPrefix(server, "https://") {
				uploadBase = server
				break
			}
		}
	}

	// 3. 逐片上传（4MB 内存缓冲复用）
	finalMD5s := append([]string(nil), blockMD5s...)
	chunk := make([]byte, baiduChunkSize)
	for _, idx := range toUpload {
		if idx < 0 || idx >= len(blockMD5s) {
			return fmt.Errorf("百度网盘返回非法分片序号 %d", idx)
		}
		start := int64(idx) * baiduChunkSize
		partSize := size - start
		if partSize <= 0 {
			return fmt.Errorf("百度网盘分片 %d 超出文件大小", idx)
		}
		if partSize > baiduChunkSize {
			partSize = baiduChunkSize
		}
		if _, err := src.Seek(baseOffset+start, io.SeekStart); err != nil {
			return fmt.Errorf("读取上传临时文件失败: %w", err)
		}
		if _, err := io.ReadFull(src, chunk[:partSize]); err != nil {
			return fmt.Errorf("读取分片 %d 失败: %w", idx, err)
		}
		var chunkBuf bytes.Buffer
		cw := multipart.NewWriter(&chunkBuf)
		fw, err := cw.CreateFormFile("file", fmt.Sprintf("part%d", idx))
		if err != nil {
			return fmt.Errorf("百度网盘分片 %d 构造失败: %w", idx, err)
		}
		if _, err := fw.Write(chunk[:partSize]); err != nil {
			return fmt.Errorf("百度网盘分片 %d 写入失败: %w", idx, err)
		}
		if err := cw.Close(); err != nil {
			return fmt.Errorf("百度网盘分片 %d 关闭失败: %w", idx, err)
		}
		uploadURL := fmt.Sprintf("%s/rest/2.0/pcs/superfile2?method=upload&type=tmpfile&path=%s&uploadid=%s&partseq=%d&access_token=%s",
			uploadBase, url.QueryEscape(appPath), url.QueryEscape(uploadID), idx, url.QueryEscape(t))
		req, err := http.NewRequest("POST", uploadURL, &chunkBuf)
		if err != nil {
			return fmt.Errorf("百度网盘分片 %d 请求构造失败: %w", idx, err)
		}
		req.Header.Set("Content-Type", cw.FormDataContentType())
		req.Header.Set("User-Agent", "pan.baidu.com")
		resp, err := d.http.Do(req)
		if err != nil {
			return fmt.Errorf("百度网盘分片 %d 上传失败: %w", idx, err)
		}
		respBody, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		var cm map[string]interface{}
		if err := json.Unmarshal(respBody, &cm); err != nil {
			return fmt.Errorf("百度网盘分片 %d 响应解析失败: %s", idx, truncate(string(respBody), 200))
		}
		if err := baiduCheck(cm); err != nil {
			return fmt.Errorf("百度网盘分片 %d 上传失败: %w", idx, err)
		}
		got := jstr(cm, "md5")
		if got == "" {
			return fmt.Errorf("百度网盘分片 %d 响应缺少 md5: %s", idx, truncate(string(respBody), 200))
		}
		if !strings.EqualFold(got, blockMD5s[idx]) {
			return fmt.Errorf("百度网盘分片 %d 校验不一致（本地 %s，远端 %s）", idx, blockMD5s[idx], got)
		}
		finalMD5s[idx] = got
	}

	// 4. create 合并文件
	finalBlockList, _ := json.Marshal(finalMD5s)
	createForm := url.Values{
		"path":       {appPath},
		"size":       {strconv.FormatInt(size, 10)},
		"isdir":      {"0"},
		"uploadid":   {uploadID},
		"rtype":      {"3"},
		"block_list": {string(finalBlockList)},
	}
	createURL := fmt.Sprintf("%s/file?method=create&access_token=%s", apiBaidu, t)
	cm, err := jreq("POST", createURL,
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
		[]byte(createForm.Encode()))
	if err != nil {
		return fmt.Errorf("百度网盘完成上传失败: %w", err)
	}
	if err := baiduCheck(cm); err != nil {
		return fmt.Errorf("百度网盘完成上传失败: %w", err)
	}
	return d.moveUploadedToTarget(appPath, filePath)
}

func (d *Baidu) Quota() (used, total int64, err error) {
	t, err := d.token()
	if err != nil {
		return 0, 0, err
	}
	// 正确的百度网盘配额 API 端点：https://pan.baidu.com/api/quota
	m, err := jreq("GET", fmt.Sprintf("https://pan.baidu.com/api/quota?access_token=%s", t), nil, nil)
	if err != nil {
		return 0, 0, err
	}
	if err := baiduCheck(m); err != nil {
		return 0, 0, err
	}
	return int64(jnum(m, "used")), int64(jnum(m, "total")), nil
}

func (d *Baidu) Capabilities() fscore.Cap {
	return fscore.Cap{
		DirectDownload: true,
		Upload:         !d.readOnly,
		StructureList:  true,
	}
}

func wrapBaiduErr(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("百度网盘操作失败: %w", err)
}
