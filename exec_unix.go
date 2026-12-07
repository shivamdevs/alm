//go:build !windows

package main

import (
	"os"
	"syscall"
)

// execArgv replaces the alm process with argv, so signals, exit status and
// the terminal belong to the script directly.
func execArgv(argv, env []string) error {
	return syscall.Exec(argv[0], argv, append(os.Environ(), env...))
}
