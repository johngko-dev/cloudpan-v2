package handler

import (
	"errors"
	"strings"
	"testing"
)

// 纯函数小安全网：下载 disposition（XSS 面）、任务类型文案、SSH 错误脱敏
func TestDispositionOf(t *testing.T) {
	cases := []struct{ name, want string }{
		{"a.html", "attachment"}, {"b.HTM", "attachment"}, {"c.svg", "attachment"}, {"d.XHTML", "attachment"},
		{"x.xht", "attachment"}, {"y.svgz", "attachment"}, {"z.mhtml", "attachment"}, {"m.xml", "attachment"},
		{"e.pdf", "inline"}, {"f.png", "inline"}, {"t.txt", "inline"}, {"j.json", "inline"},
		{"noext", "attachment"}, {"g.html.exe", "attachment"}, {"trailing.", "attachment"},
	}
	for _, c := range cases {
		if got := dispositionOf(c.name); got != c.want {
			t.Errorf("dispositionOf(%q) = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestTaskTypeName(t *testing.T) {
	m := map[string]string{
		"offline": "HTTP 离线下载", "bt": "BT/磁力链下载", "compress": "压缩",
		"decompress": "解压", "upload": "上传", "transfer": "转存",
		"unknown-typ": "unknown-typ", // 未知类型原样透出（不崩、不留空）
	}
	for k, want := range m {
		if got := taskTypeName(k); got != want {
			t.Errorf("taskTypeName(%q) = %q, want %q", k, got, want)
		}
	}
}

func TestMaskSSHErr(t *testing.T) {
	got := maskSSHErr(errors.New("ssh: handshake failed: password denied for user root"))
	if strings.Contains(got, "password") {
		t.Fatalf("错误串仍含 password 明文: %s", got)
	}
	if !strings.Contains(got, "******") {
		t.Fatalf("未见打码标记: %s", got)
	}
}
