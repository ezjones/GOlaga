// Package screen provides a double-buffered, differential ANSI terminal renderer.
package screen

import (
	"bytes"
	"io"
	"strconv"
	"sync"

	"github.com/mattn/go-runewidth"
)

const (
	enterAltScreen = "\x1b[?1049h\x1b[?25l\x1b[0m\x1b[2J\x1b[H"
	leaveAltScreen = "\x1b[0m\x1b[?25h\x1b[?1049l"
	syncBegin      = "\x1b[?2026h"
	syncEnd        = "\x1b[?2026l"
	sgrReset       = "\x1b[0m"
)

var widthCond = &runewidth.Condition{
	EastAsianWidth:     false,
	StrictEmojiNeutral: true,
}

// Style is a compact handle into a Styles table (0 = default terminal style).
type Style uint16

// Styles interns ANSI SGR escape sequences into compact uint16 handles.
type Styles struct {
	mu    sync.RWMutex
	seqs  []string
	index map[string]Style
}

// NewStyles creates a Styles table with handle 0 reserved for the default style.
func NewStyles() *Styles {
	return &Styles{
		seqs:  []string{""},
		index: map[string]Style{"": 0},
	}
}

// Intern returns a stable Style handle for the given SGR escape sequence.
func (s *Styles) Intern(seq string) Style {
	s.mu.RLock()
	if id, ok := s.index[seq]; ok {
		s.mu.RUnlock()
		return id
	}
	s.mu.RUnlock()

	s.mu.Lock()
	defer s.mu.Unlock()
	if id, ok := s.index[seq]; ok {
		return id
	}
	if len(s.seqs) >= 0xFFFF {
		return 0
	}
	id := Style(len(s.seqs))
	s.seqs = append(s.seqs, seq)
	s.index[seq] = id
	return id
}

// Seq returns the ANSI escape sequence associated with st.
func (s *Styles) Seq(st Style) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if int(st) < len(s.seqs) {
		return s.seqs[st]
	}
	return ""
}

func (s *Styles) snapshot() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.seqs
}

// Cell represents one character cell in a Frame.
type Cell struct {
	R     rune  // glyph (' ' when blank; 0 for the trailing half of a wide glyph)
	Style Style // interned SGR style handle
	Wide  bool  // true when the glyph spans two columns
}

// Frame is a W x H grid of terminal cells.
type Frame struct {
	W, H   int
	Cells  []Cell
	Styles *Styles
}

// NewFrame allocates a blank Frame of size w x h.
func NewFrame(styles *Styles, w, h int) *Frame {
	f := &Frame{Styles: styles}
	f.Reset(w, h)
	return f
}

// Reset clears the Frame and resizes it to w x h, reusing the backing slice when possible.
func (f *Frame) Reset(w, h int) {
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	f.W, f.H = w, h
	n := w * h
	if cap(f.Cells) < n {
		f.Cells = make([]Cell, n)
	}
	f.Cells = f.Cells[:n]
	for i := range f.Cells {
		f.Cells[i] = Cell{R: ' '}
	}
}

// At returns the cell at (x, y), or a blank cell if out of bounds.
func (f *Frame) At(x, y int) Cell {
	if x < 0 || y < 0 || x >= f.W || y >= f.H {
		return Cell{R: ' '}
	}
	return f.Cells[y*f.W+x]
}

// Set writes rune r with style st at (x, y), returning the column advance (0, 1, or 2).
func (f *Frame) Set(x, y int, r rune, st Style) int {
	cw := widthCond.RuneWidth(r)
	if cw == 0 {
		return 0
	}
	if x < 0 || y < 0 || x >= f.W || y >= f.H {
		return cw
	}
	if cw == 2 && x == f.W-1 {
		r, cw = ' ', 1
	}
	idx := y*f.W + x
	f.clearWideOverlap(idx, x)
	if cw == 2 {
		f.clearWideOverlap(idx+1, x+1)
		f.Cells[idx] = Cell{R: r, Style: st, Wide: true}
		f.Cells[idx+1] = Cell{R: 0, Style: st}
		return 2
	}
	f.Cells[idx] = Cell{R: r, Style: st}
	return 1
}

func (f *Frame) clearWideOverlap(idx, x int) {
	c := f.Cells[idx]
	if c.Wide && x+1 < f.W {
		f.Cells[idx+1] = Cell{R: ' '}
	}
	if c.R == 0 && x > 0 {
		f.Cells[idx-1] = Cell{R: ' '}
	}
}

// Diff encodes the minimal ANSI update sequence to transform prev into next.
// If prev is nil or has different dimensions, a full redraw is emitted.
func Diff(prev, next *Frame) []byte {
	if next == nil || next.W <= 0 || next.H <= 0 {
		return nil
	}
	full := prev == nil || prev.W != next.W || prev.H != next.H
	seqs := next.Styles.snapshot()

	var buf bytes.Buffer
	buf.Grow(next.W * 4)

	started := false
	curX, curY := -1, -1
	curStyle := Style(0)

	ensureHeader := func() {
		if started {
			return
		}
		started = true
		buf.WriteString(syncBegin)
		if full {
			buf.WriteString(sgrReset)
			buf.WriteString("\x1b[2J")
		}
	}

	var numBuf [20]byte
	moveCursor := func(x, y int) {
		buf.WriteString("\x1b[")
		buf.Write(strconv.AppendInt(numBuf[:0], int64(y+1), 10))
		buf.WriteByte(';')
		buf.Write(strconv.AppendInt(numBuf[:0], int64(x+1), 10))
		buf.WriteByte('H')
		curX, curY = x, y
	}

	for y := 0; y < next.H; y++ {
		rowOff := y * next.W
		for x := 0; x < next.W; x++ {
			c := next.Cells[rowOff+x]
			if c.R == 0 {
				continue // trailing cell of a wide glyph
			}
			if full {
				if c.R == ' ' && c.Style == 0 {
					continue
				}
			} else {
				pc := prev.Cells[rowOff+x]
				if pc == c {
					continue
				}
			}

			ensureHeader()
			if curY != y || curX != x {
				moveCursor(x, y)
			}
			if c.Style != curStyle {
				if curStyle != 0 {
					buf.WriteString(sgrReset)
				}
				if int(c.Style) < len(seqs) {
					buf.WriteString(seqs[c.Style])
				}
				curStyle = c.Style
			}
			buf.WriteRune(c.R)
			if c.Wide {
				curX += 2
			} else {
				curX++
			}
		}
	}

	if !started {
		if full {
			// Blank full frame: clear once cleanly.
			buf.WriteString(syncBegin)
			buf.WriteString(sgrReset)
			buf.WriteString("\x1b[2J")
			buf.WriteString(syncEnd)
			return buf.Bytes()
		}
		return nil
	}

	if curStyle != 0 {
		buf.WriteString(sgrReset)
	}
	buf.WriteString(syncEnd)
	return buf.Bytes()
}

// Screen manages an alternate-screen terminal surface with double-buffered diffs.
type Screen struct {
	out    io.Writer
	front  *Frame
	back   *Frame
	closed bool
}

// Open enters the alternate screen buffer, hides the cursor, and returns a Screen.
func Open(w io.Writer) *Screen {
	_, _ = io.WriteString(w, enterAltScreen)
	return &Screen{out: w}
}

// Frame returns a cleared back-buffer sized to w x h ready for painting.
func (s *Screen) Frame(styles *Styles, w, h int) *Frame {
	if s.back == nil {
		s.back = NewFrame(styles, w, h)
		return s.back
	}
	s.back.Styles = styles
	s.back.Reset(w, h)
	return s.back
}

// Present writes the diff between the previous frame and f, then swaps buffers.
func (s *Screen) Present(f *Frame) {
	if s.closed || f == nil {
		return
	}
	if delta := Diff(s.front, f); len(delta) > 0 {
		_, _ = s.out.Write(delta)
	}
	s.front, s.back = f, s.front
}

// Invalidate forces the next Present to emit a full redraw.
func (s *Screen) Invalidate() {
	s.front = nil
}

// Close restores the cursor and exits the alternate screen buffer.
func (s *Screen) Close() {
	if s.closed {
		return
	}
	s.closed = true
	_, _ = io.WriteString(s.out, leaveAltScreen)
}
