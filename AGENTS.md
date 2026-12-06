# AGENTS.md

## Project overview

`aquoplay` is a Go terminal UI (Bubble Tea) for browsing and streaming
recordings stored on a DTCP-IP compatible recorder. It shells out to the
`pydtcpip` Python CLI for discovery and embeds two Python helper scripts
(`recorder/browse.py`, `recorder/stream.py`) that drive `pydtcpip`'s
async API. The `recorder` package is also published as a reusable library.

- Module: `github.com/Thlon157-YuiChan/AquoPlay`
- Go 1.27.4 (README claims 1.23+; use whatever `go.mod` requires)
- Runtime deps: Python 3.13+ with `pydtcpip`, `mpv` (preferred) or `ffplay`

## Essential commands

```bash
go build -o aquoplay .          # build binary
go vet ./...                    # static analysis
go test ./...                   # (no test files exist yet)
go build -o aquoplay . && cp aquoplay ~/.local/bin/
```

Run:

```bash
aquoplay                                      # auto-discover recorders
aquoplay --server http://<ip>:<port>/         # direct URL
aquoplay --list                               # print recordings, no TUI
aquoplay --folders                            # dump folder tree
aquoplay --interface ...                      # (not a flag; use --server)
```

Flags are defined in `main()`: `--list`, `--folders`, `--server`.

## Architecture

- `main.go` — Bubble Tea app (`model`, `Update`, `View`). Phases:
  `phaseLoading` → `phaseServers` (when >1 recorder) → `phaseList`.
  Navigation is folder-based: `currentFolder` IDs, `subFolders`, `recordingsInFolder`,
  `parentFolder`. A synthetic folder id `"ALL"` shows every recording.
- `recorder/recorder.go` — `Server`/`Folder`/`Recording` types, `Discover`,
  `Browse`, `ParseServers`, `ParseBrowseResult`, `FindPython`.
- `recorder/stream.go` — `StartStream` (pipe stdout) and `PlayCommand`
  (builds `sh -c "python stream.py ... | player ..."`). `ShellQuote`.
- `recorder/browse.py`, `recorder/stream.py` — embedded via `//go:embed` and
  written to a temp dir at runtime, then executed with the discovered Python.

Data flow: `Discover` runs `pydtcpip discover` and parses its table output
(`│`-delimited, URL in column 5). `Browse` runs the embedded `browse.py`
which recursively walks containers via `server.browse_all` and emits JSON.
`PlayCommand` pipes `stream.py` stdout into mpv/ffplay.

## Python interpreter discovery (`FindPython`)

Order matters and is non-obvious:
1. `~/.local/share/uv/tools/pydtcpip/bin/python` (uv tool install) if it exists.
2. `python3.13` then `python3` on PATH, but only if `import pydtcpip` succeeds.
3. `uv` on PATH is detected but currently unused (no-op).

`Discover` itself shells out to the `pydtcpip` *executable* on PATH (not the
Python module), so `pydtcpip` must be installed as a console script.

## Gotchas / non-obvious

- `main()` hard-exits if `pydtcpip` or `ffplay` is missing from PATH; `mpv`
  is optional and preferred when present. It also forces `DISPLAY=:0` if unset.
- Credentials are read by pydtcpip from `$XDG_DATA_HOME/pydtcpip/credentials.env`
  (default `~/.local/share/pydtcpip/credentials.env`); missing file only warns.
- `stream.py` monkeypatches `pydtcpip.dtcp.pcp.decrypt_packet` (and the copy
  in `pydtcpip.client`) to handle E-EMI `0x0` (cleartext) recordings by
  stripping the PCP header. Do not remove this patch; E-EMI 0x0 recordings
  fail otherwise.
- `browse.py` deduplicates recordings by `id` and uses `browse_all` (paginated)
  so nothing is missed.
- `PlayCommand` returns a cleanup func that removes the temp dir; the caller
  (main.go `playCmd`) must invoke it in the `tea.ExecProcess` callback.
  `StartStream`'s stderr is drained and discarded.
- Folder root id is `"0"`; recordings with no parent default to the container
  being browsed. Mixed view is shown when the current folder has sub-folders
  or recordings; otherwise falls back to showing all recordings.
- `ShellQuote` uses single quotes; do not pass untrusted shell metacharacters
  expecting escaping beyond single-quote handling.
- No tests exist; `go test ./...` is a no-op. Verify with `go build`/`go vet`.
- Embedded scripts must be kept in sync with the `recorder` package expectations
  (JSON field names in `browseFolder`/`browseRecording`).

## Naming / style

- Type aliases in `main.go` (`folder`, `server`, `recording`) alias `recorder.*`.
- UI strings are in Japanese; keep that convention.
- Lipgloss styles: `titleStyle`, `selStyle`, `dimStyle`.
- Bubble Tea messages: `serversMsg`, `recordingsMsg`, `playbackDoneMsg`.