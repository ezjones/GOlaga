# GOlaga Progress

## Resume here — 2026-12-12 23:33

- **Branch:** `main` (local commits ahead of `origin/main` / `v0.2.1` — intentionally **not pushed**; test locally first)
- **Status:** `./bin/golaga` is rebuilt and all tests pass (`go test ./...`) with two local changes ready for user testing:
  1. **Per-event Kitty input fix** (`cmd/golaga/input.go`, `golaga_test.go`): tracks `HasEventType` per event so terminals emitting Kitty `;1:1`/`:3` on arrows (`ESC[1;1:1D` / `ESC[1;1:3D`) get instant zero-pause key-down/key-up movement, while printable keys without event types (`ESC[122u` for `Z`) fire cleanly without ever sticking.
  2. **Title-screen self-updater** (`cmd/golaga/updater.go`, `reexec_unix.go`, `reexec_windows.go`, `updater_test.go`, `main.go`, `render.go`, `Makefile`): checks `releases/latest` asynchronously on startup, shows an update banner on the title screen, and pressing `G` downloads, SHA-256 verifies, atomically replaces the binary, and relaunches (Unix) or prompts relaunch (Windows). Also adds `-version`.
- **Next action:** Ask the user how local `./bin/golaga` felt (left/right movement, `Z` firing, SFX sync, title update banner). Once approved, document `[G]` update & `-version` in `README.md`, push `main`, and publish **`v0.2.2`** built with `-trimpath -ldflags="-s -w -X main.version=v0.2.2"`.
- **Notes:**
  - Always verify fixes locally before pushing or releasing.
  - Keep the repo free of private data; `README.md` intentionally contains only an inspiration link to OLLIN (no upstream code/assets).
  - If `gh release create` hits the GraphQL rate limit, create/upload releases via GitHub REST API (`POST /repos/ezjones/GOlaga/releases`).
