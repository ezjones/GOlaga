package main

import (
	"math"

	"github.com/ezjones/GOlaga/internal/screen"
)

// brailleCanvas is a lightweight 2x4 sub-pixel canvas. Each terminal cell holds
// 8 braille dots and a priority-ordered Style, letting particle explosions,
// swoop trails, and tractor beam cones render at 2x4 sub-pixel smoothness
// underneath crisp character sprites.
type brailleCanvas struct {
	w, h  int
	dots  []uint8
	style []screen.Style
	prio  []uint8
}

var brailleBits = [4][2]uint8{
	{0x01, 0x08},
	{0x02, 0x10},
	{0x04, 0x20},
	{0x40, 0x80},
}

func (b *brailleCanvas) Reset(w, h int) {
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	n := w * h
	if cap(b.dots) < n {
		b.dots = make([]uint8, n)
		b.style = make([]screen.Style, n)
		b.prio = make([]uint8, n)
	}
	b.w, b.h = w, h
	b.dots = b.dots[:n]
	b.style = b.style[:n]
	b.prio = b.prio[:n]
	clear(b.dots)
	clear(b.style)
	clear(b.prio)
}

// Dot lights one sub-pixel at dot coordinates (dx in 0..2w-1, dy in 0..4h-1).
func (b *brailleCanvas) Dot(dx, dy int, st screen.Style, prio uint8) {
	if dx < 0 || dy < 0 || dx >= b.w*2 || dy >= b.h*4 {
		return
	}
	i := (dy/4)*b.w + dx/2
	b.dots[i] |= brailleBits[dy%4][dx%2]
	if prio >= b.prio[i] {
		b.prio[i] = prio
		b.style[i] = st
	}
}

// DotCell lights a sub-pixel using floating-point cell coordinates (cx, cy).
func (b *brailleCanvas) DotCell(cx, cy float64, st screen.Style, prio uint8) {
	b.Dot(int(math.Round(cx*2)), int(math.Round(cy*4)), st, prio)
}

// LineCell draws a sub-pixel line between two floating-point cell coordinates.
func (b *brailleCanvas) LineCell(x0, y0, x1, y1 float64, st screen.Style, prio uint8) {
	b.Line(
		int(math.Round(x0*2)), int(math.Round(y0*4)),
		int(math.Round(x1*2)), int(math.Round(y1*4)),
		st, prio,
	)
}

// Line draws a Bresenham line in dot coordinates.
func (b *brailleCanvas) Line(x0, y0, x1, y1 int, st screen.Style, prio uint8) {
	dx := x1 - x0
	if dx < 0 {
		dx = -dx
	}
	dy := y1 - y0
	if dy < 0 {
		dy = -dy
	}
	dy = -dy

	sx, sy := 1, 1
	if x0 > x1 {
		sx = -1
	}
	if y0 > y1 {
		sy = -1
	}
	for err := dx + dy; ; {
		b.Dot(x0, y0, st, prio)
		if x0 == x1 && y0 == y1 {
			return
		}
		e2 := 2 * err
		if e2 >= dy {
			err += dy
			x0 += sx
		}
		if e2 <= dx {
			err += dx
			y0 += sy
		}
	}
}

// CircleCell draws a crisp ring centered at cell coordinates (cx, cy) with radius r (in dot units).
func (b *brailleCanvas) CircleCell(cx, cy, r float64, st screen.Style, prio uint8) {
	if r <= 0.5 {
		b.DotCell(cx, cy, st, prio)
		return
	}
	steps := int(math.Ceil(2 * math.Pi * r))
	if steps < 12 {
		steps = 12
	}
	dcx := cx * 2
	dcy := cy * 4
	for i := 0; i < steps; i++ {
		a := (float64(i) / float64(steps)) * 2 * math.Pi
		dx := int(math.Round(dcx + math.Cos(a)*r))
		dy := int(math.Round(dcy + math.Sin(a)*r))
		b.Dot(dx, dy, st, prio)
	}
}

// Flush paints all lit braille cells onto a screen.Frame.
func (b *brailleCanvas) Flush(f *screen.Frame) {
	for y := 0; y < b.h; y++ {
		row := y * b.w
		for x := 0; x < b.w; x++ {
			i := row + x
			if d := b.dots[i]; d != 0 {
				f.Set(x, y, rune(0x2800)+rune(d), b.style[i])
			}
		}
	}
}
