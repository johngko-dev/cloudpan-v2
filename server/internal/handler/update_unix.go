//go:build !windows

package handler

import (
	"fmt"
	"os"
	"syscall"
)

// replaceRunningBinary 备份旧二进制并原子换入新二进制；失败时自动回滚。
func replaceRunningBinary(cur, bin string) error {
	bak := cur + ".bak"
	_ = os.Remove(bak)
	if err := os.Rename(cur, bak); err != nil {
		return fmt.Errorf("备份旧二进制失败（%w）", err)
	}
	if err := os.Rename(bin, cur); err != nil {
		_ = os.Rename(bak, cur)
		_ = os.Remove(bak)
		return fmt.Errorf("替换新二进制失败（%w），已回滚", err)
	}
	if err := os.Chmod(cur, 0o755); err != nil {
		_ = os.Remove(cur)
		_ = os.Rename(bak, cur)
		return fmt.Errorf("设置可执行权限失败（%w），已回滚", err)
	}
	return nil
}

// selfRestart 用新二进制原地 exec 接管当前进程（继承工作目录与环境变量）。
// 注意：不能用 os.Executable()——旧二进制已被改名，/proc/self/exe 指向已删除的 inode，
// 必须显式传替换后的新二进制路径。
func selfRestart(path string) error {
	if updateListener != nil {
		_ = updateListener.Close()
	}
	return syscall.Exec(path, os.Args, os.Environ())
}
