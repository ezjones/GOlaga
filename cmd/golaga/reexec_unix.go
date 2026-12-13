//go:build !windows

package main

import (
	"os"
	"syscall"
)

func supportsReexec() bool {
	return true
}

func reexecBinary(exePath string) error {
	return syscall.Exec(exePath, os.Args, os.Environ())
}
