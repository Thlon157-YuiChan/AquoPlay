# AGENTS.md

## Project overview

`aquoplay` is a Go terminal UI (tview) for browsing and streaming recordings
stored on a DTCP-IP compatible recorder. Discovery/browsing use goupnp (DLNA
ContentDirectory); streaming/decryption use libdtcpip (Go package, statically
linked). No Python runtime dependency.

- Module: `github.com/Thlon157-YuiChan/AquoPlay`
- Go 1.27.4
- Runtime deps: `mpv` (preferred) or `ffplay`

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
```

Flags: `--list`, `--folders`, `--server`.

## Architecture

- `main.go` — tview TUI app (`appState`). Phases:
  `phaseLoading` → `phaseServers` (when >1 recorder) → `phaseList`.
  Navigation is folder-based: `currentFolder` IDs, `subFolders`, `recordingsInFolder`,
  `parentFolder`. A synthetic folder id `"ALL"` shows every recording.
- `recorder/recorder.go` — `Server`/`Folder`/`Recording` types, `Discover`,
  `Browse`, `ParseBrowseResult`.
- `recorder/dlna.go` — goupnp-based DLNA discovery and ContentDirectory browse,
  DIDL-Lite parsing.
- `recorder/stream.go` — `StartStream` using libdtcpip (`DTCPClient.Stream`),
  writes decoded bytes to a pipe; `StreamProcess.Close`.

Data flow: `Discover` uses goupnp SSDP to find ContentDirectory services.
`Browse` recursively browses containers via ContentDirectory.Browse and parses
DIDL-Lite. `StartStream` uses libdtcpip to authenticate (AKE) and stream/
decrypt a recording to the player's stdin.

## Credentials

Read from `$XDG_DATA_HOME/pydtcpip/credentials.env`
(default `~/.local/share/pydtcpip/credentials.env`) via libdtcpip DeviceStore.

## Gotchas / non-obvious

- `main()` hard-exits if `ffplay` is missing from PATH; `mpv` is optional and
  preferred when present. It also forces `DISPLAY=:0` if unset.
- Folder root id is `"0"`; recordings with no parent default to the container
  being browsed.
- No tests exist; verify with `go build`/`go vet`.
- libdtcpip is pulled via `replace ../libdtcpip` for local development; for
  release, vendor or publish the module.

## Naming / style

- Type aliases in `main.go` (`folder`, `server`, `recording`) alias `recorder.*`.
- UI strings are in Japanese.
- tview primitives: `mainList` (tview.List), `statusView` (tview.TextView),
  `helpView`.
