//go:build !windows

package plugin

import "os/exec"

func configurePluginProc(_ *exec.Cmd) {}
