package main

import (
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ebitengine/oto/v3"
)

const (
	audioSampleRate = 44100
	maxVoices       = 16
)

// SoundEffect identifies one synthesized retro arcade sound effect.
type SoundEffect uint8

const (
	SfxShoot SoundEffect = iota
	SfxDualShoot
	SfxHit
	SfxEnemyExplode
	SfxBossExplode
	SfxDive
	SfxTractorBeam
	SfxCapture
	SfxRescue
	SfxStageStart
	SfxChallengingStart
	SfxExtraLife
	SfxPlayerExplode
	SfxGameOver
	sfxCount
)

type activeVoice struct {
	samples []float32
	pos     int
	gain    float32
}

// mixer implements io.Reader to stream real-time mixed 16-bit stereo PCM to oto.
type mixer struct {
	mu     sync.Mutex
	voices [maxVoices]activeVoice
	muted  atomic.Bool
}

func (m *mixer) trigger(samples []float32, gain float32) {
	if len(samples) == 0 || m.muted.Load() {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	// Prefer a free slot; otherwise steal the oldest voice (highest pos).
	slot := -1
	oldestPos := -1
	oldestIdx := 0
	for i := range m.voices {
		if m.voices[i].samples == nil {
			slot = i
			break
		}
		if m.voices[i].pos > oldestPos {
			oldestPos = m.voices[i].pos
			oldestIdx = i
		}
	}
	if slot < 0 {
		slot = oldestIdx
	}
	m.voices[slot] = activeVoice{samples: samples, pos: 0, gain: gain}
}

func (m *mixer) clear() {
	m.mu.Lock()
	for i := range m.voices {
		m.voices[i] = activeVoice{}
	}
	m.mu.Unlock()
}

// Read fills p with interleaved signed 16-bit little-endian stereo PCM frames.
func (m *mixer) Read(p []byte) (int, error) {
	frames := len(p) / 4
	if frames <= 0 {
		return 0, nil
	}
	nBytes := frames * 4
	if m.muted.Load() {
		clear(p[:nBytes])
		return nBytes, nil
	}

	m.mu.Lock()
	for f := 0; f < frames; f++ {
		var sum float32
		for i := range m.voices {
			v := &m.voices[i]
			if v.samples == nil {
				continue
			}
			sum += v.samples[v.pos] * v.gain
			v.pos++
			if v.pos >= len(v.samples) {
				v.samples = nil
			}
		}
		// Soft-clip via fast tanh so polyphonic bursts never distort harshly.
		out := float32(math.Tanh(float64(sum * 0.55)))
		s16 := int16(out * 32000)
		lo := byte(s16)
		hi := byte(s16 >> 8)
		off := f * 4
		p[off] = lo
		p[off+1] = hi
		p[off+2] = lo
		p[off+3] = hi
	}
	m.mu.Unlock()
	return nBytes, nil
}

// SoundEngine manages pre-synthesized retro arcade effects and audio output.
type SoundEngine struct {
	ctx     *oto.Context
	player  *oto.Player
	mix     *mixer
	bank    [sfxCount][]float32
	enabled bool
}

// NewSoundEngine initializes the retro synth and opens an audio context.
// If muted is true or no audio device is available, it degrades cleanly to silent mode.
func NewSoundEngine(muted bool) *SoundEngine {
	se := &SoundEngine{
		mix: &mixer{},
	}
	se.mix.muted.Store(muted)
	se.bank = buildSoundBank()

	op := &oto.NewContextOptions{
		SampleRate:   audioSampleRate,
		ChannelCount: 2,
		Format:       oto.FormatSignedInt16LE,
		BufferSize:   20 * time.Millisecond,
	}
	ctx, ready, err := oto.NewContext(op)
	if err != nil {
		// Headless or audio-less environment: remain cleanly silent.
		se.mix.muted.Store(true)
		return se
	}
	select {
	case <-ready:
	case <-time.After(1500 * time.Millisecond):
		se.mix.muted.Store(true)
		return se
	}

	player := ctx.NewPlayer(se.mix)
	// Override oto's default 500ms player prefetch buffer down to ~15ms so SFX stay tightly synced with visuals.
	player.SetBufferSize(playerBufferBytes(audioSampleRate, 2, 2, 15*time.Millisecond))
	player.Play()
	se.ctx = ctx
	se.player = player
	se.enabled = true
	return se
}

func playerBufferBytes(sampleRate, channels, bytesPerChannel int, dur time.Duration) int {
	frameBytes := channels * bytesPerChannel
	n := int(int64(sampleRate) * int64(frameBytes) * int64(dur) / int64(time.Second))
	n = (n / frameBytes) * frameBytes
	if n < frameBytes*64 {
		n = frameBytes * 64
	}
	return n
}

// Play triggers a sound effect if audio is active and not muted.
func (se *SoundEngine) Play(fx SoundEffect) {
	if se == nil || !se.enabled || fx >= sfxCount {
		return
	}
	se.mix.trigger(se.bank[fx], 1.0)
}

// Muted reports whether sound is currently muted (or unavailable).
func (se *SoundEngine) Muted() bool {
	if se == nil || !se.enabled {
		return true
	}
	return se.mix.muted.Load()
}

// ToggleMute flips mute state and returns the new muted status.
func (se *SoundEngine) ToggleMute() bool {
	if se == nil || !se.enabled {
		return true
	}
	next := !se.mix.muted.Load()
	se.mix.muted.Store(next)
	if next {
		se.mix.clear()
	}
	return next
}

// Close stops audio playback cleanly.
func (se *SoundEngine) Close() {
	if se == nil {
		return
	}
	if se.mix != nil {
		se.mix.muted.Store(true)
		se.mix.clear()
	}
	if se.player != nil {
		_ = se.player.Close()
	}
	if se.ctx != nil {
		_ = se.ctx.Suspend()
	}
}

// --- Pure-Go 8-bit chiptune waveform synthesizer ---

func buildSoundBank() [sfxCount][]float32 {
	var bank [sfxCount][]float32
	bank[SfxShoot] = synthShoot(false)
	bank[SfxDualShoot] = synthShoot(true)
	bank[SfxHit] = synthBossHit()
	bank[SfxEnemyExplode] = synthExplosion(0.19, 340, 62, 0.72)
	bank[SfxBossExplode] = synthExplosion(0.32, 240, 42, 0.92)
	bank[SfxDive] = synthDive()
	bank[SfxTractorBeam] = synthTractorBeam()
	bank[SfxCapture] = synthCapture()
	bank[SfxRescue] = synthArpeggio([]note{
		{523.25, 0.075}, {659.25, 0.075}, {783.99, 0.075},
		{1046.50, 0.085}, {1318.51, 0.085}, {1567.98, 0.18},
	}, 0.55)
	bank[SfxStageStart] = synthArpeggio([]note{
		{523.25, 0.09}, {659.25, 0.09}, {783.99, 0.09},
		{659.25, 0.07}, {783.99, 0.09}, {1046.50, 0.24},
	}, 0.50)
	bank[SfxChallengingStart] = synthArpeggio([]note{
		{587.33, 0.07}, {739.99, 0.07}, {880.00, 0.07},
		{1174.66, 0.09}, {880.00, 0.07}, {1174.66, 0.24},
	}, 0.52)
	bank[SfxExtraLife] = synthArpeggio([]note{
		{659.25, 0.07}, {783.99, 0.07}, {1318.51, 0.07},
		{1046.50, 0.07}, {1174.66, 0.07}, {1567.98, 0.16},
	}, 0.55)
	bank[SfxPlayerExplode] = synthExplosion(0.46, 190, 34, 1.0)
	bank[SfxGameOver] = synthArpeggio([]note{
		{392.00, 0.15}, {349.23, 0.15}, {329.63, 0.15},
		{293.66, 0.17}, {261.63, 0.36},
	}, 0.52)
	return bank
}

type note struct {
	freq float64
	dur  float64
}

func squareWave(phase float64) float64 {
	if math.Mod(phase, 1.0) < 0.5 {
		return 1.0
	}
	return -1.0
}

func pulseWave(phase, duty float64) float64 {
	if math.Mod(phase, 1.0) < duty {
		return 1.0
	}
	return -1.0
}

func triangleWave(phase float64) float64 {
	p := math.Mod(phase, 1.0)
	if p < 0.5 {
		return 4*p - 1
	}
	return 3 - 4*p
}

func synthShoot(dual bool) []float32 {
	dur := 0.085
	n := int(dur * audioSampleRate)
	out := make([]float32, n)
	var phase1, phase2 float64
	for i := 0; i < n; i++ {
		t := float64(i) / float64(n)
		freq := 1480.0 * math.Pow(0.24, t)
		phase1 += freq / audioSampleRate
		sig := pulseWave(phase1, 0.28) * 0.42
		if dual {
			phase2 += (freq * 1.25) / audioSampleRate
			sig = sig*0.75 + pulseWave(phase2, 0.25)*0.30
		}
		env := (1.0 - t)
		if t < 0.04 {
			env *= t / 0.04
		}
		out[i] = float32(sig * env)
	}
	return out
}

func synthBossHit() []float32 {
	dur := 0.11
	n := int(dur * audioSampleRate)
	out := make([]float32, n)
	var phase float64
	for i := 0; i < n; i++ {
		t := float64(i) / float64(n)
		freq := 880.0
		if t > 0.42 {
			freq = 1320.0
		}
		phase += freq / audioSampleRate
		env := 1.0 - t*0.85
		out[i] = float32(squareWave(phase) * 0.42 * env)
	}
	return out
}

func synthExplosion(dur, startFreq, endFreq, vol float64) []float32 {
	n := int(dur * audioSampleRate)
	out := make([]float32, n)
	// 15-bit retro LFSR noise generator (NES/Namco style crunch).
	var lfsr uint16 = 0x5A3D
	var noiseVal float64
	var phase float64
	noiseStep := 0
	for i := 0; i < n; i++ {
		t := float64(i) / float64(n)
		// Step LFSR slower as explosion decays for crunchy retro rumble.
		div := 3 + int(t*18)
		noiseStep++
		if noiseStep >= div {
			noiseStep = 0
			bit := ((lfsr >> 0) ^ (lfsr >> 1)) & 1
			lfsr = (lfsr >> 1) | (bit << 14)
			if lfsr&1 == 1 {
				noiseVal = 1.0
			} else {
				noiseVal = -1.0
			}
		}
		freq := startFreq * math.Pow(endFreq/startFreq, t)
		phase += freq / audioSampleRate
		boom := triangleWave(phase) * 0.55
		env := math.Pow(1.0-t, 1.35)
		out[i] = float32((noiseVal*0.52 + boom) * env * vol)
	}
	return out
}

func synthDive() []float32 {
	dur := 0.25
	n := int(dur * audioSampleRate)
	out := make([]float32, n)
	var phase float64
	for i := 0; i < n; i++ {
		t := float64(i) / float64(n)
		sec := float64(i) / audioSampleRate
		vib := math.Sin(2*math.Pi*22*sec) * 38.0
		freq := (760.0 - 490.0*t) + vib
		phase += freq / audioSampleRate
		env := math.Sin(math.Pi * t)
		out[i] = float32(triangleWave(phase) * 0.28 * env)
	}
	return out
}

func synthTractorBeam() []float32 {
	dur := 0.72
	n := int(dur * audioSampleRate)
	out := make([]float32, n)
	var p1, p2 float64
	for i := 0; i < n; i++ {
		t := float64(i) / float64(n)
		sec := float64(i) / audioSampleRate
		lfo := 0.5 + 0.5*math.Sin(2*math.Pi*8.5*sec)
		f1 := 240.0 + 260.0*lfo
		f2 := f1 * 1.505
		p1 += f1 / audioSampleRate
		p2 += f2 / audioSampleRate
		env := 1.0
		if t < 0.08 {
			env = t / 0.08
		} else if t > 0.82 {
			env = (1.0 - t) / 0.18
		}
		sig := (triangleWave(p1)*0.6 + math.Sin(2*math.Pi*p2)*0.4) * 0.42
		out[i] = float32(sig * env)
	}
	return out
}

func synthCapture() []float32 {
	return synthArpeggio([]note{
		{880, 0.08}, {698.46, 0.08}, {587.33, 0.08},
		{440, 0.08}, {349.23, 0.09}, {293.66, 0.16},
	}, 0.52)
}

func synthArpeggio(notes []note, vol float64) []float32 {
	total := 0
	for _, nt := range notes {
		total += int(nt.dur * audioSampleRate)
	}
	out := make([]float32, 0, total)
	for _, nt := range notes {
		n := int(nt.dur * audioSampleRate)
		var phase, subPhase float64
		for i := 0; i < n; i++ {
			t := float64(i) / float64(n)
			phase += nt.freq / audioSampleRate
			subPhase += (nt.freq * 0.5) / audioSampleRate
			env := 1.0 - t*0.35
			if t < 0.04 {
				env *= t / 0.04
			}
			if t > 0.88 {
				env *= (1.0 - t) / 0.12
			}
			sig := pulseWave(phase, 0.25)*0.65 + triangleWave(subPhase)*0.35
			out = append(out, float32(sig*env*vol))
		}
	}
	return out
}
