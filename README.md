# GOlaga

A terminal version of Galaga written in Go, running at 60 FPS with 24-bit true color, a custom differential ANSI renderer, and a 2×4 Unicode Braille sub-pixel FX layer.

**Works over SSH!** Everything renders over standard ANSI escape sequences with zero GUI dependencies and silent audio fallback on headless servers.

![GOlaga terminal demo](docs/screenshots/demo.gif)

## Screenshots

| Title Screen | Wave Combat & Braille Explosions |
| :---: | :---: |
| ![GOlaga title screen](docs/screenshots/title.png) | ![GOlaga active gameplay](docs/screenshots/gameplay.png) |

| Boss Tractor Beam | Dual Fighter Mode |
| :---: | :---: |
| ![GOlaga boss tractor beam](docs/screenshots/tractor-beam.png) | ![GOlaga dual fighter mode](docs/screenshots/dual-fighter.png) |

## Features

- **60 FPS Differential Terminal Rendering** — Double-buffered cell-grid renderer (`internal/screen`) with interned 24-bit RGB styles and DEC synchronized output so only changed cells are written each frame.
- **Built-in 8-Bit Chiptune Audio** — Pure-Go polyphonic retro sound synthesizer (laser fire, Dual Fighter blasts, Boss armor pings, LFSR explosions, dive warbles, tractor beam hum, capture alarm, rescue & stage fanfares, `1UP` chime, and Game Over cadence) with instant mute (`M` / `-mute`) and silent fallback on headless machines.
- **2×4 Braille Sub-Pixel FX Layer** — Particle explosions, expanding shockwave rings, diving flight trails, and shimmering Boss tractor beam cones render at 2×4 sub-pixel resolution beneath crisp Unicode sprites.
- **Classic Galaga Mechanics**:
  - 4-row formations (Boss Galagas, Butterflies, and Bees) sweeping in along cubic Bézier entry paths.
  - 2-hit Boss Galagas that shift from green to electric blue after taking damage.
  - **Tractor Beam & Dual Fighter** — Let a hovering Boss capture your fighter, then destroy it to rescue your ship and dock into Dual Fighter mode for twin plasma streams and an extra hit shield.
  - **Challenging Stages** — Every 3rd stage launches 4 non-firing bonus ribbons; destroy all 24 enemies for a 5,000-point Perfect bonus.
  - Extra fighter at 20,000 points (and every 30,000 thereafter), plus full hit/miss accuracy stats on Game Over.
- **Responsive Multi-Protocol Controls**:
  - **Kitty Keyboard Protocol** (`CSI-u` with key-release events) with SOCD last-key-wins movement so holding Left and Right simultaneously never stalls the ship.
  - **SGR Mouse Tracking** for zero-lag horizontal steering and click-to-fire.
  - **Standard Terminal Fallback (`STD`)** with crisp step-nudge gliding and automatic auto-fire so pressing Space never interrupts OS key repeat.
  - Focus-loss reporting (`?1004h`) to release held keys when switching windows, plus optional Win32 Input Mode (`-win32`).
- **Title-Screen Self-Updater** — Checks GitHub Releases asynchronously on startup, displays a banner when a newer release is available, and lets you press `G` to download, SHA-256 verify, atomically swap the binary, and relaunch.
- **Adaptive Arcade Viewport** — Preserves an authentic arcade playfield aspect ratio across terminal sizes, framed by a 3-layer twinkling parallax starfield.

## Install

### Quick install (macOS & Linux)

```sh
curl -fsSL https://raw.githubusercontent.com/ezjones/GOlaga/main/install.sh | sh
golaga
```

You can override the destination or release tag with environment variables:

```sh
curl -fsSL https://raw.githubusercontent.com/ezjones/GOlaga/main/install.sh | \
  INSTALL_DIR="$HOME/.local/bin" VERSION="v0.2.2" sh
```

### With Go

```sh
go install github.com/ezjones/GOlaga/cmd/golaga@latest
golaga
```

### Prebuilt binaries

Download archives for Linux, macOS, and Windows (amd64 / arm64) from the [Releases](https://github.com/ezjones/GOlaga/releases/latest) page.

## Build from Source

### Requirements

- **Go 1.25** or newer
- A terminal with **24-bit true color** and a monospace font supporting Unicode block elements and Braille patterns (e.g., Kitty, Ghostty, WezTerm, Alacritty, iTerm2, Windows Terminal)

### Build and Run

```sh
git clone https://github.com/ezjones/GOlaga.git
cd GOlaga
make build        # builds ./bin/golaga
make run          # builds and launches GOlaga
```

Or using `go` directly:

```sh
go run ./cmd/golaga
```

### CLI Flags

| Flag | Description |
| :--- | :--- |
| `-version` | Print the installed GOlaga version and exit |
| `-mute` | Start with sound effects muted |
| `-debug-keys` | Print decoded terminal key events (protocol, key, phase, raw sequence) and exit on `Q` or `Ctrl+C` |
| `-win32` | Also request Win32 Input Mode (`?9001h`) |

## Controls

| Action | Input |
| :--- | :--- |
| Move left / right | `←` / `→`, `A` / `D`, `H` / `L`, or **Mouse move** |
| Immediate brake | `↓`, `S`, or `J` |
| Fire | `Z`, `X`, `Space`, or **Left click** |
| Toggle auto-fire | `F` |
| Toggle sound mute | `M` |
| Launch / Play again | `Enter`, `Space`, `Z`, or **Left click** |
| Self-update (title screen, when available) | `G` |
| Pause / Resume | `P` |
| Restart (paused or Game Over) | `R` |
| Quit | `Q`, `Esc`, or `Ctrl+C` |

## Scoring

| Enemy / Event | Formation | Diving / Beaming | Notes |
| :--- | :---: | :---: | :--- |
| **Bee** | 100 | 200 | 1 hit |
| **Butterfly** | 160 | 320 | 1 hit |
| **Boss Galaga** | 400 | 800 | 2 hits (green → blue); +800 bonus when rescuing a captured fighter |
| **Challenging Stage** | — | 100 / hit | 5,000 bonus for a Perfect clear (24/24) |

## Architecture

| Path | Responsibility |
| :--- | :--- |
| [`cmd/golaga/main.go`](cmd/golaga/main.go) | Raw terminal setup, protocol negotiation, 60 FPS loop, `SIGWINCH` resize handling |
| [`cmd/golaga/game.go`](cmd/golaga/game.go) | Simulation state, cubic Bézier squadrons, tractor beam & Dual Fighter rescue, collisions, stages |
| [`cmd/golaga/render.go`](cmd/golaga/render.go) | Viewport scaling, parallax starfield, HUD, title/pause/game-over screens, screen shake |
| [`cmd/golaga/braille.go`](cmd/golaga/braille.go) | 2×4 sub-pixel Unicode Braille canvas with priority-ordered true-color styling |
| [`cmd/golaga/sprites.go`](cmd/golaga/sprites.go) | Interned 24-bit RGB palette and animated multi-cell Unicode sprites |
| [`cmd/golaga/input.go`](cmd/golaga/input.go) | Legacy ANSI, Kitty `CSI-u`, Win32 Input Mode, and SGR mouse parser + SOCD input state |
| [`cmd/golaga/sound.go`](cmd/golaga/sound.go) | Pure-Go polyphonic 8-bit chiptune sound synthesizer and low-latency audio mixer |
| [`cmd/golaga/updater.go`](cmd/golaga/updater.go) | Async GitHub Releases update check, SHA-256 verification, atomic binary replacement, and relaunch |
| [`cmd/golaga/golaga_test.go`](cmd/golaga/golaga_test.go) | Tests for input decoding, SOCD & fallback motion, gameplay simulation, and differential rendering |
| [`internal/screen/screen.go`](internal/screen/screen.go) | Double-buffered differential ANSI terminal screen renderer and style interning |

## Testing

```sh
make test
# or
go test -v ./...
```

## Inspiration

Terminal rendering approach inspired by [OLLIN](https://github.com/CruzCortes/OLLIN).
