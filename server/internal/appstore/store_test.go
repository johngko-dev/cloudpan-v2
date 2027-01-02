package appstore

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGetBytesPrefersLocalStaticDir(t *testing.T) {
	dir := t.TempDir()
	pkgDir := filepath.Join(dir, "packages", "flowchart", "2.1.3")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	want := []byte("local-package-content")
	if err := os.WriteFile(filepath.Join(pkgDir, "linux-amd64"), want, 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Service{
		StoreURL:  "https://example.invalid/appstore/v1",
		StaticDir: dir,
		Client:    &http.Client{Timeout: time.Second},
	}
	got, err := s.getBytes(context.Background(), "https://example.invalid/appstore/v1/packages/flowchart/2.1.3/linux-amd64", 1<<20)
	if err != nil {
		t.Fatalf("getBytes local: %v", err)
	}
	if string(got) != string(want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestGetBytesLocalStaticLimit(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "packages"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "packages", "big"), []byte("1234567890"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Service{StoreURL: "https://example.invalid/appstore/v1", StaticDir: dir}
	_, err := s.getBytes(context.Background(), "https://example.invalid/appstore/v1/packages/big", 5)
	if err == nil {
		t.Fatal("expected size limit error")
	}
}

func TestLocalStaticPathRejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(filepath.Dir(dir), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Service{StoreURL: "https://example.invalid/appstore/v1", StaticDir: dir}
	for _, raw := range []string{
		"https://example.invalid/appstore/v1/../secret.txt",
		"https://example.invalid/appstore/v1/packages/../../secret.txt",
		"https://example.invalid/appstore/v1/%2e%2e/secret.txt",
	} {
		if p, ok := s.localStaticPath(raw); ok {
			t.Fatalf("localStaticPath(%q) unexpectedly returned %q", raw, p)
		}
	}
}

func TestInitDownloadTimeouts(t *testing.T) {
	old := Default
	defer func() { Default = old }()
	s := Init(t.TempDir(), "", "")
	if s.Client == nil {
		t.Fatal("client not initialized")
	}
	if s.Client.Timeout != appstoreDownloadTimeout {
		t.Fatalf("client timeout = %v, want %v", s.Client.Timeout, appstoreDownloadTimeout)
	}
	tr, ok := s.Client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport type %T, want *http.Transport", s.Client.Transport)
	}
	if tr.ResponseHeaderTimeout != appstoreResponseHeaderTimeout {
		t.Fatalf("response header timeout = %v, want %v", tr.ResponseHeaderTimeout, appstoreResponseHeaderTimeout)
	}
}
