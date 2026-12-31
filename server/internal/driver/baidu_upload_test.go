package driver

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"sync"
	"testing"
	"time"
)

// baiduMockTransport 模拟百度开放平台上传全链路，校验现行协议参数。
type baiduMockTransport struct {
	t          *testing.T
	mu         sync.Mutex
	filePath   string
	appPath    string
	size       int64
	wantMD5s   []string
	gotParts   map[int][]byte
	createSeen bool
	moved      bool
	moveDest   string
	moveName   string
	rapid      bool
	small      bool
}

func (m *baiduMockTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	m.t.Helper()
	u := req.URL
	m.mu.Lock()
	defer m.mu.Unlock()
	reply := func(code int, body string) (*http.Response, error) {
		return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	}
	switch {
	case u.Host == "pan.baidu.com" && u.Path == "/rest/2.0/xpan/file" && u.Query().Get("method") == "list":
		// 仅用于 ensureDir 检查 /dest 是否存在
		return reply(200, `{"errno":0,"list":[{"path":"/dest","isdir":1}]}`)
	case u.Host == "pan.baidu.com" && u.Path == "/rest/2.0/xpan/file" && u.Query().Get("method") == "precreate":
		if err := req.ParseForm(); err != nil {
			return nil, err
		}
		if req.Form.Get("rtype") != "3" || req.Form.Get("autoinit") != "1" || req.Form.Get("isdir") != "0" {
			m.t.Errorf("precreate 参数不符: %v", req.Form)
		}
		m.appPath = req.Form.Get("path")
		if !strings.HasPrefix(m.appPath, "/apps/cloudpan/cpup-") || !strings.HasSuffix(m.appPath, "-big.bin") {
			m.t.Errorf("unexpected app temp path: %s", m.appPath)
		}
		if req.Form.Get("size") != fmt.Sprint(m.size) {
			m.t.Errorf("precreate size=%s want %d", req.Form.Get("size"), m.size)
		}
		var blocks []string
		if err := json.Unmarshal([]byte(req.Form.Get("block_list")), &blocks); err != nil {
			return nil, err
		}
		if fmt.Sprint(blocks) != fmt.Sprint(m.wantMD5s) {
			m.t.Errorf("precreate block_list=%v want %v", blocks, m.wantMD5s)
		}
		if m.rapid {
			return reply(200, `{"errno":0,"return_type":2,"path":`+fmt.Sprintf("%q", m.appPath)+`}`)
		}
		return reply(200, fmt.Sprintf(`{"errno":0,"return_type":1,"uploadid":"up-1","block_list":[0,1,2]}`))
	case u.Host == "pan.baidu.com" && u.Path == "/rest/2.0/xpan/file" && u.Query().Get("method") == "create":
		if err := req.ParseForm(); err != nil {
			return nil, err
		}
		if req.Form.Get("path") != m.appPath || req.Form.Get("uploadid") != "up-1" || req.Form.Get("rtype") != "3" || req.Form.Get("isdir") != "0" {
			m.t.Errorf("create 参数不符: %v", req.Form)
		}
		if req.Form.Get("size") != fmt.Sprint(m.size) {
			m.t.Errorf("create size=%s want %d", req.Form.Get("size"), m.size)
		}
		var blocks []string
		if err := json.Unmarshal([]byte(req.Form.Get("block_list")), &blocks); err != nil {
			return nil, err
		}
		if fmt.Sprint(blocks) != fmt.Sprint(m.wantMD5s) {
			m.t.Errorf("create block_list=%v want %v", blocks, m.wantMD5s)
		}
		m.createSeen = true
		return reply(200, fmt.Sprintf(`{"errno":0,"size":%d,"md5":"ok"}`, m.size))
	case u.Host == "d.pcs.baidu.com" && u.Path == "/rest/2.0/pcs/file" && u.Query().Get("method") == "locateupload":
		if u.Query().Get("uploadid") != "up-1" || u.Query().Get("path") != m.appPath || u.Query().Get("upload_version") != "2.0" {
			m.t.Errorf("locateupload 参数不符: %s", u.RawQuery)
		}
		return reply(200, `{"errno":0,"servers":[{"server":"https://upload.test"}]}`)
	case u.Host == "upload.test" && u.Path == "/rest/2.0/pcs/superfile2":
		q := u.Query()
		if q.Get("type") != "tmpfile" || q.Get("path") != m.appPath || q.Get("uploadid") != "up-1" {
			m.t.Errorf("superfile2 参数不符: %s", u.RawQuery)
		}
		var part int
		fmt.Sscanf(q.Get("partseq"), "%d", &part)
		mr, err := req.MultipartReader()
		if err != nil {
			return nil, err
		}
		partForm, err := mr.NextPart()
		if err != nil {
			return nil, err
		}
		if partForm.FormName() != "file" {
			m.t.Errorf("superfile2 文件字段名=%s want file", partForm.FormName())
		}
		data, err := io.ReadAll(partForm)
		if err != nil {
			return nil, err
		}
		sum := md5.Sum(data)
		got := hex.EncodeToString(sum[:])
		if got != m.wantMD5s[part] {
			m.t.Errorf("part %d md5 mismatch: %s want %s", part, got, m.wantMD5s[part])
		}
		m.gotParts[part] = data
		return reply(200, fmt.Sprintf(`{"md5":"%s"}`, got))
	case u.Path == "/rest/2.0/xpan/filemanager" && u.Query().Get("opera") == "move":
		if err := req.ParseForm(); err != nil {
			return nil, err
		}
		var list []struct {
			Path    string `json:"path"`
			Dest    string `json:"dest"`
			NewName string `json:"newname"`
		}
		if err := json.Unmarshal([]byte(req.Form.Get("filelist")), &list); err != nil || len(list) != 1 {
			m.t.Errorf("move filelist invalid: %v err=%v", req.Form.Get("filelist"), err)
			return reply(400, `{"errno":2}`)
		}
		if list[0].Path != m.appPath || list[0].Dest != "/dest" || list[0].NewName != "big.bin" {
			m.t.Errorf("move 参数不符: %+v (app=%s)", list[0], m.appPath)
		}
		m.moved = true
		m.moveDest, m.moveName = list[0].Dest, list[0].NewName
		return reply(200, `{"errno":0}`)
	default:
		m.t.Errorf("unexpected request: %s %s", req.Method, u.String())
		return reply(500, `{"errno":-1}`)
	}
}

func makeChunkTestData() ([]byte, []string) {
	chunk := make([]byte, baiduChunkSize)
	for i := range chunk {
		chunk[i] = byte((i*31 + 7) % 251)
	}
	last := make([]byte, 123)
	for i := range last {
		last[i] = byte(200 - i)
	}
	data := append(append(chunk, chunk...), last...)
	h1 := md5.Sum(chunk)
	h3 := md5.Sum(last)
	return data, []string{hex.EncodeToString(h1[:]), hex.EncodeToString(h1[:]), hex.EncodeToString(h3[:])}
}

func TestBaiduChunkedUploadUsesCurrentProtocolAndStreams(t *testing.T) {
	data, md5s := makeChunkTestData()
	mock := &baiduMockTransport{t: t, filePath: "/dest/big.bin", size: int64(len(data)), wantMD5s: md5s, gotParts: map[int][]byte{}}
	// 输入使用 oneByteReader 强制逐字节短读，验证 bufio 能正确拼出 4MB 分片而不是按单次 Read 误判小文件
	oldClient := client
	client = &http.Client{Transport: mock, Timeout: 30 * time.Second}
	defer func() { client = oldClient }()
	d := &Baidu{AccessToken: "tok", tokenExpire: time.Now().Add(time.Hour), http: &http.Client{Transport: mock, Timeout: 30 * time.Second}}
	if err := d.CreateFile("/dest/big.bin", &oneByteReader{r: bytes.NewReader(data)}); err != nil {
		t.Fatalf("CreateFile failed: %v", err)
	}
	if !mock.createSeen || !mock.moved || mock.moveDest != "/dest" || mock.moveName != "big.bin" {
		t.Fatalf("流程不完整: create=%v moved=%v dest=%s name=%s", mock.createSeen, mock.moved, mock.moveDest, mock.moveName)
	}
	if len(mock.gotParts) != 3 {
		t.Fatalf("uploaded parts=%d want 3", len(mock.gotParts))
	}
	var got bytes.Buffer
	for i := 0; i < 3; i++ {
		got.Write(mock.gotParts[i])
	}
	if !bytes.Equal(got.Bytes(), data) {
		t.Fatalf("assembled content mismatch: got %d bytes want %d", got.Len(), len(data))
	}
}

func TestBaiduRapidUploadStillMovesFileToTarget(t *testing.T) {
	data, md5s := makeChunkTestData()
	mock := &baiduMockTransport{t: t, filePath: "/dest/big.bin", size: int64(len(data)), wantMD5s: md5s, gotParts: map[int][]byte{}, rapid: true}
	oldClient := client
	client = &http.Client{Transport: mock, Timeout: 30 * time.Second}
	defer func() { client = oldClient }()
	d := &Baidu{AccessToken: "tok", tokenExpire: time.Now().Add(time.Hour), http: &http.Client{Transport: mock, Timeout: 30 * time.Second}}
	if err := d.CreateFile("/dest/big.bin", bytes.NewReader(data)); err != nil {
		t.Fatalf("CreateFile failed: %v", err)
	}
	if mock.createSeen || len(mock.gotParts) != 0 {
		t.Fatalf("秒传分支不应上传分片或 create: create=%v parts=%d", mock.createSeen, len(mock.gotParts))
	}
	if !mock.moved || mock.moveDest != "/dest" || mock.moveName != "big.bin" {
		t.Fatalf("秒传后未移动到目标: moved=%v dest=%s name=%s", mock.moved, mock.moveDest, mock.moveName)
	}
}

type oneByteReader struct {
	r io.Reader
}

func (o *oneByteReader) Read(p []byte) (int, error) {
	if len(p) > 1 {
		p = p[:1]
	}
	return o.r.Read(p)
}

func TestBaiduRapidUploadPrecheck(t *testing.T) {
	data, md5s := makeChunkTestData()
	mock := &baiduMockTransport{t: t, filePath: "/dest/big.bin", size: int64(len(data)), wantMD5s: md5s, gotParts: map[int][]byte{}, rapid: true}
	oldClient := client
	client = &http.Client{Transport: mock, Timeout: 30 * time.Second}
	defer func() { client = oldClient }()
	d := &Baidu{AccessToken: "tok", tokenExpire: time.Now().Add(time.Hour), http: &http.Client{Transport: mock, Timeout: 30 * time.Second}}
	ok, err := d.RapidUpload("/dest/big.bin", int64(len(data)), md5s)
	if err != nil || !ok {
		t.Fatalf("RapidUpload 命中失败: ok=%v err=%v", ok, err)
	}
	if mock.createSeen || len(mock.gotParts) != 0 {
		t.Fatalf("预检命中不应上传分片或 create: create=%v parts=%d", mock.createSeen, len(mock.gotParts))
	}
	if !mock.moved || mock.moveDest != "/dest" || mock.moveName != "big.bin" {
		t.Fatalf("预检命中后未移动到目标: moved=%v dest=%s name=%s", mock.moved, mock.moveDest, mock.moveName)
	}
	// 分片数量不符直接拒绝，不发起任何网络请求
	if ok, err := d.RapidUpload("/dest/big.bin", int64(len(data)), md5s[:1]); err == nil || ok {
		t.Fatalf("分片数量不符应报错: ok=%v err=%v", ok, err)
	}
}

func TestBaiduRapidUploadNotHit(t *testing.T) {
	data, md5s := makeChunkTestData()
	mock := &baiduMockTransport{t: t, filePath: "/dest/big.bin", size: int64(len(data)), wantMD5s: md5s, gotParts: map[int][]byte{}}
	oldClient := client
	client = &http.Client{Transport: mock, Timeout: 30 * time.Second}
	defer func() { client = oldClient }()
	d := &Baidu{AccessToken: "tok", tokenExpire: time.Now().Add(time.Hour), http: &http.Client{Transport: mock, Timeout: 30 * time.Second}}
	ok, err := d.RapidUpload("/dest/big.bin", int64(len(data)), md5s)
	if err != nil || ok {
		t.Fatalf("未命中应返回 false,nil: ok=%v err=%v", ok, err)
	}
	if mock.moved {
		t.Fatal("未命中不应移动文件")
	}
}

// baiduMoveErrno12Transport 模拟百度 filemanager 的覆盖移动行为：
// 目标已存在时 move 返回 errno=12，必须先把旧文件改名备份再移入新文件。
type baiduMoveErrno12Transport struct {
	t             *testing.T
	appPath       string
	target        string
	backupPath    string
	deletedBackup bool
	deletedTemp   bool
	restoreCalled bool
	failFinal     bool
	appMoves      int
}

func (m *baiduMoveErrno12Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	reply := func(body string) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	}
	u := req.URL
	if u.Path != "/rest/2.0/xpan/filemanager" {
		m.t.Errorf("unexpected request: %s", u.String())
		return reply(`{"errno":-1}`)
	}
	opera := u.Query().Get("opera")
	if err := req.ParseForm(); err != nil {
		return nil, err
	}
	dstDir := path.Dir(m.target)
	dstName := path.Base(m.target)
	switch opera {
	case "move":
		var list []struct {
			Path    string `json:"path"`
			Dest    string `json:"dest"`
			NewName string `json:"newname"`
		}
		if err := json.Unmarshal([]byte(req.Form.Get("filelist")), &list); err != nil || len(list) != 1 {
			m.t.Errorf("move filelist invalid: %v", req.Form.Get("filelist"))
			return reply(`{"errno":2}`)
		}
		l := list[0]
		switch {
		case l.Path == m.appPath && l.Dest == dstDir && l.NewName == dstName:
			m.appMoves++
			if m.backupPath == "" {
				return reply(`{"errno":12}`) // 目标同名文件已存在
			}
			if m.failFinal {
				return reply(`{"errno":-1}`)
			}
			return reply(`{"errno":0}`)
		case l.Path == m.target && l.Dest == dstDir && strings.HasPrefix(l.NewName, "cpbak-"):
			m.backupPath = path.Join(dstDir, l.NewName)
			return reply(`{"errno":0}`)
		case m.backupPath != "" && l.Path == m.backupPath && l.Dest == dstDir && l.NewName == dstName:
			m.restoreCalled = true
			return reply(`{"errno":0}`)
		default:
			m.t.Errorf("unexpected move payload: %+v", l)
			return reply(`{"errno":2}`)
		}
	case "delete":
		var list []string
		if err := json.Unmarshal([]byte(req.Form.Get("filelist")), &list); err != nil || len(list) != 1 {
			m.t.Errorf("delete filelist invalid: %v", req.Form.Get("filelist"))
			return reply(`{"errno":2}`)
		}
		if list[0] == m.backupPath && m.backupPath != "" {
			m.deletedBackup = true
		}
		if list[0] == m.appPath {
			m.deletedTemp = true
		}
		return reply(`{"errno":0}`)
	default:
		m.t.Errorf("unexpected opera: %s", opera)
		return reply(`{"errno":-1}`)
	}
}

func TestBaiduOverwriteMoveHandlesErrno12WithBackup(t *testing.T) {
	const app = "/apps/cloudpan/cpup-1-1-save.doc"
	const target = "/2026年集团年会总体流程.doc"
	mock := &baiduMoveErrno12Transport{t: t, appPath: app, target: target}
	oldClient := client
	client = &http.Client{Transport: mock, Timeout: 10 * time.Second}
	defer func() { client = oldClient }()
	d := &Baidu{AccessToken: "tok", tokenExpire: time.Now().Add(time.Hour), http: &http.Client{Transport: mock, Timeout: 10 * time.Second}}
	if err := d.moveUploadedToTarget(app, target); err != nil {
		t.Fatalf("覆盖写回应成功，实际失败: %v", err)
	}
	if mock.appMoves != 2 || mock.backupPath == "" || !mock.deletedBackup || mock.deletedTemp {
		t.Fatalf("覆盖流程不符: appMoves=%d backup=%s deletedBackup=%v deletedTemp=%v", mock.appMoves, mock.backupPath, mock.deletedBackup, mock.deletedTemp)
	}
}

func TestBaiduOverwriteMoveRestoresBackupWhenFinalMoveFails(t *testing.T) {
	const app = "/apps/cloudpan/cpup-2-2-save.doc"
	const target = "/2026年集团年会总体流程.doc"
	mock := &baiduMoveErrno12Transport{t: t, appPath: app, target: target, failFinal: true}
	oldClient := client
	client = &http.Client{Transport: mock, Timeout: 10 * time.Second}
	defer func() { client = oldClient }()
	d := &Baidu{AccessToken: "tok", tokenExpire: time.Now().Add(time.Hour), http: &http.Client{Transport: mock, Timeout: 10 * time.Second}}
	if err := d.moveUploadedToTarget(app, target); err == nil {
		t.Fatal("最终移动失败时应返回错误")
	}
	if mock.backupPath == "" || !mock.restoreCalled || mock.deletedBackup || !mock.deletedTemp {
		t.Fatalf("失败回滚不符: backup=%s restore=%v deletedBackup=%v deletedTemp=%v", mock.backupPath, mock.restoreCalled, mock.deletedBackup, mock.deletedTemp)
	}
}
