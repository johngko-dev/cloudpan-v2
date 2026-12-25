package appstore

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"strings"
	"testing"
)

func TestCatalogEntryPackageForPlatform(t *testing.T) {
	sha := strings.Repeat("a", 64)
	e := CatalogEntry{
		ID: "calculator", Version: "2.0.1", Platform: "linux-amd64",
		PackageURL: "packages/calculator/2.0.1/linux-amd64", Size: 10, SHA256: sha, Signature: "sig-linux",
		Platforms: map[string]PlatformPackage{
			"windows-amd64": {PackageURL: "packages/calculator/2.0.1/windows-amd64", Size: 11, SHA256: sha, Signature: "sig-win"},
			"darwin-arm64":  {PackageURL: "packages/calculator/2.0.1/darwin-arm64", Size: 12, SHA256: sha, Signature: "sig-mac"},
		},
	}
	pkg, err := e.PackageFor("linux", "amd64")
	if err != nil || pkg.PackageURL != "packages/calculator/2.0.1/linux-amd64" || pkg.Signature != "sig-linux" {
		t.Fatalf("linux-amd64 should use top-level package, got %+v err=%v", pkg, err)
	}
	pkg, err = e.PackageFor("windows", "amd64")
	if err != nil || pkg.PackageURL != "packages/calculator/2.0.1/windows-amd64" || pkg.Size != 11 || pkg.Signature != "sig-win" {
		t.Fatalf("windows-amd64 should use platforms map, got %+v err=%v", pkg, err)
	}
	pkg, err = e.PackageFor("darwin", "arm64")
	if err != nil || pkg.Signature != "sig-mac" {
		t.Fatalf("darwin-arm64 should use platforms map, got %+v err=%v", pkg, err)
	}
	if _, err := e.PackageFor("linux", "arm64"); err == nil || !strings.Contains(err.Error(), "暂不支持当前平台") {
		t.Fatalf("missing platform should return clear error, got %v", err)
	}
}

func TestVerifyCatalogPlatforms(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("b", 64)
	sig := Sign(priv, []byte("pkg"))
	cat := Catalog{
		SchemaVersion: 1,
		Apps: []CatalogEntry{{
			ID: "calculator", Name: "计算器", Version: "2.0.1", HostAPI: "^1.0", Runtime: "binary", Entry: "index.html",
			Window: Window{Width: 300, Height: 400}, Platform: "linux-amd64",
			PackageURL: "packages/calculator/2.0.1/linux-amd64", Size: 10, SHA256: sha, Signature: sig,
			Platforms: map[string]PlatformPackage{
				"windows-amd64": {PackageURL: "packages/calculator/2.0.1/windows-amd64", Size: 11, SHA256: sha, Signature: sig},
				"darwin-arm64":  {PackageURL: "packages/calculator/2.0.1/darwin-arm64", Size: 12, SHA256: sha, Signature: sig},
			},
		}},
	}
	raw, _ := json.Marshal(cat)
	s := &Service{StoreURL: DefaultStoreURL, PubKey: pub}
	got, err := s.verifyCatalog(raw, []byte(Sign(priv, raw)), "")
	if err != nil {
		t.Fatalf("valid multi-platform catalog rejected: %v", err)
	}
	if len(got.Apps) != 1 || len(got.Apps[0].Platforms) != 2 {
		t.Fatalf("platforms map lost after verification: %+v", got)
	}
	// 非官方商店地址的平台包必须被拒绝
	cat.Apps[0].Platforms["windows-amd64"] = PlatformPackage{
		PackageURL: "https://evil.example.com/plugin.exe", Size: 11, SHA256: sha, Signature: sig,
	}
	rawBad, _ := json.Marshal(cat)
	badSig := Sign(priv, rawBad)
	if _, err := s.verifyCatalog(rawBad, []byte(badSig), ""); err == nil {
		t.Fatal("platform package with absolute URL should be rejected")
	}
}
