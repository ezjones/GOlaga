package screen

import (
	"bytes"
	"strings"
	"testing"
)

func TestFrameAndDiffIncremental(t *testing.T) {
	styles := NewStyles()
	red := styles.Intern("\x1b[38;2;255;0;0m")
	cyan := styles.Intern("\x1b[1;38;2;0;255;255m")

	f1 := NewFrame(styles, 20, 5)
	f1.Set(2, 1, '▲', red)
	f1.Set(10, 3, '◆', cyan)

	full := Diff(nil, f1)
	if len(full) == 0 {
		t.Fatal("expected non-empty full diff")
	}
	if !strings.Contains(string(full), "▲") || !strings.Contains(string(full), "◆") {
		t.Fatalf("expected glyphs in full diff, got %q", full)
	}

	// Identical frame should produce empty diff.
	fSame := NewFrame(styles, 20, 5)
	fSame.Set(2, 1, '▲', red)
	fSame.Set(10, 3, '◆', cyan)
	if delta := Diff(f1, fSame); len(delta) != 0 {
		t.Fatalf("expected empty diff for identical frames, got %q", delta)
	}

	// Single cell move should produce a small incremental diff.
	f2 := NewFrame(styles, 20, 5)
	f2.Set(3, 1, '▲', red)
	f2.Set(10, 3, '◆', cyan)
	delta := Diff(f1, f2)
	if len(delta) == 0 {
		t.Fatal("expected non-empty delta")
	}
	if len(delta) >= len(full) {
		t.Fatalf("expected delta (%d B) < full (%d B)", len(delta), len(full))
	}
}

func TestScreenOpenPresentClose(t *testing.T) {
	var out bytes.Buffer
	scr := Open(&out)
	styles := NewStyles()
	f := scr.Frame(styles, 10, 4)
	f.Set(1, 1, 'X', styles.Intern("\x1b[38;2;255;255;255m"))
	scr.Present(f)
	scr.Close()

	s := out.String()
	if !strings.HasPrefix(s, enterAltScreen) {
		t.Fatal("expected alt-screen enter sequence")
	}
	if !strings.HasSuffix(s, leaveAltScreen) {
		t.Fatal("expected alt-screen leave sequence")
	}
}
