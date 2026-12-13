package main

import (
	"fmt"
	"math"
	"math/rand"
	"time"
)

const (
	// Logical arcade world coordinates (scaled cleanly onto any terminal size).
	worldW = 68.0
	worldH = 38.0

	playerY       = worldH - 3.0
	playerSpeed   = 36.0 // world units/sec
	fireCooldown  = 0.14
	playerBulletV = -44.0
	enemyBulletV  = 21.0
	dualHalfGap   = 2.6
)

type gameMode uint8

const (
	modeTitle gameMode = iota
	modeStageIntro
	modePlaying
	modePaused
	modeGameOver
)

type enemyKind uint8

const (
	kindBee enemyKind = iota
	kindButterfly
	kindBoss
)

type enemyState uint8

const (
	stateWaiting   enemyState = iota // waiting for squadron spawn delay
	stateEntering                    // sweeping along entry curve into formation
	stateFormation                   // swaying in the main grid
	stateDiving                      // swooping down toward the player
	stateBeaming                     // boss halting mid-screen with tractor beam
	stateReturning                   // flying back down from top into formation
)

type vec2 struct {
	x, y float64
}

type trailPoint struct {
	x, y float64
}

type enemy struct {
	id           int
	kind         enemyKind
	hp           int
	state        enemyState
	x, y         float64
	homeX, homeY float64 // formation slot offset (before sway)
	spawnDelay   float64
	pathT        float64
	pathDur      float64
	p0, p1, p2   vec2 // quadratic/cubic entry or dive control points
	p3           vec2
	diveShot1    bool
	diveShot2    bool
	beamTimer    float64
	beamActive   bool
	hasCaptured  bool // holds a captured player fighter above it
	challenging  bool // flies straight through on challenging stages
	trail        [6]trailPoint
	trailLen     int
}

type bullet struct {
	x, y   float64
	vx, vy float64
	player bool
}

type particle struct {
	x, y     float64
	vx, vy   float64
	life     float64
	maxLife  float64
	colorTag uint8 // 0=yellow, 1=orange, 2=red, 3=cyan, 4=white, 5=magenta, 6=green
}

type shockwave struct {
	x, y     float64
	radius   float64
	maxRad   float64
	life     float64
	maxLife  float64
	colorTag uint8
}

type popup struct {
	x, y     float64
	text     string
	life     float64
	maxLife  float64
	colorTag uint8
}

type star struct {
	x, y  float64 // normalized 0..1 of full screen
	speed float64
	layer uint8 // 0=far, 1=mid, 2=near
	phase float64
}

// rescuedShip animates a freed fighter spinning down to dock beside the player.
type rescuedShip struct {
	active bool
	x, y   float64
	t      float64
}

// capturedAnim animates the player's ship being pulled up into a Boss tractor beam.
type capturedAnim struct {
	active bool
	bossID int
	x, y   float64
	t      float64
}

// Game holds all mutable state for the Galaga prototype.
type Game struct {
	rng  *rand.Rand
	mode gameMode

	clock     float64
	modeTimer float64

	score        int
	highScore    int
	nextLifeAt   int
	stage        int
	lives        int
	shotsFired   int
	shotsHit     int
	combo        int
	comboTimer   float64
	autoFire     bool
	autoFireUser bool // true once player manually toggled F
	inputProto   InputProto
	lastVP       viewport
	screenShake  float64
	challenging  bool
	chalTotal    int
	chalKilled   int
	stageCleared bool

	// Player state
	playerX      float64
	playerAlive  bool
	respawnTimer float64
	invulnTimer  float64
	fireTimer    float64
	dualFighter  bool
	capturing    capturedAnim
	rescuing     rescuedShip

	// Entities
	nextEnemyID int
	enemies     []enemy
	bullets     []bullet
	particles   []particle
	waves       []shockwave
	popups      []popup
	stars       []star

	// Formation pacing
	diveTimer  float64
	entryDone  bool
	formationT float64
	sound      *SoundEngine
	updater    *Updater
	quit       bool
}

func (g *Game) playSfx(fx SoundEffect) {
	if g.sound != nil {
		g.sound.Play(fx)
	}
}

func (g *Game) SoundMuted() bool {
	if g.sound == nil {
		return false
	}
	return g.sound.Muted()
}

func NewGame(seed int64) *Game {
	rng := rand.New(rand.NewSource(seed))
	g := &Game{
		rng:        rng,
		mode:       modeTitle,
		highScore:  15000,
		nextLifeAt: 20000,
		autoFire:   false,
		playerX:    worldW / 2,
		playerAlive: true,
	}
	g.initStars(95)
	g.spawnTitleDemo()
	return g
}

func (g *Game) initStars(count int) {
	g.stars = make([]star, count)
	for i := range g.stars {
		layer := uint8(0)
		speed := 0.045
		if i%5 == 0 {
			layer = 2
			speed = 0.19
		} else if i%2 == 0 {
			layer = 1
			speed = 0.10
		}
		g.stars[i] = star{
			x:     g.rng.Float64(),
			y:     g.rng.Float64(),
			speed: speed,
			layer: layer,
			phase: g.rng.Float64() * 2 * math.Pi,
		}
	}
}

func (g *Game) spawnTitleDemo() {
	g.enemies = g.enemies[:0]
	for i := 0; i < 4; i++ {
		g.enemies = append(g.enemies, enemy{
			id:    i + 1,
			kind:  kindBoss,
			hp:    2,
			state: stateFormation,
			homeX: worldW/2 + (float64(i)-1.5)*9,
			homeY: 9,
		})
	}
	for i := 0; i < 6; i++ {
		g.enemies = append(g.enemies, enemy{
			id:    10 + i,
			kind:  kindButterfly,
			hp:    1,
			state: stateFormation,
			homeX: worldW/2 + (float64(i)-2.5)*7.5,
			homeY: 13,
		})
	}
	for i := 0; i < 8; i++ {
		g.enemies = append(g.enemies, enemy{
			id:    20 + i,
			kind:  kindBee,
			hp:    1,
			state: stateFormation,
			homeX: worldW/2 + (float64(i)-3.5)*6.2,
			homeY: 16.5,
		})
	}
}

func (g *Game) StartNewGame() {
	g.score = 0
	g.nextLifeAt = 20000
	g.stage = 1
	g.lives = 3
	g.shotsFired = 0
	g.shotsHit = 0
	g.combo = 0
	g.comboTimer = 0
	g.playerX = worldW / 2
	g.playerAlive = true
	g.respawnTimer = 0
	g.invulnTimer = 1.5
	g.fireTimer = 0
	g.dualFighter = false
	g.capturing = capturedAnim{}
	g.rescuing = rescuedShip{}
	g.bullets = g.bullets[:0]
	g.particles = g.particles[:0]
	g.waves = g.waves[:0]
	g.popups = g.popups[:0]
	g.beginStage(1)
}

func (g *Game) beginStage(stage int) {
	g.stage = stage
	g.mode = modeStageIntro
	g.modeTimer = 1.7
	g.challenging = stage%3 == 0
	g.stageCleared = false
	g.bullets = g.bullets[:0]
	g.enemies = g.enemies[:0]
	g.diveTimer = 1.2
	g.entryDone = false
	g.formationT = 0
	g.chalTotal = 0
	g.chalKilled = 0

	if g.challenging {
		g.spawnChallengingStage()
		g.playSfx(SfxChallengingStart)
	} else {
		g.spawnRegularStage()
		g.playSfx(SfxStageStart)
	}
}

func (g *Game) spawnRegularStage() {
	// Classic 4-row Galaga formation:
	// Row 0: 4 Boss Galagas
	// Row 1: 8 Butterflies
	// Row 2: 10 Bees
	// Row 3: 10 Bees (8 on stage 1 so wave 1 feels breezy)
	row3Count := 10
	if g.stage == 1 {
		row3Count = 8
	}

	type slot struct {
		kind  enemyKind
		homeX float64
		homeY float64
		squad int
	}
	var slots []slot
	for i := 0; i < 4; i++ {
		slots = append(slots, slot{
			kind:  kindBoss,
			homeX: worldW/2 + (float64(i)-1.5)*9.0,
			homeY: 5.5,
			squad: 0,
		})
	}
	for i := 0; i < 8; i++ {
		slots = append(slots, slot{
			kind:  kindButterfly,
			homeX: worldW/2 + (float64(i)-3.5)*6.4,
			homeY: 9.0,
			squad: 1 + (i % 2),
		})
	}
	for i := 0; i < 10; i++ {
		slots = append(slots, slot{
			kind:  kindBee,
			homeX: worldW/2 + (float64(i)-4.5)*5.4,
			homeY: 12.2,
			squad: 2 + (i % 2),
		})
	}
	for i := 0; i < row3Count; i++ {
		slots = append(slots, slot{
			kind:  kindBee,
			homeX: worldW/2 + (float64(i)-float64(row3Count-1)/2.0)*5.4,
			homeY: 15.2,
			squad: 3,
		})
	}

	squadIdx := [4]int{}
	for _, s := range slots {
		idx := squadIdx[s.squad]
		squadIdx[s.squad]++
		g.nextEnemyID++
		hp := 1
		if s.kind == kindBoss {
			hp = 2
		}
		var p0, p1, p2 vec2
		switch s.squad {
		case 0: // Top-center swoop curving left-right
			side := -1.0
			if idx%2 == 1 {
				side = 1.0
			}
			p0 = vec2{worldW/2 + side*18, -3}
			p1 = vec2{worldW/2 - side*24, 18}
			p2 = vec2{worldW/2 + side*14, 24}
		case 1: // Left ribbon loop
			p0 = vec2{-4, 26}
			p1 = vec2{24, 29}
			p2 = vec2{38, 13}
		case 2: // Right ribbon loop
			p0 = vec2{worldW + 4, 26}
			p1 = vec2{worldW - 24, 29}
			p2 = vec2{worldW - 38, 13}
		default: // Top dual dive-in
			side := -1.0
			if idx%2 == 1 {
				side = 1.0
			}
			p0 = vec2{worldW/2 + side*8, -3}
			p1 = vec2{worldW/2 + side*28, 20}
			p2 = vec2{s.homeX, 24}
		}

		delay := float64(s.squad)*0.85 + float64(idx)*0.11
		g.enemies = append(g.enemies, enemy{
			id:         g.nextEnemyID,
			kind:       s.kind,
			hp:         hp,
			state:      stateWaiting,
			x:          p0.x,
			y:          p0.y,
			homeX:      s.homeX,
			homeY:      s.homeY,
			spawnDelay: delay,
			pathDur:    1.35,
			p0:         p0,
			p1:         p1,
			p2:         p2,
			p3:         vec2{s.homeX, s.homeY},
		})
	}
}

func (g *Game) spawnChallengingStage() {
	// 4 ribbons of 6 enemies sweeping across screen without firing.
	const squads = 4
	const perSquad = 6
	g.chalTotal = squads * perSquad

	for s := 0; s < squads; s++ {
		kind := kindBee
		hp := 1
		if s == 1 || s == 2 {
			kind = kindButterfly
		} else if s == 3 {
			kind = kindBoss
			hp = 1 // 1-hit bonus bosses on challenging stage!
		}

		var p0, p1, p2, p3 vec2
		switch s {
		case 0:
			p0, p1, p2, p3 = vec2{-4, 8}, vec2{26, 28}, vec2{46, 4}, vec2{worldW + 6, 22}
		case 1:
			p0, p1, p2, p3 = vec2{worldW + 4, 8}, vec2{worldW - 26, 28}, vec2{worldW - 46, 4}, vec2{-6, 22}
		case 2:
			p0, p1, p2, p3 = vec2{worldW / 2, -4}, vec2{6, 24}, vec2{worldW - 6, 24}, vec2{worldW / 2, -5}
		default:
			p0, p1, p2, p3 = vec2{-4, 24}, vec2{20, 4}, vec2{worldW - 20, 28}, vec2{worldW + 6, 6}
		}

		for i := 0; i < perSquad; i++ {
			g.nextEnemyID++
			g.enemies = append(g.enemies, enemy{
				id:          g.nextEnemyID,
				kind:        kind,
				hp:          hp,
				state:       stateWaiting,
				x:           p0.x,
				y:           p0.y,
				spawnDelay:  float64(s)*2.4 + float64(i)*0.16,
				pathDur:     2.6,
				p0:          p0,
				p1:          p1,
				p2:          p2,
				p3:          p3,
				challenging: true,
			})
		}
	}
}

// HandleEvent processes discrete key actions (menus, pause, auto-fire, quit).
func (g *Game) HandleEvent(ev KeyEvent, in *InputState, now time.Time) {
	if ev.Phase == PhaseKittyCaps {
		return
	}
	if ev.Phase == PhaseRelease && ev.Proto != ProtoLegacy && g.inputProto == ProtoLegacy {
		g.inputProto = ev.Proto
		// Exact key-up protocol confirmed: let the user fire manually unless they toggled F.
		if !g.autoFireUser {
			g.autoFire = false
		}
	}

	if ev.Phase == PhaseFocusOut {
		in.Clear()
		return
	}

	if ev.Kind == KeyQuit && ev.Phase == PhasePress {
		g.quit = true
		return
	}

	if ev.Phase == PhasePress {
		switch ev.Kind {
		case KeyAutoFire:
			g.autoFire = !g.autoFire
			g.autoFireUser = true
			return
		case KeyMute:
			if g.sound != nil {
				g.sound.ToggleMute()
			}
			return
		case KeyUpdate:
			if g.mode == modeTitle && g.updater != nil {
				g.updater.StartUpdate()
				return
			}
		case KeyPause:
			if g.mode == modePlaying {
				g.mode = modePaused
				in.Clear()
				return
			}
			if g.mode == modePaused {
				g.mode = modePlaying
				in.Clear()
				return
			}
		case KeyRestart:
			if g.mode == modeGameOver || g.mode == modePaused {
				in.Clear()
				g.StartNewGame()
				return
			}
		case KeyEnter, KeyFire, KeyMouseFire:
			if g.mode == modeTitle || g.mode == modeGameOver {
				in.Clear()
				// In legacy terminals without key-up events, auto-fire prevents
				// pressing Space from cancelling OS key-repeat on Left/Right.
				if !g.autoFireUser && g.inputProto == ProtoLegacy {
					g.autoFire = true
				}
				g.StartNewGame()
				return
			}
		}
	}

	in.Apply(ev, now)
	if in.Proto != ProtoLegacy {
		g.inputProto = in.Proto
	}
}

// Step advances the simulation by dt seconds.
func (g *Game) Step(dt float64, in *InputState, now time.Time) {
	g.clock += dt
	g.updateStars(dt)

	if g.screenShake > 0 {
		g.screenShake = math.Max(0, g.screenShake-dt*3.2)
	}
	if g.comboTimer > 0 {
		g.comboTimer -= dt
		if g.comboTimer <= 0 {
			g.combo = 0
		}
	}

	switch g.mode {
	case modeTitle:
		g.formationT += dt
		g.updateFormationPositions()
		return
	case modePaused:
		return
	case modeGameOver:
		g.updateParticles(dt)
		g.updatePopups(dt)
		return
	case modeStageIntro:
		g.modeTimer -= dt
		g.updatePlayer(dt, in, now, false)
		g.updateParticles(dt)
		g.updatePopups(dt)
		if g.modeTimer <= 0 {
			g.mode = modePlaying
		}
		return
	}

	// modePlaying
	g.formationT += dt
	g.updatePlayer(dt, in, now, true)
	g.updateCaptureAndRescue(dt)
	g.updateEnemies(dt)
	g.updateBullets(dt)
	g.checkCollisions()
	g.updateParticles(dt)
	g.updatePopups(dt)

	// Check stage completion
	if len(g.enemies) == 0 && !g.capturing.active && !g.rescuing.active {
		if !g.stageCleared {
			g.stageCleared = true
			g.modeTimer = 1.4
			if g.challenging {
				bonus := g.chalKilled * 100
				if g.chalKilled == g.chalTotal && g.chalTotal > 0 {
					bonus = 5000
					g.addPopup(worldW/2, worldH/2-2, fmt.Sprintf("PERFECT! +%d", bonus), 0)
				} else {
					g.addPopup(worldW/2, worldH/2-2, fmt.Sprintf("HITS %d/%d  +%d", g.chalKilled, g.chalTotal, bonus), 3)
				}
				g.addScore(bonus)
			}
		} else {
			g.modeTimer -= dt
			if g.modeTimer <= 0 {
				g.beginStage(g.stage + 1)
			}
		}
	}
}

func (g *Game) updateStars(dt float64) {
	boost := 1.0
	if g.mode == modeStageIntro {
		boost = 2.4
	}
	for i := range g.stars {
		g.stars[i].y += g.stars[i].speed * boost * dt
		if g.stars[i].y >= 1.0 {
			g.stars[i].y -= 1.0
			g.stars[i].x = g.rng.Float64()
		}
	}
}

func (g *Game) updatePlayer(dt float64, in *InputState, now time.Time, allowFire bool) {
	if g.invulnTimer > 0 {
		g.invulnTimer = math.Max(0, g.invulnTimer-dt)
	}
	if g.fireTimer > 0 {
		g.fireTimer = math.Max(0, g.fireTimer-dt)
	}

	if g.capturing.active {
		return
	}

	if !g.playerAlive {
		g.respawnTimer -= dt
		if g.respawnTimer <= 0 {
			if g.lives <= 0 {
				g.mode = modeGameOver
				g.playSfx(SfxGameOver)
				return
			}
			g.playerAlive = true
			g.playerX = worldW / 2
			g.invulnTimer = 2.4
		}
		return
	}

	g.playerX = in.MovePlayer(g.playerX, dt, playerSpeed, g.lastVP, now)

	margin := 3.2
	if g.dualFighter {
		margin = 5.8
	}
	if g.playerX < margin {
		g.playerX = margin
	}
	if g.playerX > worldW-margin {
		g.playerX = worldW - margin
	}

	wantFire := allowFire && (g.autoFire || in.Firing(now))
	if wantFire && g.fireTimer <= 0 {
		maxBullets := 4
		if g.dualFighter {
			maxBullets = 8
		}
		active := 0
		for _, b := range g.bullets {
			if b.player {
				active++
			}
		}
		if active < maxBullets {
			g.fireTimer = fireCooldown
			if g.dualFighter {
				g.bullets = append(g.bullets,
					bullet{x: g.playerX - dualHalfGap, y: playerY - 1.5, vy: playerBulletV, player: true},
					bullet{x: g.playerX + dualHalfGap, y: playerY - 1.5, vy: playerBulletV, player: true},
				)
				g.shotsFired += 2
				g.playSfx(SfxDualShoot)
			} else {
				g.bullets = append(g.bullets, bullet{x: g.playerX, y: playerY - 1.5, vy: playerBulletV, player: true})
				g.shotsFired++
				g.playSfx(SfxShoot)
			}
		}
	}
}

func (g *Game) updateCaptureAndRescue(dt float64) {
	if g.capturing.active {
		g.capturing.t += dt
		// Find capturing boss
		var boss *enemy
		for i := range g.enemies {
			if g.enemies[i].id == g.capturing.bossID {
				boss = &g.enemies[i]
				break
			}
		}
		if boss == nil {
			g.capturing.active = false
			g.playerAlive = true
			g.invulnTimer = 1.5
			return
		}
		tx, ty := boss.x, boss.y-2.2
		g.capturing.x += (tx - g.capturing.x) * math.Min(1, dt*5.5)
		g.capturing.y += (ty - g.capturing.y) * math.Min(1, dt*4.5)
		if g.capturing.t >= 1.35 {
			boss.hasCaptured = true
			boss.beamActive = false
			boss.state = stateReturning
			boss.pathT = 0
			boss.pathDur = 1.2
			boss.p0 = vec2{boss.x, boss.y}
			boss.p1 = vec2{boss.x, boss.homeY + 6}
			boss.p2 = vec2{boss.homeX, boss.homeY}
			boss.p3 = vec2{boss.homeX, boss.homeY}
			g.capturing.active = false
			g.lives--
			g.playerAlive = false
			g.respawnTimer = 1.1
			g.addPopup(worldW/2, worldH/2, "FIGHTER CAPTURED!", 2)
		}
	}

	if g.rescuing.active {
		g.rescuing.t += dt
		targetX := g.playerX + dualHalfGap
		targetY := playerY
		g.rescuing.x += (targetX - g.rescuing.x) * math.Min(1, dt*4.5)
		g.rescuing.y += (targetY - g.rescuing.y) * math.Min(1, dt*4.0)
		if math.Hypot(g.rescuing.x-targetX, g.rescuing.y-targetY) < 1.2 || g.rescuing.t > 1.8 {
			g.rescuing.active = false
			if g.playerAlive {
				g.dualFighter = true
				g.addPopup(g.playerX, playerY-3, "DUAL FIGHTER!", 3)
				g.spawnExplosion(g.playerX, playerY, 16, 3)
				g.playSfx(SfxRescue)
			}
		}
	}
}

func (g *Game) formationPos(homeX, homeY float64) (float64, float64) {
	swayX := math.Sin(g.formationT*1.35) * 6.5
	breath := 1.0 + math.Sin(g.formationT*2.7)*0.045
	x := worldW/2 + (homeX-worldW/2)*breath + swayX
	y := homeY + math.Cos(g.formationT*2.7)*0.35
	return x, y
}

func (g *Game) updateFormationPositions() {
	for i := range g.enemies {
		if g.enemies[i].state == stateFormation {
			g.enemies[i].x, g.enemies[i].y = g.formationPos(g.enemies[i].homeX, g.enemies[i].homeY)
		}
	}
}

func (g *Game) updateEnemies(dt float64) {
	allInFormation := true
	divingCount := 0
	anyBeaming := false
	anyCaptured := g.capturing.active || g.rescuing.active

	for i := range g.enemies {
		e := &g.enemies[i]
		if e.state == stateWaiting || e.state == stateEntering {
			allInFormation = false
		}
		if e.state == stateDiving || e.state == stateBeaming || e.state == stateReturning {
			divingCount++
		}
		if e.state == stateBeaming {
			anyBeaming = true
		}
		if e.hasCaptured {
			anyCaptured = true
		}
	}
	if allInFormation && len(g.enemies) > 0 {
		g.entryDone = true
	}

	// Launch dive waves once formation has settled.
	if g.entryDone && !g.challenging && g.playerAlive && !g.capturing.active {
		g.diveTimer -= dt
		maxDivers := 2 + g.stage/2
		if maxDivers > 5 {
			maxDivers = 5
		}
		if g.diveTimer <= 0 && divingCount < maxDivers {
			g.launchDiver(anyBeaming, anyCaptured)
			interval := math.Max(0.75, 2.3-float64(g.stage)*0.18)
			g.diveTimer = interval * (0.75 + g.rng.Float64()*0.5)
		}
	}

	kept := g.enemies[:0]
	for i := range g.enemies {
		e := g.enemies[i]
		prevX, prevY := e.x, e.y

		switch e.state {
		case stateWaiting:
			e.spawnDelay -= dt
			if e.spawnDelay <= 0 {
				e.state = stateEntering
				e.pathT = 0
			}
		case stateEntering:
			e.pathT += dt / e.pathDur
			if e.challenging {
				if e.pathT >= 1.0 {
					continue // flew off screen
				}
				e.x, e.y = cubicBezier(e.p0, e.p1, e.p2, e.p3, e.pathT)
			} else {
				targetX, targetY := g.formationPos(e.homeX, e.homeY)
				e.p3 = vec2{targetX, targetY}
				if e.pathT >= 1.0 {
					e.x, e.y = targetX, targetY
					e.state = stateFormation
					e.trailLen = 0
				} else {
					e.x, e.y = cubicBezier(e.p0, e.p1, e.p2, e.p3, e.pathT)
				}
			}
		case stateFormation:
			e.x, e.y = g.formationPos(e.homeX, e.homeY)
			e.trailLen = 0
		case stateDiving:
			e.pathT += dt / e.pathDur
			e.x, e.y = cubicBezier(e.p0, e.p1, e.p2, e.p3, math.Min(1.0, e.pathT))

			// Fire aimed plasma shots mid-dive
			if !e.diveShot1 && e.pathT > 0.28 {
				e.diveShot1 = true
				g.fireEnemyBullet(e.x, e.y+1.0)
			}
			if !e.diveShot2 && e.pathT > 0.56 && g.stage >= 2 {
				e.diveShot2 = true
				g.fireEnemyBullet(e.x, e.y+1.0)
			}

			if e.pathT >= 1.0 {
				// Wrap from bottom back to top and smoothly return into formation
				e.state = stateReturning
				e.pathT = 0
				e.pathDur = 1.15
				tx, ty := g.formationPos(e.homeX, e.homeY)
				e.p0 = vec2{clamp(e.x, 6, worldW-6), -2.5}
				e.p1 = vec2{tx, 1.5}
				e.p2 = vec2{tx, ty - 2}
				e.p3 = vec2{tx, ty}
				e.x, e.y = e.p0.x, e.p0.y
				e.trailLen = 0
			}
		case stateBeaming:
			if !e.beamActive {
				// Fly to hover point above player
				e.pathT += dt / e.pathDur
				e.x, e.y = cubicBezier(e.p0, e.p1, e.p2, e.p3, math.Min(1.0, e.pathT))
				if e.pathT >= 1.0 {
					e.beamActive = true
					e.beamTimer = 2.6
					g.playSfx(SfxTractorBeam)
				}
			} else {
				prevBeam := e.beamTimer
				e.beamTimer -= dt
				if prevBeam > 1.5 && e.beamTimer <= 1.5 {
					g.playSfx(SfxTractorBeam)
				}
				// Check if player got caught in the tractor beam!
				if g.playerAlive && !g.dualFighter && !g.capturing.active && g.invulnTimer <= 0 {
					if math.Abs(g.playerX-e.x) < 4.2 && e.beamTimer < 2.25 && e.beamTimer > 0.25 {
						g.capturing = capturedAnim{
							active: true,
							bossID: e.id,
							x:      g.playerX,
							y:      playerY,
							t:      0,
						}
						g.playerAlive = false
						g.screenShake = 0.5
						g.playSfx(SfxCapture)
					}
				}
				if e.beamTimer <= 0 && !g.capturing.active {
					e.beamActive = false
					e.state = stateReturning
					e.pathT = 0
					e.pathDur = 1.25
					tx, ty := g.formationPos(e.homeX, e.homeY)
					e.p0 = vec2{e.x, e.y}
					e.p1 = vec2{e.x, e.y - 6}
					e.p2 = vec2{tx, ty + 4}
					e.p3 = vec2{tx, ty}
				}
			}
		case stateReturning:
			e.pathT += dt / e.pathDur
			tx, ty := g.formationPos(e.homeX, e.homeY)
			e.p3 = vec2{tx, ty}
			if e.pathT >= 1.0 {
				e.x, e.y = tx, ty
				e.state = stateFormation
				e.trailLen = 0
			} else {
				e.x, e.y = cubicBezier(e.p0, e.p1, e.p2, e.p3, e.pathT)
			}
		}

		// Record motion trail when flying fast
		if e.state == stateEntering || e.state == stateDiving || (e.state == stateBeaming && !e.beamActive) {
			if math.Hypot(e.x-prevX, e.y-prevY) > 0.05 {
				for k := len(e.trail) - 1; k > 0; k-- {
					e.trail[k] = e.trail[k-1]
				}
				e.trail[0] = trailPoint{x: e.x, y: e.y}
				if e.trailLen < len(e.trail) {
					e.trailLen++
				}
			}
		}

		kept = append(kept, e)
	}
	g.enemies = kept
}

func (g *Game) launchDiver(anyBeaming, anyCaptured bool) {
	var candidates []int
	for i := range g.enemies {
		if g.enemies[i].state == stateFormation {
			candidates = append(candidates, i)
		}
	}
	if len(candidates) == 0 {
		return
	}
	idx := candidates[g.rng.Intn(len(candidates))]
	e := &g.enemies[idx]

	// Boss tractor beam attack when player is single fighter and no ship captured yet.
	if e.kind == kindBoss && !g.dualFighter && !anyBeaming && !anyCaptured && g.rng.Float64() < 0.45 {
		e.state = stateBeaming
		e.pathT = 0
		e.pathDur = 1.25
		e.beamActive = false
		targetX := clamp(g.playerX+(g.rng.Float64()-0.5)*10, 12, worldW-12)
		e.p0 = vec2{e.x, e.y}
		e.p1 = vec2{e.x - 10, e.y - 4}
		e.p2 = vec2{targetX + 8, 12}
		e.p3 = vec2{targetX, 20.5}
		return
	}

	e.state = stateDiving
	e.pathT = 0
	e.pathDur = math.Max(1.6, 2.35-float64(g.stage)*0.07)
	e.diveShot1 = false
	e.diveShot2 = false
	g.playSfx(SfxDive)

	side := 1.0
	if e.x > worldW/2 {
		side = -1.0
	}
	aimX := clamp(g.playerX+(g.rng.Float64()-0.5)*14, 6, worldW-6)
	e.p0 = vec2{e.x, e.y}
	e.p1 = vec2{clamp(e.x+side*16, 4, worldW-4), math.Max(1, e.y-6)}
	e.p2 = vec2{clamp(aimX-side*18, 4, worldW-4), worldH * 0.62}
	e.p3 = vec2{aimX, worldH + 4}
}

func (g *Game) fireEnemyBullet(x, y float64) {
	dx := g.playerX - x
	dy := playerY - y
	dist := math.Hypot(dx, dy)
	if dist < 1 {
		dist = 1
	}
	speed := enemyBulletV + float64(g.stage)*1.2
	vx := (dx / dist) * speed * 0.65
	vy := math.Max(speed*0.72, (dy/dist)*speed)
	g.bullets = append(g.bullets, bullet{x: x, y: y, vx: vx, vy: vy, player: false})
}

func (g *Game) updateBullets(dt float64) {
	kept := g.bullets[:0]
	for _, b := range g.bullets {
		b.x += b.vx * dt
		b.y += b.vy * dt
		if b.y < -2 || b.y > worldH+2 || b.x < -2 || b.x > worldW+2 {
			continue
		}
		kept = append(kept, b)
	}
	g.bullets = kept
}

func (g *Game) checkCollisions() {
	// 1. Player bullets vs Enemies
	aliveBullets := g.bullets[:0]
	for _, b := range g.bullets {
		if !b.player {
			aliveBullets = append(aliveBullets, b)
			continue
		}
		hit := false
		for i := range g.enemies {
			e := &g.enemies[i]
			if e.state == stateWaiting {
				continue
			}
			halfW := 2.0
			if e.kind == kindBoss {
				halfW = 2.8
			}
			if math.Abs(b.x-e.x) <= halfW && math.Abs(b.y-e.y) <= 1.4 {
				hit = true
				g.shotsHit++
				e.hp--
				if e.hp <= 0 {
					g.destroyEnemy(i)
				} else {
					// Boss first hit: sparks & turns electric blue!
					g.spawnExplosion(e.x, e.y, 10, 3)
					g.addPopup(e.x, e.y-1.5, "HIT!", 3)
					g.playSfx(SfxHit)
				}
				break
			}
		}
		if !hit {
			aliveBullets = append(aliveBullets, b)
		}
	}
	g.bullets = aliveBullets

	// 2. Enemy bullets & diving enemies vs Player
	if !g.playerAlive || g.invulnTimer > 0 || g.capturing.active {
		return
	}

	checkPlayerHit := func(x, y, rx, ry float64) bool {
		if g.dualFighter {
			if math.Abs(x-(g.playerX-dualHalfGap)) <= rx && math.Abs(y-playerY) <= ry {
				return true
			}
			if math.Abs(x-(g.playerX+dualHalfGap)) <= rx && math.Abs(y-playerY) <= ry {
				return true
			}
			return false
		}
		return math.Abs(x-g.playerX) <= rx && math.Abs(y-playerY) <= ry
	}

	keptB := g.bullets[:0]
	playerHit := false
	for _, b := range g.bullets {
		if !b.player && !playerHit && checkPlayerHit(b.x, b.y, 2.2, 1.3) {
			playerHit = true
			continue
		}
		keptB = append(keptB, b)
	}
	g.bullets = keptB

	if !playerHit {
		for i := range g.enemies {
			e := &g.enemies[i]
			if e.state == stateWaiting {
				continue
			}
			if checkPlayerHit(e.x, e.y, 2.8, 1.6) {
				playerHit = true
				g.destroyEnemy(i)
				break
			}
		}
	}

	if playerHit {
		g.damagePlayer()
	}
}

func (g *Game) destroyEnemy(idx int) {
	e := g.enemies[idx]
	g.enemies = append(g.enemies[:idx], g.enemies[idx+1:]...)

	g.combo++
	g.comboTimer = 1.6
	if e.challenging {
		g.chalKilled++
	}

	pts := 100
	colorTag := uint8(0)
	switch e.kind {
	case kindBee:
		pts = 100
		if e.state == stateDiving {
			pts = 200
		}
		colorTag = 0
	case kindButterfly:
		pts = 160
		if e.state == stateDiving {
			pts = 320
		}
		colorTag = 2
	case kindBoss:
		pts = 400
		if e.state == stateDiving || e.state == stateBeaming {
			pts = 800
		}
		colorTag = 6
	}

	if e.hasCaptured {
		pts += 800
		g.rescuing = rescuedShip{
			active: true,
			x:      e.x,
			y:      e.y - 1.5,
			t:      0,
		}
		g.addPopup(e.x, e.y-2.5, "FIGHTER RESCUED!", 3)
	}

	g.addScore(pts)
	if pts >= 320 {
		g.addPopup(e.x, e.y-1, fmt.Sprintf("+%d", pts), colorTag)
	}

	count := 18
	if e.kind == kindBoss {
		count = 30
		g.screenShake = math.Max(g.screenShake, 0.35)
		g.playSfx(SfxBossExplode)
	} else {
		g.playSfx(SfxEnemyExplode)
	}
	g.spawnExplosion(e.x, e.y, count, colorTag)
}

func (g *Game) damagePlayer() {
	g.screenShake = 0.85
	g.combo = 0
	g.playSfx(SfxPlayerExplode)
	if g.dualFighter {
		// Lose one of the twin fighters and keep fighting!
		g.dualFighter = false
		g.invulnTimer = 2.0
		g.spawnExplosion(g.playerX+dualHalfGap, playerY, 24, 1)
		g.addPopup(g.playerX, playerY-2.5, "SHIELD LOST", 1)
		return
	}
	g.spawnExplosion(g.playerX, playerY, 36, 1)
	g.lives--
	g.playerAlive = false
	g.respawnTimer = 1.5
}

func (g *Game) addScore(pts int) {
	g.score += pts
	if g.score > g.highScore {
		g.highScore = g.score
	}
	if g.score >= g.nextLifeAt {
		g.lives++
		g.nextLifeAt += 30000
		g.addPopup(worldW/2, 8, "1UP EXTRA FIGHTER!", 6)
		g.playSfx(SfxExtraLife)
	}
}

func (g *Game) addPopup(x, y float64, text string, colorTag uint8) {
	g.popups = append(g.popups, popup{
		x:        x,
		y:        y,
		text:     text,
		life:     1.1,
		maxLife:  1.1,
		colorTag: colorTag,
	})
}

func (g *Game) spawnExplosion(x, y float64, count int, colorTag uint8) {
	for i := 0; i < count; i++ {
		a := g.rng.Float64() * 2 * math.Pi
		spd := 5.0 + g.rng.Float64()*20.0
		tag := colorTag
		switch i % 3 {
		case 1:
			tag = 1 // orange
		case 2:
			tag = 4 // white hot core
		}
		life := 0.25 + g.rng.Float64()*0.45
		g.particles = append(g.particles, particle{
			x:        x,
			y:        y,
			vx:       math.Cos(a) * spd,
			vy:       math.Sin(a) * spd * 0.65,
			life:     life,
			maxLife:  life,
			colorTag: tag,
		})
	}
	g.waves = append(g.waves, shockwave{
		x:        x,
		y:        y,
		radius:   1.0,
		maxRad:   7.5 + float64(count)*0.18,
		life:     0.32,
		maxLife:  0.32,
		colorTag: colorTag,
	})
}

func (g *Game) updateParticles(dt float64) {
	kp := g.particles[:0]
	for _, p := range g.particles {
		p.life -= dt
		if p.life <= 0 {
			continue
		}
		p.x += p.vx * dt
		p.y += p.vy * dt
		p.vx *= 1.0 - dt*2.4
		p.vy *= 1.0 - dt*2.4
		kp = append(kp, p)
	}
	g.particles = kp

	kw := g.waves[:0]
	for _, w := range g.waves {
		w.life -= dt
		if w.life <= 0 {
			continue
		}
		prog := 1.0 - w.life/w.maxLife
		w.radius = 1.0 + prog*w.maxRad
		kw = append(kw, w)
	}
	g.waves = kw
}

func (g *Game) updatePopups(dt float64) {
	kp := g.popups[:0]
	for _, p := range g.popups {
		p.life -= dt
		if p.life <= 0 {
			continue
		}
		p.y -= dt * 2.2
		kp = append(kp, p)
	}
	g.popups = kp
}

func cubicBezier(p0, p1, p2, p3 vec2, t float64) (float64, float64) {
	u := 1.0 - t
	tt := t * t
	uu := u * u
	uuu := uu * u
	ttt := tt * t
	x := uuu*p0.x + 3*uu*t*p1.x + 3*u*tt*p2.x + ttt*p3.x
	y := uuu*p0.y + 3*uu*t*p1.y + 3*u*tt*p2.y + ttt*p3.y
	return x, y
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
