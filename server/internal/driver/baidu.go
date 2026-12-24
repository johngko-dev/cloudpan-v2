package driver

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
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
	if be, ok := err.(*baiduErr); ok {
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

	if d.AccessToken != "" && time.Now().Before(d.tokenExpire) {
		return d.AccessToken, nil
	}
	if d.RefreshToken == "" {
		return "", fmt.Errorf("百度网盘授权已失效（无 refresh_token），请重新授权")
	}
	u := fmt.Sprintf("https://openapi.baidu.com/oauth/2.0/token?grant_type=refresh_token&client_id=%s&client_secret=%s&refresh_token=%s",
		url.QueryEscape(d.ClientID), url.QueryEscape(d.ClientSecret), url.QueryEscape(d.RefreshToken))
	m, err := jreq("GET", u, nil, nil)
	if err != nil {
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

// CreateFile 上传文件到百度网盘。
// 小文件（<=4MB）单步上传；大文件分片上传（superfile2）。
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
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	size := int64(len(data))

	// 确保父目录存在
	parent := path.Dir(c)
	if parent != "/" {
		if err := d.ensureDir(parent, t); err != nil {
			return err
		}
	}

	if size <= 4<<20 {
		return d.singleUpload(c, data, size, t)
	}
	return d.chunkedUpload(c, data, size, t)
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

// singleUpload 单步上传（小文件 <= 4MB）
// 百度 API 要求：先上传到 /apps/<APP_NAME>/ 目录，然后移动到目标位置
func (d *Baidu) singleUpload(filePath string, data []byte, size int64, t string) error {
	// 1. 上传到应用目录 /apps/cloudpan/<filename>
	appPath := "/apps/cloudpan/" + path.Base(filePath)

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	// 请求体中只包含 file 字段
	fw, err := w.CreateFormFile("file", path.Base(filePath))
	if err != nil {
		return err
	}
	_, err = fw.Write(data)
	if err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}

	// path 和 ondup 参数放在 URL 查询字符串中（path 需要 URL 编码）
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

	// 2. 上传成功后，从 /apps/cloudpan/ 移动到目标路径
	if filePath != appPath {
		if err := d.Move(appPath, path.Dir(filePath)); err != nil {
			return fmt.Errorf("上传成功但移动文件失败: %w", err)
		}
	}

	return nil
}

// chunkedUpload 分片上传（大文件 > 4MB，superfile2 协议）
// 百度 API 要求：先上传到 /apps/<APP_NAME>/ 目录，然后移动到目标位置
// 流程：precreate（获取 uploadid）→ 逐片 upload → create（完成）→ move（移动到目标）
func (d *Baidu) chunkedUpload(filePath string, data []byte, size int64, t string) error {
	const chunkSize = 4 << 20 // 4MB

	// 上传到应用目录 /apps/cloudpan/<filename>
	appPath := "/apps/cloudpan/" + path.Base(filePath)

	// 计算每片的 MD5
	var blockMD5s []string
	for i := 0; i < len(data); i += chunkSize {
		end := i + chunkSize
		if end > len(data) {
			end = len(data)
		}
		h := md5.Sum(data[i:end])
		blockMD5s = append(blockMD5s, hex.EncodeToString(h[:]))
	}

	// 1. precreate（使用 pan.baidu.com）
	blockListJSON, _ := json.Marshal(blockMD5s)
	preForm := url.Values{
		"path":        {appPath},
		"size":        {fmt.Sprintf("%d", size)},
		"block_list":  {string(blockListJSON)},
		"auto_rename": {"false"},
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
	uploadID := jstr(m, "uploadid")

	// return_type=2 表示秒传，无需上传分片
	if returnType == 2 {
		return nil
	}

	// 2. 逐片上传（使用 d.pcs.baidu.com）
	for i := range blockMD5s {
		start := i * chunkSize
		end := start + chunkSize
		if end > len(data) {
			end = len(data)
		}
		chunk := data[start:end]

		var chunkBuf bytes.Buffer
		cw := multipart.NewWriter(&chunkBuf)
		_ = cw.WriteField("path", appPath)
		_ = cw.WriteField("uploadid", uploadID)
		_ = cw.WriteField("partnum", fmt.Sprintf("%d", i))
		fw, err := cw.CreateFormFile("content", fmt.Sprintf("part%d", i))
		if err != nil {
			return fmt.Errorf("百度网盘分片 %d 构造失败: %w", i, err)
		}
		if _, err := fw.Write(chunk); err != nil {
			return fmt.Errorf("百度网盘分片 %d 写入失败: %w", i, err)
		}
		if err := cw.Close(); err != nil {
			return fmt.Errorf("百度网盘分片 %d 关闭失败: %w", i, err)
		}

		uploadURL := fmt.Sprintf("%s/superfile2?method=upload&access_token=%s&uploadid=%s",
			apiBaiduUpload, t, url.QueryEscape(uploadID))
		req, err := http.NewRequest("POST", uploadURL, &chunkBuf)
		if err != nil {
			return fmt.Errorf("百度网盘分片 %d 请求构造失败: %w", i, err)
		}
		req.Header.Set("Content-Type", cw.FormDataContentType())
		resp, err := d.http.Do(req)
		if err != nil {
			return fmt.Errorf("百度网盘分片 %d 上传失败: %w", i, err)
		}
		respBody, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		var cm map[string]interface{}
		if err := json.Unmarshal(respBody, &cm); err != nil {
			return fmt.Errorf("百度网盘分片 %d 响应解析失败: %s", i, truncate(string(respBody), 200))
		}
		if err := baiduCheck(cm); err != nil {
			return fmt.Errorf("百度网盘分片 %d 上传失败: %w", i, err)
		}
	}

	// 3. create（完成上传，使用 pan.baidu.com）
	createForm := url.Values{
		"path":     {appPath},
		"uploadid": {uploadID},
	}
	createURL := fmt.Sprintf("%s/file?method=create&access_token=%s", apiBaidu, t)
	cm, err := jreq("POST", createURL,
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
		[]byte(createForm.Encode()))
	if err != nil {
		return fmt.Errorf("百度网盘完成上传失败: %w", err)
	}
	if err := baiduCheck(cm); err != nil {
		return err
	}

	// 4. 移动到目标路径
	if filePath != appPath {
		if err := d.Move(appPath, path.Dir(filePath)); err != nil {
			return fmt.Errorf("上传成功但移动文件失败: %w", err)
		}
	}

	return nil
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