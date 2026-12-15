package core

import "syscall"

const createNoWindow = 0x08000000

func HiddenWindow() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}
