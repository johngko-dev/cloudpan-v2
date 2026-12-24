//go:build windows

package appstore

func syscallKill(pid int) error { return nil }
