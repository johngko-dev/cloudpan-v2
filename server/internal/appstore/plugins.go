package appstore

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"cloudpan/internal/model"
)

const (
	PluginNotInstalled = "not_installed"
	PluginNeedsConfig  = "needs_config"
	PluginError        = "error"
	PluginReady        = "ready"
	PluginDisabled     = "disabled"
	SecretMask         = "••••••••"
)

type pluginProc struct {
	id      string
	version string
	cmd     *exec.Cmd
	sock    string
	pidPath string
	done    chan struct{}
}

var (
	procMu sync.Mutex
	procs  = map[string]*pluginProc{}
	keyMu  sync.Mutex
)

func (s *Service) pluginRunDir() string { return filepath.Join(s.DataDir, "run", "plugins") }

// socketDir 返回短路径运行目录：Unix domain socket 的 sun_path 仅 108 字节，
// 当部署目录很深（如云电脑验证实例）时不能把 .sock 放在数据目录下。
func (s *Service) socketDir() string {
	sum := sha256.Sum256([]byte(s.DataDir))
	dir := filepath.Join(os.TempDir(), "cp-"+fmt.Sprintf("%x", sum[:6]))
	_ = os.MkdirAll(dir, 0o700)
	return dir
}

func (s *Service) PluginSocket(id string) string {
	return filepath.Join(s.socketDir(), id+".sock")
}
func (s *Service) PluginLogPath(id string) string {
	return filepath.Join(s.pluginRunDir(), id+".log")
}
func (s *Service) pluginPIDPath(id string) string {
	return filepath.Join(s.pluginRunDir(), id+".pid")
}

// killStalePluginProc 清理上次核心进程异常退出后仍存活的同 ID 插件过程（PID 文件 + cmdline 校验，避免误杀）。
func (s *Service) killStalePluginProc(id string) {
	raw, err := os.ReadFile(s.pluginPIDPath(id))
	if err != nil {
		return
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 1 || pid == os.Getpid() {
		return
	}
	cmdline, rerr := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
	if rerr == nil {
		line := strings.ReplaceAll(string(cmdline), "\x00", " ")
		if !strings.Contains(line, "/data/apps/"+id+"/") || !strings.Contains(line, "--app-id "+id) {
			_ = os.Remove(s.pluginPIDPath(id))
			return
		}
	}
	_ = syscallKill(pid)
	_ = os.Remove(s.pluginPIDPath(id))
}
func (s *Service) pluginBinary(id, version string) string {
	return filepath.Join(s.AppDir(id, version), "plugin")
}

func (p *pluginProc) Socket() string { return p.sock }

func (p *pluginProc) alive() bool {
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

func (s *Service) httpClientForSocket(sock string, timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		}},
	}
}

func tailFile(path string, n int) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	if len(b) > n {
		b = b[len(b)-n:]
	}
	return strings.TrimSpace(string(b))
}

// startPluginProc 启动单个二进制插件并通过 Unix Socket 握手核对清单。
func (s *Service) startPluginProc(id, version string) (*pluginProc, error) {
	procMu.Lock()
	if p := procs[id]; p != nil && p.version == version && p.alive() {
		procMu.Unlock()
		return p, nil
	}
	if p := procs[id]; p != nil {
		stopProcLocked(p)
		delete(procs, id)
	}
	procMu.Unlock()

	bin := s.pluginBinary(id, version)
	if st, err := os.Stat(bin); err != nil || st.IsDir() {
		return nil, fmt.Errorf("插件二进制不存在，请重新安装")
	}
	if err := os.MkdirAll(s.pluginRunDir(), 0o755); err != nil {
		return nil, err
	}
	sock := s.PluginSocket(id)
	s.killStalePluginProc(id)
	_ = os.Remove(sock)
	logPath := s.PluginLogPath(id)
	logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	dataDir := filepath.Join(s.DataDir, "plugins", id)
	_ = os.MkdirAll(dataDir, 0o700)
	args := []string{"--socket", sock, "--app-id", id, "--data-dir", dataDir}
	resDir := filepath.Join(s.AppDir(id, version), "resources")
	if st, err := os.Stat(resDir); err == nil && st.IsDir() {
		args = append(args, "--resources-dir", resDir)
	}
	cmd := exec.Command(bin, args...)
	cmd.Dir = dataDir
	cmd.Stdout = logf
	cmd.Stderr = logf
	cmd.Env = []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "HOME=" + dataDir, "TMPDIR=" + dataDir}
	cmd.SysProcAttr = pluginSysProcAttr()
	if err := cmd.Start(); err != nil {
		logf.Close()
		return nil, fmt.Errorf("启动插件进程失败: %w", err)
	}
	logf.Close()
	_ = os.WriteFile(s.pluginPIDPath(id), []byte(strconv.Itoa(cmd.Process.Pid)), 0o600)
	p := &pluginProc{id: id, version: version, cmd: cmd, sock: sock, pidPath: s.pluginPIDPath(id), done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(p.done)
	}()

	client := s.httpClientForSocket(sock, 2*time.Second)
	deadline := time.Now().Add(8 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		if !p.alive() {
			lastErr = fmt.Errorf("插件进程提前退出: %s", tailFile(logPath, 400))
			break
		}
		if st, err := os.Stat(sock); err == nil && st.Mode()&os.ModeSocket != 0 {
			resp, err := client.Get("http://plugin/__cp/health")
			if err == nil {
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
				resp.Body.Close()
				if resp.StatusCode == 200 {
					mresp, err2 := client.Get("http://plugin/__cp/manifest")
					if err2 == nil {
						raw, _ := io.ReadAll(io.LimitReader(mresp.Body, 1<<20))
						mresp.Body.Close()
						var m Manifest
						if json.Unmarshal(raw, &m) == nil && m.ID == id && m.Version == version {
							_ = body
							// 进程重启后必须重新注入已解密配置，否则插件内存配置为空（Office 代理、功能开关都会失效）。
							if cfg := s.DecryptedConfig(id); cfg != nil {
								payload, _ := json.Marshal(map[string]any{"config": cfg})
								creq, _ := http.NewRequest(http.MethodPost, "http://plugin/__cp/config", bytes.NewReader(payload))
								creq.Header.Set("Content-Type", "application/json")
								if cresp, cerr := client.Do(creq); cerr == nil {
									cresp.Body.Close()
									if cresp.StatusCode >= 300 {
										lastErr = fmt.Errorf("插件配置注入失败（HTTP %d）", cresp.StatusCode)
										continue
									}
								} else {
									lastErr = fmt.Errorf("插件配置注入失败: %w", cerr)
									continue
								}
							}
							client.CloseIdleConnections()
							procMu.Lock()
							procs[id] = p
							procMu.Unlock()
							return p, nil
						}
						lastErr = fmt.Errorf("插件握手清单与商店版本不一致")
					}
				}
			}
			lastErr = err
		}
		time.Sleep(60 * time.Millisecond)
	}
	if lastErr == nil {
		lastErr = errors.New("等待插件就绪超时")
	}
	stopProcLocked(p)
	_ = os.Remove(sock)
	return nil, lastErr
}

func stopProcLocked(p *pluginProc) {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return
	}
	pluginKillProc(p)
	select {
	case <-p.done:
	case <-time.After(3 * time.Second):
	}
	_ = os.Remove(p.sock)
	if p.pidPath != "" {
		_ = os.Remove(p.pidPath)
	}
}

// CleanupStalePluginProcs 核心启动时扫描 run/plugins/*.pid，回收上次未正常退出的全部插件进程。
func (s *Service) CleanupStalePluginProcs() {
	entries, err := os.ReadDir(s.pluginRunDir())
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".pid") {
			continue
		}
		s.killStalePluginProc(strings.TrimSuffix(e.Name(), ".pid"))
	}
}

// StopPlugin 停用/卸载/升级时停止插件进程并撤销全部短会话。
func (s *Service) StopPlugin(id string) {
	procMu.Lock()
	if p := procs[id]; p != nil {
		stopProcLocked(p)
		delete(procs, id)
	}
	procMu.Unlock()
	_ = model.DB.Where("app_id = ?", id).Delete(&model.AppSession{}).Error
}

// EnsurePluginProc 在请求到达时确保二进制进程已启动并完成握手。
func (s *Service) EnsurePluginProc(id string) (*pluginProc, *InstalledView, error) {
	v, err := s.GetInstalled(id)
	if err != nil {
		return nil, nil, err
	}
	if !v.Enabled {
		return nil, v, fmt.Errorf("应用已停用")
	}
	p, err := s.startPluginProc(id, v.Version)
	if err != nil {
		return nil, v, err
	}
	return p, v, nil
}

func (s *Service) callPlugin(id string, method, path string, payload any, timeout time.Duration) (int, []byte, error) {
	p, _, err := s.EnsurePluginProc(id)
	if err != nil {
		return 0, nil, err
	}
	var body io.Reader
	if payload != nil {
		raw, _ := json.Marshal(payload)
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, "http://plugin"+path, body)
	if err != nil {
		return 0, nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := s.httpClientForSocket(p.sock, timeout)
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, respBody, nil
}

func (s *Service) schemaFor(v *InstalledView) *ConfigSchema {
	if v == nil || v.Manifest.ConfigSchema == nil {
		return nil
	}
	cs := *v.Manifest.ConfigSchema
	if cs.Version <= 0 {
		cs.Version = 1
	}
	if cs.Activation == "" {
		cs.Activation = "auto"
	}
	return &cs
}

func schemaRequired(cs *ConfigSchema) bool {
	return cs != nil && cs.Activation == "config_required"
}

func (s *Service) loadConfigRow(id string) *model.PluginConfig {
	var row model.PluginConfig
	if err := model.DB.Where("app_id = ?", id).First(&row).Error; err != nil {
		return nil
	}
	return &row
}

// PluginStatus 返回插件生命周期状态；needs_config 的插件不会启动对外服务。
func (s *Service) PluginStatus(id string) (status string, errMsg string) {
	v, err := s.GetInstalled(id)
	if err != nil {
		return PluginNotInstalled, ""
	}
	if !v.Enabled {
		return PluginDisabled, ""
	}
	cs := s.schemaFor(v)
	row := s.loadConfigRow(id)
	if schemaRequired(cs) {
		if row == nil || row.Status != PluginReady {
			return PluginNeedsConfig, ""
		}
		if row.SchemaVersion > 0 && row.SchemaVersion != cs.Version {
			return PluginNeedsConfig, "插件配置协议已更新，请重新确认配置"
		}
	}
	if _, err := s.startPluginProc(id, v.Version); err != nil {
		return PluginError, err.Error()
	}
	return PluginReady, ""
}

// PluginReady 供路由门控使用：只有已安装、启用且配置测试通过、进程健康才放行。
func (s *Service) PluginReady(id string) bool {
	st, _ := s.PluginStatus(id)
	return st == PluginReady
}

// PluginFeatureReady 把历史功能 key 映射到对应插件；核心不再维护第二套插件功能开关。
var featureToPlugin = map[string]string{
	"office": "officeeditor", "whiteboard": "whiteboard", "mindmap": "mindmap", "flowchart": "flowchart",
	"image_editor": "imageeditor", "photopea": "photopea", "cad_viewer": "cadviewer", "svg_editor": "svgeditor",
	"code_editor": "codeeditor", "pdf_reader": "pdfreader", "pdf_toolbox": "pdfbox", "archive_view": "archiveviewer",
	"epub_reader": "epubreader", "eml_viewer": "emlviewer", "music_player": "musicplayer", "picasa": "picasa",
	"speedtest": "speedtest", "storage_analysis": "storage_analysis", "wallpapers": "wallpapers",
	"browser": "browser", "terminal": "terminal",
}

func FeaturePluginID(feature string) (string, bool) {
	id, ok := featureToPlugin[feature]
	return id, ok
}

// ---- 配置加密存储（AES-256-GCM，密钥在 DataDir 私有文件中） ----
func (s *Service) configKey() ([]byte, error) {
	keyMu.Lock()
	defer keyMu.Unlock()
	path := filepath.Join(s.DataDir, "pluginconfig.key")
	if raw, err := os.ReadFile(path); err == nil && len(raw) == 32 {
		return raw, nil
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(s.DataDir, 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, key, 0o600); err != nil {
		return nil, err
	}
	return key, nil
}

func (s *Service) sealSecret(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	key, err := s.configKey()
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	enc := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return "enc:v1:" + base64.StdEncoding.EncodeToString(enc), nil
}

func (s *Service) openSecret(stored string) string {
	if stored == "" || !strings.HasPrefix(stored, "enc:v1:") {
		return stored
	}
	key, err := s.configKey()
	if err != nil {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, "enc:v1:"))
	if err != nil {
		return ""
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return ""
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil || len(raw) < gcm.NonceSize() {
		return ""
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
	if err != nil {
		return ""
	}
	return string(plain)
}

func fieldIsSecret(f ConfigField) bool { return f.Secret || f.Type == "password" }

func (s *Service) decryptFields(vals map[string]any, fields []ConfigField) map[string]any {
	out := map[string]any{}
	for _, f := range fields {
		v, ok := vals[f.Key]
		if !ok {
			continue
		}
		if f.Type == "list" {
			if arr, ok := v.([]any); ok {
				rows := make([]any, 0, len(arr))
				for _, it := range arr {
					if m, ok := it.(map[string]any); ok {
						rows = append(rows, s.decryptFields(m, f.Fields))
					}
				}
				out[f.Key] = rows
			}
			continue
		}
		if fieldIsSecret(f) {
			if str, ok := v.(string); ok {
				out[f.Key] = s.openSecret(str)
			}
			continue
		}
		out[f.Key] = v
	}
	return out
}

func sealFields(vals map[string]any, fields []ConfigField, s *Service) (map[string]any, error) {
	out := map[string]any{}
	for _, f := range fields {
		v, ok := vals[f.Key]
		if !ok {
			continue
		}
		if f.Type == "list" {
			if arr, ok := v.([]any); ok {
				rows := make([]any, 0, len(arr))
				for _, it := range arr {
					if m, ok := it.(map[string]any); ok {
						sealed, err := sealFields(m, f.Fields, s)
						if err != nil {
							return nil, err
						}
						rows = append(rows, sealed)
					}
				}
				out[f.Key] = rows
			}
			continue
		}
		if fieldIsSecret(f) {
			str := strings.TrimSpace(fmt.Sprint(v))
			if str == "" || str == "<nil>" {
				out[f.Key] = ""
				continue
			}
			enc, err := s.sealSecret(str)
			if err != nil {
				return nil, err
			}
			out[f.Key] = enc
			continue
		}
		out[f.Key] = v
	}
	return out, nil
}

func maskFields(vals map[string]any, fields []ConfigField) map[string]any {
	out := map[string]any{}
	for _, f := range fields {
		v, ok := vals[f.Key]
		if !ok {
			continue
		}
		if f.Type == "list" {
			if arr, ok := v.([]any); ok {
				rows := make([]any, 0, len(arr))
				for _, it := range arr {
					if m, ok := it.(map[string]any); ok {
						rows = append(rows, maskFields(m, f.Fields))
					}
				}
				out[f.Key] = rows
			}
			continue
		}
		if fieldIsSecret(f) {
			str := fmt.Sprint(v)
			if str != "" && str != "<nil>" {
				out[f.Key] = SecretMask
			} else {
				out[f.Key] = ""
			}
			continue
		}
		out[f.Key] = v
	}
	return out
}

// DecryptedConfig 返回指定插件已保存的明文配置（仅核心内部使用，不下发前端）。
func (s *Service) DecryptedConfig(id string) map[string]any {
	v, err := s.GetInstalled(id)
	if err != nil {
		return nil
	}
	row := s.loadConfigRow(id)
	if row == nil || strings.TrimSpace(row.Values) == "" {
		return nil
	}
	var stored map[string]any
	if json.Unmarshal([]byte(row.Values), &stored) != nil {
		return nil
	}
	return s.decryptFields(stored, s.schemaFor(v).Fields)
}

func valString(v any) string {
	if v == nil {
		return ""
	}
	if str, ok := v.(string); ok {
		return strings.TrimSpace(str)
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func mergeSecrets(in, existing map[string]any, fields []ConfigField) map[string]any {
	out := map[string]any{}
	for _, f := range fields {
		v, ok := in[f.Key]
		if f.Type == "list" {
			var oldRows []any
			if existing != nil {
				oldRows, _ = existing[f.Key].([]any)
			}
			arr, _ := v.([]any)
			rows := make([]any, 0, len(arr))
			for i, it := range arr {
				m, _ := it.(map[string]any)
				if m == nil {
					continue
				}
				var old map[string]any
				if i < len(oldRows) {
					old, _ = oldRows[i].(map[string]any)
				}
				rows = append(rows, mergeSecrets(m, old, f.Fields))
			}
			out[f.Key] = rows
			continue
		}
		if fieldIsSecret(f) {
			str := valString(v)
			if str == "" || str == SecretMask || strings.HasPrefix(str, "enc:v1:") {
				if existing != nil {
					if old, ok := existing[f.Key]; ok {
						out[f.Key] = valString(old)
						continue
					}
				}
				out[f.Key] = ""
			} else {
				out[f.Key] = str
			}
			continue
		}
		if !ok {
			if existing != nil {
				if old, ok2 := existing[f.Key]; ok2 {
					out[f.Key] = old
				}
			} else if f.Default != nil {
				out[f.Key] = f.Default
			}
			continue
		}
		out[f.Key] = v
	}
	return out
}

func validateFieldValues(vals map[string]any, fields []ConfigField, prefix string) error {
	for _, f := range fields {
		label := f.Label
		if label == "" {
			label = f.Key
		}
		v := vals[f.Key]
		if f.Type == "list" {
			arr, ok := v.([]any)
			if !ok || len(arr) == 0 {
				if f.Required {
					return fmt.Errorf("%s：至少填写一项", label)
				}
				continue
			}
			for i, it := range arr {
				m, ok := it.(map[string]any)
				if !ok {
					return fmt.Errorf("%s 第 %d 项格式无效", label, i+1)
				}
				if err := validateFieldValues(m, f.Fields, fmt.Sprintf("%s[%d].", label, i+1)); err != nil {
					return err
				}
			}
			continue
		}
		if f.Type == "switch" {
			b, _ := v.(bool)
			if f.Required && !b {
				return fmt.Errorf("%s：必须确认开启", label)
			}
			continue
		}
		str := valString(v)
		if str == "" {
			if f.Required {
				return fmt.Errorf("%s：不能为空", prefix+label)
			}
			continue
		}
		switch f.Type {
		case "url":
			if !strings.HasPrefix(str, "http://") && !strings.HasPrefix(str, "https://") {
				return fmt.Errorf("%s：地址必须以 http:// 或 https:// 开头", prefix+label)
			}
		case "number":
			if _, err := strconv.ParseFloat(str, 64); err != nil {
				return fmt.Errorf("%s：必须为数字", prefix+label)
			}
		case "select":
			if len(f.Options) > 0 {
				found := false
				for _, o := range f.Options {
					if o == str {
						found = true
						break
					}
				}
				if !found {
					return fmt.Errorf("%s：选项无效", prefix+label)
				}
			}
		}
	}
	return nil
}

// PluginConfigView 管理端配置视图（secret 已掩码）。
type PluginConfigView struct {
	AppID         string         `json:"appId"`
	Status        string         `json:"status"`
	LastError     string         `json:"lastError,omitempty"`
	Schema        *ConfigSchema  `json:"schema"`
	Values        map[string]any `json:"values"`
	HasSaved      bool           `json:"hasSaved"`
	SchemaVersion int            `json:"schemaVersion"`
	LastTestAt    *time.Time     `json:"lastTestAt,omitempty"`
}

func (s *Service) GetPluginConfigView(id string) (*PluginConfigView, error) {
	v, err := s.GetInstalled(id)
	if err != nil {
		return nil, err
	}
	cs := s.schemaFor(v)
	row := s.loadConfigRow(id)
	vals := map[string]any{}
	if row != nil && row.Values != "" {
		var stored map[string]any
		if json.Unmarshal([]byte(row.Values), &stored) == nil && cs != nil {
			vals = maskFields(s.decryptFields(stored, cs.Fields), cs.Fields)
		}
	}
	st, errMsg := s.PluginStatus(id)
	view := &PluginConfigView{AppID: id, Status: st, Schema: cs, Values: vals, HasSaved: row != nil, LastTestAt: func() *time.Time {
		if row != nil {
			return row.LastTestAt
		}
		return nil
	}()}
	if row != nil {
		view.SchemaVersion = row.SchemaVersion
		view.LastError = row.LastError
	}
	if errMsg != "" {
		view.LastError = errMsg
	}
	return view, nil
}

// TestPluginConfig 按 schema 校验并调用插件 /__cp/config/test（不落库）。
func (s *Service) TestPluginConfig(id string, input map[string]any) (map[string]any, error) {
	v, err := s.GetInstalled(id)
	if err != nil {
		return nil, err
	}
	cs := s.schemaFor(v)
	if cs == nil {
		return map[string]any{"ok": true, "message": "该插件无需配置"}, nil
	}
	row := s.loadConfigRow(id)
	var existing map[string]any
	if row != nil && row.Values != "" {
		var stored map[string]any
		if json.Unmarshal([]byte(row.Values), &stored) == nil {
			existing = s.decryptFields(stored, cs.Fields)
		}
	}
	merged := mergeSecrets(input, existing, cs.Fields)
	for _, f := range cs.Fields {
		if _, ok := merged[f.Key]; !ok && f.Default != nil {
			merged[f.Key] = f.Default
		}
	}
	if err := validateFieldValues(merged, cs.Fields, ""); err != nil {
		return nil, err
	}
	status, body, err := s.callPlugin(id, http.MethodPost, "/__cp/config/test", map[string]any{"config": merged}, 40*time.Second)
	if err != nil {
		return nil, fmt.Errorf("调用插件配置测试失败: %w", err)
	}
	var res struct {
		OK      bool             `json:"ok"`
		Message string           `json:"message"`
		Results []map[string]any `json:"results"`
	}
	_ = json.Unmarshal(body, &res)
	if status >= 300 || !res.OK {
		msg := res.Message
		if msg == "" {
			msg = fmt.Sprintf("插件配置测试失败（HTTP %d）", status)
		}
		return map[string]any{"ok": false, "message": msg, "results": res.Results}, errors.New(msg)
	}
	return map[string]any{"ok": true, "message": res.Message, "results": res.Results}, nil
}

// SavePluginConfig 校验 → 测试连接 → 加密落库 → 热推送插件 → 状态置 ready。
func (s *Service) SavePluginConfig(id string, input map[string]any) (*PluginConfigView, error) {
	v, err := s.GetInstalled(id)
	if err != nil {
		return nil, err
	}
	cs := s.schemaFor(v)
	if cs == nil {
		return s.GetPluginConfigView(id)
	}
	row := s.loadConfigRow(id)
	var existing map[string]any
	if row != nil && row.Values != "" {
		var stored map[string]any
		if json.Unmarshal([]byte(row.Values), &stored) == nil {
			existing = s.decryptFields(stored, cs.Fields)
		}
	}
	merged := mergeSecrets(input, existing, cs.Fields)
	for _, f := range cs.Fields {
		if _, ok := merged[f.Key]; !ok && f.Default != nil {
			merged[f.Key] = f.Default
		}
	}
	if err := validateFieldValues(merged, cs.Fields, ""); err != nil {
		return nil, err
	}
	// 先进行真实连接测试，失败不落库、不改变既有状态
	status, body, err := s.callPlugin(id, http.MethodPost, "/__cp/config/test", map[string]any{"config": merged}, 40*time.Second)
	if err != nil {
		return nil, fmt.Errorf("配置测试失败: %w", err)
	}
	var testRes struct {
		OK      bool   `json:"ok"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(body, &testRes)
	if status >= 300 || !testRes.OK {
		msg := testRes.Message
		if msg == "" {
			msg = fmt.Sprintf("配置测试失败（HTTP %d）", status)
		}
		return nil, errors.New(msg)
	}
	sealed, err := sealFields(merged, cs.Fields, s)
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(sealed)
	now := time.Now()
	err = model.DB.Transaction(func(tx *gorm.DB) error {
		var r model.PluginConfig
		e := tx.Where("app_id = ?", id).First(&r).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			r = model.PluginConfig{AppID: id}
		} else if e != nil {
			return e
		}
		r.Values = string(raw)
		r.SchemaVersion = cs.Version
		r.Status = PluginReady
		r.LastError = ""
		r.LastTestAt = &now
		r.UpdatedAt = now
		return tx.Save(&r).Error
	})
	if err != nil {
		return nil, err
	}
	// 热推送配置给插件进程；失败只记录到日志不影响已保存配置（下次启动重新推送）
	_, _, _ = s.callPlugin(id, http.MethodPost, "/__cp/config", map[string]any{"config": merged}, 8*time.Second)
	return s.GetPluginConfigView(id)
}

// MigrateLegacyPluginConfigs 幂等迁移旧核心站点设置到插件配置（只迁一次，不删旧设置）。
func (s *Service) MigrateLegacyPluginConfigs() {
	if model.DB == nil {
		return
	}
	if row := s.loadConfigRow("officeeditor"); row != nil && strings.TrimSpace(row.Values) != "" && strings.TrimSpace(row.Values) != "{}" {
		return
	}
	var rows []model.SiteSetting
	model.DB.Where("`key` IN ?", []string{"onlyoffice_dses", "onlyoffice_url", "onlyoffice_jwt"}).Find(&rows)
	kv := map[string]string{}
	for _, r := range rows {
		kv[r.Key] = r.Value
	}
	type ds struct {
		Name     string `json:"name"`
		URL      string `json:"url"`
		JWT      string `json:"jwt"`
		Priority int    `json:"priority"`
	}
	var dses []ds
	if raw := strings.TrimSpace(kv["onlyoffice_dses"]); raw != "" && raw != "[]" {
		_ = json.Unmarshal([]byte(raw), &dses)
	}
	if len(dses) == 0 && strings.TrimSpace(kv["onlyoffice_url"]) != "" {
		dses = append(dses, ds{Name: "default", URL: strings.TrimRight(strings.TrimSpace(kv["onlyoffice_url"]), "/"), JWT: kv["onlyoffice_jwt"], Priority: 0})
	}
	if len(dses) == 0 {
		return
	}
	// JSON 往返把结构体切片转为 []any(map[string]any)，与配置引擎的解密/掩码类型一致。
	var anyDSes []any
	{
		b, _ := json.Marshal(dses)
		_ = json.Unmarshal(b, &anyDSes)
	}
	vals := map[string]any{"dses": anyDSes}
	stored, err := sealFields(vals, officeSchema().Fields, s)
	if err != nil {
		return
	}
	raw, _ := json.Marshal(stored)
	now := time.Now()
	var row model.PluginConfig
	if s.loadConfigRow("officeeditor") == nil {
		_ = model.DB.Create(&model.PluginConfig{AppID: "officeeditor", Values: string(raw), SchemaVersion: 1, Status: PluginReady, LastTestAt: &now, UpdatedAt: now}).Error
	} else {
		_ = model.DB.Model(&row).Where("app_id = ?", "officeeditor").Updates(map[string]any{"values": string(raw), "schema_version": 1, "status": PluginReady, "last_test_at": &now, "updated_at": now}).Error
	}
}

// MigratePremiereToYunmu 幂等迁移旧 Premiere 插件用户数据到云幕剪辑 yunmu 命名空间。
// 旧键 app.premiere.* 永久保留作备份；仅当目标 app.yunmu.* 不存在时复制。
// 旧自动保存键 app.premiere.autosave_v1 映射为 app.yunmu.autosave_v2（由 yunmu 启动时按 v1→v2 兼容迁移）。
func (s *Service) MigratePremiereToYunmu() {
	if model.DB == nil {
		return
	}
	var rows []model.UserSetting
	if err := model.DB.Where("`key` LIKE ?", "app.premiere.%").Find(&rows).Error; err != nil {
		log.Printf("[migrate] read premiere settings failed: %v", err)
		return
	}
	migrated := 0
	for _, r := range rows {
		suffix := strings.TrimPrefix(r.Key, "app.premiere.")
		if suffix == "" || suffix == r.Key {
			continue
		}
		target := "app.yunmu." + suffix
		if suffix == "autosave_v1" {
			target = "app.yunmu.autosave_v2"
		}
		// 空值/null 不迁移，避免把无效旧值覆盖成“已有项目”
		if strings.TrimSpace(r.Value) == "" || strings.TrimSpace(r.Value) == "null" {
			continue
		}
		var cnt int64
		if err := model.DB.Model(&model.UserSetting{}).Where("user_id = ? AND `key` = ?", r.UserID, target).Count(&cnt).Error; err != nil {
			log.Printf("[migrate] count %s failed: %v", target, err)
			continue
		}
		if cnt > 0 {
			continue
		}
		row := model.UserSetting{UserID: r.UserID, Key: target, Value: r.Value}
		if err := model.DB.Create(&row).Error; err != nil {
			log.Printf("[migrate] copy %s -> %s failed: %v", r.Key, target, err)
			continue
		}
		migrated++
	}
	if migrated > 0 {
		log.Printf("[migrate] MigratePremiereToYunmu: copied %d settings rows (old keys kept as backup)", migrated)
	}
}

func officeSchema() *ConfigSchema {
	return &ConfigSchema{Version: 1, Activation: "config_required", Fields: []ConfigField{{
		Key: "dses", Label: "Document Server 列表", Type: "list", Required: true,
		Help: "配置一个或多个 ONLYOFFICE Document Server；保存前会逐个测试 /healthcheck，全部通过后才启用 Office 编辑器。",
		Fields: []ConfigField{
			{Key: "name", Label: "名称", Type: "text", Required: true, Placeholder: "默认文档服务"},
			{Key: "url", Label: "服务地址", Type: "url", Required: true, Placeholder: "https://office.example.com"},
			{Key: "jwt", Label: "JWT 密钥", Type: "password", Secret: true, Help: "留空表示该 Document Server 未启用 JWT"},
		},
	}}}
}

// UpdatePluginConfigFailure 记录最近一次测试/启动失败信息，不覆盖已保存的 Values。
func (s *Service) UpdatePluginConfigFailure(id, msg string) {
	row := s.loadConfigRow(id)
	if row == nil {
		return
	}
	model.DB.Model(&model.PluginConfig{}).Where("app_id = ?", id).Updates(map[string]any{"last_error": msg, "updated_at": time.Now()})
}

// Hash helper to avoid unused import churn in older files.
var _ = sha256.Sum256

// ValidatePluginBinary 安装落盘前在临时目录启动二进制并握手，核对内嵌 manifest 与商店条目。
func (s *Service) ValidatePluginBinary(bin string, e CatalogEntry) error {
	tmpDir, err := os.MkdirTemp(s.socketDir(), "p-")
	if err != nil {
		tmpDir, err = os.MkdirTemp("", "cp-probe-")
		if err != nil {
			return err
		}
	}
	defer os.RemoveAll(tmpDir)
	sock := filepath.Join(tmpDir, "s.sock")
	cmd := exec.Command(bin, "--socket", sock, "--app-id", e.ID)
	cmd.Dir = tmpDir
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + tmpDir, "TMPDIR=" + tmpDir}
	cmd.SysProcAttr = pluginSysProcAttr()
	var logBuf bytes.Buffer
	cmd.Stdout = &logBuf
	cmd.Stderr = &logBuf
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("无法执行插件二进制: %w", err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	kill := func() {
		if cmd.Process != nil {
			_ = syscallKill(cmd.Process.Pid)
		}
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}
	client := s.httpClientForSocket(sock, 2*time.Second)
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-done:
			return fmt.Errorf("插件进程退出: %s", strings.TrimSpace(logBuf.String()))
		default:
		}
		resp, err := client.Get("http://plugin/__cp/manifest")
		if err == nil {
			raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			resp.Body.Close()
			if resp.StatusCode == 200 {
				m, err := ParseManifest(raw)
				client.CloseIdleConnections()
				kill()
				if err != nil {
					return fmt.Errorf("内嵌 manifest 无效: %w", err)
				}
				if m.ID != e.ID || m.Version != e.Version {
					return fmt.Errorf("内嵌 manifest 与商店目录不一致（%s@%s）", m.ID, m.Version)
				}
				if m.Privileged != e.Privileged {
					return fmt.Errorf("内嵌特权标记与商店目录不一致")
				}
				return nil
			}
		}
		time.Sleep(60 * time.Millisecond)
	}
	client.CloseIdleConnections()
	kill()
	return fmt.Errorf("插件握手超时: %s", strings.TrimSpace(logBuf.String()))
}
