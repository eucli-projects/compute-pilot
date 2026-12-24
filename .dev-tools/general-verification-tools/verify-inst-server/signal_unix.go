//go:build unix

package main

import (
	"os/exec"
	"syscall"
	"time"
)

const gracefulStopTimeout = 5 * time.Second

func terminateProcess(cmd *exec.Cmd, done <-chan struct{}) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	timer := time.NewTimer(gracefulStopTimeout)
	defer timer.Stop()
	select {
	case <-done:
		return
	case <-timer.C:
		_ = cmd.Process.Kill()
		<-done
	}
}
