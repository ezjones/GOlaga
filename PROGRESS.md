# GOlaga Progress

## Resume here — 2026-12-13 00:05

- **Branch:** `main` (clean, pushed to `origin/main` and tagged `v0.2.2`)
- **Latest release:** `v0.2.2` — fixes Kitty keyboard protocol alt-screen stack ordering (enter `\x1b[?1049h` before pushing `\x1b[>11u`), per-event Kitty input handling so printable keys never stick while arrows stay instant zero-pause, title-screen self-updater (`[G]` + `-version`), and README updates (`Works over SSH!`, `[G]`, `-version`).
- **Next action:** None pending — ready for new features or feedback.
- **Notes:**
  - Always verify fixes locally before pushing or releasing.
  - Keep the repo free of private data; `README.md` intentionally contains only an inspiration link to OLLIN (no upstream code/assets).
  - If `gh release create` hits the GraphQL rate limit, create/upload releases via GitHub REST API (`POST /repos/ezjones/GOlaga/releases`).
