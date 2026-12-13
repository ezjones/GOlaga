//go:build windows

package main

import (
	"os"
	"time"

	"github.com/charmbracelet/x/term"
)

func watchResize() (<-chan struct{}, func()) {
	out := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		defer close(out)
		lastW, lastH, _ := term.GetSize(os.Stdout.Fd())
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				nw, nh, err := term.GetSize(os.Stdout.Fd())
				if err == nil && nw > 0 && nh > 0 && (nw != lastW || nh != lastH) {
					lastW, lastH = nw, nh
					select {
					case out <- struct{}{}:
					default:
					}
				}
			}
		}
	}()
	return out, func() {
		close(done)
	}
}
