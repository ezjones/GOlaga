package main

import (
	"fmt"
	"math"

	"github.com/ezjones/GOlaga/internal/screen"
)

// Renderer paints a Game onto a screen.Frame using interned true-color
// styles and a 2x4 Braille sub-pixel FX layer.
type Renderer struct {
	styles  *screen.Styles
	pal     palette
	braille brailleCanvas
}

func NewRenderer(styles *screen.Styles) *Renderer {
	return &Renderer{
		styles: styles,
		pal:    newPalette(styles),
	}
}

type viewport struct {
	x, y int // top-left of inner playfield
	w, h int // inner playfield size in cells
}

func computeViewport(sw, sh int) viewport {
	// Reserve 2 rows at top (HUD + border) and 2 rows at bottom (border + controls).
	availH := sh - 4
	if availH < 12 {
		availH = max(1, sh-2)
	}
	availW := sw - 2
	if availW < 20 {
		availW = max(1, sw)
	}

	// Keep an authentic arcade aspect ratio even on ultrawide terminals.
	idealW := int(math.Round(float64(availH) * 2.05))
	if idealW < 64 {
		idealW = 64
	}
	vw := min(availW, idealW)
	vh := availH

	vx := (sw - vw) / 2
	vy := (sh-vh)/2
	if vy < 2 {
		vy = 2
	}
	if vy+vh+2 > sh {
		vh = max(1, sh-vy-2)
	}
	return viewport{x: vx, y: vy, w: vw, h: vh}
}

func (v viewport) toCell(wx, wy float64) (float64, float64) {
	sx := float64(v.x) + (wx/worldW)*float64(v.w-1)
	sy := float64(v.y) + (wy/worldH)*float64(v.h-1)
	return sx, sy
}

// Render paints the full frame.
func (r *Renderer) Render(f *screen.Frame, g *Game) {
	w, h := f.W, f.H
	if w < 10 || h < 8 {
		r.drawText(f, 0, 0, "Terminal too small", r.pal.boldRed)
		return
	}

	vp := computeViewport(w, h)

	// Subtle screen shake offset on big explosions/hits
	shakeX, shakeY := 0, 0
	if g.screenShake > 0.05 {
		amp := g.screenShake * 1.4
		shakeX = int(math.Round(math.Sin(g.clock*68) * amp))
		shakeY = int(math.Round(math.Cos(g.clock*54) * amp * 0.5))
	}
	svp := viewport{x: vp.x + shakeX, y: vp.y + shakeY, w: vp.w, h: vp.h}

	// 1. Background parallax starfield across full terminal
	r.drawStars(f, g)

	// 2. Braille sub-pixel FX layer (trails, tractor beam, shockwaves, particles)
	r.braille.Reset(w, h)
	if g.mode != modeTitle {
		r.drawTrails(g, svp)
		r.drawTractorBeams(g, svp)
		r.drawParticles(g, svp)
		r.braille.Flush(f)
	}

	// 3. Playfield border & HUD
	r.drawBorder(f, vp)
	r.drawTopHUD(f, g, vp)
	r.drawBottomHUD(f, g, vp)

	// 4. Mode-specific content
	if g.mode == modeTitle {
		r.drawTitleScreen(f, g, vp)
		return
	}

	r.drawEnemies(f, g, svp)
	r.drawBullets(f, g, svp)
	r.drawPlayer(f, g, svp)
	r.drawPopups(f, g, svp)

	switch g.mode {
	case modeStageIntro:
		r.drawStageIntro(f, g, vp)
	case modePaused:
		r.drawPaused(f, vp)
	case modeGameOver:
		r.drawGameOver(f, g, vp)
	}
}

func (r *Renderer) drawStars(f *screen.Frame, g *Game) {
	for _, s := range g.stars {
		x := int(s.x * float64(f.W))
		y := int(s.y * float64(f.H))
		twinkle := math.Sin(g.clock*3.4 + s.phase)
		if twinkle < -0.65 {
			continue
		}
		var ch rune
		var st screen.Style
		switch s.layer {
		case 0:
			ch = '·'
			st = r.pal.darkSlate
		case 1:
			ch = '.'
			if twinkle > 0.55 {
				st = r.pal.gray
			} else {
				st = r.pal.dimGray
			}
		default:
			if twinkle > 0.6 {
				ch = '✦'
				st = r.pal.brightCyan
			} else if twinkle > 0.0 {
				ch = '+'
				st = r.pal.blue
			} else {
				ch = '·'
				st = r.pal.dimCyan
			}
		}
		f.Set(x, y, ch, st)
	}
}

func (r *Renderer) drawTrails(g *Game, vp viewport) {
	for i := range g.enemies {
		e := &g.enemies[i]
		if e.trailLen < 2 {
			continue
		}
		st := r.pal.dimCyan
		switch e.kind {
		case kindBee:
			st = r.pal.gold
		case kindButterfly:
			st = r.pal.red
		case kindBoss:
			st = r.pal.cyan
		}
		for k := 0; k < e.trailLen-1; k++ {
			x0, y0 := vp.toCell(e.trail[k].x, e.trail[k].y)
			x1, y1 := vp.toCell(e.trail[k+1].x, e.trail[k+1].y)
			r.braille.LineCell(x0, y0, x1, y1, st, 2)
		}
	}
}

func (r *Renderer) drawTractorBeams(g *Game, vp viewport) {
	for i := range g.enemies {
		e := &g.enemies[i]
		if e.state != stateBeaming || !e.beamActive {
			continue
		}
		// Shimmering expanding Braille cone descending from the hovering Boss.
		openFrac := math.Min(1.0, (2.6-e.beamTimer)/0.45)
		if e.beamTimer < 0.35 {
			openFrac = math.Max(0, e.beamTimer/0.35)
		}
		topX, topY := vp.toCell(e.x, e.y+1.2)
		_, botY := vp.toCell(e.x, playerY+1.5)
		beamH := (botY - topY) * openFrac
		if beamH < 1 {
			continue
		}
		halfBottom := 6.5 * (float64(vp.w) / worldW)

		// Left and right glowing cone edges
		r.braille.LineCell(topX-1, topY, topX-halfBottom*openFrac, topY+beamH, r.pal.brightCyan, 4)
		r.braille.LineCell(topX+1, topY, topX+halfBottom*openFrac, topY+beamH, r.pal.brightCyan, 4)

		// Cascading tractor rings moving downward
		const rings = 9
		scroll := math.Mod(g.clock*3.2, 1.0)
		for k := 0; k < rings; k++ {
			frac := (float64(k) + scroll) / float64(rings)
			if frac > openFrac {
				continue
			}
			ry := topY + (botY-topY)*frac
			hw := 1.0 + halfBottom*frac
			st := r.pal.cyan
			if (k+int(g.clock*10))%2 == 0 {
				st = r.pal.magenta
			}
			r.braille.LineCell(topX-hw, ry, topX+hw, ry, st, 5)
		}
	}
}

func (r *Renderer) drawParticles(g *Game, vp viewport) {
	for _, w := range g.waves {
		cx, cy := vp.toCell(w.x, w.y)
		r.braille.CircleCell(cx, cy, w.radius, r.tagStyle(w.colorTag), 3)
	}
	for _, p := range g.particles {
		cx, cy := vp.toCell(p.x, p.y)
		st := r.tagStyle(p.colorTag)
		if p.life < p.maxLife*0.35 {
			st = r.pal.red
		}
		r.braille.DotCell(cx, cy, st, 6)
	}
}

func (r *Renderer) drawEnemies(f *screen.Frame, g *Game, vp viewport) {
	anim := int(g.clock*5.0) % 2
	for i := range g.enemies {
		e := &g.enemies[i]
		if e.state == stateWaiting {
			continue
		}
		sx, sy := vp.toCell(e.x, e.y)
		cx, cy := int(math.Round(sx)), int(math.Round(sy))
		if cy < vp.y || cy >= vp.y+vp.h || cx < vp.x || cx >= vp.x+vp.w {
			continue
		}

		var sp sprite
		switch e.kind {
		case kindBee:
			sp = spriteBee[anim]
		case kindButterfly:
			sp = spriteButterfly[anim]
		case kindBoss:
			if e.hp >= 2 {
				sp = spriteBossGreen[anim]
			} else {
				sp = spriteBossBlue[anim]
			}
		}
		drawSprite(f, r.pal, sp, cx, cy)

		if e.hasCaptured {
			drawSprite(f, r.pal, spriteCaptured, cx, cy-2)
		}
	}
}

func (r *Renderer) drawBullets(f *screen.Frame, g *Game, vp viewport) {
	for _, b := range g.bullets {
		sx, sy := vp.toCell(b.x, b.y)
		cx, cy := int(math.Round(sx)), int(math.Round(sy))
		if cx < vp.x || cx >= vp.x+vp.w || cy < vp.y || cy >= vp.y+vp.h {
			continue
		}
		if b.player {
			f.Set(cx, cy, '┃', r.pal.boldCyan)
			if cy+1 < vp.y+vp.h {
				f.Set(cx, cy+1, '│', r.pal.blue)
			}
		} else {
			ch := '◆'
			st := r.pal.boldRed
			if int(g.clock*14)%2 == 0 {
				ch = '●'
				st = r.pal.orange
			}
			f.Set(cx, cy, ch, st)
		}
	}
}

func (r *Renderer) drawPlayer(f *screen.Frame, g *Game, vp viewport) {
	thruster := int(g.clock*18) % 2

	if g.capturing.active {
		sx, sy := vp.toCell(g.capturing.x, g.capturing.y)
		drawSprite(f, r.pal, spriteCaptured, int(math.Round(sx)), int(math.Round(sy)))
	}

	if g.rescuing.active {
		sx, sy := vp.toCell(g.rescuing.x, g.rescuing.y)
		drawSprite(f, r.pal, spritePlayer[thruster], int(math.Round(sx)), int(math.Round(sy)))
	}

	if !g.playerAlive {
		return
	}
	if g.invulnTimer > 0 && int(g.clock*14)%2 == 0 {
		return
	}

	if g.dualFighter {
		lx, ly := vp.toCell(g.playerX-dualHalfGap, playerY)
		rx, ry := vp.toCell(g.playerX+dualHalfGap, playerY)
		drawSprite(f, r.pal, spritePlayer[thruster], int(math.Round(lx)), int(math.Round(ly)))
		drawSprite(f, r.pal, spritePlayer[thruster], int(math.Round(rx)), int(math.Round(ry)))
	} else {
		px, py := vp.toCell(g.playerX, playerY)
		drawSprite(f, r.pal, spritePlayer[thruster], int(math.Round(px)), int(math.Round(py)))
	}
}

func (r *Renderer) drawPopups(f *screen.Frame, g *Game, vp viewport) {
	for _, p := range g.popups {
		sx, sy := vp.toCell(p.x, p.y)
		cx := int(math.Round(sx)) - len(p.text)/2
		cy := int(math.Round(sy))
		r.drawText(f, cx, cy, p.text, r.tagStyle(p.colorTag))
	}
}

func (r *Renderer) drawBorder(f *screen.Frame, vp viewport) {
	x0, y0 := vp.x-1, vp.y-1
	x1, y1 := vp.x+vp.w, vp.y+vp.h
	st := r.pal.deepBlue

	f.Set(x0, y0, '┌', st)
	f.Set(x1, y0, '┐', st)
	f.Set(x0, y1, '└', st)
	f.Set(x1, y1, '┘', st)
	for x := x0 + 1; x < x1; x++ {
		f.Set(x, y0, '─', st)
		f.Set(x, y1, '─', st)
	}
	for y := y0 + 1; y < y1; y++ {
		f.Set(x0, y, '│', st)
		f.Set(x1, y, '│', st)
	}
}

func (r *Renderer) drawTopHUD(f *screen.Frame, g *Game, vp viewport) {
	y := vp.y - 2
	if y < 0 {
		return
	}
	left := fmt.Sprintf("1UP %06d", g.score)
	r.drawText(f, vp.x, y, "1UP ", r.pal.boldRed)
	r.drawText(f, vp.x+4, y, fmt.Sprintf("%06d", g.score), r.pal.boldWhite)

	hiLabel := fmt.Sprintf("HIGH %06d", g.highScore)
	hiX := vp.x + (vp.w-len(hiLabel))/2
	if hiX > vp.x+len(left)+1 {
		r.drawText(f, hiX, y, "HIGH ", r.pal.boldYellow)
		r.drawText(f, hiX+5, y, fmt.Sprintf("%06d", g.highScore), r.pal.boldWhite)
	}

	stageNum := g.stage
	if stageNum < 1 {
		stageNum = 1
	}
	flags := ""
	for i := 0; i < min(stageNum, 5); i++ {
		flags += "⚑"
	}
	stageText := fmt.Sprintf("STAGE %d %s", stageNum, flags)
	rx := vp.x + vp.w - runeLen(stageText)
	if rx > hiX+len(hiLabel)+1 {
		r.drawText(f, rx, y, stageText, r.pal.boldCyan)
	}
}

func (r *Renderer) drawBottomHUD(f *screen.Frame, g *Game, vp viewport) {
	y := vp.y + vp.h + 1
	if y >= f.H {
		return
	}

	// Lives icons on the left
	x := vp.x
	r.drawText(f, x, y, "SHIPS ", r.pal.gray)
	x += 6
	for i := 0; i < max(0, g.lives); i++ {
		f.Set(x, y, '▲', r.pal.boldWhite)
		x += 2
	}
	if g.dualFighter {
		r.drawText(f, x+1, y, "DUAL", r.pal.boldCyan)
	}

	// Auto-fire, sound, input mode & controls on the right
	type hudSeg struct {
		text string
		st   screen.Style
	}
	protoTag := "[" + g.inputProto.String() + "]"
	protoStyle := r.pal.dimGray
	if g.inputProto != ProtoLegacy {
		protoStyle = r.pal.cyan
	}
	autoLabel := "AUTO:OFF"
	autoStyle := r.pal.dimGray
	if g.autoFire {
		autoLabel = "AUTO:ON"
		autoStyle = r.pal.boldGreen
	}
	sfxLabel := "SFX:ON"
	sfxStyle := r.pal.boldGreen
	if g.SoundMuted() {
		sfxLabel = "SFX:OFF"
		sfxStyle = r.pal.dimGray
	}

	fullSegs := []hudSeg{
		{protoTag, protoStyle},
		{" [←/→/MOUSE] MOVE  [SPACE/Z/CLICK] FIRE  [F] ", r.pal.dimGray},
		{autoLabel, autoStyle},
		{"  [M] ", r.pal.dimGray},
		{sfxLabel, sfxStyle},
		{"  [P] PAUSE  [Q] QUIT", r.pal.dimGray},
	}
	compactSegs := []hudSeg{
		{protoTag, protoStyle},
		{" [←/→] [Z/SPC] [F]", r.pal.dimGray},
		{autoLabel, autoStyle},
		{" [M]", r.pal.dimGray},
		{sfxLabel, sfxStyle},
		{" [P] [Q]", r.pal.dimGray},
	}
	tinySegs := []hudSeg{
		{protoTag, protoStyle},
		{" [Z/SPC] [F]", r.pal.dimGray},
		{"AUTO", autoStyle},
		{" [M]", r.pal.dimGray},
		{"SFX", sfxStyle},
		{" [P][Q]", r.pal.dimGray},
	}

	segsWidth := func(segs []hudSeg) int {
		total := 0
		for _, s := range segs {
			total += runeLen(s.text)
		}
		return total
	}

	minX := x + 1
	if g.dualFighter {
		minX = x + 6
	}
	availRight := (vp.x + vp.w) - minX

	segs := fullSegs
	if segsWidth(segs) > availRight {
		segs = compactSegs
	}
	if segsWidth(segs) > availRight {
		segs = tinySegs
	}
	totalW := segsWidth(segs)
	cx := vp.x + vp.w - totalW
	if cx >= minX {
		for _, s := range segs {
			r.drawText(f, cx, y, s.text, s.st)
			cx += runeLen(s.text)
		}
	}
}

func (r *Renderer) drawTitleScreen(f *screen.Frame, g *Game, vp viewport) {
	// Subtle live demo formation in the upper half if tall enough
	cx := vp.x + vp.w/2
	logoY := vp.y + 2

	logoColors := []screen.Style{
		r.pal.boldCyan,
		r.pal.cyan,
		r.pal.blue,
		r.pal.violet,
		r.pal.magenta,
		r.pal.boldRed,
	}
	for i, line := range titleLogo {
		x := cx - runeLen(line)/2
		r.drawText(f, x, logoY+i, line, logoColors[i%len(logoColors)])
	}

	sub := "TERMINAL ARCADE EDITION"
	if version != "" && version != "dev" {
		sub += "  " + version
	}
	r.drawText(f, cx-len(sub)/2, logoY+len(titleLogo)+1, sub, r.pal.boldYellow)

	// Score table with live animated sprites
	anim := int(g.clock*4.5) % 2
	tableY := logoY + len(titleLogo) + 4
	if tableY+9 < vp.y+vp.h {
		r.drawText(f, cx-13, tableY, "── SCORE ADVANCE TABLE ──", r.pal.gray)
		drawSprite(f, r.pal, spriteBossGreen[anim], cx-11, tableY+2)
		r.drawText(f, cx-6, tableY+2, "BOSS GALAGA    400 / 800  (2 HITS)", r.pal.green)

		drawSprite(f, r.pal, spriteButterfly[anim], cx-11, tableY+5)
		r.drawText(f, cx-6, tableY+5, "BUTTERFLY      160 / 320", r.pal.brightRed)

		drawSprite(f, r.pal, spriteBee[anim], cx-11, tableY+8)
		r.drawText(f, cx-6, tableY+8, "BEE            100 / 200", r.pal.yellow)
	}

	// Update notification banner (non-blocking check on title screen)
	promptY := vp.y + vp.h - 4
	if up := g.updater.Snapshot(); up.phase != updateIdle && up.phase != updateChecking && up.phase != updateUpToDate {
		var msg string
		var st screen.Style
		switch up.phase {
		case updateAvailable:
			msg = fmt.Sprintf("▲  UPDATE AVAILABLE: %s  —  PRESS [G] TO UPDATE", up.latest)
			st = r.pal.boldGreen
		case updateDownloading:
			spin := []rune{'⠋', '⠙', '⠹', '⠸', '⠼', '⠴', '⠦', '⠧', '⠇', '⠏'}
			ch := spin[int(g.clock*12)%len(spin)]
			msg = fmt.Sprintf("%c  %s", ch, up.message)
			st = r.pal.boldCyan
		case updateDone:
			msg = "✓  " + up.message
			st = r.pal.boldGreen
		case updateFailed:
			msg = fmt.Sprintf("✕  UPDATE FAILED: %s  ([G] RETRY)", up.message)
			st = r.pal.boldRed
		}
		if msg != "" && runeLen(msg) <= vp.w-2 {
			r.drawText(f, cx-runeLen(msg)/2, promptY-2, msg, st)
		}
	}

	// Prompt
	if int(g.clock*2.4)%2 == 0 {
		msg := "▶  PRESS ENTER, SPACE, OR Z TO LAUNCH  ◀"
		r.drawText(f, cx-runeLen(msg)/2, promptY, msg, r.pal.boldWhite)
	}
	tip := "Tip: Let a Boss tractor-beam capture your fighter, then destroy it for DUAL FIGHTER!"
	if len(tip) <= vp.w-2 {
		r.drawText(f, cx-len(tip)/2, promptY+2, tip, r.pal.dimCyan)
	}
}

func (r *Renderer) drawStageIntro(f *screen.Frame, g *Game, vp viewport) {
	cx := vp.x + vp.w/2
	cy := vp.y + vp.h/2 - 1
	if g.challenging {
		title := "★  CHALLENGING STAGE  ★"
		r.drawText(f, cx-runeLen(title)/2, cy, title, r.pal.boldYellow)
		sub := "NO ENEMY FIRE — SHOOT EVERY SQUADRON FOR 5000 BONUS"
		if len(sub) <= vp.w-2 {
			r.drawText(f, cx-len(sub)/2, cy+2, sub, r.pal.cyan)
		}
	} else {
		title := fmt.Sprintf("STAGE %d", g.stage)
		r.drawText(f, cx-len(title)/2, cy, title, r.pal.boldCyan)
		sub := "PLAYER 1 READY"
		r.drawText(f, cx-len(sub)/2, cy+2, sub, r.pal.boldYellow)
	}
}

func (r *Renderer) drawPaused(f *screen.Frame, vp viewport) {
	cx := vp.x + vp.w/2
	cy := vp.y + vp.h/2
	r.drawBox(f, cx-14, cy-2, 28, 5, r.pal.cyan)
	r.drawText(f, cx-3, cy-1, "PAUSED", r.pal.boldWhite)
	r.drawText(f, cx-11, cy+1, "[P] RESUME   [R] RESTART", r.pal.gray)
}

func (r *Renderer) drawGameOver(f *screen.Frame, g *Game, vp viewport) {
	cx := vp.x + vp.w/2
	cy := vp.y + vp.h/2

	r.drawBox(f, cx-20, cy-5, 40, 11, r.pal.red)
	r.drawText(f, cx-5, cy-4, "GAME  OVER", r.pal.boldRed)

	acc := 0.0
	if g.shotsFired > 0 {
		acc = 100.0 * float64(g.shotsHit) / float64(g.shotsFired)
	}
	lines := []struct {
		label string
		val   string
		st    screen.Style
	}{
		{"FINAL SCORE", fmt.Sprintf("%06d", g.score), r.pal.boldWhite},
		{"HIGH SCORE", fmt.Sprintf("%06d", g.highScore), r.pal.boldYellow},
		{"STAGE REACHED", fmt.Sprintf("%d", g.stage), r.pal.boldCyan},
		{"SHOTS FIRED", fmt.Sprintf("%d", g.shotsFired), r.pal.gray},
		{"NUMBER OF HITS", fmt.Sprintf("%d", g.shotsHit), r.pal.gray},
		{"HIT-MISS RATIO", fmt.Sprintf("%.1f%%", acc), r.pal.boldGreen},
	}
	for i, ln := range lines {
		r.drawText(f, cx-16, cy-2+i, ln.label, r.pal.gray)
		r.drawText(f, cx+16-len(ln.val), cy-2+i, ln.val, ln.st)
	}

	if int(g.clock*2.2)%2 == 0 {
		msg := "PRESS ENTER OR R TO PLAY AGAIN"
		r.drawText(f, cx-len(msg)/2, cy+5, msg, r.pal.boldWhite)
	}
}

func (r *Renderer) drawBox(f *screen.Frame, x, y, w, h int, border screen.Style) {
	for yy := y + 1; yy < y+h-1; yy++ {
		for xx := x + 1; xx < x+w-1; xx++ {
			f.Set(xx, yy, ' ', 0)
		}
	}
	f.Set(x, y, '╔', border)
	f.Set(x+w-1, y, '╗', border)
	f.Set(x, y+h-1, '╚', border)
	f.Set(x+w-1, y+h-1, '╝', border)
	for xx := x + 1; xx < x+w-1; xx++ {
		f.Set(xx, y, '═', border)
		f.Set(xx, y+h-1, '═', border)
	}
	for yy := y + 1; yy < y+h-1; yy++ {
		f.Set(x, yy, '║', border)
		f.Set(x+w-1, yy, '║', border)
	}
}

func (r *Renderer) drawText(f *screen.Frame, x, y int, s string, st screen.Style) {
	col := x
	for _, ch := range s {
		col += f.Set(col, y, ch, st)
	}
}

func (r *Renderer) tagStyle(tag uint8) screen.Style {
	switch tag {
	case 0:
		return r.pal.boldYellow
	case 1:
		return r.pal.orange
	case 2:
		return r.pal.boldRed
	case 3:
		return r.pal.boldCyan
	case 4:
		return r.pal.boldWhite
	case 5:
		return r.pal.boldMagenta
	case 6:
		return r.pal.boldGreen
	default:
		return r.pal.white
	}
}

func runeLen(s string) int {
	n := 0
	for range s {
		n++
	}
	return n
}
