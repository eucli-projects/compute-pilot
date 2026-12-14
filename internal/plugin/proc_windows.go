//go:build windows

package plugin

import (
	"os/exec"
	"syscall"
)

func configurePluginProc(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: 0x08000000, // CREATE_NO_WINDOW
	}
}
