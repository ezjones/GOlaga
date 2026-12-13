package main

import (
	"math"
	"testing"
	"time"
)

func TestPlayerBufferBytesLowLatency(t *testing.T) {
	got := playerBufferBytes(44100, 2, 2, 15*time.Millisecond)
	if got%4 != 0 {
		t.Fatalf("expected 4-byte aligned buffer size, got %d", got)
	}
	if got < 1000 || got > 4000 {
		t.Fatalf("expected ~15ms buffer (~2644 B), got %d", got)
	}
}

func TestSoundBankSynthesisAndMixer(t *testing.T) {
	bank := buildSoundBank()
	for fx := SoundEffect(0); fx < sfxCount; fx++ {
		buf := bank[fx]
		if len(buf) == 0 {
			t.Fatalf("sound effect %d produced empty buffer", fx)
		}
		var peak float32
		for _, s := range buf {
			if math.IsNaN(float64(s)) || math.IsInf(float64(s), 0) {
				t.Fatalf("sound effect %d contains NaN/Inf", fx)
			}
			a := float32(math.Abs(float64(s)))
			if a > peak {
				peak = a
			}
		}
		if peak < 0.05 {
			t.Fatalf("sound effect %d is nearly silent (peak=%v)", fx, peak)
		}
	}

	// Verify polyphonic mixing produces non-zero PCM and mute produces zeros.
	mix := &mixer{}
	mix.trigger(bank[SfxShoot], 1.0)
	mix.trigger(bank[SfxEnemyExplode], 1.0)
	pcm := make([]byte, 1024)
	n, err := mix.Read(pcm)
	if err != nil || n != len(pcm) {
		t.Fatalf("Read returned n=%d err=%v", n, err)
	}
	nonZero := false
	for _, b := range pcm {
		if b != 0 {
			nonZero = true
			break
		}
	}
	if !nonZero {
		t.Fatal("expected non-zero mixed PCM samples")
	}

	mix.muted.Store(true)
	n, err = mix.Read(pcm)
	if err != nil || n != len(pcm) {
		t.Fatalf("muted Read returned n=%d err=%v", n, err)
	}
	for i, b := range pcm {
		if b != 0 {
			t.Fatalf("expected silence when muted, got byte %d at %d", b, i)
		}
	}
}
