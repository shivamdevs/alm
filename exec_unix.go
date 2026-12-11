//go:build !windows

package main

import (
	"os"
	"os/exec"
	"syscall"
	"time"
)

// execArgv replaces the alm process with argv, so signals, exit status and
// the terminal belong to the script directly.
func execArgv(argv, env []string) error {
	return syscall.Exec(argv[0], argv, append(os.Environ(), env...))
}

// detach runs cmd in a session of its own: no controlling terminal (so
// interactive prompts fail fast instead of hanging), and one process group
// that killTree can stop as a whole.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

// killTree stops cmd and everything it started.
func killTree(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	go func(pid int) {
		time.Sleep(3 * time.Second)
		syscall.Kill(-pid, syscall.SIGKILL)
	}(cmd.Process.Pid)
}
