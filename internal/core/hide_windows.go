package core

import (
	"os/exec"
	"syscall"
)

// hide は黒いコンソール画面が一瞬出るのを防ぎます。
func hide(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
}
