package handler

import "testing"

func TestPickReleaseAssetByPlatform(t *testing.T) {
	assets := []releaseAsset{
		{Name: "SHA256SUMS"},
		{Name: "cloudpan-linux-amd64-v2.1.0.tar.gz"},
		{Name: "cloudpan-linux-arm64-v2.1.0.tar.gz"},
		{Name: "cloudpan-darwin-amd64-v2.1.0.tar.gz"},
		{Name: "cloudpan-darwin-arm64-v2.1.0.tar.gz"},
		{Name: "cloudpan-windows-amd64-v2.1.0.zip"},
	}
	cases := []struct{ goos, goarch, want string }{
		{"linux", "amd64", "cloudpan-linux-amd64-v2.1.0.tar.gz"},
		{"linux", "arm64", "cloudpan-linux-arm64-v2.1.0.tar.gz"},
		{"darwin", "arm64", "cloudpan-darwin-arm64-v2.1.0.tar.gz"},
		{"darwin", "amd64", "cloudpan-darwin-amd64-v2.1.0.tar.gz"},
		{"windows", "amd64", "cloudpan-windows-amd64-v2.1.0.zip"},
	}
	for _, c := range cases {
		got, err := pickReleaseAsset(c.goos, c.goarch, assets)
		if err != nil {
			t.Fatalf("%s/%s: %v", c.goos, c.goarch, err)
		}
		if got.Name != c.want {
			t.Fatalf("%s/%s = %s, want %s", c.goos, c.goarch, got.Name, c.want)
		}
	}
	if _, err := pickReleaseAsset("windows", "arm64", assets); err == nil {
		t.Fatal("unsupported platform should return error")
	}
}

func TestIsExecutableMagic(t *testing.T) {
	good := [][]byte{{0x7f, 'E', 'L', 'F'}, {'M', 'Z', 0x90, 0}, {0xcf, 0xfa, 0xed, 0xfe}, {0xfe, 0xed, 0xfa, 0xcf}}
	for _, g := range good {
		if !isExecutableMagic(g) {
			t.Fatalf("expected executable magic: %x", g)
		}
	}
	if isExecutableMagic([]byte("PK\x03\x04")) {
		t.Fatal("zip should not be treated as executable")
	}
}
