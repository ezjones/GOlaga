package main

import (
	"testing"
	"time"

	"github.com/ezjones/GOlaga/internal/screen"
)

func TestParseKeysLegacyKittyAndWin32(t *testing.T) {
	// Legacy left arrow, space, Kitty release for 'a' (97) & right arrow, Ctrl+C in Kitty,
	// plus Win32 Input Mode: Left down, Left repeat, Left up, Space down, Space up, FocusOut.
	raw := []byte("\x1b[D \x1b[97;1:3u\x1b[1;1:3C\x1b[99;5:1u\x1b[37;75;0;1;0;1_\x1b[37;75;0;1;0;1_\x1b[37;75;0;0;0;1_\x1b[32;57;32;1;0;1_\x1b[32;57;32;0;0;1_\x1b[O")
	events, rem := parseKeys(raw)
	if len(rem) != 0 {
		t.Fatalf("expected no remainder, got %q", rem)
	}
	want := []KeyEvent{
		{Kind: KeyLeft, Phase: PhasePress, Proto: ProtoLegacy},
		{Kind: KeyFire, Phase: PhasePress, Proto: ProtoLegacy},
		{Kind: KeyLeft, Phase: PhaseRelease, Proto: ProtoKitty},
		{Kind: KeyRight, Phase: PhaseRelease, Proto: ProtoKitty},
		{Kind: KeyQuit, Phase: PhasePress, Proto: ProtoKitty},
		{Kind: KeyLeft, Phase: PhasePress, Proto: ProtoWin32},
		{Kind: KeyLeft, Phase: PhaseRepeat, Proto: ProtoWin32},
		{Kind: KeyLeft, Phase: PhaseRelease, Proto: ProtoWin32},
		{Kind: KeyFire, Phase: PhasePress, Proto: ProtoWin32},
		{Kind: KeyFire, Phase: PhaseRelease, Proto: ProtoWin32},
		{Kind: KeyNone, Phase: PhaseFocusOut, Proto: ProtoLegacy},
	}
	if len(events) != len(want) {
		t.Fatalf("got %d events (%+v), want %d (%+v)", len(events), events, len(want), want)
	}
	for i := range want {
		if events[i].Kind != want[i].Kind || events[i].Phase != want[i].Phase || events[i].Proto != want[i].Proto {
			t.Errorf("event[%d] = %+v, want %+v", i, events[i], want[i])
		}
	}
}

func TestParseKeysPartialEscape(t *testing.T) {
	events, rem := parseKeys([]byte("a\x1b[1;1:"))
	if len(events) != 1 || events[0].Kind != KeyLeft {
		t.Fatalf("unexpected events: %+v", events)
	}
	if string(rem) != "\x1b[1;1:" {
		t.Fatalf("unexpected remainder: %q", rem)
	}

	// Trailing bare ESC must NOT immediately emit KeyQuit until flushEsc=true.
	events, rem = parseKeys([]byte("\x1b"))
	if len(events) != 0 || string(rem) != "\x1b" {
		t.Fatalf("trailing bare ESC should wait, got events=%+v rem=%q", events, rem)
	}

	// SGR mouse move and click/release
	events, rem = parseKeys([]byte("\x1b[<35;25;10M\x1b[<0;25;10M\x1b[<0;25;10m"))
	if len(rem) != 0 || len(events) != 3 {
		t.Fatalf("expected 3 mouse events, got %d (%+v)", len(events), events)
	}
	if events[0].Kind != KeyMouseMove || events[0].MouseX != 24 {
		t.Errorf("unexpected mouse move: %+v", events[0])
	}
	if events[1].Kind != KeyMouseFire || events[1].Phase != PhasePress {
		t.Errorf("unexpected mouse press: %+v", events[1])
	}
	if events[2].Kind != KeyMouseFire || events[2].Phase != PhaseRelease {
		t.Errorf("unexpected mouse release: %+v", events[2])
	}
}

func TestInputStateSOCDAndLegacyStep(t *testing.T) {
	now := time.Unix(1700000000, 0)
	vp := viewport{x: 10, y: 2, w: 68, h: 36}

	// Legacy mode: initial press glides smoothly and stops cleanly after tap window;
	// holding into OS key-repeat cruises steadily and stops cleanly when released.
	var leg InputState
	leg.Apply(KeyEvent{Kind: KeyRight, Phase: PhasePress, Proto: ProtoLegacy}, now)
	x := 34.0
	for i := 0; i < 20; i++ { // ~333ms (> 260ms tap window)
		now = now.Add(tickDur)
		x = leg.MovePlayer(x, 1.0/60.0, playerSpeed, vp, now)
	}
	if x <= 38.0 || x > 43.0 {
		t.Fatalf("expected smooth tap glide right from 34, got %v", x)
	}
	// Further ticks without input must keep ship completely still (never stuck!).
	now = now.Add(tickDur)
	x2 := leg.MovePlayer(x, 1.0/60.0, playerSpeed, vp, now)
	if x2 != x {
		t.Fatalf("ship kept sliding after glide finished: %v -> %v", x, x2)
	}

	// Simulate OS repeat stream (every 33ms after a 250ms delay): must cruise smoothly with no stop.
	now = now.Add(time.Second)
	leg.Apply(KeyEvent{Kind: KeyRight, Phase: PhasePress, Proto: ProtoLegacy}, now)
	curX := 34.0
	for i := 1; i <= 15; i++ { // 250ms
		now = now.Add(tickDur)
		prevX := curX
		curX = leg.MovePlayer(curX, 1.0/60.0, playerSpeed, vp, now)
		if curX <= prevX {
			t.Fatalf("ship stalled during initial 250ms window at tick %d", i)
		}
	}
	// First OS repeat arrives at 500ms (even after the 260ms tap glide expired) -> switches to continuous cruise.
	now = now.Add(250 * time.Millisecond)
	leg.MovePlayer(curX, 1.0/60.0, playerSpeed, vp, now) // let tap glide expire first
	leg.Apply(KeyEvent{Kind: KeyRight, Phase: PhasePress, Proto: ProtoLegacy}, now)
	if !leg.legacyRepeating {
		t.Fatal("expected legacyRepeating to activate on first OS repeat at 500ms")
	}

	// Spec-compliant Kitty terminal that omits :1 on press (ESC[D) but emits :3 on release (ESC[1;1:3D):
	// once a release is observed for that key, subsequent presses without :1 are treated as exact immediately.
	var omitted InputState
	omitted.Apply(KeyEvent{Kind: KeyLeft, Phase: PhasePress, Proto: ProtoLegacy}, now)
	omitted.Apply(KeyEvent{Kind: KeyLeft, Phase: PhaseRelease, Proto: ProtoKitty, HasEventType: true}, now.Add(50*time.Millisecond))
	omitted.Apply(KeyEvent{Kind: KeyLeft, Phase: PhasePress, Proto: ProtoLegacy}, now.Add(100*time.Millisecond))
	if got := omitted.ExactMoveDir(); got != -1 {
		t.Fatalf("expected exact -1 after release was observed for KeyLeft, got %v", got)
	}
	omitted.Apply(KeyEvent{Kind: KeyLeft, Phase: PhaseRelease, Proto: ProtoKitty, HasEventType: true}, now.Add(150*time.Millisecond))
	if got := omitted.ExactMoveDir(); got != 0 {
		t.Fatalf("expected 0 after release, got %v", got)
	}

	// Mixed Kitty terminal (arrows send ;1:1/:3 event types, printable keys like 'z' send ESC[122u without event types):
	// - First arrow press MUST move continuously immediately (no 500ms key-repeat freeze!)
	// - Releasing arrow MUST stop immediately
	// - Pressing 'z' without release event MUST fire once and NEVER stick firing non-stop!
	mixedEvs, rem := parseKeys([]byte("\x1b[1;1:1D\x1b[122u\x1b[1;1:3D"))
	if len(rem) != 0 || len(mixedEvs) != 3 {
		t.Fatalf("expected 3 mixed Kitty events, got %d (%+v)", len(mixedEvs), mixedEvs)
	}
	if !mixedEvs[0].HasEventType || mixedEvs[1].HasEventType || !mixedEvs[2].HasEventType {
		t.Fatalf("unexpected HasEventType flags: %+v", mixedEvs)
	}
	var mixed InputState
	mixed.Apply(mixedEvs[0], now) // LEFT PRESS (;1:1)
	if got := mixed.ExactMoveDir(); got != -1 {
		t.Fatalf("expected immediate exact move -1 on first ESC[1;1:1D, got %v", got)
	}
	mixed.Apply(mixedEvs[1], now) // FIRE PRESS (ESC[122u, no event type)
	if !mixed.Firing(now) {
		t.Fatal("expected initial shot from ESC[122u")
	}
	// After 150ms (> fbFireHoldDur), firing MUST stop automatically (never stuck!).
	if mixed.Firing(now.Add(150 * time.Millisecond)) {
		t.Fatal("ESC[122u without event type must NOT stick firing non-stop")
	}
	// Meanwhile LEFT must STILL be held smoothly until ESC[1;1:3D arrives!
	if got := mixed.ExactMoveDir(); got != -1 {
		t.Fatalf("expected LEFT still active while firing, got %v", got)
	}
	mixed.Apply(mixedEvs[2], now.Add(200*time.Millisecond)) // LEFT RELEASE (;1:3)
	if got := mixed.ExactMoveDir(); got != 0 {
		t.Fatalf("expected 0 after LEFT release, got %v", got)
	}

	// SOCD last-key-wins when BOTH Left and Right are held with event types!
	var socd InputState
	socd.Apply(KeyEvent{Kind: KeyLeft, Phase: PhasePress, Proto: ProtoKitty, HasEventType: true}, now)
	if got := socd.ExactMoveDir(); got != -1 {
		t.Fatalf("expected -1, got %v", got)
	}
	// Press Right while still holding Left -> MUST move Right (+1), never freeze at 0!
	socd.Apply(KeyEvent{Kind: KeyRight, Phase: PhasePress, Proto: ProtoKitty, HasEventType: true}, now)
	if got := socd.ExactMoveDir(); got != 1 {
		t.Fatalf("expected SOCD last-key-wins +1 while holding both, got %v", got)
	}
	// Release Right while still holding Left -> smoothly resume Left (-1)!
	socd.Apply(KeyEvent{Kind: KeyRight, Phase: PhaseRelease, Proto: ProtoKitty, HasEventType: true}, now)
	if got := socd.ExactMoveDir(); got != -1 {
		t.Fatalf("expected resume Left -1 after releasing Right, got %v", got)
	}
	socd.Apply(KeyEvent{Kind: KeyLeft, Phase: PhaseRelease, Proto: ProtoKitty, HasEventType: true}, now)
	if got := socd.ExactMoveDir(); got != 0 {
		t.Fatalf("expected 0 after releasing both, got %v", got)
	}
}

func TestGameSimulationAndBossTwoHits(t *testing.T) {
	g := NewGame(42)
	var in InputState
	now := time.Now()

	if g.mode != modeTitle {
		t.Fatalf("expected title mode, got %v", g.mode)
	}
	g.HandleEvent(KeyEvent{Kind: KeyEnter, Phase: PhasePress}, &in, now)
	if g.mode != modeStageIntro {
		t.Fatalf("expected stage intro, got %v", g.mode)
	}

	// Advance past stage intro and let enemies enter formation.
	for i := 0; i < 450; i++ {
		now = now.Add(tickDur)
		g.Step(1.0/60.0, &in, now)
	}
	if g.mode != modePlaying {
		t.Fatalf("expected playing mode, got %v", g.mode)
	}
	if len(g.enemies) == 0 {
		t.Fatal("expected active enemies")
	}

	// Verify Boss takes 2 hits to destroy and increments score.
	bossIdx := -1
	for i := range g.enemies {
		if g.enemies[i].kind == kindBoss {
			bossIdx = i
			break
		}
	}
	if bossIdx < 0 {
		t.Fatal("expected at least one boss")
	}
	bx, by := g.enemies[bossIdx].x, g.enemies[bossIdx].y
	g.bullets = append(g.bullets, bullet{x: bx, y: by, vy: playerBulletV, player: true})
	g.checkCollisions()
	if g.enemies[bossIdx].hp != 1 {
		t.Fatalf("expected boss HP to drop to 1 after first hit, got %d", g.enemies[bossIdx].hp)
	}

	g.bullets = append(g.bullets, bullet{x: bx, y: by, vy: playerBulletV, player: true})
	g.checkCollisions()
	if g.score < 400 {
		t.Fatalf("expected at least 400 points for boss kill, got %d", g.score)
	}
}

func TestRenderAllModesAndSizes(t *testing.T) {
	styles := screen.NewStyles()
	r := NewRenderer(styles)
	g := NewGame(7)
	var in InputState
	now := time.Now()

	sizes := [][2]int{{80, 24}, {120, 40}, {200, 55}, {30, 12}}
	for _, sz := range sizes {
		f1 := screen.NewFrame(styles, sz[0], sz[1])
		r.Render(f1, g)
		diff := screen.Diff(nil, f1)
		if len(diff) == 0 {
			t.Fatalf("expected non-empty ANSI output for %dx%d", sz[0], sz[1])
		}
	}

	// Step into active play and verify incremental diff is much smaller than full frame.
	g.StartNewGame()
	for i := 0; i < 200; i++ {
		now = now.Add(tickDur)
		g.Step(1.0/60.0, &in, now)
	}
	fPrev := screen.NewFrame(styles, 120, 40)
	r.Render(fPrev, g)
	fullBytes := len(screen.Diff(nil, fPrev))

	now = now.Add(tickDur)
	g.Step(1.0/60.0, &in, now)
	fNext := screen.NewFrame(styles, 120, 40)
	r.Render(fNext, g)
	deltaBytes := len(screen.Diff(fPrev, fNext))

	if deltaBytes == 0 {
		t.Fatal("expected non-zero delta between animated frames")
	}
	if deltaBytes >= fullBytes {
		t.Fatalf("expected incremental diff (%d B) < full frame (%d B)", deltaBytes, fullBytes)
	}
}
