package driver

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type aliyunTestState struct {
	mu            sync.Mutex
	createBody    map[string]interface{}
	parts         map[int]string
	partSize      int64
	download      string
	listItems     []map[string]interface{}
	completeCalls int
}

func withAliyunTestServer(t *testing.T, st *aliyunTestState) *Aliyun {
	t.Helper()
	dir := t.TempDir()
	cloudTempDirMu.Lock()
	oldTemp := cloudTempDir
	cloudTempDir = dir
	cloudTempDirMu.Unlock()
	t.Cleanup(func() {
		cloudTempDirMu.Lock()
		cloudTempDir = oldTemp
		cloudTempDirMu.Unlock()
	})

	var srv *httptest.Server
	mux := http.NewServeMux()
	requireAuth := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Authorization") != "Bearer test-access" {
			http.Error(w, `{"code":"AccessTokenInvalid"}`, http.StatusUnauthorized)
			return false
		}
		return true
	}
	mux.HandleFunc("/adrive/v1.0/user/getSpaceInfo", func(w http.ResponseWriter, r *http.Request) {
		if !requireAuth(w, r) {
			return
		}
		_, _ = io.WriteString(w, `{"personal_space_info":{"used_size":12345,"total_size":99999}}`)
	})
	mux.HandleFunc("/adrive/v1.0/openFile/create", func(w http.ResponseWriter, r *http.Request) {
		if !requireAuth(w, r) {
			return
		}
		var body map[string]interface{}
		_ = json.NewDecoder(r.Body).Decode(&body)
		st.mu.Lock()
		st.createBody = body
		ps := st.partSize
		st.mu.Unlock()
		if ps <= 0 {
			ps = aliyunPartSize
		}
		resp := map[string]interface{}{
			"file_id":   "fid-1",
			"upload_id": "up-1",
			"part_size": ps,
			"part_info_list": []map[string]interface{}{
				{"part_number": 1, "upload_url": srv.URL + "/upload/1"},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	})
	mux.HandleFunc("/adrive/v1.0/openFile/getUploadUrl", func(w http.ResponseWriter, r *http.Request) {
		if !requireAuth(w, r) {
			return
		}
		var body struct {
			PartNumbers []int `json:"part_number_list"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		list := make([]map[string]interface{}, 0, len(body.PartNumbers))
		for _, n := range body.PartNumbers {
			list = append(list, map[string]interface{}{"part_number": n, "upload_url": srv.URL + "/upload/" + strconv.Itoa(n)})
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"part_info_list": list})
	})
	mux.HandleFunc("/upload/", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/upload/"))
		b, _ := io.ReadAll(r.Body)
		st.mu.Lock()
		if st.parts == nil {
			st.parts = map[int]string{}
		}
		st.parts[n] = string(b)
		st.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/adrive/v1.0/openFile/complete", func(w http.ResponseWriter, r *http.Request) {
		if !requireAuth(w, r) {
			return
		}
		st.mu.Lock()
		st.completeCalls++
		st.mu.Unlock()
		_, _ = io.WriteString(w, `{}`)
	})
	mux.HandleFunc("/adrive/v1.0/openFile/getDownloadUrl", func(w http.ResponseWriter, r *http.Request) {
		if !requireAuth(w, r) {
			return
		}
		st.mu.Lock()
		u := srv.URL + "/download/content"
		st.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"url": u})
	})
	mux.HandleFunc("/download/content", func(w http.ResponseWriter, r *http.Request) {
		st.mu.Lock()
		content := st.download
		st.mu.Unlock()
		_, _ = io.WriteString(w, content)
	})
	mux.HandleFunc("/adrive/v1.0/openFile/list", func(w http.ResponseWriter, r *http.Request) {
		if !requireAuth(w, r) {
			return
		}
		st.mu.Lock()
		items := st.listItems
		st.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"items": items})
	})
	srv = httptest.NewServer(mux)

	oldAPI := apiAli
	oldClient := aliClient
	apiAli = srv.URL
	aliClient = srv.Client()
	t.Cleanup(func() {
		apiAli = oldAPI
		aliClient = oldClient
		srv.Close()
	})
	return &Aliyun{
		AuthMode:    "public",
		AccessToken: "test-access",
		DriveID:     "drive-test",
		tokenExpire: time.Now().Add(time.Hour),
		idCache:     map[string]string{"/": "root"},
		http:        srv.Client(),
	}
}

func TestAliyunQuotaUsesSpaceInfo(t *testing.T) {
	st := &aliyunTestState{}
	d := withAliyunTestServer(t, st)
	used, total, err := d.Quota()
	if err != nil {
		t.Fatalf("Quota error: %v", err)
	}
	if used != 12345 || total != 99999 {
		t.Fatalf("Quota = %d/%d, want 12345/99999", used, total)
	}
}

func TestAliyunCreateFileStreamsAndCleansTemp(t *testing.T) {
	st := &aliyunTestState{partSize: 4}
	d := withAliyunTestServer(t, st)
	// 不可 Seek 的 Reader 会先落 cloud_tmp 一次性 spool，结束后必须立即清空
	nonSeek := struct{ io.Reader }{strings.NewReader("abcdefghij")}
	if err := d.CreateFile("/a.txt", nonSeek); err != nil {
		t.Fatalf("CreateFile(non-seekable): %v", err)
	}
	st.mu.Lock()
	body := st.createBody
	parts := st.parts
	completeCalls := st.completeCalls
	st.mu.Unlock()
	if body["check_name_mode"] != "refuse" {
		t.Fatalf("check_name_mode = %v, want refuse", body["check_name_mode"])
	}
	if _, hasFileID := body["file_id"]; hasFileID {
		t.Fatalf("new file must not send file_id: %#v", body)
	}
	if body["size"].(float64) != 10 {
		t.Fatalf("size = %v, want 10", body["size"])
	}
	if parts[1] != "abcd" || parts[2] != "efgh" || parts[3] != "ij" {
		t.Fatalf("parts = %#v", parts)
	}
	if completeCalls != 1 {
		t.Fatalf("complete calls = %d, want 1", completeCalls)
	}
	entries, err := os.ReadDir(CloudTempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("cloud temp dir not cleaned: %v", entries)
	}

	// 可 Seek Reader 直接流式分片读取，也不能残留临时文件
	st.parts = map[int]string{}
	if err := d.CreateFile("/b.txt", strings.NewReader("0123456789")); err != nil {
		t.Fatalf("CreateFile(seekable): %v", err)
	}
	st.mu.Lock()
	parts = st.parts
	st.mu.Unlock()
	if parts[1] != "0123" || parts[2] != "4567" || parts[3] != "89" {
		t.Fatalf("seekable parts = %#v", parts)
	}
	entries, _ = os.ReadDir(CloudTempDir())
	if len(entries) != 0 {
		t.Fatalf("cloud temp dir not cleaned after seekable upload: %v", entries)
	}

	// 同名覆盖：createFile 必须带已有 file_id 原地覆盖（开放平台不接受 overwrite 模式）
	st.mu.Lock()
	st.listItems = []map[string]interface{}{{"file_id": "existing-1", "name": "c.txt", "type": "file"}}
	st.mu.Unlock()
	st.parts = map[int]string{}
	if err := d.CreateFile("/c.txt", strings.NewReader("xyz")); err != nil {
		t.Fatalf("CreateFile(overwrite): %v", err)
	}
	st.mu.Lock()
	obody := st.createBody
	st.mu.Unlock()
	if obody["file_id"] != "existing-1" || obody["check_name_mode"] != "refuse" {
		t.Fatalf("overwrite body = %#v, want file_id=existing-1 check_name_mode=refuse", obody)
	}
}

func TestAliyunOpenFreshAndImmediateCleanup(t *testing.T) {
	st := &aliyunTestState{download: "version-1"}
	d := withAliyunTestServer(t, st)
	d.idCache["/f.txt"] = "fid-file"
	rc, err := d.Open("/f.txt")
	if err != nil {
		t.Fatalf("Open v1: %v", err)
	}
	b, _ := io.ReadAll(rc)
	if string(b) != "version-1" {
		t.Fatalf("content v1 = %q", b)
	}
	entries, _ := os.ReadDir(CloudTempDir())
	if len(entries) != 1 {
		t.Fatalf("expected one active temp file, got %v", entries)
	}
	_ = rc.Close()
	entries, _ = os.ReadDir(CloudTempDir())
	if len(entries) != 0 {
		t.Fatalf("temp file not removed on Close: %v", entries)
	}

	// 同一路径再次打开必须重新下载（不能复用旧缓存），关闭后再次清空
	st.mu.Lock()
	st.download = "version-2"
	st.mu.Unlock()
	rc2, err := d.Open("/f.txt")
	if err != nil {
		t.Fatalf("Open v2: %v", err)
	}
	b2, _ := io.ReadAll(rc2)
	_ = rc2.Close()
	if string(b2) != "version-2" {
		t.Fatalf("content v2 = %q (stale cache?)", b2)
	}
	entries, _ = os.ReadDir(CloudTempDir())
	if len(entries) != 0 {
		t.Fatalf("temp file not removed on second Close: %v", entries)
	}
}

func TestCleanupLegacyAndStaleCloudTemp(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "cloudpan_cache_deadbeef.part")
	oldStale := filepath.Join(dir, "cloudpan-read-old.part")
	newActive := filepath.Join(dir, "cloudpan-read-new.part")
	for _, p := range []string{legacy, oldStale, newActive} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(oldStale, old, old)
	if n := CleanupLegacyCloudCache(dir); n != 1 {
		t.Fatalf("legacy removed = %d, want 1", n)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("legacy cache still exists: %v", err)
	}
	if n := CleanupStaleCloudTemp(24*time.Hour, dir); n != 1 {
		t.Fatalf("stale removed = %d, want 1", n)
	}
	if _, err := os.Stat(oldStale); !os.IsNotExist(err) {
		t.Fatalf("old stale file still exists: %v", err)
	}
	if _, err := os.Stat(newActive); err != nil {
		t.Fatalf("recent active temp file must be kept: %v", err)
	}
}

func TestAliyunFindChildDoesNotPoisonParentCache(t *testing.T) {
	st := &aliyunTestState{listItems: []map[string]interface{}{
		{"name": "other.txt", "file_id": "child-other"},
	}}
	d := withAliyunTestServer(t, st)
	if _, found, err := d.findChild("root", "missing.txt"); err != nil || found {
		t.Fatalf("findChild found=%v err=%v", found, err)
	}
	if id, ok := d.cachedID("/"); !ok || id != "root" {
		t.Fatalf("root cache poisoned: id=%q ok=%v", id, ok)
	}
}
