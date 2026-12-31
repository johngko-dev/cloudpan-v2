package handler

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	jwt "github.com/golang-jwt/jwt/v5"

	"cloudpan/internal/dto"
	"cloudpan/internal/fscore"
	"cloudpan/internal/middleware"
	"cloudpan/internal/model"
)

// ---- Office 立即保存（ONLYOFFICE 自动保存完成 → 强制写回云盘并归档版本）----

// officeSaveTicket 由 /api/office/config 签发的短时保存凭证，绑定当前用户、文件、
// 编辑器 document.key 与 DS 实例下标，避免客户端伪造任意 key 向文档服务器发命令。
type officeSaveTicket struct {
	Kind     string `json:"k"`
	PolicyID uint   `json:"p,omitempty"`
	UID      uint   `json:"u"`
	Path     string `json:"path,omitempty"`
	ShareID  uint   `json:"s,omitempty"`
	Rel      string `json:"r,omitempty"`
	Key      string `json:"key"`
	DSIndex  int    `json:"ds"`
	Exp      int64  `json:"exp"`
}

func (h *OfficeHandler) signOfficeSaveTicket(t officeSaveTicket) string {
	t.Exp = time.Now().Add(24 * time.Hour).Unix()
	b, _ := json.Marshal(t)
	mac := hmac.New(sha256.New, h.Site.Cfg.Secret)
	mac.Write(b)
	return base64.RawURLEncoding.EncodeToString(b) + "." + hex.EncodeToString(mac.Sum(nil))
}

func (h *OfficeHandler) verifyOfficeSaveTicket(tok string) (*officeSaveTicket, error) {
	dot := strings.Index(tok, ".")
	if dot <= 0 {
		return nil, errors.New("保存凭证非法")
	}
	raw, err := base64.RawURLEncoding.DecodeString(tok[:dot])
	if err != nil {
		return nil, errors.New("保存凭证非法")
	}
	mac := hmac.New(sha256.New, h.Site.Cfg.Secret)
	mac.Write(raw)
	if !hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(tok[dot+1:])) {
		return nil, errors.New("保存凭证校验失败")
	}
	var t officeSaveTicket
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, errors.New("保存凭证载荷非法")
	}
	if (t.Kind != "local" && t.Kind != "shared") || t.UID == 0 || t.Key == "" {
		return nil, errors.New("保存凭证内容非法")
	}
	if time.Now().Unix() > t.Exp {
		return nil, errors.New("保存凭证已过期，请重新打开文档")
	}
	return &t, nil
}

// 旧编辑器延迟保存回调防护：记录当前活跃编辑器 key，恢复历史版本时把旧 key 加入黑名单，
// 避免恢复后旧文档服务器的迟到保存回调覆盖恢复结果。
var officeKeyGuard = struct {
	sync.Mutex
	active  map[string]map[string]time.Time
	blocked map[string]time.Time
}{
	active:  map[string]map[string]time.Time{},
	blocked: map[string]time.Time{},
}

func pruneOfficeKeyGuardLocked(now time.Time) {
	for k, m := range officeKeyGuard.active {
		for key, seen := range m {
			if now.Sub(seen) > 6*time.Hour {
				delete(m, key)
			}
		}
		if len(m) == 0 {
			delete(officeKeyGuard.active, k)
		}
	}
	for slot, exp := range officeKeyGuard.blocked {
		if now.After(exp) {
			delete(officeKeyGuard.blocked, slot)
		}
	}
}

func officeKeySlot(cbKey, docKey string) string { return cbKey + "\x00" + docKey }

func recordOfficeActiveKey(cbKey, docKey string) {
	if cbKey == "" || docKey == "" {
		return
	}
	now := time.Now()
	officeKeyGuard.Lock()
	defer officeKeyGuard.Unlock()
	pruneOfficeKeyGuardLocked(now)
	if officeKeyGuard.active[cbKey] == nil {
		officeKeyGuard.active[cbKey] = map[string]time.Time{}
	}
	officeKeyGuard.active[cbKey][docKey] = now
}

// blockOfficeActiveKeys 将文件当前所有活跃编辑器 key（以及显式传入的 key）加入回调黑名单。
func blockOfficeActiveKeys(cbKey string, extraKeys ...string) {
	if cbKey == "" {
		return
	}
	now := time.Now()
	officeKeyGuard.Lock()
	defer officeKeyGuard.Unlock()
	pruneOfficeKeyGuardLocked(now)
	exp := now.Add(30 * time.Minute)
	for k := range officeKeyGuard.active[cbKey] {
		officeKeyGuard.blocked[officeKeySlot(cbKey, k)] = exp
	}
	for _, k := range extraKeys {
		if k != "" {
			officeKeyGuard.blocked[officeKeySlot(cbKey, k)] = exp
		}
	}
	delete(officeKeyGuard.active, cbKey)
}

func isOfficeCallbackKeyBlocked(cbKey, docKey string) bool {
	if cbKey == "" || docKey == "" {
		return false
	}
	now := time.Now()
	officeKeyGuard.Lock()
	defer officeKeyGuard.Unlock()
	slot := officeKeySlot(cbKey, docKey)
	exp, ok := officeKeyGuard.blocked[slot]
	if !ok {
		return false
	}
	if now.After(exp) {
		delete(officeKeyGuard.blocked, slot)
		return false
	}
	return true
}

// 等待器：按 (文件回调键 + 强制保存请求 userdata) 精确关联文档服务器回调。
var officeSaveWaiters = struct {
	sync.Mutex
	m map[string]chan officeCallbackEvent
}{m: map[string]chan officeCallbackEvent{}}

func officeWaiterSlot(cbKey, requestID string) string { return cbKey + "\x00" + requestID }

func registerOfficeSaveWaiter(cbKey, requestID string) chan officeCallbackEvent {
	ch := make(chan officeCallbackEvent, 1)
	officeSaveWaiters.Lock()
	officeSaveWaiters.m[officeWaiterSlot(cbKey, requestID)] = ch
	officeSaveWaiters.Unlock()
	return ch
}

func unregisterOfficeSaveWaiter(cbKey, requestID string) {
	officeSaveWaiters.Lock()
	delete(officeSaveWaiters.m, officeWaiterSlot(cbKey, requestID))
	officeSaveWaiters.Unlock()
}

func notifyOfficeSaveWaiters(cbKey, requestID string, ev officeCallbackEvent) {
	if cbKey == "" || requestID == "" {
		return
	}
	officeSaveWaiters.Lock()
	ch := officeSaveWaiters.m[officeWaiterSlot(cbKey, requestID)]
	officeSaveWaiters.Unlock()
	if ch == nil {
		return
	}
	select {
	case ch <- ev:
	default:
	}
}

func newOfficeRequestID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("fs-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

func officeForceSaveErrText(code int) string {
	switch code {
	case 1:
		return "文档服务器找不到当前编辑会话（编辑器可能已关闭或文档已重新加载）"
	case 2:
		return "文档服务器未配置保存回调地址"
	case 3:
		return "文档服务器内部保存出错"
	case 4:
		return "当前没有需要保存的修改"
	default:
		return fmt.Sprintf("文档服务器返回错误码 %d", code)
	}
}

// callOfficeForceSave 调用 ONLYOFFICE CommandService.ashx 的 forcesave 命令。
func callOfficeForceSave(ds OfficeDS, key, userdata string, timeout time.Duration) (int, error) {
	payload := map[string]interface{}{
		"c":        "forcesave",
		"key":      key,
		"userdata": userdata,
	}
	if ds.JWT != "" {
		tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
			"c": "forcesave", "key": key, "userdata": userdata,
		})
		signed, err := tok.SignedString([]byte(ds.JWT))
		if err != nil {
			return 0, err
		}
		payload["token"] = signed
	}
	body, _ := json.Marshal(payload)
	endpoint := strings.TrimRight(ds.URL, "/") + "/coauthoring/CommandService.ashx"
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("文档服务器命令服务返回 HTTP %d", resp.StatusCode)
	}
	var out struct {
		Error int `json:"error"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return 0, errors.New("文档服务器命令服务返回格式异常")
	}
	return out.Error, nil
}

func officeVersionSummary(d fscore.Driver, policyID uint, vp string) (latest int, count int) {
	md := fscore.MetaOf(d)
	if md == nil {
		// 云盘策略：历史版本存放在各自云盘隐藏目录，按策略 + 真实路径查询元数据
		vers := cloudVersionsForFile(d, policyID, vp)
		if len(vers) == 0 {
			return 0, 0
		}
		return vers[0].Version, len(vers)
	}
	node, err := md.NodeAt(vp)
	if err != nil || node == nil || node.IsDir {
		return 0, 0
	}
	var vers []model.FileVersion
	model.DB.Where("node_id = ? AND policy_id = ?", node.ID, policyID).Order("version DESC").Find(&vers)
	if len(vers) == 0 {
		return 0, 0
	}
	return vers[0].Version, len(vers)
}

// ForceSave 登录用户主动/自动触发即时保存：
// 1) 校验保存凭证与当前用户、文件写权限；
// 2) 调文档服务器 forcesave，要求其立刻编译当前内容并回调 status=6；
// 3) 等回调写回云盘并归档数据库版本后返回最新版本号；超时返回 pending 交由插件轮询。
func (h *OfficeHandler) ForceSave(c *gin.Context) {
	u := middleware.CurrentUser(c)
	x := ctxOf(c)
	var in struct {
		SaveToken string `json:"saveToken" binding:"required"`
		Key       string `json:"key"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	tk, err := h.verifyOfficeSaveTicket(in.SaveToken)
	if err != nil {
		dto.Fail(c, 403, err.Error())
		return
	}
	if tk.UID != u.ID {
		dto.Fail(c, 403, "保存凭证与当前用户不匹配")
		return
	}
	key := strings.TrimSpace(in.Key)
	if key == "" {
		key = tk.Key
	}
	if key != tk.Key {
		dto.Fail(c, 400, "文档标识与保存凭证不匹配")
		return
	}
	// 重新校验当前文件权限与存在性
	var d fscore.Driver
	var vp string
	var cbKey string
	policyID := tk.PolicyID
	if tk.Kind == "shared" {
		if h.LoadShare == nil {
			dto.Fail(c, 500, "共享服务不可用")
			return
		}
		sh, dd, ok := h.LoadShare(c, tk.ShareID)
		if !ok {
			return
		}
		if sh.Perm != "rw" {
			dto.Fail(c, 403, "当前共享为只读，无法保存")
			return
		}
		full, ok := userShareFull(sh, tk.Rel)
		if !ok {
			dto.Fail(c, 403, "路径越界")
			return
		}
		d, vp = dd, full
		policyID = sh.PolicyID
		cbKey = cbKeyShared(tk.ShareID, tk.Rel)
	} else {
		pol := &model.Policy{}
		if err := model.DB.First(pol, tk.PolicyID).Error; err != nil {
			dto.Fail(c, 404, "存储策略不存在")
			return
		}
		if pol.ReadOnly {
			dto.Fail(c, 403, "存储策略为只读，无法保存")
			return
		}
		op, dd, rerr := h.Site.Fs.Resolve(u, x.group, tk.PolicyID)
		if rerr != nil {
			dto.Fail(c, 403, rerr.Error())
			return
		}
		if op.ReadOnly || (u.Role != "admin" && x.group != nil && x.group.ReadOnly) {
			dto.Fail(c, 403, "当前账号为只读权限，无法保存")
			return
		}
		if _, serr := dd.Stat(tk.Path); serr != nil {
			dto.Fail(c, 404, "文件不存在")
			return
		}
		d, vp = dd, tk.Path
		cbKey = cbKeyLocal(tk.PolicyID, tk.Path)
	}

	list := dsList()
	dsIdx := tk.DSIndex
	if dsIdx < 0 || dsIdx >= len(list) {
		_, activeIdx, ok := activeDSWithIndex()
		if !ok {
			dto.Fail(c, 400, "ONLYOFFICE 未配置")
			return
		}
		dsIdx = activeIdx
	}
	ds := list[dsIdx]

	reqID := newOfficeRequestID()
	ch := registerOfficeSaveWaiter(cbKey, reqID)
	defer unregisterOfficeSaveWaiter(cbKey, reqID)
	start := time.Now()
	cmdErr, err := callOfficeForceSave(ds, key, reqID, 12*time.Second)
	if err != nil {
		log.Printf("[office] forcesave 命令调用失败 key=%s ds=%s: %v", key[:minInt(len(key), 8)], ds.Name, err)
		dto.Fail(c, 502, "调用文档服务器强制保存失败："+err.Error())
		return
	}
	if cmdErr == 4 {
		latest, count := officeVersionSummary(d, policyID, vp)
		dto.OK(c, gin.H{
			"saved": true, "pending": false, "noChanges": true,
			"version": latest, "versionCount": count, "elapsedMs": time.Since(start).Milliseconds(),
		})
		return
	}
	if cmdErr != 0 {
		dto.Fail(c, 502, "文档服务器强制保存失败："+officeForceSaveErrText(cmdErr))
		return
	}

	// 等待对应 userdata 的保存回调完成（回调内同步写回文件并归档版本）
	timer := time.NewTimer(20 * time.Second)
	defer timer.Stop()
	select {
	case ev := <-ch:
		latest, count := officeVersionSummary(d, policyID, vp)
		if !ev.OK {
			dto.OK(c, gin.H{
				"saved": false, "pending": false,
				"error": ev.Text, "elapsedMs": time.Since(start).Milliseconds(),
			})
			return
		}
		dto.OK(c, gin.H{
			"saved": true, "pending": false,
			"version": latest, "versionCount": count, "bytes": ev.Bytes, "savedAt": ev.At,
			"elapsedMs": time.Since(start).Milliseconds(),
		})
	case <-timer.C:
		latest, count := officeVersionSummary(d, policyID, vp)
		dto.OK(c, gin.H{
			"saved": false, "pending": true,
			"version": latest, "versionCount": count, "elapsedMs": time.Since(start).Milliseconds(),
		})
	case <-c.Request.Context().Done():
		dto.OK(c, gin.H{"saved": false, "pending": true})
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
