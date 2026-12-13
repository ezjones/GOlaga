//go:build windows

package main

func supportsReexec() bool {
	return false
}

func reexecBinary(exePath string) error {
	return nil
}
