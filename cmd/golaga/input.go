package main

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// KeyKind identifies logical game controls.
type KeyKind uint8

const (
	KeyNone KeyKind = iota
	KeyLeft
	KeyRight
	KeyUp
	KeyDown
	KeyFire
	KeyEnter
	KeyPause
	KeyAutoFire
	KeyMute
	KeyUpdate
	KeyRestart
	KeyQuit
	KeyMouseMove
	KeyMouseFire
	keyKindCount
)

func (k KeyKind) String() string {
	switch k {
	case KeyLeft:
		return "LEFT"
	case KeyRight:
		return "RIGHT"
	case KeyUp:
		return "UP"
	case KeyDown:
		return "DOWN"
	case KeyFire:
		return "FIRE"
	case KeyEnter:
		return "ENTER"
	case KeyPause:
		return "PAUSE"
	case KeyAutoFire:
		return "AUTOFIRE"
	case KeyMute:
		return "MUTE"
	case KeyUpdate:
		return "UPDATE"
	case KeyRestart:
		return "RESTART"
	case KeyQuit:
		return "QUIT"
	case KeyMouseMove:
		return "MOUSE_MOVE"
	case KeyMouseFire:
		return "MOUSE_FIRE"
	default:
		return "NONE"
	}
}

// KeyPhase distinguishes press, repeat, release, and focus loss.
type KeyPhase uint8

const (
	PhasePress KeyPhase = iota
	PhaseRepeat
	PhaseRelease
	PhaseFocusOut
	PhaseKittyCaps
)

func (p KeyPhase) String() string {
	switch p {
	case PhasePress:
		return "PRESS"
	case PhaseRepeat:
		return "REPEAT"
	case PhaseRelease:
		return "RELEASE"
	case PhaseFocusOut:
		return "FOCUS_OUT"
	case PhaseKittyCaps:
		return "KITTY_CAPS"
	default:
		return "?"
	}
}

// InputProto identifies which keyboard protocol produced an event.
type InputProto uint8

const (
	ProtoLegacy InputProto = iota
	ProtoKitty
	ProtoWin32
)

func (p InputProto) String() string {
	switch p {
	case ProtoKitty:
		return "KITTY"
	case ProtoWin32:
		return "WIN32"
	default:
		return "STD"
	}
}

// KeyEvent is one parsed keyboard or mouse event from stdin.
type KeyEvent struct {
	Kind         KeyKind
	Phase        KeyPhase
	Proto        InputProto
	HasEventType bool   // true when the terminal explicitly reported press/repeat/release event types
	MouseX       int    // 0-based terminal column (for KeyMouseMove / KeyMouseFire)
	MouseY       int    // 0-based terminal row
	Raw          string // raw sequence for -debug-keys diagnostics
}

// InputState tracks active controls with:
//   - True simultaneous key-down / key-up with SOCD "last-key-wins" for keys
//     whose events explicitly carry event-type reporting (e.g. Kitty ;1:1/:3
//     on arrows, or Win32 Input Mode after a real release is observed).
//   - Smooth eased-glide + steady repeat-cruise fallback for keys without
//     key-release events (e.g. legacy terminals or partial Kitty implementations
//     that send CSI 122 u without event types for printable keys).
//   - Seamless SGR mouse movement & click-to-fire support.
type InputState struct {
	Proto InputProto

	// Per-key exact held state: ONLY set by events that explicitly report
	// event types (HasEventType=true for Kitty) or for keys that have already
	// delivered a confirmed PhaseRelease, so keys without release events can
	// NEVER get stuck!
	exactDown [keyKindCount]bool
	released  [keyKindCount]bool
	lastDir   float64 // SOCD last-pressed direction (-1 or +1)

	// Legacy fallback state (smooth eased initial press + steady repeat cruise).
	legacyDir       float64   // active glide direction (-1, 0, or +1)
	legacyLastDir   float64   // last pressed direction (retained across tap->repeat gap)
	legacyPressAt   time.Time // timestamp of the most recent move press/repeat
	legacyHoldUntil time.Time // coast/cruise deadline
	legacyRepeating bool      // true once OS key-repeat stream is active
	fbFireUntil     time.Time
	fireQueued      bool

	// Optional mouse control (activates on mouse move, yields on keyboard move).
	mouseActive bool
	mouseCol    int
	mouseDown   bool
}

const (
	legacyTapFullDur   = 140 * time.Millisecond // full-speed window on initial press
	legacyTapTotalDur  = 260 * time.Millisecond // total glide (140ms full + 120ms smooth taper)
	legacyRepeatGapMax = 580 * time.Millisecond // max interval between press and first OS repeat
	legacyRepeatHold   = 115 * time.Millisecond // cruise watchdog between repeat ticks
	fbFireHoldDur      = 100 * time.Millisecond // < fireCooldown (140ms) so 1 tap = 1 shot, hold = continuous
)

// isExactEvent reports whether this event's key reliably delivers PhaseRelease.
func (in *InputState) isExactEvent(ev KeyEvent) bool {
	if ev.Proto == ProtoKitty && ev.HasEventType {
		return true
	}
	if in.released[ev.Kind] {
		return true
	}
	return false
}

// Apply updates held state from an incoming event.
func (in *InputState) Apply(ev KeyEvent, now time.Time) {
	if ev.Phase == PhaseFocusOut {
		in.Clear()
		return
	}
	if ev.Phase == PhaseKittyCaps {
		return
	}
	if ev.Proto != ProtoLegacy && in.Proto == ProtoLegacy {
		in.Proto = ev.Proto
	}
	if ev.Kind == KeyNone || ev.Kind >= keyKindCount {
		return
	}

	// Mouse events
	switch ev.Kind {
	case KeyMouseMove:
		in.mouseActive = true
		in.mouseCol = ev.MouseX
		return
	case KeyMouseFire:
		in.mouseActive = true
		in.mouseCol = ev.MouseX
		if ev.Phase == PhaseRelease {
			in.mouseDown = false
		} else {
			in.mouseDown = true
			if ev.Phase == PhasePress {
				in.fireQueued = true
			}
		}
		return
	}

	if ev.Phase == PhaseRelease {
		in.released[ev.Kind] = true
		in.exactDown[ev.Kind] = false
		return
	}

	exact := in.isExactEvent(ev)
	if exact {
		in.exactDown[ev.Kind] = true
	}

	switch ev.Kind {
	case KeyLeft:
		in.mouseActive = false
		in.lastDir = -1
		if exact {
			in.legacyDir = 0
			in.legacyLastDir = 0
			in.legacyHoldUntil = time.Time{}
			in.legacyRepeating = false
		} else {
			in.applyLegacyMove(-1, now)
		}
	case KeyRight:
		in.mouseActive = false
		in.lastDir = 1
		if exact {
			in.legacyDir = 0
			in.legacyLastDir = 0
			in.legacyHoldUntil = time.Time{}
			in.legacyRepeating = false
		} else {
			in.applyLegacyMove(1, now)
		}
	case KeyDown:
		// Brake immediately.
		in.legacyDir = 0
		in.legacyLastDir = 0
		in.legacyHoldUntil = time.Time{}
		in.legacyRepeating = false
		in.exactDown[KeyLeft] = false
		in.exactDown[KeyRight] = false
	case KeyFire:
		if !exact {
			in.fbFireUntil = now.Add(fbFireHoldDur)
		}
		if ev.Phase == PhasePress {
			in.fireQueued = true
		}
	}
}

func (in *InputState) applyLegacyMove(dir float64, now time.Time) {
	sameDir := in.legacyLastDir == dir && !in.legacyPressAt.IsZero() && now.Sub(in.legacyPressAt) <= legacyRepeatGapMax
	in.legacyDir = dir
	in.legacyLastDir = dir
	in.legacyPressAt = now
	if sameDir {
		in.legacyRepeating = true
		in.legacyHoldUntil = now.Add(legacyRepeatHold)
	} else {
		in.legacyRepeating = false
		in.legacyHoldUntil = now.Add(legacyTapTotalDur)
	}
}

// MovePlayer updates playerX by dt using whichever input mode is active:
//   - Mouse tracking (if user moved the mouse inside the terminal)
//   - True key-down/key-up with SOCD last-key-wins (for keys with exact event types)
//   - Smooth eased initial glide + steady repeat cruise (for legacy / no-release keys)
func (in *InputState) MovePlayer(playerX, dt, speed float64, vp viewport, now time.Time) float64 {
	if in.mouseActive && vp.w > 1 {
		targetX := (float64(in.mouseCol-vp.x) / float64(vp.w-1)) * worldW
		diff := targetX - playerX
		maxStep := speed * 2.2 * dt
		if diff > maxStep {
			return playerX + maxStep
		}
		if diff < -maxStep {
			return playerX - maxStep
		}
		return targetX
	}

	if dir := in.ExactMoveDir(); dir != 0 {
		return playerX + dir*speed*dt
	}

	// Legacy STD mode: smooth full-speed press with gentle taper into OS repeat cruise.
	if in.legacyDir == 0 || in.legacyHoldUntil.IsZero() || !now.Before(in.legacyHoldUntil) {
		in.legacyDir = 0
		in.legacyRepeating = false
		return playerX
	}
	if in.legacyRepeating {
		return playerX + in.legacyDir*speed*dt
	}
	elapsed := now.Sub(in.legacyPressAt)
	scale := 1.0
	if elapsed > legacyTapFullDur {
		rem := legacyTapTotalDur - elapsed
		taperDur := legacyTapTotalDur - legacyTapFullDur
		if rem <= 0 {
			in.legacyDir = 0
			return playerX
		}
		scale = float64(rem) / float64(taperDur)
	}
	return playerX + in.legacyDir*speed*scale*dt
}

// ExactMoveDir returns horizontal direction in {-1, 0, +1} using SOCD
// last-key-wins so holding Left and Right together NEVER freezes the ship.
func (in *InputState) ExactMoveDir() float64 {
	left := in.exactDown[KeyLeft]
	right := in.exactDown[KeyRight]
	if left && right {
		if in.lastDir != 0 {
			return in.lastDir
		}
		return 1
	}
	if left {
		return -1
	}
	if right {
		return 1
	}
	return 0
}

// Firing reports whether the player is actively firing right now.
func (in *InputState) Firing(now time.Time) bool {
	if in.fireQueued {
		in.fireQueued = false
		return true
	}
	if in.mouseDown {
		return true
	}
	if in.exactDown[KeyFire] {
		return true
	}
	return !in.fbFireUntil.IsZero() && now.Before(in.fbFireUntil)
}

// Clear resets held keys (e.g., on pause, focus loss, or state transition).
func (in *InputState) Clear() {
	clear(in.exactDown[:])
	in.lastDir = 0
	in.legacyDir = 0
	in.legacyLastDir = 0
	in.legacyPressAt = time.Time{}
	in.legacyHoldUntil = time.Time{}
	in.legacyRepeating = false
	in.fbFireUntil = time.Time{}
	in.fireQueued = false
	in.mouseDown = false
}

// keyParser maintains minimal state across reads so Win32 repeated KeyDown
// events are properly classified as PhaseRepeat rather than repeated presses.
type keyParser struct {
	win32Down map[int]bool
}

func newKeyParser() *keyParser {
	return &keyParser{win32Down: make(map[int]bool)}
}

// startInputReader reads raw terminal bytes and sends parsed KeyEvents.
func startInputReader(r io.Reader) <-chan KeyEvent {
	rawCh := make(chan []byte, 64)
	go func() {
		defer close(rawCh)
		buf := make([]byte, 512)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				chunk := make([]byte, n)
				copy(chunk, buf[:n])
				rawCh <- chunk
			}
			if err != nil {
				return
			}
		}
	}()

	out := make(chan KeyEvent, 128)
	go func() {
		defer close(out)
		parser := newKeyParser()
		var pending []byte
		var escTimer *time.Timer
		var escC <-chan time.Time

		stopEscTimer := func() {
			if escTimer != nil {
				escTimer.Stop()
				escTimer = nil
				escC = nil
			}
		}

		emit := func(evs []KeyEvent) {
			for _, ev := range evs {
				select {
				case out <- ev:
				default:
				}
			}
		}

		for {
			select {
			case chunk, ok := <-rawCh:
				if !ok {
					stopEscTimer()
					if len(pending) > 0 {
						evs, _ := parser.parse(pending, true)
						emit(evs)
					}
					return
				}
				stopEscTimer()
				pending = append(pending, chunk...)
				evs, rem := parser.parse(pending, false)
				emit(evs)
				pending = append(pending[:0], rem...)
				if len(pending) > 0 && pending[0] == 0x1b {
					escTimer = time.NewTimer(25 * time.Millisecond)
					escC = escTimer.C
				}

			case <-escC:
				stopEscTimer()
				if len(pending) > 0 {
					evs, rem := parser.parse(pending, true)
					emit(evs)
					pending = append(pending[:0], rem...)
				}
			}
		}
	}()
	return out
}

// parseKeys is a stateless convenience wrapper for tests.
func parseKeys(data []byte) ([]KeyEvent, []byte) {
	return newKeyParser().parse(data, false)
}

// parse decodes Legacy ANSI, Kitty CSI-u, Win32 Input Mode, and SGR Mouse sequences.
func (p *keyParser) parse(data []byte, flushEsc bool) ([]KeyEvent, []byte) {
	var out []KeyEvent
	i := 0
	for i < len(data) {
		b := data[i]
		if b != 0x1b {
			if ev, ok := mapRune(rune(b), PhasePress, ProtoLegacy); ok {
				ev.Raw = fmt.Sprintf("%q", string([]byte{b}))
				out = append(out, ev)
			}
			i++
			continue
		}

		if i+1 >= len(data) {
			if flushEsc {
				out = append(out, KeyEvent{Kind: KeyQuit, Phase: PhasePress, Proto: ProtoLegacy, Raw: "ESC"})
				i++
				continue
			}
			return out, data[i:]
		}

		next := data[i+1]
		switch next {
		case '[': // CSI sequence: ESC [ params final
			j := i + 2
			for j < len(data) && (data[j] < 0x40 || data[j] > 0x7e) {
				j++
			}
			if j >= len(data) {
				if flushEsc {
					return out, nil
				}
				return out, data[i:]
			}
			params := string(data[i+2 : j])
			final := data[j]
			if ev, ok := p.parseCSI(params, final); ok {
				ev.Raw = "ESC[" + params + string(final)
				out = append(out, ev)
			}
			i = j + 1

		case 'O': // SS3 arrow keys: ESC O A/B/C/D
			if i+2 >= len(data) {
				if flushEsc {
					return out, nil
				}
				return out, data[i:]
			}
			if ev, ok := parseArrow(data[i+2], PhasePress, ProtoLegacy); ok {
				ev.Raw = "ESCO" + string(data[i+2])
				out = append(out, ev)
			}
			i += 3

		default:
			i += 2
		}
	}
	return out, nil
}

func (p *keyParser) parseCSI(params string, final byte) (KeyEvent, bool) {
	// Focus-in (\x1b[I) and Focus-out (\x1b[O)
	if params == "" && final == 'O' {
		return KeyEvent{Phase: PhaseFocusOut}, true
	}
	if params == "" && final == 'I' {
		return KeyEvent{}, false
	}

	// SGR Mouse: ESC [ < Cb ; Cx ; Cy M/m
	if strings.HasPrefix(params, "<") && (final == 'M' || final == 'm') {
		return parseSGRMouse(params[1:], final)
	}

	// Kitty protocol capability query reply: \x1b[?<flags>u
	// Flag 2 (report event types) confirms the terminal will emit key-release (:3) events.
	if strings.HasPrefix(params, "?") {
		if final == 'u' {
			if flags, err := strconv.Atoi(params[1:]); err == nil && (flags&2) != 0 {
				return KeyEvent{Kind: KeyNone, Phase: PhaseKittyCaps, Proto: ProtoKitty}, true
			}
		}
		return KeyEvent{}, false
	}

	// Win32 Input Mode: CSI Vk ; Sc ; Uc ; Kd ; Cs ; Rc _
	if final == '_' {
		return p.parseWin32(params)
	}

	phase, hasEventType := parseEventType(params)
	proto := ProtoLegacy
	if hasEventType || final == 'u' {
		proto = ProtoKitty
	}

	switch final {
	case 'A', 'B', 'C', 'D':
		ev, ok := parseArrow(final, phase, proto)
		ev.HasEventType = hasEventType
		return ev, ok

	case 'u': // Kitty keyboard protocol: keycode[:shifted][;modifiers[:event-type]]u
		parts := strings.Split(params, ";")
		if len(parts) == 0 || parts[0] == "" {
			return KeyEvent{}, false
		}
		keyField := strings.SplitN(parts[0], ":", 2)[0]
		code, err := strconv.Atoi(keyField)
		if err != nil {
			return KeyEvent{}, false
		}
		mods := 1
		if len(parts) >= 2 && parts[1] != "" {
			modField := strings.SplitN(parts[1], ":", 2)[0]
			if m, err := strconv.Atoi(modField); err == nil {
				mods = m
			}
		}
		if (code == 'c' || code == 'C') && ((mods-1)&4 != 0) {
			return KeyEvent{Kind: KeyQuit, Phase: phase, Proto: ProtoKitty, HasEventType: hasEventType}, true
		}
		if code == 27 {
			return KeyEvent{Kind: KeyQuit, Phase: phase, Proto: ProtoKitty, HasEventType: hasEventType}, true
		}
		if code == 13 {
			return KeyEvent{Kind: KeyEnter, Phase: phase, Proto: ProtoKitty, HasEventType: hasEventType}, true
		}
		ev, ok := mapRune(rune(code), phase, ProtoKitty)
		ev.HasEventType = hasEventType
		return ev, ok
	}
	return KeyEvent{}, false
}

func parseSGRMouse(params string, final byte) (KeyEvent, bool) {
	parts := strings.Split(params, ";")
	if len(parts) != 3 {
		return KeyEvent{}, false
	}
	cb, err1 := strconv.Atoi(parts[0])
	cx, err2 := strconv.Atoi(parts[1])
	cy, err3 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || err3 != nil {
		return KeyEvent{}, false
	}
	// Convert 1-based terminal coordinates to 0-based cells.
	x, y := cx-1, cy-1

	// Ignore scroll wheel (cb & 64 != 0).
	if cb&64 != 0 {
		return KeyEvent{}, false
	}
	// Motion event (cb & 32 != 0): move fighter horizontally.
	if cb&32 != 0 {
		return KeyEvent{Kind: KeyMouseMove, Phase: PhasePress, MouseX: x, MouseY: y}, true
	}
	// Left mouse button (low 2 bits == 0).
	if cb&3 == 0 {
		phase := PhasePress
		if final == 'm' {
			phase = PhaseRelease
		}
		return KeyEvent{Kind: KeyMouseFire, Phase: phase, MouseX: x, MouseY: y}, true
	}
	return KeyEvent{}, false
}

// parseWin32 parses Microsoft ConPTY / WezTerm Win32 Input Mode:
// CSI Vk ; Sc ; Uc ; Kd ; Cs ; Rc _
func (p *keyParser) parseWin32(params string) (KeyEvent, bool) {
	parts := strings.Split(params, ";")
	getInt := func(idx, def int) int {
		if idx >= len(parts) || parts[idx] == "" {
			return def
		}
		v, err := strconv.Atoi(parts[idx])
		if err != nil {
			return def
		}
		return v
	}

	vk := getInt(0, 0)
	uc := getInt(2, 0)
	kd := getInt(3, 0)
	cs := getInt(4, 0)

	keyID := vk
	if keyID == 0 {
		keyID = -uc
	}

	var phase KeyPhase
	if kd == 0 {
		phase = PhaseRelease
		delete(p.win32Down, keyID)
	} else {
		if p.win32Down[keyID] {
			phase = PhaseRepeat
		} else {
			phase = PhasePress
			p.win32Down[keyID] = true
		}
	}

	if vk == 67 && (cs&(0x04|0x08)) != 0 {
		return KeyEvent{Kind: KeyQuit, Phase: phase, Proto: ProtoWin32}, true
	}

	switch vk {
	case 37: // VK_LEFT
		return KeyEvent{Kind: KeyLeft, Phase: phase, Proto: ProtoWin32}, true
	case 39: // VK_RIGHT
		return KeyEvent{Kind: KeyRight, Phase: phase, Proto: ProtoWin32}, true
	case 38: // VK_UP
		return KeyEvent{Kind: KeyUp, Phase: phase, Proto: ProtoWin32}, true
	case 40: // VK_DOWN
		return KeyEvent{Kind: KeyDown, Phase: phase, Proto: ProtoWin32}, true
	case 32: // VK_SPACE
		return KeyEvent{Kind: KeyFire, Phase: phase, Proto: ProtoWin32}, true
	case 13: // VK_RETURN
		return KeyEvent{Kind: KeyEnter, Phase: phase, Proto: ProtoWin32}, true
	case 27: // VK_ESCAPE
		return KeyEvent{Kind: KeyQuit, Phase: phase, Proto: ProtoWin32}, true
	case 'A', 'H':
		return KeyEvent{Kind: KeyLeft, Phase: phase, Proto: ProtoWin32}, true
	case 'D', 'L':
		return KeyEvent{Kind: KeyRight, Phase: phase, Proto: ProtoWin32}, true
	case 'W', 'K':
		return KeyEvent{Kind: KeyUp, Phase: phase, Proto: ProtoWin32}, true
	case 'S', 'J':
		return KeyEvent{Kind: KeyDown, Phase: phase, Proto: ProtoWin32}, true
	case 'Z', 'X':
		return KeyEvent{Kind: KeyFire, Phase: phase, Proto: ProtoWin32}, true
	case 'P':
		return KeyEvent{Kind: KeyPause, Phase: phase, Proto: ProtoWin32}, true
	case 'F':
		return KeyEvent{Kind: KeyAutoFire, Phase: phase, Proto: ProtoWin32}, true
	case 'M':
		return KeyEvent{Kind: KeyMute, Phase: phase, Proto: ProtoWin32}, true
	case 'G':
		return KeyEvent{Kind: KeyUpdate, Phase: phase, Proto: ProtoWin32}, true
	case 'R':
		return KeyEvent{Kind: KeyRestart, Phase: phase, Proto: ProtoWin32}, true
	case 'Q':
		return KeyEvent{Kind: KeyQuit, Phase: phase, Proto: ProtoWin32}, true
	}

	if uc > 0 {
		return mapRune(rune(uc), phase, ProtoWin32)
	}
	return KeyEvent{}, false
}

func parseEventType(params string) (KeyPhase, bool) {
	parts := strings.Split(params, ";")
	if len(parts) < 2 {
		return PhasePress, false
	}
	sub := strings.Split(parts[1], ":")
	if len(sub) < 2 {
		return PhasePress, false
	}
	switch sub[1] {
	case "2":
		return PhaseRepeat, true
	case "3":
		return PhaseRelease, true
	default:
		return PhasePress, true
	}
}

func parseArrow(final byte, phase KeyPhase, proto InputProto) (KeyEvent, bool) {
	switch final {
	case 'D':
		return KeyEvent{Kind: KeyLeft, Phase: phase, Proto: proto}, true
	case 'C':
		return KeyEvent{Kind: KeyRight, Phase: phase, Proto: proto}, true
	case 'A':
		return KeyEvent{Kind: KeyUp, Phase: phase, Proto: proto}, true
	case 'B':
		return KeyEvent{Kind: KeyDown, Phase: phase, Proto: proto}, true
	default:
		return KeyEvent{}, false
	}
}

func mapRune(r rune, phase KeyPhase, proto InputProto) (KeyEvent, bool) {
	switch r {
	case 0x03, 'q', 'Q': // Ctrl+C or Q
		return KeyEvent{Kind: KeyQuit, Phase: phase, Proto: proto}, true
	case 'a', 'A', 'h', 'H':
		return KeyEvent{Kind: KeyLeft, Phase: phase, Proto: proto}, true
	case 'd', 'D', 'l', 'L':
		return KeyEvent{Kind: KeyRight, Phase: phase, Proto: proto}, true
	case 'w', 'W', 'k', 'K':
		return KeyEvent{Kind: KeyUp, Phase: phase, Proto: proto}, true
	case 's', 'S', 'j', 'J':
		return KeyEvent{Kind: KeyDown, Phase: phase, Proto: proto}, true
	case ' ', 'z', 'Z', 'x', 'X':
		return KeyEvent{Kind: KeyFire, Phase: phase, Proto: proto}, true
	case '\r', '\n':
		return KeyEvent{Kind: KeyEnter, Phase: phase, Proto: proto}, true
	case 'p', 'P':
		return KeyEvent{Kind: KeyPause, Phase: phase, Proto: proto}, true
	case 'f', 'F':
		return KeyEvent{Kind: KeyAutoFire, Phase: phase, Proto: proto}, true
	case 'm', 'M':
		return KeyEvent{Kind: KeyMute, Phase: phase, Proto: proto}, true
	case 'g', 'G':
		return KeyEvent{Kind: KeyUpdate, Phase: phase, Proto: proto}, true
	case 'r', 'R':
		return KeyEvent{Kind: KeyRestart, Phase: phase, Proto: proto}, true
	default:
		return KeyEvent{}, false
	}
}
