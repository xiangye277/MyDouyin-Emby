//go:build !windows

package media

import "os/exec"

// hideWindow does nothing here: no console is opened.
func hideWindow(cmd *exec.Cmd) {}
