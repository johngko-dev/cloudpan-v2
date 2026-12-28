package fscore

import (
	"bytes"
	"testing"
	"time"
)

// 回归：目录复制/移动到自身子目录必须快速拒绝，不能递归克隆失控。
func TestCopyMoveIntoOwnSubtreeRejected(t *testing.T) {
	e := newCommercialEnv(t)
	if err := e.aDrv.Mkdir("/a"); err != nil {
		t.Fatal(err)
	}
	if err := e.aDrv.Mkdir("/a/b"); err != nil {
		t.Fatal(err)
	}
	if err := e.aDrv.CreateFile("/a/b/f.txt", bytes.NewBufferString("x")); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- e.aDrv.Copy("/a", "/a/b") }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Copy(/a -> /a/b) 应被拒绝")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Copy(/a -> /a/b) 2 秒内未返回（递归失控）")
	}
	if err := e.aDrv.Move("/a", "/a/b"); err == nil {
		t.Fatal("Move(/a -> /a/b) 应被拒绝")
	}
	// 正常复制到其他目录仍可用（不能误伤）
	if err := e.aDrv.Mkdir("/dest"); err != nil {
		t.Fatal(err)
	}
	if err := e.aDrv.Copy("/a", "/dest"); err != nil {
		t.Fatalf("正常目录复制不应受影响: %v", err)
	}
	if got := e.read(t, e.aDrv, "/dest/a/b/f.txt"); got != "x" {
		t.Fatalf("复制内容异常: %q", got)
	}
}
