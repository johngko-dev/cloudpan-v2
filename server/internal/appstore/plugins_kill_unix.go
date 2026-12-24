//go:build !windows

package appstore

import "syscall"

func syscallKill(pid int) error { return syscall.Kill(-pid, syscall.SIGKILL) }
