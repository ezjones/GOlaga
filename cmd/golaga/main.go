// GOlaga — a 60 FPS, 24-bit true-color terminal arcade shooter.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/ezjones/GOlaga/internal/screen"
)

const (
	// Enable enhanced input protocols cleanly:
	// - Kitty keyboard protocol flags 11 (1=disambiguate, 2=event types, 8=all keys as CSI-u)
	// - SGR any-event mouse tracking (?1003h + ?1006h) for zero-lag mouse steering + click fire
	// - Focus reporting (?1004h) so alt-tabbing clears any held keys
	// Note: Win32 Input Mode (?9001h) is intentionally NOT forced over WSL/ConPTY
	// because ConPTY can drop key-up events; pass -win32 to opt in.
	inputModeEnter = "\x1b[>11u\x1b[?1003h\x1b[?1006h\x1b[?1004h"
	inputModeLeave = "\x1b[?1004l\x1b[?1006l\x1b[?1003l\x1b[<u"

	targetFPS = 60
	tickDur   = time.Second / targetFPS
)

func main() {
	debugKeys := flag.Bool("debug-keys", false, "print decoded terminal key events and exit on Ctrl+C/Q")
	enableWin32 := flag.Bool("win32", false, "also request Win32 Input Mode (?9001h)")
	mute := flag.Bool("mute", false, "start with sound effects muted")
	showVersion := flag.Bool("version", false, "print GOlaga version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("golaga %s\n", version)
		return
	}

	if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
		fmt.Fprintln(os.Stderr, "golaga must be run in an interactive terminal")
		os.Exit(1)
	}

	reexecPath := runInteractive(*debugKeys, *enableWin32, *mute)
	if reexecPath != "" {
		if err := reexecBinary(reexecPath); err != nil {
			fmt.Fprintf(os.Stderr, "failed to relaunch updated golaga: %v\n", err)
			os.Exit(1)
		}
	}
}

func runInteractive(debugKeys, enableWin32, mute bool) string {
	oldState, err := term.MakeRaw(os.Stdin.Fd())
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to enter raw mode: %v\n", err)
		os.Exit(1)
	}
	defer term.Restore(os.Stdin.Fd(), oldState)

	enterSeq := inputModeEnter
	leaveSeq := inputModeLeave
	if enableWin32 {
		enterSeq += "\x1b[?9001h"
		leaveSeq = "\x1b[?9001l" + leaveSeq
	}
	if debugKeys {
		io.WriteString(os.Stdout, enterSeq)
		defer io.WriteString(os.Stdout, leaveSeq)
		runKeyDebugger()
		return ""
	}

	// Enter the alternate screen BEFORE pushing Kitty keyboard flags (\x1b[>11u).
	// Per the Kitty keyboard protocol spec, main and alternate screens maintain
	// separate keyboard mode stacks: pushing before \x1b[?1049h leaves the
	// alternate screen with flags=0 (disabling Kitty key-release events in game).
	// Defers run LIFO so leaveSeq pops the alt-screen stack before leaving alt screen.
	scr := screen.Open(os.Stdout)
	defer scr.Close()

	io.WriteString(os.Stdout, enterSeq)
	defer io.WriteString(os.Stdout, leaveSeq)

	w, h, err := term.GetSize(os.Stdout.Fd())
	if err != nil || w <= 0 || h <= 0 {
		w, h = 80, 24
	}

	// Listen for terminal resize and termination signals.
	winch, stopResize := watchResize()
	defer stopResize()

	sigQuit := make(chan os.Signal, 1)
	signal.Notify(sigQuit, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigQuit)

	keys := startInputReader(os.Stdin)

	sound := NewSoundEngine(mute)
	defer sound.Close()

	updater := NewUpdater()
	updater.StartCheck()

	styles := screen.NewStyles()
	renderer := NewRenderer(styles)
	game := NewGame(time.Now().UnixNano())
	game.sound = sound
	game.updater = updater
	game.lastVP = computeViewport(w, h)
	var input InputState

	ticker := time.NewTicker(tickDur)
	defer ticker.Stop()

	lastTick := time.Now()

	// Present initial frame immediately.
	frame := scr.Frame(styles, w, h)
	renderer.Render(frame, game)
	scr.Present(frame)

	for !game.quit {
		select {
		case <-sigQuit:
			return ""

		case <-winch:
			if nw, nh, err := term.GetSize(os.Stdout.Fd()); err == nil && nw > 0 && nh > 0 {
				w, h = nw, nh
				game.lastVP = computeViewport(w, h)
				scr.Invalidate()
			}

		case ev, ok := <-keys:
			if !ok {
				return ""
			}
			game.HandleEvent(ev, &input, time.Now())

		case now := <-ticker.C:
			// Drain any queued input events before stepping simulation.
		drain:
			for {
				select {
				case ev, ok := <-keys:
					if !ok {
						return ""
					}
					game.HandleEvent(ev, &input, now)
				default:
					break drain
				}
			}

			dt := now.Sub(lastTick).Seconds()
			lastTick = now
			if dt > 0.05 {
				dt = 0.05 // clamp dt spikes on resume/suspend
			}

			game.Step(dt, &input, now)

			f := scr.Frame(styles, w, h)
			renderer.Render(f, game)
			scr.Present(f)

			if exePath, ok := updater.ReexecPath(); ok && game.mode == modeTitle {
				// Let the "UPDATED! RESTARTING..." confirmation frame show briefly.
				time.Sleep(350 * time.Millisecond)
				return exePath
			}
		}
	}
	return ""
}

func runKeyDebugger() {
	io.WriteString(os.Stdout, "Golaga Key Debugger — press keys (Q or Ctrl+C to quit)\r\n")
	keys := startInputReader(os.Stdin)
	for ev := range keys {
		fmt.Fprintf(os.Stdout, "proto=%-5s kind=%-10s phase=%-9s raw=%s\r\n",
			ev.Proto, ev.Kind, ev.Phase, ev.Raw)
		if ev.Kind == KeyQuit && ev.Phase == PhasePress {
			return
		}
	}
}
