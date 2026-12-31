package driver

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"cloudpan/internal/fscore"
	"cloudpan/internal/model"
)

// apiAli 是阿里云盘开放平台地址；声明为变量便于单元测试替换。
var apiAli = "https://openapi.alipan.com"

const (
	aliyunRefreshURL  = "https://api.alistgo.com/alist/ali_open/token"
	openListRefresh   = "https://api.oplist.org/alicloud/renewapi"
	aliyunPartSize    = int64(20 << 20) // 默认 20MB 分片（向官方 10000 分片上限对齐）
	aliyunMaxPartCnt  = 10000
	aliyunHTTPTimeout = 120 * time.Second
)

var (
	aliClient    = &http.Client{Timeout: aliyunHTTPTimeout}
	openListBase = "https://api.oplist.org"
)

// Aliyun 阿里云盘驱动。支持两种授权：
//   - public（默认）：个人开发者无需申请开放平台应用，粘贴 AList/OpenList 公共授权取得的
//     refresh_token，由在线刷新端点换取 access_token；
//   - direct：已获批开放平台应用的开发者，使用自己的 client_id/client_secret 走官方 OAuth。
type Aliyun struct {
	PolicyID     uint
	AuthMode     string // public | direct
	ClientID     string
	ClientSecret string
	RefreshToken string
	RefreshURL   string
	AccessToken  string
	DriveID      string
	tokenExpire  time.Time
	idCache      map[string]string
	idMu         sync.Mutex
	tokenMu      sync.Mutex
	driveMu      sync.Mutex
	http         *http.Client
}

func NewAliyun(p *model.Policy) (fscore.Driver, error) {
	o := p.Opts()
	if strings.TrimSpace(o["refresh_token"]) == "" {
		return nil, fmt.Errorf("阿里云盘需要 refresh_token，请先在存储策略中粘贴或完成授权")
	}
	mode := strings.ToLower(strings.TrimSpace(o["auth_mode"]))
	if mode == "" {
		// 兼容旧配置：填了自建应用凭据的按 direct；否则默认 public
		if o["client_id"] != "" && o["client_secret"] != "" {
			mode = "direct"
		} else {
			mode = "public"
		}
	}
	if mode == "direct" && (strings.TrimSpace(o["client_id"]) == "" || strings.TrimSpace(o["client_secret"]) == "") {
		return nil, fmt.Errorf("阿里云盘「自建应用直连」模式需要 ClientID 和 ClientSecret")
	}
	return &Aliyun{
		PolicyID: p.ID, AuthMode: mode,
		ClientID: strings.TrimSpace(o["client_id"]), ClientSecret: strings.TrimSpace(o["client_secret"]),
		RefreshToken: strings.TrimSpace(o["refresh_token"]),
		RefreshURL:   strings.TrimSpace(o["refresh_url"]),
		idCache:      map[string]string{"/": "root"},
		http:         aliClient,
	}, nil
}

// AliyunAuthURL 生成官方授权页地址（direct 模式）。redirectURI 为回调地址或 oob；
// client_id 为空时返回错误，避免生成无法打开的授权页。
func AliyunAuthURL(clientID, redirectURI, state string) (string, error) {
	clientID = strings.TrimSpace(clientID)
	if clientID == "" {
		return "", fmt.Errorf("阿里云盘直连模式需要先填写 ClientID")
	}
	if redirectURI == "" {
		redirectURI = "oob"
	}
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("scope", "user:base,file:all:read,file:all:write")
	if state != "" {
		q.Set("state", state)
	}
	return apiAli + "/oauth/authorize?" + q.Encode(), nil
}

// AliyunExchangeCode 用授权码换 token（direct 模式），redirectURI 须与授权页一致。
// 先 JSON 提交；部分应用返回 415/400 时回退 application/x-www-form-urlencoded。
func AliyunExchangeCode(clientID, clientSecret, code, redirectURI string) (refresh, access string, err error) {
	if strings.TrimSpace(clientID) == "" || strings.TrimSpace(clientSecret) == "" {
		return "", "", fmt.Errorf("换取 token 需要 ClientID 和 ClientSecret")
	}
	if redirectURI == "" {
		redirectURI = "oob"
	}
	body := map[string]interface{}{
		"client_id": clientID, "client_secret": clientSecret, "grant_type": "authorization_code",
		"code": code, "redirect_uri": redirectURI,
	}
	m, err := aliJSON("POST", apiAli+"/oauth/access_token", nil, body)
	if err != nil && (strings.Contains(err.Error(), "HTTP 415") || strings.Contains(err.Error(), "HTTP 400")) {
		form := url.Values{}
		for k, v := range body {
			form.Set(k, fmt.Sprint(v))
		}
		m, err = aliForm("POST", apiAli+"/oauth/access_token", form)
	}
	if err != nil {
		return "", "", err
	}
	return jstr(m, "refresh_token"), jstr(m, "access_token"), nil
}

// AliyunPublicQRStart 通过 OpenList 公共授权服务申请阿里云盘扫码授权二维码。
// 返回二维码内容（官方 oauth/qrcode 链接）、会话 sid 与查询状态所需的 Cookie。
func AliyunPublicQRStart() (qrURL, sid, cookie string, err error) {
	q := url.Values{}
	q.Set("driver", "alicloud")
	q.Set("server_use", "true")
	q.Set("client_uid", "")
	q.Set("client_key", "")
	q.Set("driver_txt", "alicloud_qr")
	q.Set("server_set", "true")
	req, err := http.NewRequest("GET", openListBase+"/alicloud/requests?"+q.Encode(), nil)
	if err != nil {
		return "", "", "", err
	}
	req.Header.Set("User-Agent", "CloudPan/aliyun-qr")
	resp, err := aliClient.Do(req)
	if err != nil {
		return "", "", "", fmt.Errorf("请求公共授权服务失败: %w", err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", "", "", err
	}
	var m map[string]interface{}
	_ = json.Unmarshal(payload, &m)
	qrURL = strings.TrimSpace(jstr(m, "text"))
	sid = strings.TrimSpace(jstr(m, "sid"))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || qrURL == "" || sid == "" {
		msg := strings.TrimSpace(jstr(m, "text"))
		if msg == "" {
			msg = truncate(strings.TrimSpace(string(payload)), 240)
		}
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return "", "", "", fmt.Errorf("获取扫码授权二维码失败: %s", msg)
	}
	// 回调接口依赖 requests 下发的 Cookie 识别授权类型与公共应用身份；若上游未返回则补齐默认值。
	have := map[string]bool{}
	var parts []string
	for _, ck := range resp.Cookies() {
		if ck.Name == "" {
			continue
		}
		have[ck.Name] = true
		parts = append(parts, ck.Name+"="+ck.Value)
	}
	if !have["driver_txt"] {
		parts = append(parts, "driver_txt=alicloud_qr")
	}
	if !have["server_use"] {
		parts = append(parts, "server_use=true")
	}
	return qrURL, sid, strings.Join(parts, "; "), nil
}

// AliyunPublicQRImage 拉取官方扫码二维码图片并转为 data URL（避免浏览器直连外域图片受限或热链拦截）。
func AliyunPublicQRImage(qrURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(qrURL))
	if err != nil || u.Scheme != "https" || u.Hostname() != "openapi.alipan.com" {
		return "", fmt.Errorf("二维码图片地址不合法")
	}
	req, err := http.NewRequest("GET", qrURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "CloudPan/aliyun-qr")
	resp, err := aliClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("下载二维码图片失败: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK || len(data) == 0 {
		return "", fmt.Errorf("下载二维码图片失败: HTTP %d", resp.StatusCode)
	}
	ct := strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if !strings.HasPrefix(ct, "image/") {
		ct = "image/jpeg"
	}
	return "data:" + ct + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

// AliyunPublicQRPoll 查询公共扫码授权状态。
// state: pending（等待扫码/确认）| confirmed（已取得 refresh_token）| expired（二维码过期或取消）。
func AliyunPublicQRPoll(sid, cookie string) (state, refreshToken, message string, err error) {
	q := url.Values{}
	q.Set("driver", "alicloud")
	q.Set("server_use", "true")
	q.Set("driver_txt", "alicloud_qr")
	q.Set("code", sid)
	q.Set("grant_type", "authorization_code")
	req, err := http.NewRequest("GET", openListBase+"/alicloud/callback?"+q.Encode(), nil)
	if err != nil {
		return "", "", "", err
	}
	req.Header.Set("User-Agent", "CloudPan/aliyun-qr")
	if strings.TrimSpace(cookie) != "" {
		req.Header.Set("Cookie", cookie)
	}
	resp, err := aliClient.Do(req)
	if err != nil {
		return "", "", "", err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", "", "", err
	}
	var m map[string]interface{}
	_ = json.Unmarshal(payload, &m)
	text := strings.TrimSpace(jstr(m, "text"))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if rt := strings.TrimSpace(jstr(m, "refresh_token")); rt != "" {
			return "confirmed", rt, "", nil
		}
		if text == "" {
			text = strings.TrimSpace(string(payload))
		}
		if text == "" {
			text = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return "", "", text, fmt.Errorf("%s", truncate(text, 240))
	}
	// OpenList 在用户未扫码/未确认时返回 401 {"text":"Login failed:<status>"}
	if strings.HasPrefix(text, "Login failed:") {
		st := strings.TrimSpace(strings.TrimPrefix(text, "Login failed:"))
		low := strings.ToLower(st)
		switch {
		case strings.Contains(low, "expire") || strings.Contains(low, "cancel") || strings.Contains(low, "decline") || strings.Contains(low, "fail"):
			return "expired", "", "二维码已过期或授权已取消，请重新扫码", nil
		case strings.Contains(low, "scan"):
			return "pending", "", "已扫码，请在手机阿里云盘 App 上确认授权", nil
		case strings.Contains(low, "wait") || low == "":
			return "pending", "", "等待用手机阿里云盘 App 扫码…", nil
		default:
			return "pending", "", "等待手机确认授权…", nil
		}
	}
	if text == "" {
		text = truncate(strings.TrimSpace(string(payload)), 240)
	}
	if text == "" {
		text = fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode >= 500 {
		// 公共授权服务临时故障：保持轮询，避免误报失败打断用户扫码
		return "pending", "", "授权服务繁忙，正在重试…", nil
	}
	return "", "", text, fmt.Errorf("%s", truncate(text, 240))
}

// Ping 验证驱动连通性（不依赖不存在的配额接口）。
func (d *Aliyun) Ping() error {
	_, err := d.List("/")
	return err
}

func (d *Aliyun) token() (string, error) { return d.getToken(false) }

func (d *Aliyun) getToken(force bool) (string, error) {
	d.tokenMu.Lock()
	defer d.tokenMu.Unlock()
	if !force && d.AccessToken != "" && time.Now().Before(d.tokenExpire) {
		return d.AccessToken, nil
	}
	oldSub := aliJWTSub(d.RefreshToken)
	var m map[string]interface{}
	var err error
	if d.AuthMode == "direct" {
		m, err = d.refreshDirect()
	} else {
		m, err = d.refreshPublic()
	}
	if err != nil {
		return "", fmt.Errorf("阿里云盘鉴权失败: %w", err)
	}
	access := strings.TrimSpace(jstr(m, "access_token"))
	if access == "" {
		msg := strings.TrimSpace(jstr(m, "text"))
		if msg == "" {
			msg = "未返回 access_token"
		}
		return "", fmt.Errorf("阿里云盘刷新 token 失败: %s", truncate(msg, 200))
	}
	rt := strings.TrimSpace(jstr(m, "refresh_token"))
	if rt != "" {
		newSub := aliJWTSub(rt)
		if oldSub != "" && newSub != "" && oldSub != newSub {
			return "", fmt.Errorf("阿里云盘刷新后的账号身份不一致，已拒绝覆盖原 token")
		}
		d.RefreshToken = rt
		// refresh_token 会轮换：必须立即落库，否则驱动缓存销毁后授权失效
		persistPolicyOpt(d.PolicyID, "refresh_token", rt)
	}
	exp := int64(jnum(m, "expires_in"))
	if exp < 300 {
		exp = 7200
	}
	if exp > 120 {
		exp -= 120
	}
	d.AccessToken = access
	d.tokenExpire = time.Now().Add(time.Duration(exp) * time.Second)
	return d.AccessToken, nil
}

// refreshPublic 使用 AList/OpenList 公共在线刷新端点（个人用户默认路径）。
func (d *Aliyun) refreshPublic() (map[string]interface{}, error) {
	endpoint := d.RefreshURL
	if endpoint == "" {
		endpoint = aliyunRefreshURL
	}
	tryGet := func(base string) (map[string]interface{}, error) {
		q := url.Values{}
		q.Set("refresh_ui", d.RefreshToken)
		q.Set("server_use", "true")
		q.Set("driver_txt", "alicloud_qr")
		sep := "?"
		if strings.Contains(base, "?") {
			sep = "&"
		}
		m, err := aliJSON("GET", base+sep+q.Encode(), nil, nil)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(jstr(m, "text")) != "" {
			return nil, fmt.Errorf("%s", truncate(jstr(m, "text"), 240))
		}
		if jstr(m, "access_token") == "" {
			return nil, fmt.Errorf("公共刷新端点未返回 access_token")
		}
		return m, nil
	}
	m, err := tryGet(endpoint)
	if err == nil {
		return m, nil
	}
	firstErr := err
	// 旧版 POST 回退：仅当配置了自建应用凭据时可用
	if d.ClientID != "" && d.ClientSecret != "" {
		legacy := map[string]interface{}{
			"client_id": d.ClientID, "client_secret": d.ClientSecret,
			"grant_type": "refresh_token", "refresh_token": d.RefreshToken,
		}
		if lm, lerr := aliJSON("POST", endpoint, nil, legacy); lerr == nil && jstr(lm, "access_token") != "" {
			return lm, nil
		}
	}
	// 默认 AList 端点失败时试 OpenList 同源端点
	if endpoint == aliyunRefreshURL {
		if om, oerr := tryGet(openListRefresh); oerr == nil {
			return om, nil
		}
	}
	return nil, firstErr
}

// refreshDirect 使用官方 oauth/access_token 刷新（direct 模式）。
func (d *Aliyun) refreshDirect() (map[string]interface{}, error) {
	body := map[string]interface{}{
		"client_id": d.ClientID, "client_secret": d.ClientSecret,
		"grant_type": "refresh_token", "refresh_token": d.RefreshToken,
	}
	m, err := aliJSON("POST", apiAli+"/oauth/access_token", nil, body)
	if err != nil && (strings.Contains(err.Error(), "HTTP 415") || strings.Contains(err.Error(), "HTTP 400")) {
		form := url.Values{}
		form.Set("client_id", d.ClientID)
		form.Set("client_secret", d.ClientSecret)
		form.Set("grant_type", "refresh_token")
		form.Set("refresh_token", d.RefreshToken)
		m, err = aliForm("POST", apiAli+"/oauth/access_token", form)
	}
	if err != nil {
		return nil, err
	}
	return m, nil
}

func (d *Aliyun) api(method, ep string, body interface{}) (map[string]interface{}, error) {
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		t, err := d.getToken(attempt > 0)
		if err != nil {
			return nil, err
		}
		h := map[string]string{"Authorization": "Bearer " + t}
		m, err := aliJSON(method, apiAli+ep, h, body)
		if err == nil {
			return m, nil
		}
		lastErr = err
		if attempt == 0 && aliTokenInvalid(err.Error()) {
			continue // token 失效：强制刷新后重试一次
		}
		break
	}
	return nil, lastErr
}

func aliTokenInvalid(s string) bool {
	return strings.Contains(s, "AccessTokenInvalid") || strings.Contains(s, "AccessTokenExpired") ||
		strings.Contains(s, "I400JD") || strings.Contains(s, "HTTP 401")
}

// aliJSON 带 429/5xx 退避重试的 JSON 请求（尊重 Retry-After）。
func aliJSON(method, rawURL string, headers map[string]string, body interface{}) (map[string]interface{}, error) {
	var data []byte
	if body != nil {
		switch b := body.(type) {
		case []byte:
			data = b
		default:
			data, _ = json.Marshal(body)
		}
	}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		var rd io.Reader
		if data != nil {
			rd = bytes.NewReader(data)
		}
		req, err := http.NewRequest(method, rawURL, rd)
		if err != nil {
			return nil, err
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		if data != nil && req.Header.Get("Content-Type") == "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := aliClient.Do(req)
		if err != nil {
			lastErr = err
			if attempt < 2 {
				time.Sleep(time.Duration(attempt+1) * 300 * time.Millisecond)
				continue
			}
			return nil, err
		}
		payload, rerr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if rerr != nil {
			return nil, rerr
		}
		if resp.StatusCode == 429 || resp.StatusCode >= 500 {
			lastErr = fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncate(string(payload), 240))
			if attempt < 2 {
				wait := retryAfter(resp.Header.Get("Retry-After"), attempt)
				time.Sleep(wait)
				continue
			}
			return nil, lastErr
		}
		if resp.StatusCode >= 400 {
			return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncate(string(payload), 240))
		}
		if len(bytes.TrimSpace(payload)) == 0 {
			return map[string]interface{}{}, nil
		}
		var m map[string]interface{}
		if err := json.Unmarshal(payload, &m); err != nil {
			return nil, fmt.Errorf("响应解析失败: %s", truncate(string(payload), 240))
		}
		return m, nil
	}
	return nil, lastErr
}

func aliForm(method, rawURL string, form url.Values) (map[string]interface{}, error) {
	req, err := http.NewRequest(method, rawURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := aliClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncate(string(payload), 240))
	}
	var m map[string]interface{}
	if err := json.Unmarshal(payload, &m); err != nil {
		return nil, fmt.Errorf("响应解析失败: %s", truncate(string(payload), 240))
	}
	return m, nil
}

func retryAfter(h string, attempt int) time.Duration {
	if sec, err := strconv.Atoi(strings.TrimSpace(h)); err == nil && sec > 0 {
		if sec > 10 {
			sec = 10
		}
		return time.Duration(sec) * time.Second
	}
	return time.Duration(attempt+1) * 500 * time.Millisecond
}

func aliJWTSub(tok string) string {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return ""
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var m map[string]interface{}
	if json.Unmarshal(b, &m) != nil {
		return ""
	}
	s, _ := m["sub"].(string)
	return s
}

func (d *Aliyun) driveID() (string, error) {
	d.driveMu.Lock()
	defer d.driveMu.Unlock()
	if d.DriveID != "" {
		return d.DriveID, nil
	}
	m, err := d.api("POST", "/adrive/v1.0/user/getDriveInfo", map[string]interface{}{})
	if err != nil {
		return "", err
	}
	id := jstr(m, "default_drive_id")
	if id == "" {
		if dm := jmap(m, "default_drive"); dm != nil {
			id = jstr(dm, "drive_id")
		}
	}
	if id == "" {
		return "", fmt.Errorf("未获取到 drive_id")
	}
	d.DriveID = id
	return id, nil
}

func (d *Aliyun) cachedID(vp string) (string, bool) {
	d.idMu.Lock()
	defer d.idMu.Unlock()
	id, ok := d.idCache[vp]
	return id, ok
}

func (d *Aliyun) setCache(vp, id string) {
	d.idMu.Lock()
	d.idCache[vp] = id
	d.idMu.Unlock()
}

func (d *Aliyun) findChild(pid, name string) (string, bool, error) {
	id, _, found, err := d.findChildEntry(pid, name)
	return id, found, err
}

func (d *Aliyun) findChildEntry(pid, name string) (id, typ string, found bool, err error) {
	driveID, err := d.driveID()
	if err != nil {
		return "", "", false, err
	}
	marker := ""
	for {
		body := map[string]interface{}{"drive_id": driveID, "parent_file_id": pid, "limit": 200}
		if marker != "" {
			body["marker"] = marker
		}
		m, err := d.api("POST", "/adrive/v1.0/openFile/list", body)
		if err != nil {
			return "", "", false, err
		}
		for _, it := range jarr(m, "items") {
			f, ok := it.(map[string]interface{})
			if !ok {
				continue
			}
			n := jstr(f, "name")
			fid := jstr(f, "file_id")
			// 注意：不能把父目录 pid 当作子项路径写入缓存；findChild 的调用方按路径解析
			// 时只能使用自身逐级 list 得到的完整路径。
			if n == name && fid != "" {
				return fid, jstr(f, "type"), true, nil
			}
		}
		marker = jstr(m, "next_marker")
		if marker == "" {
			return "", "", false, nil
		}
	}
}

func (d *Aliyun) resolveID(vp string) (string, error) {
	c, err := fscore.Clean(vp)
	if err != nil {
		return "", err
	}
	if c == "/" {
		return "root", nil
	}
	if id, ok := d.cachedID(c); ok {
		return id, nil
	}
	parent := path.Dir(c)
	pid, err := d.resolveID(parent)
	if err != nil {
		return "", err
	}
	seg := path.Base(c)
	// 先列出父目录填充缓存，再查目标
	driveID, err := d.driveID()
	if err != nil {
		return "", err
	}
	marker := ""
	var found string
	for {
		body := map[string]interface{}{"drive_id": driveID, "parent_file_id": pid, "limit": 200}
		if marker != "" {
			body["marker"] = marker
		}
		m, err := d.api("POST", "/adrive/v1.0/openFile/list", body)
		if err != nil {
			return "", err
		}
		for _, it := range jarr(m, "items") {
			f, ok := it.(map[string]interface{})
			if !ok {
				continue
			}
			n := jstr(f, "name")
			id := jstr(f, "file_id")
			if id != "" {
				d.setCache(path.Join(parent, n), id)
			}
			if n == seg && id != "" {
				found = id
			}
		}
		if found != "" {
			return found, nil
		}
		marker = jstr(m, "next_marker")
		if marker == "" {
			break
		}
	}
	return "", fmt.Errorf("阿里云盘路径不存在: %s", c)
}

func (d *Aliyun) List(dir string) ([]fscore.Entry, error) {
	c, err := fscore.Clean(dir)
	if err != nil {
		return nil, err
	}
	pid, err := d.resolveID(c)
	if err != nil {
		return nil, err
	}
	driveID, err := d.driveID()
	if err != nil {
		return nil, err
	}
	var out []fscore.Entry
	marker := ""
	for {
		body := map[string]interface{}{"drive_id": driveID, "parent_file_id": pid, "limit": 200}
		if marker != "" {
			body["marker"] = marker
		}
		m, err := d.api("POST", "/adrive/v1.0/openFile/list", body)
		if err != nil {
			return nil, err
		}
		for _, it := range jarr(m, "items") {
			f, ok := it.(map[string]interface{})
			if !ok {
				continue
			}
			name := jstr(f, "name")
			isDir := jstr(f, "type") == "folder"
			ext := ""
			if !isDir {
				if i := strings.LastIndex(name, "."); i > 0 {
					ext = strings.ToLower(name[i+1:])
				}
			}
			mt, _ := time.Parse(time.RFC3339, jstr(f, "updated_at"))
			out = append(out, fscore.Entry{Name: name, IsDir: isDir, Size: int64(jnum(f, "size")), ModTime: mt.UnixMilli(), Ext: ext})
			if id := jstr(f, "file_id"); id != "" {
				d.setCache(path.Join(c, name), id)
			}
		}
		marker = jstr(m, "next_marker")
		if marker == "" {
			break
		}
	}
	sortEntries(out)
	return out, nil
}

func (d *Aliyun) Stat(p string) (*fscore.Entry, error) {
	c, err := fscore.Clean(p)
	if err != nil {
		return nil, err
	}
	if c == "/" {
		return &fscore.Entry{Name: "/", IsDir: true}, nil
	}
	items, err := d.List(path.Dir(c))
	if err != nil {
		return nil, err
	}
	base := path.Base(c)
	for _, it := range items {
		if it.Name == base {
			return &it, nil
		}
	}
	return nil, os.ErrNotExist
}

func (d *Aliyun) Mkdir(dir string) error {
	c, err := fscore.Clean(dir)
	if err != nil {
		return err
	}
	pid, err := d.resolveID(path.Dir(c))
	if err != nil {
		return err
	}
	driveID, err := d.driveID()
	if err != nil {
		return err
	}
	m, err := d.api("POST", "/adrive/v1.0/openFile/create", map[string]interface{}{
		"drive_id": driveID, "parent_file_id": pid, "name": path.Base(c), "type": "folder", "check_name_mode": "refuse",
	})
	if err != nil {
		return err
	}
	if fid := jstr(m, "file_id"); fid != "" {
		d.setCache(c, fid)
	}
	return nil
}

func (d *Aliyun) Rename(p, newName string) error {
	c, err := fscore.Clean(p)
	if err != nil {
		return err
	}
	fid, err := d.resolveID(c)
	if err != nil {
		return err
	}
	driveID, err := d.driveID()
	if err != nil {
		return err
	}
	_, err = d.api("POST", "/adrive/v1.0/openFile/update", map[string]interface{}{
		"drive_id": driveID, "file_id": fid, "name": newName,
	})
	d.invalidate(c)
	if err == nil {
		d.setCache(path.Join(path.Dir(c), newName), fid)
	}
	return err
}

func (d *Aliyun) Move(src, dstDir string) error {
	sc, err := fscore.Clean(src)
	if err != nil {
		return err
	}
	dc, err := fscore.Clean(dstDir)
	if err != nil {
		return err
	}
	fid, err := d.resolveID(sc)
	if err != nil {
		return err
	}
	tid, err := d.resolveID(dc)
	if err != nil {
		return err
	}
	driveID, err := d.driveID()
	if err != nil {
		return err
	}
	_, err = d.api("POST", "/adrive/v1.0/openFile/move", map[string]interface{}{
		"drive_id": driveID, "file_id": fid, "to_parent_file_id": tid, "check_name_mode": "ignore",
	})
	d.invalidate(sc)
	if err == nil {
		d.invalidate(dc)
	}
	return err
}

func (d *Aliyun) Copy(src, dstDir string) error {
	sc, err := fscore.Clean(src)
	if err != nil {
		return err
	}
	dc, err := fscore.Clean(dstDir)
	if err != nil {
		return err
	}
	fid, err := d.resolveID(sc)
	if err != nil {
		return err
	}
	tid, err := d.resolveID(dc)
	if err != nil {
		return err
	}
	driveID, err := d.driveID()
	if err != nil {
		return err
	}
	_, err = d.api("POST", "/adrive/v1.0/openFile/copy", map[string]interface{}{
		"drive_id": driveID, "file_id": fid, "to_parent_file_id": tid, "auto_rename": false,
	})
	if err == nil {
		d.invalidate(dc)
	}
	return err
}

func (d *Aliyun) Delete(p string) error {
	c, err := fscore.Clean(p)
	if err != nil {
		return err
	}
	fid, err := d.resolveID(c)
	if err != nil {
		return err
	}
	driveID, err := d.driveID()
	if err != nil {
		return err
	}
	_, err = d.api("POST", "/adrive/v1.0/openFile/recyclebin/trash", map[string]interface{}{
		"drive_id": driveID, "file_id": fid,
	})
	d.invalidate(c)
	return err
}

func (d *Aliyun) invalidate(vp string) {
	d.idMu.Lock()
	for k := range d.idCache {
		if k == vp || strings.HasPrefix(k, vp+"/") {
			delete(d.idCache, k)
		}
	}
	d.idMu.Unlock()
}

func (d *Aliyun) DirectURL(p string) (string, error) {
	c, err := fscore.Clean(p)
	if err != nil {
		return "", err
	}
	fid, err := d.resolveID(c)
	if err != nil {
		return "", err
	}
	driveID, err := d.driveID()
	if err != nil {
		return "", err
	}
	m, err := d.api("POST", "/adrive/v1.0/openFile/getDownloadUrl", map[string]interface{}{
		"drive_id": driveID, "file_id": fid, "expire_sec": 3600,
	})
	if err != nil {
		return "", err
	}
	u := jstr(m, "url")
	if u == "" {
		return "", fmt.Errorf("阿里云盘未返回下载地址")
	}
	return u, nil
}

func (d *Aliyun) Open(p string) (fscore.ReadSeekCloser, error) {
	// 刚完成上传/离线下载的文件在阿里云盘侧可能短暂（约 1 秒）无法签发下载地址；
	// 路径确实不存在时立即返回，其余瞬时错误做短退避重试，避免用户看到“文件不存在”或编辑器首开失败。
	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		u, err := d.DirectURL(p)
		if err == nil {
			rc, derr := downloadToTemp(d.http, u)
			if derr == nil {
				return rc, nil
			}
			err = derr
		}
		lastErr = err
		if attempt < 4 {
			time.Sleep(400 * time.Millisecond)
		}
	}
	return nil, lastErr
}

func (d *Aliyun) getUploadURLs(fid, uploadID string, parts []int) (map[int]string, error) {
	driveID, err := d.driveID()
	if err != nil {
		return nil, err
	}
	out := map[int]string{}
	for _, pn := range parts {
		m, err := d.api("POST", "/adrive/v1.0/openFile/getUploadUrl", map[string]interface{}{
			"drive_id": driveID, "file_id": fid, "upload_id": uploadID, "part_number_list": []int{pn},
		})
		if err != nil {
			return nil, err
		}
		for _, it := range jarr(m, "part_info_list") {
			pi, ok := it.(map[string]interface{})
			if !ok || int(jnum(pi, "part_number")) != pn {
				continue
			}
			if u := jstr(pi, "upload_url"); u != "" {
				out[pn] = u
			}
		}
	}
	return out, nil
}

// putAliPart 上传单个分片：429/5xx 退避重试 3 次，200/201/204/409 均视为成功（AList 兼容实践）。
func (d *Aliyun) putAliPart(uploadURL string, chunk []byte, partNumber int) error {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		req, err := http.NewRequest("PUT", uploadURL, bytes.NewReader(chunk))
		if err != nil {
			return err
		}
		req.ContentLength = int64(len(chunk))
		resp, err := d.http.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("上传分片 %d 失败: %w", partNumber, err)
			time.Sleep(time.Duration(attempt+1) * 300 * time.Millisecond)
			continue
		}
		payload, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode == 200 || resp.StatusCode == 201 || resp.StatusCode == 204 || resp.StatusCode == 409 {
			return nil
		}
		lastErr = fmt.Errorf("上传分片 %d 失败: HTTP %d %s", partNumber, resp.StatusCode, truncate(string(payload), 120))
		if resp.StatusCode == 429 || resp.StatusCode >= 500 {
			time.Sleep(retryAfter(resp.Header.Get("Retry-After"), attempt))
			continue
		}
		break
	}
	return lastErr
}

// CreateFile 阿里云盘流式分片上传（不整文件读入内存）：声明 part_info_list、20MB 默认分片、
// 10000 片上限、接受 409 分片响应、429/5xx 重试、上传链接缺失时用 getUploadUrl 续取。
// 不可 Seek 的 Reader 先落一次性临时文件（Close 即删），Seekable Reader 直接按分片读取。
func (d *Aliyun) CreateFile(p string, r io.Reader) error {
	c, err := fscore.Clean(p)
	if err != nil {
		return err
	}
	var rs io.ReadSeeker
	var cleanup func()
	if seeker, ok := r.(io.ReadSeeker); ok {
		rs = seeker
	} else {
		tmp, terr := CreateCloudTemp("cloudpan-spool-*.part")
		if terr != nil {
			return terr
		}
		tmpPath := tmp.Name()
		cleanup = func() {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
		if _, cerr := io.Copy(tmp, r); cerr != nil {
			cleanup()
			return cerr
		}
		if _, serr := tmp.Seek(0, io.SeekStart); serr != nil {
			cleanup()
			return serr
		}
		rs = tmp
	}
	if cleanup != nil {
		defer cleanup()
	}
	baseOff, err := rs.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	endOff, err := rs.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	size := endOff - baseOff
	if size < 0 {
		return fmt.Errorf("上传流长度无效")
	}
	if _, err := rs.Seek(baseOff, io.SeekStart); err != nil {
		return err
	}

	partSize := aliyunPartSize
	if size > partSize*aliyunMaxPartCnt {
		partSize = (size + aliyunMaxPartCnt - 1) / aliyunMaxPartCnt
		partSize = ((partSize + (1 << 20) - 1) >> 20) << 20
	}
	partCount := int((size + partSize - 1) / partSize)
	if size == 0 {
		partCount = 0
	}
	pid, err := d.resolveID(path.Dir(c))
	if err != nil {
		return err
	}
	driveID, err := d.driveID()
	if err != nil {
		return err
	}
	partInfo := make([]map[string]interface{}, 0, partCount)
	for i := 1; i <= partCount; i++ {
		partInfo = append(partInfo, map[string]interface{}{"part_number": i})
	}
	// 阿里云盘开放平台 createFile 不认 "overwrite" 模式（仅 ignore/auto_rename/refuse/
	// check_name_and_hash）：覆盖同名文件必须携带已有 file_id 原地写入新版本；
	// 无同名文件时用 refuse 防止并发上传产生重复同名项。
	existingID, existingType, exists, ferr := d.findChildEntry(pid, path.Base(c))
	if ferr != nil {
		return ferr
	}
	if exists && existingType == "folder" {
		return fmt.Errorf("目标位置已存在同名文件夹: %s", path.Base(c))
	}
	body := map[string]interface{}{
		"drive_id": driveID, "parent_file_id": pid, "name": path.Base(c),
		"type": "file", "check_name_mode": "refuse", "size": size,
		"part_info_list": partInfo,
	}
	if exists {
		body["file_id"] = existingID
	}
	m, err := d.api("POST", "/adrive/v1.0/openFile/create", body)
	if err != nil {
		return err
	}
	if jstr(m, "rapid_upload") == "true" || m["rapid_upload"] == true {
		d.invalidate(path.Dir(c))
		return nil
	}
	fid := jstr(m, "file_id")
	uploadID := jstr(m, "upload_id")
	if fid == "" || uploadID == "" {
		return fmt.Errorf("阿里云盘创建上传会话失败：缺少 file_id/upload_id")
	}
	if ps := int64(jnum(m, "part_size")); ps > 0 {
		partSize = ps
		// 服务端返回的大小可能不同，重新计算分片数
		partCount = int((size + partSize - 1) / partSize)
		if size == 0 {
			partCount = 0
		}
	}
	urls := map[int]string{}
	for _, it := range jarr(m, "part_info_list") {
		pi, ok := it.(map[string]interface{})
		if !ok {
			continue
		}
		pn := int(jnum(pi, "part_number"))
		if u := jstr(pi, "upload_url"); pn > 0 && u != "" {
			urls[pn] = u
		}
	}
	var buf []byte
	for n := 1; n <= partCount; n++ {
		start := int64(n-1) * partSize
		end := start + partSize
		if end > size {
			end = size
		}
		length := int(end - start)
		if len(buf) < length {
			buf = make([]byte, length)
		}
		chunk := buf[:length]
		if _, serr := rs.Seek(baseOff+start, io.SeekStart); serr != nil {
			return fmt.Errorf("读取上传流分片 %d 失败: %w", n, serr)
		}
		if _, rerr := io.ReadFull(rs, chunk); rerr != nil {
			return fmt.Errorf("读取上传流分片 %d 失败: %w", n, rerr)
		}
		u := urls[n]
		if u == "" {
			more, err := d.getUploadURLs(fid, uploadID, []int{n})
			if err != nil {
				return fmt.Errorf("获取分片 %d 上传地址失败: %w", n, err)
			}
			u = more[n]
		}
		if u == "" {
			return fmt.Errorf("分片 %d 缺少上传地址", n)
		}
		if err := d.putAliPart(u, chunk, n); err != nil {
			// 上传链接过期时尝试续取一次
			if more, uerr := d.getUploadURLs(fid, uploadID, []int{n}); uerr == nil && more[n] != "" {
				if err2 := d.putAliPart(more[n], chunk, n); err2 == nil {
					continue
				}
			}
			return err
		}
	}
	_, err = d.api("POST", "/adrive/v1.0/openFile/complete", map[string]interface{}{
		"drive_id": driveID, "file_id": fid, "upload_id": uploadID,
	})
	if err != nil {
		return fmt.Errorf("完成上传失败: %w", err)
	}
	d.invalidate(path.Dir(c))
	return nil
}

// Quota 查询阿里云盘开放平台真实容量（与 OpenList 官方驱动同源接口）。
func (d *Aliyun) Quota() (used, total int64, err error) {
	m, err := d.api("POST", "/adrive/v1.0/user/getSpaceInfo", nil)
	if err != nil {
		return 0, 0, err
	}
	info := jmap(m, "personal_space_info")
	if info == nil {
		return 0, 0, fmt.Errorf("阿里云盘空间接口未返回 personal_space_info")
	}
	used = int64(jnum(info, "used_size"))
	total = int64(jnum(info, "total_size"))
	if used < 0 {
		used = 0
	}
	if total < 0 {
		total = 0
	}
	return used, total, nil
}

func (d *Aliyun) Capabilities() fscore.Cap {
	return fscore.Cap{DirectDownload: true, Upload: true, StructureList: true}
}
