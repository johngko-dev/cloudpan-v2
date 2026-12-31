package handler

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	jwt "github.com/golang-jwt/jwt/v5"

	"cloudpan/internal/driver"
	"cloudpan/internal/dto"
	"cloudpan/internal/fscore"
	"cloudpan/internal/middleware"
	"cloudpan/internal/model"
)

// OfficeHandler ONLYOFFICE Document Server 集成
type OfficeHandler struct {
	Site *SiteHandler
	// Secret 站点 HMAC 密钥：匿名分享编辑器端点校验提取码 stoken 用（带提取码的分享）
	Secret []byte
	// LoadShare 共享可见性加载器（由 router 注入 UserShareHandler.loadShareByID）；
	// 仅 Config（登录态）需要；File/Callback 走无用户上下文的 token 自授权解析
	LoadShare func(c *gin.Context, id uint) (*model.UserShare, fscore.Driver, bool)
}

// officeTarget DS 拉取/回调目标：
// kind=local → PolicyID+UID+Path（UID=文件属主，本地策略按属主隔离目录解析）
// kind=shared → ShareID+Rel（共享内容属创建者，回调保存走创建者隔离目录）
// kind=pub → ShareToken+Rel（公开分享链接；token 本身即授权，保存走分享者隔离目录）
type officeTarget struct {
	Kind       string `json:"k"`
	PolicyID   uint   `json:"p"`
	UID        uint   `json:"u"`
	Path       string `json:"path"`
	ShareID    uint   `json:"s"`
	ShareToken string `json:"t"`
	Rel        string `json:"r"`
	// Edit=false（view 签发）的 token 只允许拉取文件，回调保存一律拒绝——
	// 否则只读组用户/只读共享查看者可持合法 token 伪造回调覆盖他人文件
	Edit bool  `json:"e"`
	Exp  int64 `json:"exp"`
}

func parseUintQuery(c *gin.Context, key string) uint {
	v, _ := strconv.ParseUint(c.Query(key), 10, 32)
	return uint(v)
}

// ---- 实时协作会话注册表（「正在编辑」提示）----
//
// docKey 是确定性的（同文件同 mtime → 同 docKey），ONLYOFFICE DS 会把同 docKey 的多个
// 编辑器天然合并为协作编辑；注册表只回答「此刻还有谁开着这篇文档」。前端编辑器顶栏/
// 分享页持随机会话 ID 周期性调 status 注册+心跳，文件列表/查看场景用 batch 只读查询。
// 内存态：重启后列表自然清空，属提示性信息，不影响编辑正确性。

type editSessionEntry struct {
	Name string
	Mode string
	Last time.Time
}

var editSessions = struct {
	sync.Mutex
	m map[string]map[string]*editSessionEntry // docKey -> sessID -> entry
}{m: map[string]map[string]*editSessionEntry{}}

// 超过 3 次心跳（20s 间隔）未更新视为已离开编辑器
const editSessionTTL = 90 * time.Second

// docKeyFor 计算文档的 document.key：同一文件的任何视图（属主自己打开 / 共享盘打开 /
// 公开分享链接打开）必须得到同一 docKey，DS 才会把它们合并进同一个协作会话——
// 故 key 一律以「属主 policy + 属主路径 + mtime」规范化，与打开入口无关。
func docKeyFor(policyID uint, vp string, mod int64) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d|%s|%d", policyID, vp, mod)))
	return base64.RawURLEncoding.EncodeToString(sum[:])[:20]
}

func pruneEditSessionsLocked(now time.Time) {
	for k, m := range editSessions.m {
		for id, e := range m {
			if now.Sub(e.Last) > editSessionTTL {
				delete(m, id)
			}
		}
		if len(m) == 0 {
			delete(editSessions.m, k)
		}
	}
}

func snapshotEditors(m map[string]*editSessionEntry, meSess string) []map[string]interface{} {
	ids := make([]string, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]map[string]interface{}, 0, len(m))
	for _, id := range ids {
		en := m[id]
		out = append(out, map[string]interface{}{"name": en.Name, "mode": en.Mode, "me": id == meSess})
	}
	return out
}

// touchEditSession (docKey, sess) 心跳注册，返回当前编辑者列表（含 me 标记）
func touchEditSession(docKey, sess, name, mode string) []map[string]interface{} {
	editSessions.Lock()
	defer editSessions.Unlock()
	pruneEditSessionsLocked(time.Now())
	m := editSessions.m[docKey]
	if m == nil {
		m = map[string]*editSessionEntry{}
		editSessions.m[docKey] = m
	}
	e := m[sess]
	if e == nil {
		e = &editSessionEntry{}
		m[sess] = e
	}
	e.Name = name
	e.Mode = mode
	e.Last = time.Now()
	return snapshotEditors(m, sess)
}

// listEditSessions 只读查询（文件列表徽章用，不注册调用者）
func listEditSessions(docKey string) []map[string]interface{} {
	editSessions.Lock()
	defer editSessions.Unlock()
	pruneEditSessionsLocked(time.Now())
	m := editSessions.m[docKey]
	if len(m) == 0 {
		return []map[string]interface{}{}
	}
	return snapshotEditors(m, "")
}

// signFileToken 生成供 DS 使用的短期签名 token：b64url(JSON).hex(hmac(JSON))
// JSON 载荷避免旧版 "|" 分隔在路径含分隔符时歧义
func (h *OfficeHandler) signFileToken(t officeTarget) string {
	t.Exp = time.Now().Add(24 * time.Hour).Unix()
	b, _ := json.Marshal(t)
	mac := hmac.New(sha256.New, h.Site.Cfg.Secret)
	mac.Write(b)
	return base64.RawURLEncoding.EncodeToString(b) + "." + hex.EncodeToString(mac.Sum(nil))
}

func (h *OfficeHandler) verifyToken(tok string) (*officeTarget, error) {
	dot := strings.Index(tok, ".")
	if dot <= 0 {
		return nil, errors.New("token 非法")
	}
	raw, err := base64.RawURLEncoding.DecodeString(tok[:dot])
	if err != nil {
		return nil, errors.New("token 非法")
	}
	mac := hmac.New(sha256.New, h.Site.Cfg.Secret)
	mac.Write(raw)
	if !hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(tok[dot+1:])) {
		return nil, errors.New("token 校验失败")
	}
	var t officeTarget
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, errors.New("token 载荷非法")
	}
	if t.Kind != "local" && t.Kind != "shared" && t.Kind != "pub" {
		return nil, errors.New("token 类型非法")
	}
	if time.Now().Unix() > t.Exp {
		return nil, errors.New("token 已过期")
	}
	return &t, nil
}

// resolveShared 从 token 解析共享文件（无用户上下文：token 本身即授权，
// 但路径仍须落在共享根内，存储/共享失效则失败）
func (h *OfficeHandler) resolveShared(t *officeTarget) (*model.UserShare, *model.Policy, fscore.Driver, string, error) {
	var sh model.UserShare
	if err := model.DB.First(&sh, t.ShareID).Error; err != nil {
		return nil, nil, nil, "", errors.New("共享不存在或已取消")
	}
	var p model.Policy
	if err := model.DB.First(&p, sh.PolicyID).Error; err != nil {
		return nil, nil, nil, "", errors.New("存储已失效")
	}
	full, ok := userShareFull(&sh, t.Rel)
	if !ok {
		return nil, nil, nil, "", errors.New("路径越界")
	}
	d, err := h.Site.Fs.DriverForSharePath(&p, userOfID(sh.OwnerID), sh.Path)
	if err != nil {
		return nil, nil, nil, "", err
	}
	return &sh, &p, d, full, nil
}

// loadPublicShare 公开分享加载（匿名上下文：分享 token 本身即凭据），
// 语义与 ShareHandler.loadShare 一致（过期/次数用完/分享者禁用均不可用）
func loadPublicShare(token string) (*model.Share, error) {
	var sh model.Share
	if err := model.DB.Where("token = ?", token).First(&sh).Error; err != nil {
		return nil, errors.New("分享不存在或已取消")
	}
	if sh.RemainDownloads == 0 {
		return nil, errors.New("下载次数已用完")
	}
	if !sh.Available() {
		return nil, errors.New("分享已过期")
	}
	if sh.CollectOnly {
		return nil, errors.New("文件收集分享不提供在线编辑")
	}
	var owner model.User
	if err := model.DB.First(&owner, sh.UserID).Error; err != nil || owner.Disabled {
		return nil, errors.New("分享者账号不可用")
	}
	return &sh, nil
}

// resolvePub 从 token 解析公开分享文件（无用户上下文：token 本身即授权，
// 路径锚定分享根内；保存走分享者隔离目录并归档旧版本）
func (h *OfficeHandler) resolvePub(t *officeTarget) (*model.Share, *model.Policy, fscore.Driver, string, error) {
	sh, err := loadPublicShare(t.ShareToken)
	if err != nil {
		return nil, nil, nil, "", err
	}
	var p model.Policy
	if err := model.DB.First(&p, sh.PolicyID).Error; err != nil {
		return nil, nil, nil, "", errors.New("存储已失效")
	}
	full, ok := shareAnchor(t.Rel, sh.Path)
	if !ok {
		return nil, nil, nil, "", errors.New("路径越界")
	}
	d, err := h.Site.Fs.DriverForSharePath(&p, userOfID(sh.UserID), sh.Path)
	if err != nil {
		return nil, nil, nil, "", err
	}
	return sh, &p, d, full, nil
}

// officeDocType 扩展名 → ONLYOFFICE 文档类型
func officeDocType(ext string) string {
	switch ext {
	case "xlsx", "xls", "csv", "ods":
		return "cell"
	case "pptx", "ppt", "odp":
		return "slide"
	}
	return "word"
}

// buildOfficeConfig 组装 DocsAPI 编辑器配置；DS 启用 JWT 时签名并附加 token。
// customization 启用紧凑头部/工具栏、标签式工具栏、隐藏文件名与标尺，
// 配合插件 34px 紧凑快捷栏扩大正文工作区；autosave/forcesave 保持不变。
func (h *OfficeHandler) buildOfficeConfig(publicBase, jwtSecret, docKey, title, fileType, docType, mode, fileToken string, user map[string]interface{}) map[string]interface{} {
	docURL := fmt.Sprintf("%s/api/office/file?token=%s", publicBase, fileToken)
	callbackURL := fmt.Sprintf("%s/api/office/callback?token=%s", publicBase, fileToken)
	cfgMap := map[string]interface{}{
		"documentType": docType,
		"type":         "desktop",
		"document": map[string]interface{}{
			"fileType": fileType,
			"key":      docKey,
			"title":    title,
			"url":      docURL,
			"permissions": map[string]interface{}{
				"edit": mode == "edit", "download": true, "print": true, "comment": true,
			},
		},
		"editorConfig": map[string]interface{}{
			"callbackUrl": callbackURL,
			"lang":        "zh",
			"mode":        mode,
			"user":        user,
			"customization": map[string]interface{}{
				"autosave":            true,
				"forcesave":           true,
				"compactHeader":       true,
				"compactToolbar":      true,
				"toolbarNoTabs":       true,
				"toolbarHideFileName": true,
				"hideRulers":          true,
			},
		},
	}
	if jwtSecret != "" {
		token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims(cfgMap))
		if signed, err := token.SignedString([]byte(jwtSecret)); err == nil {
			cfgMap["token"] = signed
		}
	}
	return cfgMap
}

// publicBase Document Server 回拉文件/回调用的基础地址，优先级：
// 1) 环境变量 CP_PUBLIC_URL 显式设置（运维意图）
// 2) 站点设置 public_url（管理控制台填写，需 DS 可达）
// 3) 当前请求的 Host 推导（浏览器能到达的地址，单机部署下通常 DS 也能到达）
// 注意：Cfg.PublicURL 未显式设置时只是 localhost 默认值，不能直接用于远端 DS
// publicBaseOf 站点对外地址（Document Server / 云盘 OAuth 回调等第三方回拉用）：
// CP_PUBLIC_URL 环境变量 > 站点设置 public_url > 当前请求的 host
// （Cfg.PublicURL 默认值只是占位，不代表运维意图，不作回退）
func publicBaseOf(site *SiteHandler, c *gin.Context) string {
	if site.Cfg.PublicURLOverridden {
		if b := strings.TrimRight(site.Cfg.PublicURL, "/"); b != "" {
			return b
		}
	}
	if b := strings.TrimRight(GetSiteSettings()["public_url"], "/"); b != "" {
		return b
	}
	scheme := "http"
	if c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + c.Request.Host
}

func (h *OfficeHandler) publicBase(c *gin.Context) string { return publicBaseOf(h.Site, c) }

// Health 管理员探测 Document Server 连通性（/healthcheck）；?url= 可指定探测任意地址（DS 列表编辑器「测试」按钮）
func (h *OfficeHandler) Health(c *gin.Context) {
	dsURL := strings.TrimRight(strings.TrimSpace(c.Query("url")), "/")
	if dsURL == "" {
		if ds := activeDS(); ds != nil {
			dsURL = ds.URL
		}
	}
	if dsURL == "" {
		dto.Fail(c, 400, "未配置 Document Server 地址")
		return
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(dsURL + "/healthcheck")
	if err != nil {
		dto.OK(c, gin.H{"ok": false, "msg": "连接失败：" + err.Error()})
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		dto.OK(c, gin.H{"ok": false, "msg": fmt.Sprintf("HTTP %d：%s", resp.StatusCode, strings.TrimSpace(string(body)))})
		return
	}
	dto.OK(c, gin.H{"ok": true, "msg": "连接正常：" + strings.TrimSpace(string(body))})
}

// Config 签发编辑器配置
// 本地盘：GET /api/office/config?policyId=&path=&mode=edit|view
// 共享盘：GET /api/office/config?shareId=&rel=&mode=edit|view（ro 共享强制 view）
func (h *OfficeHandler) Config(c *gin.Context) {
	u := middleware.CurrentUser(c)
	x := ctxOf(c)
	ds, dsIdx, okDS := activeDSWithIndex() // 多 DS：健康 + 优先级选择（回退单 DS 设置）
	if !okDS {
		dto.Fail(c, 400, "ONLYOFFICE 未配置：请在管理控制台-站点设置中填写 Document Server 地址；留空 JWT 表示 Document Server 未启用 JWT")
		return
	}
	dsURL, jwtSecret := ds.URL, ds.JWT
	dsTotal := len(dsList())
	mode := c.DefaultQuery("mode", "edit")
	if mode != "edit" && mode != "view" {
		mode = "edit"
	}
	shareID := parseUintQuery(c, "shareId")
	policyID := parseUintQuery(c, "policyId")
	if shareID == 0 && policyID == 0 {
		dto.Fail(c, 400, "参数错误")
		return
	}
	var d fscore.Driver
	var vp string
	var keyPolicy uint // docKey 规范化的属主 policy（共享视图用创建者 policy，保证跨视图同 key）
	editable := u.Role == "admin"
	if shareID != 0 {
		if h.LoadShare == nil {
			dto.Fail(c, 500, "共享服务不可用")
			return
		}
		sh, dd, ok := h.LoadShare(c, shareID)
		if !ok {
			return
		}
		full, ok := userShareFull(sh, c.Query("rel"))
		if !ok {
			dto.Fail(c, 403, "路径越界")
			return
		}
		editable = sh.Perm == "rw" // 共享可写性只看共享授权（admin 也不能借 ro 共享写别人盘）
		d, vp, keyPolicy = dd, full, sh.PolicyID
	} else {
		v, err := fscore.Clean(c.Query("path"))
		if err != nil {
			dto.Fail(c, 400, "参数错误")
			return
		}
		op, dd, err := h.Site.Fs.Resolve(u, x.group, policyID)
		if err != nil {
			dto.Fail(c, 403, err.Error())
			return
		}
		// 只读用户组（非 admin）只能 view，与 fs.go requireWritable 语义一致
		editable = u.Role == "admin" || x.group == nil || !x.group.ReadOnly
		if op.ReadOnly {
			editable = false // 只读策略（内置资源库）：仅可在线查看，不可编辑保存
		}
		d, vp, keyPolicy = dd, v, policyID
	}
	if !editable {
		mode = "view"
	}
	e, err := d.Stat(vp)
	if err != nil {
		dto.Fail(c, 404, "文件不存在")
		return
	}
	if e.IsDir {
		dto.Fail(c, 400, "不能打开目录")
		return
	}
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(vp)), ".")
	editFlag := mode == "edit"
	var fileToken string
	if shareID != 0 {
		fileToken = h.signFileToken(officeTarget{Kind: "shared", ShareID: shareID, Rel: strings.TrimPrefix(c.Query("rel"), "/"), Edit: editFlag})
	} else {
		fileToken = h.signFileToken(officeTarget{Kind: "local", PolicyID: policyID, UID: u.ID, Path: vp, Edit: editFlag})
	}
	// document.key：属主 policy+路径+mtime 规范化（跨视图同 key → DS 原生合并协作）
	docKey := docKeyFor(keyPolicy, vp, e.ModTime)

	// 签发即时保存凭证（绑定用户、文件、document.key、DS 下标）；记录活跃 key 供恢复时拦截旧回调。
	var saveToken string
	if editFlag {
		if shareID != 0 {
			rel := strings.TrimPrefix(c.Query("rel"), "/")
			saveToken = h.signOfficeSaveTicket(officeSaveTicket{Kind: "shared", ShareID: shareID, Rel: rel, UID: u.ID, Key: docKey, DSIndex: dsIdx})
			recordOfficeActiveKey(cbKeyShared(shareID, rel), docKey)
		} else {
			saveToken = h.signOfficeSaveTicket(officeSaveTicket{Kind: "local", PolicyID: policyID, Path: vp, UID: u.ID, Key: docKey, DSIndex: dsIdx})
			recordOfficeActiveKey(cbKeyLocal(policyID, vp), docKey)
		}
	}

	cfgMap := h.buildOfficeConfig(h.publicBase(c), jwtSecret, docKey, e.Name, ext, officeDocType(ext), mode, fileToken,
		map[string]interface{}{"id": fmt.Sprintf("u-%d", u.ID), "name": u.Nickname})
	// dsIndex 对应插件配置 dses 数组下标：前端经同源 /__ds/<dsIndex>/ 代理访问当前生效 DS，
	// 确保多 DS 故障切换时 api.js、编辑器配置与 JWT 密钥始终来自同一台健康实例。
	dto.OK(c, gin.H{
		"documentServer": dsURL, "config": cfgMap,
		"dsName": ds.Name, "dsIndex": dsIdx, "dsTotal": dsTotal, "jwtEnabled": jwtSecret != "",
		"saveToken": saveToken,
	})
}

// ConfigShare 公开分享链接的编辑器配置（匿名访问，Cloudreve 分享模式）：
// GET /api/s/:token/office?path=rel&st=
// 任何人持分享链接即可打开 ONLYOFFICE 完整编辑器；编辑权限由分享创建者的
// 允许在线编辑开关决定（默认允许），保存走分享者隔离目录并归档旧版本。
// 带提取码的分享须先 verify 拿 stoken。
func (h *OfficeHandler) ConfigShare(c *gin.Context) {
	ds := activeDS() // 多 DS：健康 + 优先级选择（回退单 DS 设置）
	if ds == nil {
		dto.Fail(c, 400, "站点未开启在线 Office（管理员未配置 Document Server）")
		return
	}
	dsURL, jwtSecret := ds.URL, ds.JWT
	sh, err := loadPublicShare(c.Param("token"))
	if err != nil {
		dto.Fail(c, 404, err.Error())
		return
	}
	// 加密分享：Document Server 拿到的只会是密文，在线编辑无意义（前端已隐藏入口，此处纵深防御）
	if sh.Encrypted {
		dto.Fail(c, 403, "加密分享不支持在线编辑，请下载后本地打开")
		return
	}
	if sh.PasswordHash != "" && !checkShareStoken(h.Secret, sh.Token, c.Query("st")) {
		dto.Fail(c, 401, "请先输入提取码")
		return
	}
	var p model.Policy
	if err := model.DB.First(&p, sh.PolicyID).Error; err != nil {
		dto.Fail(c, 404, "存储已失效")
		return
	}
	d, err := h.Site.Fs.DriverForSharePath(&p, userOfID(sh.UserID), sh.Path)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	// 路径锚定分享根内（单文件分享 rel 为空即分享文件本身）
	vp, ok := shareAnchor(c.Query("path"), sh.Path)
	if !ok {
		dto.Fail(c, 403, "路径非法")
		return
	}
	e, err := d.Stat(vp)
	if err != nil {
		dto.Fail(c, 404, "文件不存在")
		return
	}
	if e.IsDir {
		dto.Fail(c, 400, "不能打开目录")
		return
	}
	mode := c.DefaultQuery("mode", "edit")
	if mode != "edit" && mode != "view" {
		mode = "edit"
	}
	if !sh.AllowEdit {
		mode = "view" // 分享创建者关闭了在线编辑
	}
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(vp)), ".")
	fileToken := h.signFileToken(officeTarget{Kind: "pub", ShareToken: sh.Token, Rel: strings.TrimPrefix(c.Query("path"), "/"), Edit: mode == "edit"})
	// document.key：属主 policy+路径+mtime 规范化（与属主自己打开同一文件同 key → 协作合并）
	docKey := docKeyFor(p.ID, vp, e.ModTime)

	cfgMap := h.buildOfficeConfig(h.publicBase(c), jwtSecret, docKey, e.Name, ext, officeDocType(ext), mode, fileToken,
		map[string]interface{}{"id": "guest", "name": "访客"})
	dto.OK(c, gin.H{"documentServer": dsURL, "config": cfgMap})
}

// Status 查询并心跳某文档的协作编辑状态（登录态）：
// GET /api/office/status?policyId=&path= 或 ?shareId=&rel=，另带
// sess（前端随机会话 ID，20s 心跳一次）、name、mode。
// 返回该 docKey 的编辑者列表与文件 mtime——mtime 变化即「文档已被他人更新」，
// 前端据此提示并刷新列表（docKey 随之改变，刷新编辑器才会重新同步最新内容）。
func (h *OfficeHandler) Status(c *gin.Context) {
	u := middleware.CurrentUser(c)
	x := ctxOf(c)
	sess := c.Query("sess")
	if sess == "" {
		sess = "anon"
	}
	mode := c.DefaultQuery("mode", "edit")
	name := c.Query("name")
	if name == "" {
		name = u.Nickname
	}
	shareID := parseUintQuery(c, "shareId")
	policyID := parseUintQuery(c, "policyId")
	if shareID == 0 && policyID == 0 {
		dto.Fail(c, 400, "参数错误")
		return
	}
	var docKey string
	var modTime int64
	release := c.Query("release") == "1" // 编辑器关闭时 keepalive 发一次，主动放锁
	if shareID != 0 {
		if h.LoadShare == nil {
			dto.Fail(c, 500, "共享服务不可用")
			return
		}
		sh, dd, ok := h.LoadShare(c, shareID)
		if !ok {
			return
		}
		full, ok := userShareFull(sh, c.Query("rel"))
		if !ok {
			dto.Fail(c, 403, "路径越界")
			return
		}
		e, err := dd.Stat(full)
		if err != nil {
			dto.Fail(c, 404, "文件不存在")
			return
		}
		if e.IsDir {
			dto.Fail(c, 400, "不能打开目录")
			return
		}
		docKey = docKeyFor(sh.PolicyID, full, e.ModTime)
		modTime = e.ModTime
		// B13 协作硬锁：编辑模式的每次心跳顺带续锁；release=1 主动放锁
		if release {
			releaseEditLock(sh.PolicyID, full, sess)
		} else if mode == "edit" {
			touchEditLock(sh.PolicyID, full, sess, u.ID, name)
		}
	} else {
		v, err := fscore.Clean(c.Query("path"))
		if err != nil {
			dto.Fail(c, 400, "参数错误")
			return
		}
		_, dd, err := h.Site.Fs.Resolve(u, x.group, policyID)
		if err != nil {
			dto.Fail(c, 403, err.Error())
			return
		}
		e, err := dd.Stat(v)
		if err != nil {
			dto.Fail(c, 404, "文件不存在")
			return
		}
		if e.IsDir {
			dto.Fail(c, 400, "不能打开目录")
			return
		}
		docKey = docKeyFor(policyID, v, e.ModTime)
		modTime = e.ModTime
		if release {
			releaseEditLock(policyID, v, sess)
		} else if mode == "edit" {
			touchEditLock(policyID, v, sess, u.ID, name)
		}
	}
	dto.OK(c, gin.H{"docKey": docKey, "modTime": modTime, "editors": touchEditSession(docKey, sess, name, mode)})
}

// StatusShare 公开分享链接的协作编辑状态（匿名，Cloudreve 分享模式）：
// GET /api/s/:token/office/status?path=&st=（带提取码的分享须先 verify 拿 st）
func (h *OfficeHandler) StatusShare(c *gin.Context) {
	sess := c.Query("sess")
	if sess == "" {
		sess = "anon"
	}
	mode := "edit"
	sh, err := loadPublicShare(c.Param("token"))
	if err != nil {
		dto.Fail(c, 404, err.Error())
		return
	}
	if sh.PasswordHash != "" && !checkShareStoken(h.Secret, sh.Token, c.Query("st")) {
		dto.Fail(c, 401, "请先输入提取码")
		return
	}
	if !sh.AllowEdit {
		mode = "view"
	}
	var p model.Policy
	if err := model.DB.First(&p, sh.PolicyID).Error; err != nil {
		dto.Fail(c, 404, "存储已失效")
		return
	}
	d, err := h.Site.Fs.DriverForSharePath(&p, userOfID(sh.UserID), sh.Path)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	vp, ok := shareAnchor(c.Query("path"), sh.Path)
	if !ok {
		dto.Fail(c, 403, "路径非法")
		return
	}
	e, err := d.Stat(vp)
	if err != nil {
		dto.Fail(c, 404, "文件不存在")
		return
	}
	if e.IsDir {
		dto.Fail(c, 400, "不能打开目录")
		return
	}
	docKey := docKeyFor(p.ID, vp, e.ModTime)
	// B13：分享链接的编辑者同样持硬锁（匿名 uid=0，属主写入也会被挡——
	// 这正是「检出即锁」语义；编辑器关闭/90s 无心跳自动放锁）
	if c.Query("release") == "1" {
		releaseEditLock(p.ID, vp, sess)
	} else if mode == "edit" {
		touchEditLock(p.ID, vp, sess, 0, "访客（分享链接）")
	}
	dto.OK(c, gin.H{"docKey": docKey, "modTime": e.ModTime, "editors": touchEditSession(docKey, sess, "访客", mode)})
}

// StatusBatch 批量只读查询多个文档的协作编辑状态（登录态，文件列表「正在编辑」徽章用）：
// POST /api/office/status-batch  body: [{"key":"...","policyId":1,"path":"/a.docx"}...]
// 返回 {key: {"editors":[{name,mode}],"modTime":...}}；解析失败的项跳过。
// 只读——不把列表查看者登记为编辑者，避免「打开目录就显示有人编辑」。
func (h *OfficeHandler) StatusBatch(c *gin.Context) {
	u := middleware.CurrentUser(c)
	x := ctxOf(c)
	var items []struct {
		Key      string `json:"key"`
		PolicyID uint   `json:"policyId"`
		ShareID  uint   `json:"shareId"`
		Path     string `json:"path"`
		Rel      string `json:"rel"`
	}
	if err := c.ShouldBindJSON(&items); err != nil || len(items) == 0 {
		dto.Fail(c, 400, "参数错误")
		return
	}
	if len(items) > 200 {
		items = items[:200]
	}
	out := map[string]map[string]interface{}{}
	for i := range items {
		it := &items[i]
		var docKey string
		var modTime int64
		if it.ShareID != 0 {
			if h.LoadShare == nil {
				continue
			}
			sh, dd, ok := h.LoadShare(c, it.ShareID)
			if !ok {
				continue
			}
			full, ok := userShareFull(sh, it.Rel)
			if !ok {
				continue
			}
			e, err := dd.Stat(full)
			if err != nil || e.IsDir {
				continue
			}
			docKey = docKeyFor(sh.PolicyID, full, e.ModTime)
			modTime = e.ModTime
		} else if it.PolicyID != 0 {
			v, err := fscore.Clean(it.Path)
			if err != nil {
				continue
			}
			_, dd, err := h.Site.Fs.Resolve(u, x.group, it.PolicyID)
			if err != nil {
				continue
			}
			e, err := dd.Stat(v)
			if err != nil || e.IsDir {
				continue
			}
			docKey = docKeyFor(it.PolicyID, v, e.ModTime)
			modTime = e.ModTime
		} else {
			continue
		}
		out[it.Key] = map[string]interface{}{"editors": listEditSessions(docKey), "modTime": modTime}
	}
	dto.OK(c, out)
}

// File DS 服务端拉取文件
func (h *OfficeHandler) File(c *gin.Context) {
	t, err := h.verifyToken(c.Query("token"))
	if err != nil {
		dto.FailHTTP(c, 403, err.Error())
		return
	}
	var d fscore.Driver
	var vp string
	if t.Kind == "shared" {
		_, _, dd, full, err := h.resolveShared(t)
		if err != nil {
			dto.FailHTTP(c, 404, err.Error())
			return
		}
		d, vp = dd, full
	} else if t.Kind == "pub" {
		_, _, dd, full, err := h.resolvePub(t)
		if err != nil {
			dto.FailHTTP(c, 404, err.Error())
			return
		}
		d, vp = dd, full
	} else {
		var p model.Policy
		if err := model.DB.First(&p, t.PolicyID).Error; err != nil {
			dto.FailHTTP(c, 404, "存储不存在")
			return
		}
		d, err = h.Site.Fs.DriverFor(&p, userOfID(t.UID)) // 文件属主的隔离目录
		if err != nil {
			dto.FailHTTP(c, 400, err.Error())
			return
		}
		vp = t.Path
	}
	rc, err := d.Open(vp)
	if err != nil {
		dto.FailHTTP(c, 404, "文件不存在")
		return
	}
	defer rc.Close()
	// Document Server 依赖正确类型识别 Office 文档；但主动内容类型（HTML/XHTML/SVG/XML/MHTML）
	// 以及无扩展名文件必须强制下载，避免此端点被当作同源页面执行脚本。
	name := path.Base(vp)
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	if ext == "" || activeContentExts[ext] {
		serveSafeContent(c, name, time.Now(), rc, true)
		return
	}
	c.Header("Cache-Control", "no-cache")
	http.ServeContent(c.Writer, c.Request, name, time.Now(), rc)
}

type dsCallback struct {
	Key           string `json:"key"`
	Status        int    `json:"status"`
	URL           string `json:"url"`
	UserData      string `json:"userdata"`
	ForceSaveType int    `json:"forcesavetype"`
}

// Callback DS 保存回调：status 2/6 携带新文件 URL，下载覆盖原文件
func (h *OfficeHandler) Callback(c *gin.Context) {
	t, err := h.verifyToken(c.Query("token"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"error": 1, "message": err.Error()})
		return
	}
	var cb dsCallback
	if err := c.ShouldBindJSON(&cb); err != nil {
		c.JSON(http.StatusOK, gin.H{"error": 1})
		return
	}
	// view 签发的 token 一律不落盘（防只读身份借回调覆盖他人文件）
	if !t.Edit {
		c.JSON(http.StatusOK, gin.H{"error": 0})
		return
	}
	ev := officeCallbackEvent{At: time.Now().Unix(), Status: cb.Status}
	ev.Event, ev.Text, ev.OK = callbackStatusDefaults(cb.Status)
	if len(cb.Key) >= 8 {
		ev.Key = cb.Key[:8]
	}
	key := cbKeyLocal(t.PolicyID, t.Path)
	switch t.Kind {
	case "shared":
		key = cbKeyShared(t.ShareID, t.Rel)
	case "pub":
		key = cbKeyPub(t.ShareToken, t.Rel)
	}
	if cb.Key != "" && isOfficeCallbackKeyBlocked(key, cb.Key) {
		log.Printf("[office] 忽略旧编辑器延迟保存回调 key=%s status=%d", ev.Key, cb.Status)
		ev.OK = false
		ev.Text = "已忽略旧编辑器延迟保存回调（内容已恢复，未覆盖）"
		recordOfficeCallback(key, ev)
		c.JSON(http.StatusOK, gin.H{"error": 0})
		return
	}
	record := func() {
		recordOfficeCallback(key, ev)
		notifyOfficeSaveWaiters(key, cb.UserData, ev)
	}
	applySave := func(verb string, n int64, serr error) {
		if serr != nil {
			ev.OK = false
			ev.Text = verb + "失败：" + serr.Error()
			return
		}
		ev.OK = true
		ev.Bytes = n
		ev.Text = fmt.Sprintf("%s成功（%s）", verb, humanBytes(n))
	}
	if cb.Status == 2 || cb.Status == 6 {
		verb := "保存"
		if cb.Status == 6 {
			verb = "强制保存"
		}
		if cb.URL == "" {
			ev.OK = false
			ev.Text = "保存回调未提供文件地址"
			record()
			c.JSON(http.StatusOK, gin.H{"error": 0})
			return
		}
		if t.Kind == "shared" {
			sh, p, d, full, rerr := h.resolveShared(t)
			if rerr != nil {
				// 保存产物未落盘但响应已回 error:0——必须留日志，否则「编辑器显示已保存、文件却没变」无从排查
				log.Printf("[office] 回调解析 shared 失败 share=%d: %v", t.ShareID, rerr)
				ev.OK = false
				ev.Text = verb + "失败：共享文件解析失败"
				record()
			} else {
				// 新内核 CreateFile 在事务中自动归档旧版本；云盘策略在回调里用服务端 Copy 归档
				n, serr := h.saveCallbackBody(c, cb.URL, full, d, t.UID, p, sh.OwnerID,
					func(string) {}, fmt.Sprintf("share:%d %s", t.ShareID, full))
				applySave(verb, n, serr)
				record()
			}
		} else if t.Kind == "pub" {
			sh, p, d, full, rerr := h.resolvePub(t)
			if rerr != nil {
				// 不打 token 本身（日志脱敏红线），只记事件类型
				log.Printf("[office] 回调解析 pub 失败: %v", rerr)
				ev.OK = false
				ev.Text = verb + "失败：公开分享解析失败"
				record()
			} else {
				n, serr := h.saveCallbackBody(c, cb.URL, full, d, 0, p, sh.UserID,
					func(string) {}, fmt.Sprintf("pubshare:%s %s", t.ShareToken, full))
				applySave(verb, n, serr)
				record()
			}
		} else {
			var p model.Policy
			if derr := model.DB.First(&p, t.PolicyID).Error; derr != nil {
				log.Printf("[office] 回调找不到策略 policy=%d: %v", t.PolicyID, derr)
				ev.OK = false
				ev.Text = verb + "失败：存储策略不存在"
				record()
			} else if p.ReadOnly {
				// 只读策略：丢弃保存产物（view 签发的 token 本就不落盘，此处兜底）
				ev.OK = false
				ev.Text = "存储策略为只读，未写回文件"
				record()
				c.JSON(http.StatusOK, gin.H{"error": 0})
				return
			} else if d, derr := h.Site.Fs.DriverFor(&p, userOfID(t.UID)); derr != nil {
				log.Printf("[office] 回调取驱动失败 policy=%d path=%s: %v", t.PolicyID, t.Path, derr)
				ev.OK = false
				ev.Text = verb + "失败：无法访问存储"
				record()
			} else {
				n, serr := h.saveCallbackBody(c, cb.URL, t.Path, d, t.UID, &p, t.UID, func(string) {},
					fmt.Sprintf("policy:%d %s", t.PolicyID, t.Path))
				applySave(verb, n, serr)
				record()
			}
		}
	} else {
		record()
	}
	c.JSON(http.StatusOK, gin.H{"error": 0})
}

// saveCallbackBody 拉取 DS 保存产物并覆盖原文件（覆盖前归档旧版本）。
// 保存产物流式落到数据盘一次性临时文件（Close 即删），不整文件读入内存，也不保留本地副本。
// 写回前按「新大小 - 旧大小」原子提交分盘配额：正增量超限直接拒绝保存，写入失败回滚；
// 负增量写回成功后扣减。
// 安全：cbURL 指向 ONLYOFFICE 文档服务器（DS）的受控地址，必须与站点配置的
// onlyoffice_url 同 host 且仅 http/https，防止回调被利用发起对任意内网地址的请求（SSRF）。
// 返回值用于「保存回调可视化」：成功时写入字节数，失败时返回可展示的简短原因（详细错误只记服务端日志）。
func (h *OfficeHandler) saveCallbackBody(c *gin.Context, cbURL, vp string, d fscore.Driver, operatorID uint, policy *model.Policy, quotaOwnerID uint, archive func(phys string), auditDetail string) (int64, error) {
	quotaPolicyID := uint(0)
	if policy != nil {
		quotaPolicyID = policy.ID
	}
	// host 白名单校验：仅允许拉取配置中 ONLYOFFICE 服务同源的地址
	u, err := url.Parse(cbURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		log.Printf("[office] 保存产物 URL 非法（%s）: %v", auditDetail, err)
		return 0, errors.New("保存产物地址非法")
	}
	// 多 DS：放行所有已配置 DS 的主机（故障切换后保存可能来自另一台）
	allowed := map[string]struct{}{}
	for _, host := range dsHosts() {
		allowed[host] = struct{}{}
	}
	// 同源 DS 代理模式下，ONLYOFFICE 在保存回调里使用站点公开域名 + /api/appstore/content/<sid>/__ds/...；
	// 该地址是本系统自己的受控路由，同样属于可信回调来源。
	if c != nil {
		if pb, perr := url.Parse(h.publicBase(c)); perr == nil && pb.Host != "" {
			allowed[pb.Host] = struct{}{}
		}
	}
	if len(allowed) == 0 {
		log.Printf("[office] 未配置任何 ONLYOFFICE 主机，丢弃保存产物（%s）", auditDetail)
		return 0, errors.New("未配置 Document Server 主机")
	}
	if _, ok := allowed[u.Host]; !ok {
		log.Printf("[office] 保存产物主机 %s 不在 DS 白名单，拒绝拉取（%s）", u.Host, auditDetail)
		return 0, errors.New("保存产物来源不在 Document Server 白名单")
	}
	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Get(cbURL)
	if err != nil {
		log.Printf("[office] 拉取保存产物失败（%s）: %v", auditDetail, err)
		return 0, errors.New("拉取保存产物失败（连接异常）")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		log.Printf("[office] 拉取保存产物返回 HTTP %d（%s）", resp.StatusCode, auditDetail)
		return 0, fmt.Errorf("拉取保存产物返回 HTTP %d", resp.StatusCode)
	}
	tmp, terr := driver.CreateCloudTemp("office-save-*.part")
	if terr != nil {
		log.Printf("[office] 创建保存临时文件失败（%s）: %v", auditDetail, terr)
		return 0, errors.New("服务器临时文件创建失败")
	}
	tmpPath := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}()
	const maxOfficeSave = int64(2 << 30) // 2GiB 上限，防止异常回调拖爆内存/磁盘
	written, err := io.Copy(tmp, io.LimitReader(resp.Body, maxOfficeSave+1))
	if err != nil {
		log.Printf("[office] 读取保存产物失败（%s）: %v", auditDetail, err)
		return 0, errors.New("读取保存产物失败")
	}
	if written > maxOfficeSave {
		log.Printf("[office] 保存产物超过 2GiB 上限（%s）", auditDetail)
		return 0, errors.New("保存产物超过 2GiB 上限")
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		log.Printf("[office] 临时文件定位失败（%s）: %v", auditDetail, err)
		return 0, errors.New("读取保存产物失败")
	}

	// 旧大小用于计算覆盖后的净增量；新文件（原路径不存在）按全额记。
	var oldSize int64
	if st, serr := d.Stat(vp); serr == nil && st != nil && !st.IsDir {
		oldSize = st.Size
	}
	delta := written - oldSize
	var quotaOwner *model.User
	quotaCommitted := false
	if quotaPolicyID != 0 && quotaOwnerID != 0 {
		quotaOwner = userOfID(quotaOwnerID)
		if quotaOwner == nil {
			log.Printf("[office] 保存配额属主不存在 owner=%d policy=%d（%s）", quotaOwnerID, quotaPolicyID, auditDetail)
			return 0, errors.New("文件所有者不存在，无法保存")
		}
		if delta > 0 {
			ok, msg := commitQuotaCore(ctx3{user: quotaOwner}, quotaOwner, quotaPolicyID, delta)
			if !ok {
				log.Printf("[office] 保存配额校验失败 owner=%d policy=%d delta=%d: %s（%s）", quotaOwnerID, quotaPolicyID, delta, msg, auditDetail)
				return 0, errors.New(msg)
			}
			quotaCommitted = true
		}
	}

	if phys, perr := fscore.PhysicalOf(d, vp); perr == nil {
		archive(phys)
	}
	// 云盘策略（百度/阿里等外部网盘，无本地 MetaDriver）：覆盖前用云盘服务端 Copy 把旧文件归档到
	// 该云盘隐藏目录 .cloudpan_versions 下，服务器不落任何版本副本；归档失败只记日志不阻断本次保存。
	var archivedCloud *model.FileVersion
	if fscore.MetaOf(d) == nil && policy != nil && policy.Type != "local" && policy.Type != "builtin" {
		fallback := "分享编辑"
		if operatorID == 0 {
			fallback = "公开分享编辑"
		}
		av, aerr := cloudArchiveVersion(d, policy, vp, quotaOwnerID, operatorID, fallback)
		if aerr != nil {
			log.Printf("[office-version] 云盘版本归档失败（继续保存）policy=%d path=%s（%s）: %v", policy.ID, vp, auditDetail, aerr)
		} else {
			archivedCloud = av
		}
	}
	var werr error
	if md := fscore.MetaOf(d); md != nil && operatorID != 0 {
		werr = md.CreateFileAs(vp, tmp, operatorID)
	} else {
		werr = d.CreateFile(vp, tmp)
	}
	if werr != nil {
		if archivedCloud != nil {
			cloudDiscardVersion(d, policy, vp, archivedCloud)
		}
		if quotaCommitted {
			adjustPolicyUsage(quotaOwner.ID, quotaPolicyID, -delta)
		}
		log.Printf("[office] 保存产物写回失败（%s）: %v", auditDetail, werr)
		return 0, errors.New("写回文件失败")
	}
	if quotaPolicyID != 0 && quotaOwnerID != 0 {
		if delta < 0 {
			adjustPolicyUsage(quotaOwner.ID, quotaPolicyID, delta)
		}
		touchPolicyUsage(quotaPolicyID)
	}
	model.DB.Create(&model.AuditLog{UserID: 0, Username: "onlyoffice", Action: "office-save",
		Detail: auditDetail + fmt.Sprintf(" (%d bytes)", written)})
	return written, nil
}

// ---- 云盘授权 ----

// CloudAuth 云盘 OAuth 授权辅助
type CloudAuth struct{ Site *SiteHandler }

type cloudAuthSession struct {
	PolicyID uint
	Type     string
	Exp      int64
	Done     bool
	Err      string

	// 阿里云盘公共授权扫码：由后端向 OpenList 公共授权服务申请二维码并轮询状态，
	// 成功后将 refresh_token 直接写回当前策略。
	mu       sync.Mutex
	QRKind   string
	QRSID    string
	QRCookie string
}

// 授权会话状态：用于前端轮询“本次授权是否完成”，避免编辑已有旧 token 的策略时
// 复用 /cloud/status 被旧 token 误判为成功。按 state 键控（回调/管理端点共用）。
var cloudAuthSessions sync.Map

// AuthURL 返回指定策略类型的授权页地址。
// aliyun/baidu 走扫码绑定：授权页 redirect_uri 指向本系统 /api/cloud/callback（带签名 state），
// 用户手机扫码→厂商授权→厂商重定向回回调接口自动完成 token 交换，全程无需人工复制粘贴。
// 管理端前端把返回的 url 渲染成二维码（手机扫码）或提供链接（电脑浏览器打开均可）。
func (h *CloudAuth) AuthURL(c *gin.Context) {
	policyID := parseUintQuery(c, "policyId")
	var p model.Policy
	if err := model.DB.First(&p, policyID).Error; err != nil {
		dto.Fail(c, 404, "存储策略不存在")
		return
	}
	o := p.Opts()
	switch p.Type {
	case "aliyun", "baidu":
		if p.Type == "aliyun" {
			mode := strings.ToLower(strings.TrimSpace(o["auth_mode"]))
			if mode == "" && o["client_id"] != "" && o["client_secret"] != "" {
				mode = "direct"
			}
			if mode != "direct" {
				qrURL, sid, cookie, err := driver.AliyunPublicQRStart()
				if err != nil {
					dto.Fail(c, 502, "获取阿里云盘扫码授权二维码失败："+err.Error())
					return
				}
				st := h.signState(cloudAuthState{PolicyID: p.ID, Type: p.Type})
				cloudAuthSessions.Store(st, &cloudAuthSession{
					PolicyID: p.ID, Type: p.Type, Exp: time.Now().Add(30 * time.Minute).Unix(),
					QRKind: "aliyun_public", QRSID: sid, QRCookie: cookie,
				})
				// OpenList 返回的 text 本身是官方二维码图片地址（image/jpeg），
				// 必须直接展示图片内容，不能再把它编码成二维码；后端拉取后内联为 data URL，避免浏览器外链加载失败。
				qrImage, err := driver.AliyunPublicQRImage(qrURL)
				if err != nil {
					dto.Fail(c, 502, "获取阿里云盘扫码授权二维码失败："+err.Error())
					return
				}
				dto.OK(c, gin.H{"url": qrURL, "qrImage": qrImage, "mode": "qr", "state": st,
					"tip": "正在等待扫码授权… 请用手机阿里云盘 App 扫描二维码并确认授权。"})
				return
			}
		}
		// ?mode=code → 授权码粘贴回退（手机完全不可达本站时用：oob 地址页面上直接显示授权码）
		if c.Query("mode") == "code" {
			var u string
			if p.Type == "aliyun" {
				uu, err := driver.AliyunAuthURL(o["client_id"], "oob", "")
				if err != nil {
					dto.Fail(c, 400, err.Error())
					return
				}
				u = uu
			} else {
				u = driver.BaiduAuthURL(o["client_id"], "oob", "")
			}
			dto.OK(c, gin.H{"url": u, "mode": "code"})
			return
		}
		redirect := publicBaseOf(h.Site, c) + "/api/cloud/callback"
		st := h.signState(cloudAuthState{PolicyID: p.ID, Type: p.Type, Redirect: redirect})
		var u string
		if p.Type == "aliyun" {
			uu, err := driver.AliyunAuthURL(o["client_id"], redirect, st)
			if err != nil {
				dto.Fail(c, 400, err.Error())
				return
			}
			u = uu
		} else {
			u = driver.BaiduAuthURL(o["client_id"], redirect, st)
		}
		cloudAuthSessions.Store(st, &cloudAuthSession{PolicyID: p.ID, Type: p.Type, Exp: time.Now().Add(30 * time.Minute).Unix()})
		tip := "正在等待授权… 请用手机系统相机或浏览器扫码打开授权页并确认（不要用网盘 App 直接扫此码）。"
		if p.Type == "baidu" {
			tip = "正在等待授权… 这是网页授权二维码，请用手机系统相机/浏览器扫码打开授权页登录确认，或用电脑浏览器点开下方链接；不要用百度网盘 App 直接扫。"
		}
		dto.OK(c, gin.H{"url": u, "mode": "qr", "redirect": redirect, "state": st, "tip": tip})
	case "pan123":
		dto.OK(c, gin.H{"url": "", "mode": "keys"}) // 123 直接用 clientID/secret，无需跳转
	case "tianyi":
		dto.OK(c, gin.H{"url": "", "mode": "cookie"})
	default:
		dto.OK(c, gin.H{"url": "", "mode": "none"})
	}
}

// cloudAuthState 云盘授权回调 state（HMAC 签名：防伪造回调、防跨策略注入 code、防重放）
type cloudAuthState struct {
	PolicyID uint   `json:"p"`
	Type     string `json:"t"`
	Redirect string `json:"r"` // 授权页所用 redirect_uri，换码时必须一致
	Exp      int64  `json:"exp"`
}

func (h *CloudAuth) signState(st cloudAuthState) string {
	st.Exp = time.Now().Add(30 * time.Minute).Unix()
	b, _ := json.Marshal(st)
	mac := hmac.New(sha256.New, h.Site.Cfg.Secret)
	mac.Write(b)
	return base64.RawURLEncoding.EncodeToString(b) + "." + hex.EncodeToString(mac.Sum(nil))
}

func (h *CloudAuth) verifyState(tok string, out *cloudAuthState) error {
	dot := strings.IndexByte(tok, '.')
	if dot <= 0 || dot == len(tok)-1 {
		return fmt.Errorf("state 非法")
	}
	b, err := base64.RawURLEncoding.DecodeString(tok[:dot])
	if err != nil {
		return fmt.Errorf("state 非法")
	}
	mac := hmac.New(sha256.New, h.Site.Cfg.Secret)
	mac.Write(b)
	if !hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(tok[dot+1:])) {
		return fmt.Errorf("state 签名不匹配")
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("state 解析失败")
	}
	if time.Now().Unix() > out.Exp {
		return fmt.Errorf("授权链接已过期，请重新发起")
	}
	return nil
}

// Callback 云盘 OAuth 回调（公开路由：厂商把用户浏览器重定向到这里，此时浏览器未必登录本系统）。
// 校验 state → 授权码换 token → 写回策略 options → 渲染结果页。
func (h *CloudAuth) Callback(c *gin.Context) {
	var msg, cls, icon string
	fail := func(m string) {
		msg, cls, icon = m, "err", "✕"
	}
	st := cloudAuthState{}
	stateTok := c.Query("state")
	if err := h.verifyState(stateTok, &st); err != nil {
		fail("授权状态校验失败：" + err.Error())
	} else if c.Query("error") != "" {
		fail("厂商返回错误：" + c.Query("error") + " " + c.Query("error_description"))
	} else if code := c.Query("code"); code == "" {
		fail("未收到授权码（用户可能取消了授权，或厂商应用未配置回调地址）")
	} else {
		var p model.Policy
		if err := model.DB.First(&p, st.PolicyID).Error; err != nil {
			fail("存储策略不存在（可能已被删除）")
		} else if p.Type != st.Type {
			fail("策略类型不匹配")
		} else {
			o := p.Opts()
			switch st.Type {
			case "aliyun":
				refresh, _, err := driver.AliyunExchangeCode(o["client_id"], o["client_secret"], code, st.Redirect)
				if err != nil {
					fail("授权码换取 token 失败：" + err.Error())
				} else {
					o["refresh_token"] = refresh
					o["auth_mode"] = "direct"
				}
			case "baidu":
				access, refresh, err := driver.BaiduExchangeCode(o["client_id"], o["client_secret"], code, st.Redirect)
				if err != nil {
					fail("授权码换取 token 失败：" + err.Error())
				} else {
					o["access_token"] = access
					if refresh != "" {
						o["refresh_token"] = refresh
					}
				}
			default:
				fail("不支持的授权类型")
			}
			if msg == "" {
				b, _ := json.Marshal(o)
				model.DB.Model(&p).UpdateColumn("options", string(b))
				h.Site.Fs.Invalidate(p.ID)
				markCloudAuthDone(p.ID, "")
				model.DB.Create(&model.AuditLog{UserID: 0, Username: "cloud-callback", Action: "cloud-bind",
					Detail: "云盘授权成功 " + p.Name + " (" + p.Type + ")"})
				msg, cls, icon = "云盘绑定成功，可以关闭此窗口返回 CloudPan 管理台。", "ok", "✓"
			}
		}
	}
	if msg != "" && cls == "err" && stateTok != "" {
		if v, ok := cloudAuthSessions.Load(stateTok); ok {
			if ss, ok2 := v.(*cloudAuthSession); ok2 {
				ss.Err = msg
			}
		}
	}
	// 占位符替换（不走 fmt 格式化：模板 CSS 含 % 号，c.String 的 format 语义会错位）
	out := strings.NewReplacer("__CLS__", cls, "__ICON__", icon, "__MSG__", html.EscapeString(msg)).Replace(callbackHTML)
	c.Data(200, "text/html; charset=utf-8", []byte(out))
}

// callbackHTML 回调结果页（手机端打开，移动端友好）
const callbackHTML = `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>CloudPan · 云盘绑定</title><style>
body{font-family:system-ui,-apple-system,'PingFang SC','Microsoft YaHei',sans-serif;display:flex;align-items:center;justify-content:center;min-height:100vh;margin:0;background:#f4f6fb}
.card{background:#fff;border-radius:18px;box-shadow:0 10px 34px rgba(30,50,90,.14);padding:44px 36px;text-align:center;max-width:380px;margin:16px}
.icon{width:68px;height:68px;border-radius:50%;margin:0 auto 18px;display:flex;align-items:center;justify-content:center;font-size:34px}
.ok .icon{background:#e7f7ee;color:#18a058}.err .icon{background:#fdecec;color:#d4380d}
h1{font-size:20px;margin:0 0 10px;color:#222}p{font-size:14px;color:#667;margin:0;line-height:1.8;word-break:break-all}
</style></head><body><div class="card __CLS__"><div class="icon">__ICON__</div><h1>CloudPan 云盘绑定</h1><p>__MSG__</p></div></body></html>`

// Exchange 用授权码换取 token 并写回策略 options
func (h *CloudAuth) Exchange(c *gin.Context) {
	var in struct {
		PolicyID uint   `json:"policyId" binding:"required"`
		Type     string `json:"type" binding:"required"`
		Code     string `json:"code" binding:"required"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	var p model.Policy
	if err := model.DB.First(&p, in.PolicyID).Error; err != nil {
		dto.Fail(c, 404, "存储策略不存在")
		return
	}
	o := p.Opts()
	switch in.Type {
	case "aliyun":
		refresh, _, err := driver.AliyunExchangeCode(o["client_id"], o["client_secret"], in.Code, "oob")
		if err != nil {
			dto.Fail(c, 400, err.Error())
			return
		}
		o["refresh_token"] = refresh
		o["auth_mode"] = "direct"
	case "baidu":
		acc, refresh, err := driver.BaiduExchangeCode(o["client_id"], o["client_secret"], in.Code, "oob")
		if err != nil {
			dto.Fail(c, 400, err.Error())
			return
		}
		o["access_token"] = acc
		if refresh != "" {
			o["refresh_token"] = refresh
		}
	default:
		dto.Fail(c, 400, "不支持的授权类型")
		return
	}
	b, _ := json.Marshal(o)
	model.DB.Model(&p).UpdateColumn("options", string(b))
	h.Site.Fs.Invalidate(p.ID)
	markCloudAuthDone(p.ID, "")
	middleware.Audit(c, "admin", "云盘授权成功 "+p.Name)
	dto.OK(c, gin.H{"ok": true})
}

// Status 授权连通性探测
func (h *CloudAuth) Status(c *gin.Context) {
	policyID := parseUintQuery(c, "policyId")
	var p model.Policy
	if err := model.DB.First(&p, policyID).Error; err != nil {
		dto.Fail(c, 404, "存储策略不存在")
		return
	}
	if p.Type == "local" {
		dto.OK(c, gin.H{"ok": true, "msg": "本地存储"})
		return
	}
	d, err := h.Site.Fs.DriverFor(&p, nil) // 云盘连通性探测（本地策略已提前返回）
	if err != nil {
		dto.OK(c, gin.H{"ok": false, "msg": err.Error()})
		return
	}
	// 阿里云盘开放平台没有可靠配额接口：用根目录列表实际探活
	if ping, ok := d.(interface{ Ping() error }); ok {
		if err := ping.Ping(); err != nil {
			dto.OK(c, gin.H{"ok": false, "msg": err.Error()})
			return
		}
	}
	used, total, err := d.Quota()
	if err != nil {
		dto.OK(c, gin.H{"ok": false, "msg": err.Error()})
		return
	}
	dto.OK(c, gin.H{"ok": true, "used": used, "total": total})
}

// AuthStatus 是一次授权会话的完成状态（避免编辑已有旧 token 的策略被 /cloud/status 误判成功）。
func (h *CloudAuth) AuthStatus(c *gin.Context) {
	policyID := parseUintQuery(c, "policyId")
	state := c.Query("state")
	v, ok := cloudAuthSessions.Load(state)
	if !ok {
		dto.OK(c, gin.H{"ok": false, "pending": false, "msg": "授权会话不存在或已过期，请重新发起"})
		return
	}
	ss, _ := v.(*cloudAuthSession)
	if ss == nil || ss.PolicyID != policyID {
		dto.OK(c, gin.H{"ok": false, "pending": false, "msg": "授权会话与策略不匹配"})
		return
	}
	if time.Now().Unix() > ss.Exp {
		cloudAuthSessions.Delete(state)
		dto.OK(c, gin.H{"ok": false, "pending": false, "msg": "授权会话已过期，请重新发起"})
		return
	}
	if ss.Err != "" {
		dto.OK(c, gin.H{"ok": false, "pending": false, "msg": ss.Err})
		return
	}
	if ss.Done {
		cloudAuthSessions.Delete(state)
		dto.OK(c, gin.H{"ok": true, "pending": false})
		return
	}
	if ss.QRKind == "aliyun_public" {
		ss.mu.Lock()
		st, rt, msg, err := driver.AliyunPublicQRPoll(ss.QRSID, ss.QRCookie)
		if err != nil {
			ss.mu.Unlock()
			// 网络抖动不结束会话，继续等待下一轮轮询
			dto.OK(c, gin.H{"ok": false, "pending": true, "msg": "查询授权状态失败，正在重试…"})
			return
		}
		switch st {
		case "pending":
			ss.mu.Unlock()
			if msg == "" {
				msg = "等待用手机阿里云盘 App 扫码…"
			}
			dto.OK(c, gin.H{"ok": false, "pending": true, "msg": msg})
			return
		case "confirmed":
			var p model.Policy
			if err := model.DB.First(&p, ss.PolicyID).Error; err != nil {
				ss.mu.Unlock()
				ss.Err = "存储策略不存在（可能已被删除）"
				dto.OK(c, gin.H{"ok": false, "pending": false, "msg": ss.Err})
				return
			}
			o := p.Opts()
			o["refresh_token"] = rt
			if strings.TrimSpace(o["auth_mode"]) == "" {
				o["auth_mode"] = "public"
			}
			b, _ := json.Marshal(o)
			if err := model.DB.Model(&p).UpdateColumn("options", string(b)).Error; err != nil {
				ss.mu.Unlock()
				ss.Err = "保存授权令牌失败，请重试"
				dto.OK(c, gin.H{"ok": false, "pending": false, "msg": ss.Err})
				return
			}
			h.Site.Fs.Invalidate(p.ID)
			ss.Done = true
			ss.mu.Unlock()
			cloudAuthSessions.Delete(state)
			model.DB.Create(&model.AuditLog{UserID: 0, Username: "cloud-qr", Action: "cloud-bind",
				Detail: "云盘授权成功 " + p.Name + " (" + p.Type + ")"})
			dto.OK(c, gin.H{"ok": true, "pending": false})
			return
		default:
			ss.mu.Unlock()
			if msg == "" {
				msg = "二维码已过期或授权已取消，请重新扫码"
			}
			ss.Err = msg
			cloudAuthSessions.Delete(state)
			dto.OK(c, gin.H{"ok": false, "pending": false, "msg": msg})
			return
		}
	}
	dto.OK(c, gin.H{"ok": false, "pending": true})
}

func markCloudAuthDone(policyID uint, errMsg string) {
	cloudAuthSessions.Range(func(k, v interface{}) bool {
		ss, ok := v.(*cloudAuthSession)
		if !ok || ss.PolicyID != policyID {
			return true
		}
		if errMsg != "" {
			ss.Err = errMsg
		} else {
			ss.Done = true
		}
		return true
	})
}
