//go:build windows

package appstore

import (
	"syscall"
)

func pluginSysProcAttr() *syscall.SysProcAttr { return nil }

func pluginKillProc(p *pluginProc) {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return
	}
	_ = p.cmd.Process.Kill()
}
