package updater

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCoreTagAndCompare(t *testing.T) {
	good := []string{"v2.6.0", "v2.6.1", "v1.0.0-rc.1"}
	for _, s := range good {
		if !IsCoreTag(s) {
			t.Fatalf("应识别为核心标签: %s", s)
		}
	}
	for _, s := range []string{"helper-v1.0.2", "v1.0", "2.6.0", "v1.0.0-beta+meta"} {
		if IsCoreTag(s) {
			t.Fatalf("不应识别为核心标签: %s", s)
		}
	}
	if CompareVersion("2.6.1", "2.6.0") <= 0 || CompareVersion("2.6.0", "2.6.0") != 0 || CompareVersion("2.6.0", "2.7.0") >= 0 {
		t.Fatal("CompareVersion 比较异常")
	}
	if CompareVersion("2.6.0", "2.6.0-rc.1") <= 0 {
		t.Fatal("稳定版应大于同号预发布版")
	}
}

func mockReleases(t *testing.T, assetsFor map[string][]ReleaseAsset) *httptest.Server {
	t.Helper()
	mk := func(tag string, assets []ReleaseAsset, draft, pre bool) map[string]any {
		return map[string]any{
			"tag_name": tag, "name": "CloudPan " + tag, "body": "notes " + tag,
			"draft": draft, "prerelease": pre, "html_url": "https://example.com/releases/" + tag,
			"published_at": "2026-12-26T00:00:00Z", "assets": assets,
		}
	}
	assets := func(tag string) []ReleaseAsset {
		if a, ok := assetsFor[tag]; ok {
			return a
		}
		return []ReleaseAsset{
			{Name: "cloudpan-linux-amd64-" + tag + ".tar.gz", URL: "https://dl.example.com/" + tag + "/linux-amd64"},
			{Name: "cloudpan-linux-arm64-" + tag + ".tar.gz", URL: "https://dl.example.com/" + tag + "/linux-arm64"},
			{Name: "cloudpan-darwin-arm64-" + tag + ".tar.gz", URL: "https://dl.example.com/" + tag + "/darwin-arm64"},
			{Name: "cloudpan-windows-amd64-" + tag + ".zip", URL: "https://dl.example.com/" + tag + "/windows-amd64"},
			{Name: "cloudpan-source-" + tag + ".tar.gz", URL: "https://dl.example.com/" + tag + "/source"},
			{Name: "SHA256SUMS", URL: "https://dl.example.com/" + tag + "/SHA256SUMS"},
		}
	}
	releases := []any{
		mk("helper-v9.9.9", assets("helper-v9.9.9"), false, false),
		mk("v2.7.0", assets("v2.7.0"), false, true), // prerelease 不应当选 latest
		mk("v2.6.2", assets("v2.6.2"), true, false), // draft 跳过
		mk("v2.6.1", assets("v2.6.1"), false, false),
		mk("v2.6.0", assets("v2.6.0"), false, false),
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/releases"):
			_ = json.NewEncoder(w).Encode(releases)
		case strings.Contains(r.URL.Path, "/releases/tags/"):
			tag := filepath.Base(r.URL.Path)
			for _, x := range releases {
				if x.(map[string]any)["tag_name"] == tag {
					_ = json.NewEncoder(w).Encode(x)
					return
				}
			}
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestResolveReleaseSelectsCoreAndAssets(t *testing.T) {
	srv := mockReleases(t, nil)
	defer srv.Close()
	t.Setenv("CP_UPDATE_API_BASE", srv.URL)
	t.Setenv("CP_UPDATE_REPO", "test/repo")
	ctx := context.Background()

	// 取最新稳定核心版：跳过 helper-v*、draft、prerelease
	rel, err := ResolveRelease(ctx, "2.6.0", "", ModeBinary, "linux", "amd64", "")
	if err != nil {
		t.Fatal(err)
	}
	if rel.Tag != "v2.6.1" || rel.Version != "2.6.1" || rel.AssetName != "cloudpan-linux-amd64-v2.6.1.tar.gz" {
		t.Fatalf("解析结果异常: %+v", rel)
	}
	if rel.SumsURL != "https://dl.example.com/v2.6.1/SHA256SUMS" {
		t.Fatalf("SumsURL 异常: %s", rel.SumsURL)
	}

	// 源码版选源码包 + 代理前缀
	rel, err = ResolveRelease(ctx, "2.6.0", "v2.6.1", ModeSource, "linux", "amd64", "https://proxy.example/")
	if err != nil {
		t.Fatal(err)
	}
	if rel.AssetName != "cloudpan-source-v2.6.1.tar.gz" || rel.AssetURL != "https://proxy.example/https://dl.example.com/v2.6.1/source" {
		t.Fatalf("源码版资产/代理异常: %+v", rel)
	}

	// 各平台二进制命名
	cases := []struct{ os, arch, want string }{
		{"linux", "arm64", "cloudpan-linux-arm64-v2.6.1.tar.gz"},
		{"darwin", "arm64", "cloudpan-darwin-arm64-v2.6.1.tar.gz"},
		{"windows", "amd64", "cloudpan-windows-amd64-v2.6.1.zip"},
	}
	for _, c := range cases {
		r, err := ResolveRelease(ctx, "2.6.0", "", ModeBinary, c.os, c.arch, "")
		if err != nil || r.AssetName != c.want {
			t.Fatalf("%s/%s => %v, %v", c.os, c.arch, r.AssetName, err)
		}
	}
	if _, err := ResolveRelease(ctx, "2.6.0", "", ModeBinary, "windows", "arm64", ""); err == nil {
		t.Fatal("Windows arm64 应报无资产")
	}

	// 已是最新 → ErrNoUpdate
	if _, err := ResolveRelease(ctx, "2.6.1", "", ModeBinary, "linux", "amd64", ""); !errors.Is(err, ErrNoUpdate) {
		t.Fatalf("应返回 ErrNoUpdate，实际 %v", err)
	}
	// 非法标签 / helper 标签拒绝
	if _, err := ResolveRelease(ctx, "2.6.0", "helper-v9.9.9", ModeBinary, "linux", "amd64", ""); err == nil {
		t.Fatal("非核心标签应被拒绝")
	}
}

func TestReleaseWithoutSumsRejected(t *testing.T) {
	srv := mockReleases(t, map[string][]ReleaseAsset{
		"v2.6.1": {
			{Name: "cloudpan-linux-amd64-v2.6.1.tar.gz", URL: "https://dl.example.com/a"},
		},
	})
	defer srv.Close()
	t.Setenv("CP_UPDATE_API_BASE", srv.URL)
	t.Setenv("CP_UPDATE_REPO", "test/repo")
	_, err := ResolveRelease(context.Background(), "2.0.0", "v2.6.1", ModeBinary, "linux", "amd64", "")
	if err == nil || !strings.Contains(err.Error(), "SHA256SUMS") {
		t.Fatalf("缺少 SHA256SUMS 应拒绝，实际 %v", err)
	}
}

func TestArchiveExtractionSafety(t *testing.T) {
	dir := t.TempDir()
	// tar.gz 正常解包
	tarPath := filepath.Join(dir, "ok.tar.gz")
	f, _ := os.Create(tarPath)
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	body := []byte("binary-content")
	_ = tw.WriteHeader(&tar.Header{Name: "./cloudpan", Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
	_, _ = tw.Write(body)
	_ = tw.Close()
	_ = gz.Close()
	_ = f.Close()
	out := filepath.Join(dir, "out")
	if err := extractTarGz(tarPath, out); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(out, "cloudpan"))
	if string(got) != string(body) {
		t.Fatalf("解包内容异常: %q", got)
	}
	// 路径穿越 tar 拒绝
	evilPath := filepath.Join(dir, "evil.tar.gz")
	f2, _ := os.Create(evilPath)
	gz2 := gzip.NewWriter(f2)
	tw2 := tar.NewWriter(gz2)
	_ = tw2.WriteHeader(&tar.Header{Name: "../escape", Mode: 0o644, Size: 1, Typeflag: tar.TypeReg})
	_, _ = tw2.Write([]byte("x"))
	_ = tw2.Close()
	_ = gz2.Close()
	_ = f2.Close()
	if err := extractTarGz(evilPath, filepath.Join(dir, "out2")); err == nil {
		t.Fatal("路径穿越 tar 应被拒绝")
	}
	// zip 正常 + 穿越拒绝
	zipPath := filepath.Join(dir, "ok.zip")
	zf, _ := os.Create(zipPath)
	zw := zip.NewWriter(zf)
	w, _ := zw.Create("cloudpan.exe")
	_, _ = w.Write([]byte("pe"))
	_ = zw.Close()
	_ = zf.Close()
	outz := filepath.Join(dir, "outz")
	if err := extractZip(zipPath, outz); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(outz, "cloudpan.exe")); string(b) != "pe" {
		t.Fatalf("zip 解包异常: %q", b)
	}
	ez, _ := os.Create(filepath.Join(dir, "evil.zip"))
	zw2 := zip.NewWriter(ez)
	_, _ = zw2.Create("../evil.txt")
	_ = zw2.Close()
	_ = ez.Close()
	if err := extractZip(filepath.Join(dir, "evil.zip"), filepath.Join(dir, "outz2")); err == nil {
		t.Fatal("路径穿越 zip 应被拒绝")
	}
}

func TestChecksumAndSourceRoot(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "SHA256SUMS")
	_ = os.WriteFile(p, []byte("ABCDEF  cloudpan-source-v2.6.1.tar.gz\n123  other\n"), 0o644)
	got, err := checksumFromSums(p, "cloudpan-source-v2.6.1.tar.gz")
	if err != nil || got != "abcdef" {
		t.Fatalf("checksum 解析异常: %q %v", got, err)
	}
	if _, err := checksumFromSums(p, "missing.tar.gz"); err == nil {
		t.Fatal("缺少条目应报错")
	}
	// 源码包顶层目录定位
	stage := filepath.Join(dir, "stage")
	sub := filepath.Join(stage, "cloudpan-source-v2.6.1")
	_ = os.MkdirAll(sub, 0o755)
	_ = os.WriteFile(filepath.Join(sub, "build.sh"), []byte("#!/bin/bash\n"), 0o755)
	root, err := locateSourceRoot(stage)
	if err != nil || root != sub {
		t.Fatalf("源码根目录定位异常: %q %v", root, err)
	}
}

func TestDetectDeployment(t *testing.T) {
	// 二进制版
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "cloudpan.meta"), []byte("MODE=binary\nVERSION=v2.6.1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "cloudpanctl"), []byte("#!/bin/bash\n"), 0o755)
	bin := filepath.Join(root, "cloudpan")
	_ = os.WriteFile(bin, []byte("x"), 0o755)
	dep, err := DetectDeployment(bin, filepath.Join(root, "data"), "18322")
	if err != nil || dep.Mode != ModeBinary || dep.Root != root || dep.BinaryPath != bin {
		t.Fatalf("binary 识别异常: %+v %v", dep, err)
	}
	// 源码版（server/cloudpan + 根目录 meta）
	sroot := t.TempDir()
	_ = os.MkdirAll(filepath.Join(sroot, "server"), 0o755)
	_ = os.WriteFile(filepath.Join(sroot, "cloudpan.meta"), []byte("MODE=source\nVERSION=v2.6.1\n"), 0o644)
	sbin := filepath.Join(sroot, "server", "cloudpan")
	_ = os.WriteFile(sbin, []byte("x"), 0o755)
	sdep, err := DetectDeployment(sbin, "", "18322")
	if err != nil || sdep.Mode != ModeSource || sdep.Root != sroot || sdep.BinaryPath != sbin || sdep.WorkDir != filepath.Join(sroot, "server") {
		t.Fatalf("source 识别异常: %+v %v", sdep, err)
	}
	if isWindows() {
		_ = io.Discard
	}
}

func TestVersionCompareAndMetaUpdate(t *testing.T) {
	if !versionAtLeast("go version go1.27.0 linux/amd64", "1.27.0") {
		t.Fatal("go 1.27.0 应满足要求")
	}
	if versionAtLeast("v20.19.1", "20.20.0") {
		t.Fatal("20.19.1 不应满足 20.20.0")
	}
	if !versionAtLeast("v26.15.1", "18.0.0") {
		t.Fatal("Node 26 应满足 >=18")
	}
	root := t.TempDir()
	meta := filepath.Join(root, "cloudpan.meta")
	if err := os.WriteFile(meta, []byte("MODE=source\nVERSION=v1.0.0\nLOG=/tmp/x.log\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := updateMetaVersion(root, "v2.6.1"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(meta)
	s := string(raw)
	if !strings.Contains(s, "VERSION=v2.6.1") || !strings.Contains(s, "MODE=source") || !strings.Contains(s, "LOG=/tmp/x.log") {
		t.Fatalf("cloudpan.meta 更新异常: %q", s)
	}
	if err := CheckWritable(root, filepath.Join(root, "data")); err != nil {
		t.Fatalf("可写预检应通过: %v", err)
	}
}
