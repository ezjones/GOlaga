package main

import (
	"fmt"

	"github.com/ezjones/GOlaga/internal/screen"
)

// palette holds every interned true-color style used by the game.
type palette struct {
	white       screen.Style
	brightCyan  screen.Style
	cyan        screen.Style
	dimCyan     screen.Style
	blue        screen.Style
	deepBlue    screen.Style
	red         screen.Style
	brightRed   screen.Style
	orange      screen.Style
	yellow      screen.Style
	gold        screen.Style
	green       screen.Style
	brightGreen screen.Style
	magenta     screen.Style
	violet      screen.Style
	gray        screen.Style
	dimGray     screen.Style
	darkSlate   screen.Style
	boldWhite   screen.Style
	boldYellow  screen.Style
	boldRed     screen.Style
	boldCyan    screen.Style
	boldGreen   screen.Style
	boldMagenta screen.Style
}

func fgRGB(r, g, b uint8) string {
	return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", r, g, b)
}

func boldRGB(r, g, b uint8) string {
	return fmt.Sprintf("\x1b[1;38;2;%d;%d;%dm", r, g, b)
}

func newPalette(st *screen.Styles) palette {
	return palette{
		white:       st.Intern(fgRGB(245, 248, 255)),
		brightCyan:  st.Intern(fgRGB(120, 245, 255)),
		cyan:        st.Intern(fgRGB(50, 200, 235)),
		dimCyan:     st.Intern(fgRGB(35, 110, 145)),
		blue:        st.Intern(fgRGB(75, 145, 255)),
		deepBlue:    st.Intern(fgRGB(42, 74, 130)),
		red:         st.Intern(fgRGB(240, 62, 74)),
		brightRed:   st.Intern(fgRGB(255, 102, 112)),
		orange:      st.Intern(fgRGB(255, 154, 48)),
		yellow:      st.Intern(fgRGB(255, 224, 72)),
		gold:        st.Intern(fgRGB(230, 185, 45)),
		green:       st.Intern(fgRGB(62, 224, 128)),
		brightGreen: st.Intern(fgRGB(142, 255, 178)),
		magenta:     st.Intern(fgRGB(242, 82, 214)),
		violet:      st.Intern(fgRGB(156, 98, 255)),
		gray:        st.Intern(fgRGB(145, 160, 180)),
		dimGray:     st.Intern(fgRGB(82, 95, 114)),
		darkSlate:   st.Intern(fgRGB(42, 54, 70)),
		boldWhite:   st.Intern(boldRGB(255, 255, 255)),
		boldYellow:  st.Intern(boldRGB(255, 230, 82)),
		boldRed:     st.Intern(boldRGB(255, 76, 86)),
		boldCyan:    st.Intern(boldRGB(110, 245, 255)),
		boldGreen:   st.Intern(boldRGB(100, 255, 152)),
		boldMagenta: st.Intern(boldRGB(255, 110, 235)),
	}
}

// sprite is a multi-cell colored glyph block drawn centered on a cell.
type sprite struct {
	glyphs []string
	colors []string // single-letter color code per rune; '.' or ' ' = transparent
}

var (
	spritePlayer = [2]sprite{
		{
			glyphs: []string{
				"  ▲  ",
				"▄█◆█▄",
				"▀ ▀ ▀",
			},
			colors: []string{
				"  W  ",
				"RWBWR",
				"R O R",
			},
		},
		{
			glyphs: []string{
				"  ▲  ",
				"▄█◆█▄",
				"▀ ▄ ▀",
			},
			colors: []string{
				"  W  ",
				"RWBWR",
				"R C R",
			},
		},
	}

	spriteCaptured = sprite{
		glyphs: []string{
			"  ▲  ",
			"▄█◆█▄",
		},
		colors: []string{
			"  R  ",
			"MRYRM",
		},
	}

	spriteBee = [2]sprite{
		{
			glyphs: []string{
				"▀◈▀",
				"╱ ╲",
			},
			colors: []string{
				"YBY",
				"R R",
			},
		},
		{
			glyphs: []string{
				"▄◈▄",
				"╲ ╱",
			},
			colors: []string{
				"YBY",
				"R R",
			},
		},
	}

	spriteButterfly = [2]sprite{
		{
			glyphs: []string{
				"◄◆►",
				"▀▼▀",
			},
			colors: []string{
				"RWR",
				"BRB",
			},
		},
		{
			glyphs: []string{
				"▄◆▄",
				"◄▼►",
			},
			colors: []string{
				"RWR",
				"BRB",
			},
		},
	}

	spriteBossGreen = [2]sprite{
		{
			glyphs: []string{
				"▄▀█▀▄",
				"◄▀▼▀►",
			},
			colors: []string{
				"GYRYG",
				"GGYGG",
			},
		},
		{
			glyphs: []string{
				"▀▄█▄▀",
				"▄▀▼▀▄",
			},
			colors: []string{
				"GYRYG",
				"GGYGG",
			},
		},
	}

	spriteBossBlue = [2]sprite{
		{
			glyphs: []string{
				"▄▀█▀▄",
				"◄▀▼▀►",
			},
			colors: []string{
				"CYMYC",
				"CCYCC",
			},
		},
		{
			glyphs: []string{
				"▀▄█▄▀",
				"▄▀▼▀▄",
			},
			colors: []string{
				"CYMYC",
				"CCYCC",
			},
		},
	}

	titleLogo = []string{
		" ██████╗  ██████╗ ██╗      █████╗  ██████╗  █████╗ ",
		"██╔════╝ ██╔═══██╗██║     ██╔══██╗██╔════╝ ██╔══██╗",
		"██║  ███╗██║   ██║██║     ███████║██║  ███╗███████║",
		"██║   ██║██║   ██║██║     ██╔══██║██║   ██║██╔══██║",
		"╚██████╔╝╚██████╔╝███████╗██║  ██║╚██████╔╝██║  ██║",
		" ╚═════╝  ╚═════╝ ╚══════╝╚═╝  ╚═╝ ╚═════╝ ╚═╝  ╚═╝",
	}
)

func (p palette) colorCode(code byte) screen.Style {
	switch code {
	case 'W':
		return p.boldWhite
	case 'R':
		return p.red
	case 'B':
		return p.blue
	case 'C':
		return p.brightCyan
	case 'Y':
		return p.yellow
	case 'O':
		return p.orange
	case 'G':
		return p.green
	case 'M':
		return p.magenta
	case 'V':
		return p.violet
	default:
		return p.white
	}
}

func drawSprite(f *screen.Frame, pal palette, sp sprite, cx, cy int) {
	rows := len(sp.glyphs)
	if rows == 0 {
		return
	}
	y0 := cy - rows/2
	for r, line := range sp.glyphs {
		runes := []rune(line)
		cols := sp.colors[r]
		x0 := cx - len(runes)/2
		for c, ch := range runes {
			if ch == ' ' {
				continue
			}
			var code byte = 'W'
			if c < len(cols) {
				code = cols[c]
			}
			f.Set(x0+c, y0+r, ch, pal.colorCode(code))
		}
	}
}
