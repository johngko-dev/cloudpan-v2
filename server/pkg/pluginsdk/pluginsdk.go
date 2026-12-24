// Package pluginsdk 是 CloudPan 单文件二进制插件的公开 SDK。
// 插件只监听核心指定的 Unix Socket，不接触数据库凭据与公网端口。
package pluginsdk

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"
)

type manifestMeta struct {
	ID           string `json:"id"`
	Version      string `json:"version"`
	ConfigSchema *struct {
		Activation string `json:"activation"`
	} `json:"configSchema,omitempty"`
}

type server struct {
	ui        fs.FS
	resources fs.FS
	manifest  []byte
	meta      manifestMeta
	mu        sync.RWMutex
	config    map[string]any
}

// Main 启动插件 sidecar（由每个插件自己的 main 调用，传入嵌入的 UI 与 manifest.json）。
// 可选资源包目录通过核心的 --resources-dir 传入；资源包中的文件优先于二进制内嵌 UI。
func Main(ui fs.FS, manifest []byte) {
	var sock, appID, dataDir, resourcesDir string
	flag.StringVar(&sock, "socket", "", "unix socket path")
	flag.StringVar(&appID, "app-id", "", "plugin id")
	flag.StringVar(&dataDir, "data-dir", "", "plugin data dir")
	flag.StringVar(&resourcesDir, "resources-dir", "", "optional plugin resource pack dir")
	flag.Parse()
	if sock == "" {
		log.Fatal("pluginsdk: --socket is required")
	}
	var m manifestMeta
	if err := json.Unmarshal(manifest, &m); err != nil || m.ID == "" {
		log.Fatalf("pluginsdk: invalid embedded manifest: %v", err)
	}
	if appID != "" && appID != m.ID {
		log.Fatalf("pluginsdk: app-id %q does not match manifest %q", appID, m.ID)
	}
	if dataDir != "" {
		_ = os.MkdirAll(dataDir, 0o700)
	}
	s := &server{ui: ui, manifest: manifest, meta: m}
	if resourcesDir != "" {
		if st, err := os.Stat(resourcesDir); err == nil && st.IsDir() {
			s.resources = os.DirFS(resourcesDir)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/__cp/health", s.health)
	mux.HandleFunc("/__cp/manifest", s.manifestHandler)
	mux.HandleFunc("/__cp/config/validate", s.configValidate)
	mux.HandleFunc("/__cp/config/test", s.configTest)
	mux.HandleFunc("/__cp/config", s.configSet)
	mux.HandleFunc("/__ds/", s.dsProxy)
	mux.HandleFunc("/", s.static)
	_ = os.Remove(sock)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		log.Fatalf("pluginsdk: listen %s: %v", sock, err)
	}
	_ = os.Chmod(sock, 0o600)
	hs := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	log.Printf("[plugin:%s@%s] listening on %s", m.ID, m.Version, sock)
	if err := hs.Serve(ln); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"ok": true, "id": s.meta.ID, "version": s.meta.Version})
}

func (s *server) manifestHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(s.manifest)
}

func readConfigBody(r *http.Request) (map[string]any, error) {
	if r.Method != http.MethodPost {
		return nil, fmt.Errorf("method not allowed")
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var wrap struct {
		Config map[string]any `json:"config"`
	}
	if err := json.Unmarshal(raw, &wrap); err != nil {
		return nil, fmt.Errorf("invalid config json")
	}
	if wrap.Config == nil {
		wrap.Config = map[string]any{}
	}
	return wrap.Config, nil
}

func (s *server) configValidate(w http.ResponseWriter, r *http.Request) {
	cfg, err := readConfigBody(r)
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "message": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "config": cfg})
}

func (s *server) configSet(w http.ResponseWriter, r *http.Request) {
	cfg, err := readConfigBody(r)
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "message": err.Error()})
		return
	}
	s.mu.Lock()
	s.config = cfg
	s.mu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *server) configTest(w http.ResponseWriter, r *http.Request) {
	cfg, err := readConfigBody(r)
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "message": err.Error()})
		return
	}
	if s.meta.ID == "officeeditor" {
		s.testOffice(w, cfg)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "message": "配置校验通过"})
}

func (s *server) testOffice(w http.ResponseWriter, cfg map[string]any) {
	raw, ok := cfg["dses"].([]any)
	if !ok || len(raw) == 0 {
		writeJSON(w, 400, map[string]any{"ok": false, "message": "至少需要配置一个 Document Server"})
		return
	}
	client := &http.Client{Timeout: 8 * time.Second}
	type result struct{ Name, URL, Status, Message string }
	results := make([]result, 0, len(raw))
	var errs []string
	for i, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			errs = append(errs, fmt.Sprintf("第 %d 项格式无效", i+1))
			continue
		}
		url := strings.TrimRight(strings.TrimSpace(fmt.Sprint(m["url"])), "/")
		name := strings.TrimSpace(fmt.Sprint(m["name"]))
		if name == "" || name == "<nil>" {
			name = fmt.Sprintf("DS-%d", i+1)
		}
		if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
			errs = append(errs, name+" 地址必须以 http:// 或 https:// 开头")
			results = append(results, result{Name: name, URL: url, Status: "error", Message: "地址无效"})
			continue
		}
		start := time.Now()
		resp, err := client.Get(url + "/healthcheck")
		if err != nil {
			msg := "连接失败: " + err.Error()
			errs = append(errs, name+" "+msg)
			results = append(results, result{Name: name, URL: url, Status: "error", Message: msg})
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		resp.Body.Close()
		if resp.StatusCode != 200 || (len(body) > 0 && strings.Contains(strings.ToLower(string(body)), "false")) {
			msg := fmt.Sprintf("healthcheck 返回 HTTP %d", resp.StatusCode)
			errs = append(errs, name+" "+msg)
			results = append(results, result{Name: name, URL: url, Status: "error", Message: msg})
			continue
		}
		results = append(results, result{Name: name, URL: url, Status: "ok", Message: fmt.Sprintf("连接成功（%dms）", time.Since(start).Milliseconds())})
	}
	if len(errs) > 0 {
		writeJSON(w, 400, map[string]any{"ok": false, "message": strings.Join(errs, "；"), "results": results})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "message": "全部 Document Server 连接正常", "results": results})
}

// currentConfig 返回核心最近一次推送的明文配置（只保存在插件进程内存中）。
func (s *server) currentConfig() map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]any, len(s.config))
	for k, v := range s.config {
		out[k] = v
	}
	return out
}

// dsProxy 供 Office 插件前端通过核心同源路径代理 Document Server（避免第三方域名/CDN 抖动
// 与混合内容问题）。对配置的 DS 严格透传，并带上 X-Forwarded-Host 让 ONLYOFFICE 生成
// 带虚拟路径的资源地址。
func (s *server) dsProxy(w http.ResponseWriter, r *http.Request) {
	if s.meta.ID != "officeeditor" {
		http.NotFound(w, r)
		return
	}
	cfg := s.currentConfig()
	raw, _ := cfg["dses"].([]any)
	if len(raw) == 0 {
		http.Error(w, "Document Server 尚未配置", http.StatusBadGateway)
		return
	}
	dsURL := ""
	if first, ok := raw[0].(map[string]any); ok {
		dsURL = strings.TrimSpace(fmt.Sprint(first["url"]))
	}
	target, err := url.Parse(strings.TrimRight(dsURL, "/"))
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
		http.Error(w, "Document Server 地址无效", http.StatusBadGateway)
		return
	}
	prefix := strings.TrimSuffix(strings.TrimSpace(r.Header.Get("X-CloudPan-Public-Prefix")), "/")
	if prefix == "" {
		prefix = r.Host
	}
	proto := strings.TrimSpace(r.Header.Get("X-CloudPan-Public-Proto"))
	if proto == "" {
		proto = "https"
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	orig := proxy.Director
	proxy.Director = func(req *http.Request) {
		orig(req)
		req.URL.Path = strings.TrimPrefix(r.URL.Path, "/__ds")
		if req.URL.Path == "" {
			req.URL.Path = "/"
		}
		req.URL.RawPath = ""
		req.URL.RawQuery = r.URL.RawQuery
		req.Host = target.Host
		// ONLYOFFICE 依据 Host + X-Forwarded-Host 的虚拟路径生成资源、WebSocket 与下载地址
		req.Header.Set("X-Forwarded-Host", prefix+"/__ds")
		req.Header.Set("X-Forwarded-Proto", proto)
		req.Header.Set("X-Forwarded-For", r.RemoteAddr)
	}
	proxy.ModifyResponse = func(resp *http.Response) error {
		if loc := resp.Header.Get("Location"); loc != "" {
			if strings.HasPrefix(loc, target.String()) {
				resp.Header.Set("Location", prefix+"/__ds"+strings.TrimPrefix(loc, target.String()))
			} else if strings.HasPrefix(loc, "/") && !strings.HasPrefix(loc, "/__ds/") {
				resp.Header.Set("Location", "/api/appstore/content/"+strings.TrimPrefix(strings.TrimPrefix(prefix, r.Host), "/")+"/__ds"+loc)
			}
		}
		return nil
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, e error) {
		http.Error(w, "Document Server 代理失败: "+e.Error(), http.StatusBadGateway)
	}
	proxy.ServeHTTP(w, r)
}

func contentType(name string) string {
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".html":
		return "text/html; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".wasm":
		return "application/wasm"
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	return "application/octet-stream"
}

func (s *server) readAsset(rel string) ([]byte, error) {
	if s.resources != nil {
		if data, err := fs.ReadFile(s.resources, rel); err == nil {
			return data, nil
		}
	}
	return fs.ReadFile(s.ui, rel)
}

func (s *server) static(w http.ResponseWriter, r *http.Request) {
	clean := path.Clean("/" + r.URL.Path)
	rel := strings.TrimPrefix(clean, "/")
	if rel == "" {
		rel = "index.html"
	}
	if strings.Contains(rel, "..") {
		http.NotFound(w, r)
		return
	}
	data, err := s.readAsset(rel)
	if err != nil {
		// SPA fallback for paths without extension
		if !strings.Contains(path.Base(rel), ".") {
			if idx, e2 := s.readAsset("index.html"); e2 == nil {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write(idx)
				return
			}
		}
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", contentType(rel))
	if strings.HasSuffix(strings.ToLower(rel), ".html") {
		w.Header().Set("Cache-Control", "no-cache")
	} else {
		w.Header().Set("Cache-Control", "private, max-age=86400")
	}
	_, _ = w.Write(data)
}
