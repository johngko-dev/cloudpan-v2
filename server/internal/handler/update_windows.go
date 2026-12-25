//go:build windows

package handler

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"time"
)

// replaceRunningBinary Windows 下先把正在运行的 exe 改名备份，再把新 exe 落位。
// 若被系统拒绝（极少数文件锁/杀软场景），回滚并返回明确的错误提示。
func replaceRunningBinary(cur, bin string) error {
	bak := cur + ".bak"
	_ = os.Remove(bak)
	if err := os.Rename(cur, bak); err != nil {
		return fmt.Errorf("备份旧程序失败（%w），请关闭占用后重试或手动替换", err)
	}
	if err := os.Rename(bin, cur); err != nil {
		_ = os.Rename(bak, cur)
		_ = os.Remove(bak)
		return fmt.Errorf("替换新程序失败（%w），已回滚", err)
	}
	return nil
}

// selfRestart Windows 没有 syscall.Exec：关闭监听后启动新进程并退出当前进程。
// 新进程带 CP_UPDATE_RESTART=1，main 会短暂重试绑定端口，覆盖旧进程退出窗口。
func selfRestart(path string) error {
	if updateListener != nil {
		_ = updateListener.Close()
	}
	cwd, _ := os.Getwd()
	cmd := exec.Command(path, os.Args[1:]...)
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(), "CP_UPDATE_RESTART=1")
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	// 稍等新进程完成启动探测后退出旧进程
	go func() {
		time.Sleep(500 * time.Millisecond)
		os.Exit(0)
	}()
	_ = runtime.GOOS
	return nil
}
