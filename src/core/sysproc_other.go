//go:build !windows

package core

import "syscall"

func HiddenWindow() *syscall.SysProcAttr { return nil }
