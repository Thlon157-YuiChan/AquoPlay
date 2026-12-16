// Command aquoplay is a small terminal UI for streaming recordings stored on
// a DTCP-IP compatible recorder. It drives the pydtcpip CLI for discovery and
// playback, and hands the decoded MPEG-2 TS stream to ffplay.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/Thlon157-YuiChan/AquoPlay/recorder"
)

var (
	pydtcpipBin string
	ffplayBin   string
	mpvBin      string
)

// Type aliases keep the rest of main.go readable while delegating to the
// reusable recorder package.
type folder = recorder.Folder
type server = recorder.Server
type recording = recorder.Recording

type appState struct {
	servers       []server
	serverIdx     int
	folders       []folder
	recs          []recording
	currentFolder string
	viewMode      string
	serverURL     string
	serverName    string
	status        string
	err           string
	phase         int
}

const (
	phaseLoading = iota
	phaseServers
	phaseList
)

var state appState

var (
	app        *tview.Application
	mainList   *tview.List
	statusView *tview.TextView
	helpView   *tview.TextView
)

func (s *appState) subFolders(parentID string) []folder {
	var result []folder
	for _, f := range s.folders {
		if f.ParentID == parentID {
			result = append(result, f)
		}
	}
	return result
}

func (s *appState) recordingsInFolder(folderID string) []recording {
	var result []recording
	for _, r := range s.recs {
		if r.ParentID == folderID {
			result = append(result, r)
		}
	}
	return result
}

func (s *appState) parentFolder(folderID string) string {
	for _, f := range s.folders {
		if f.ID == folderID {
			return f.ParentID
		}
	}
	return ""
}

func humanSize(n int64) string {
	if n <= 0 {
		return "-"
	}
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%dB", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f%cB", float64(n)/float64(div), "KMGTPE"[exp])
}

func shortDate(s string) string {
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}

func shortDuration(s string) string {
	parts := strings.Split(s, ":")
	if len(parts) == 3 {
		h, _ := strconv.Atoi(parts[0])
		if h == 0 {
			return parts[1] + ":" + parts[2]
		}
		return strconv.Itoa(h) + ":" + parts[1] + ":" + parts[2]
	}
	return s
}

func setStatus(msg string) {
	state.status = msg
	if statusView != nil {
		statusView.SetText(msg)
	}
}

func populateServers() {
	mainList.Clear()
	for i, s := range state.servers {
		idx := i
		mainList.AddItem(fmt.Sprintf("%s  %s", s.Name, s.Model), s.URL, 0, func() {
			startBrowse(state.servers[idx].URL, state.servers[idx].Name)
		})
	}
	mainList.SetCurrentItem(0)
}

func populateList() {
	mainList.Clear()
	subFolders := state.subFolders(state.currentFolder)
	var recs []recording
	if state.currentFolder == "ALL" {
		recs = state.recs
	} else {
		recs = state.recordingsInFolder(state.currentFolder)
	}
	for _, f := range subFolders {
		title := f.Title
		if title == "" {
			title = f.ID
		}
		mainList.AddItem(fmt.Sprintf("[D] %s", title), "", 0, nil)
	}
	for _, rec := range recs {
		prefix := "E"
		if !rec.Encrypted {
			prefix = "F"
		}
		if rec.Broadcast {
			prefix = "L"
		}
		line := fmt.Sprintf("%s  %s  %7s  %6s  %s",
			prefix, shortDate(rec.Date), shortDuration(rec.Duration), humanSize(rec.Size), rec.Title)
		mainList.AddItem(line, "", 0, nil)
	}
	mainList.SetCurrentItem(0)
}

func handleSelect() {
	switch state.phase {
	case phaseServers:
		idx := mainList.GetCurrentItem()
		if idx >= 0 && idx < len(state.servers) {
			startBrowse(state.servers[idx].URL, state.servers[idx].Name)
		}
	case phaseList:
		subFolders := state.subFolders(state.currentFolder)
		var recs []recording
		if state.currentFolder == "ALL" {
			recs = state.recs
		} else {
			recs = state.recordingsInFolder(state.currentFolder)
		}
		idx := mainList.GetCurrentItem()
		if idx < len(subFolders) {
			if len(subFolders) > 0 {
				state.currentFolder = subFolders[idx].ID
				populateList()
				setStatus("")
			}
		} else {
			recIdx := idx - len(subFolders)
			if recIdx >= 0 && recIdx < len(recs) {
				playRecording(recs[recIdx])
			}
		}
	}
}

func startBrowse(url, name string) {
	state.serverURL = url
	state.serverName = name
	state.status = "録画を読み込んでいます..."
	setStatus(state.status)
	state.currentFolder = "0"
	go func() {
		res, err := recorder.Browse(context.Background(), url)
		app.QueueUpdateDraw(func() {
			if err != nil {
				setStatus(err.Error())
				state.phase = phaseList
				return
			}
			if len(res.Recordings) == 0 && len(res.Folders) == 0 {
				setStatus("録画が見つかりませんでした")
				state.phase = phaseList
				return
			}
			state.folders = res.Folders
			state.recs = res.Recordings
			state.phase = phaseList
			setStatus("")
			if state.currentFolder == "" {
				state.currentFolder = "0"
			}
			hasAll := false
			for _, f := range state.folders {
				if f.ID == "ALL" {
					hasAll = true
					break
				}
			}
			if !hasAll && len(state.recs) > 0 {
				state.folders = append([]folder{{ID: "ALL", Title: "すべての録画", ParentID: "0"}}, state.folders...)
			}
			subFolders := state.subFolders(state.currentFolder)
			recsInFolder := state.recordingsInFolder(state.currentFolder)
			if len(subFolders) > 0 || len(recsInFolder) > 0 {
				state.viewMode = "mixed"
				setStatus("")
			} else if len(state.recs) > 0 {
				state.viewMode = "recordings"
				state.currentFolder = "0"
				setStatus("フォルダ構造が異なるため、全録画を表示しています。")
			} else {
				state.viewMode = "recordings"
				setStatus("録画が見つかりませんでした。")
			}
			populateList()
		})
	}()
}

func startDiscover() {
	setStatus("レコーダーを探しています...")
	go func() {
		servers, err := recorder.Discover(context.Background(), 5)
		app.QueueUpdateDraw(func() {
			if err != nil {
				setStatus(err.Error())
				return
			}
			if len(servers) == 0 {
				setStatus("レコーダーが見つかりませんでした")
				return
			}
			state.servers = servers
			if len(servers) == 1 {
				state.serverURL = servers[0].URL
				state.serverName = servers[0].Name
				state.status = "録画を読み込んでいます..."
				setStatus(state.status)
				state.currentFolder = "0"
				startBrowse(state.serverURL, state.serverName)
			} else {
				state.phase = phaseServers
				populateServers()
				setStatus("")
			}
		})
	}()
}

func folderUp() {
	if state.currentFolder == "ALL" {
		state.currentFolder = "0"
		populateList()
		setStatus("")
		return
	}
	parent := state.parentFolder(state.currentFolder)
	if parent == "" {
		parent = "0"
	}
	if parent != state.currentFolder {
		state.currentFolder = parent
		populateList()
		setStatus("")
		for state.currentFolder != "0" && len(state.subFolders(state.currentFolder)) == 0 && len(state.recordingsInFolder(state.currentFolder)) == 0 && state.currentFolder != "ALL" {
			p := state.parentFolder(state.currentFolder)
			if p == "" || p == state.currentFolder {
				break
			}
			state.currentFolder = p
			populateList()
			setStatus("")
		}
	}
}

func playRecording(rec recording) {
	setStatus("再生を開始しています...")
	var playerBin string
	var playerArgs []string
	if mpvBin != "" {
		playerBin = mpvBin
		playerArgs = []string{"--no-terminal", "--force-seekable=no", "--cache=yes",
			"--demuxer-max-bytes=512MiB", "--demuxer-max-back-bytes=512MiB",
			"--cache-pause=no", "--keep-open=yes", "--title=" + rec.Title, "-"}
	} else {
		playerBin = ffplayBin
		playerArgs = []string{"-loglevel", "panic", "-nostats", "-autoexit",
			"-infbuf", "-window_title", rec.Title, "-i", "pipe:0"}
	}

	stream, err := recorder.StartStream(context.Background(), state.serverURL, rec.ID)
	if err != nil {
		setStatus("再生に失敗しました: " + err.Error())
		return
	}

	cmd := exec.Command(playerBin, playerArgs...)
	cmd.Stdin = stream.Stdout
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	app.Suspend(func() {
		cmd.Run()
		stream.Close()
	})
	setStatus("")
}

func reloadBrowse() {
	setStatus("録画を読み込んでいます...")
	startBrowse(state.serverURL, state.serverName)
}

func listRecordings(serverURL string) error {
	servers := []server{{URL: serverURL}}
	if serverURL == "" {
		discovered, err := recorder.Discover(context.Background(), 5)
		if err != nil {
			return err
		}
		servers = discovered
		if len(servers) == 0 {
			return fmt.Errorf("レコーダーが見つかりませんでした")
		}
	}
	for _, s := range servers {
		fmt.Printf("%s  %s  %s\n", s.Name, s.Model, s.URL)

		res, err := recorder.Browse(context.Background(), s.URL)
		if err != nil {
			return err
		}
		for _, rec := range res.Recordings {
			prefix := "E"
			if !rec.Encrypted {
				prefix = "F"
			}
			if rec.Broadcast {
				prefix = "L"
			}
			fmt.Printf("%s  %s  %7s  %6s  %s\n",
				prefix, shortDate(rec.Date), shortDuration(rec.Duration), humanSize(rec.Size), rec.Title)
		}
	}
	return nil
}

func dumpFolders(serverURL string) error {
	servers := []server{{URL: serverURL}}
	if serverURL == "" {
		discovered, err := recorder.Discover(context.Background(), 5)
		if err != nil {
			return err
		}
		servers = discovered
		if len(servers) == 0 {
			return fmt.Errorf("レコーダーが見つかりませんでした")
		}
	}
	for _, s := range servers {
		fmt.Printf("%s  %s  %s\n", s.Name, s.Model, s.URL)

		res, err := recorder.Browse(context.Background(), s.URL)
		if err != nil {
			return err
		}
		fmt.Println("=== Folders ===")
		for _, f := range res.Folders {
			fmt.Printf("  %s (parent: %s)\n", f.ID, f.ParentID)
		}
		fmt.Println("=== Recordings per folder ===")
		folderCounts := make(map[string]int)
		for _, r := range res.Recordings {
			folderCounts[r.ParentID]++
		}
		for folder, count := range folderCounts {
			fmt.Printf("  %s: %d recordings\n", folder, count)
		}
		fmt.Printf("Total: %d folders, %d recordings\n", len(res.Folders), len(res.Recordings))
	}
	return nil
}

func main() {
	list := flag.Bool("list", false, "list recordings without the terminal UI")
	folders := flag.Bool("folders", false, "list folder structure without the terminal UI")
	serverURL := flag.String("server", "", "device description URL (skip discovery)")
	flag.Parse()
	if *folders {
		if err := dumpFolders(*serverURL); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	if *list {
		if err := listRecordings(*serverURL); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	for _, bin := range []string{"pydtcpip", "ffplay"} {
		if _, err := exec.LookPath(bin); err != nil {
			fmt.Fprintf(os.Stderr, "%s が見つかりません。PATH を確認してください。\n", bin)
			os.Exit(1)
		}
	}

	pydtcpipBin, _ = exec.LookPath("pydtcpip")
	ffplayBin, _ = exec.LookPath("ffplay")
	mpvBin, _ = exec.LookPath("mpv")
	if pydtcpipBin == "" {
		pydtcpipBin = "pydtcpip"
	}
	if ffplayBin == "" {
		ffplayBin = "ffplay"
	}
	if os.Getenv("DISPLAY") == "" {
		os.Setenv("DISPLAY", ":0")
	}

	dataHome := os.Getenv("XDG_DATA_HOME")
	if dataHome == "" {
		dataHome = filepath.Join(os.Getenv("HOME"), ".local", "share")
	}
	if _, err := os.Stat(filepath.Join(dataHome, "pydtcpip", "credentials.env")); err != nil {
		fmt.Fprintf(os.Stderr, "警告: credentials.env が見つかりません (%s)。ストリーミング再生に失敗する可能性があります。\n", filepath.Join(dataHome, "pydtcpip", "credentials.env"))
	}

	app = tview.NewApplication()
	mainList = tview.NewList().ShowSecondaryText(false)
	mainList.SetSelectedBackgroundColor(tcell.ColorBlue)
	mainList.SetSelectedTextColor(tcell.ColorWhite)
	statusView = tview.NewTextView().SetDynamicColors(true)
	statusView.SetTextAlign(tview.AlignLeft)

	helpView = tview.NewTextView()
	helpView.SetTextAlign(tview.AlignLeft)
	helpView.SetText("↑↓/PgUp/PgDn: 選択  P/Enter: 開く/再生  Backspace: 戻る  r: 更新  Esc: レコーダー選択  q: 終了")

	root := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(mainList, 0, 1, true).
		AddItem(helpView, 1, 0, false).
		AddItem(statusView, 1, 0, false)

	app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Key() {
		case tcell.KeyCtrlC:
			app.Stop()
			return nil
		case tcell.KeyEnter:
			handleSelect()
			return nil
		}
		switch event.Rune() {
		case 'q':
			app.Stop()
			return nil
		case 'r':
			if state.phase == phaseList && state.serverURL != "" {
				reloadBrowse()
			}
			return nil
		case 'p', 'P':
			handleSelect()
			return nil
		}
		if event.Key() == tcell.KeyEscape {
			if state.phase == phaseList && len(state.servers) > 1 {
				state.phase = phaseServers
				populateServers()
				setStatus("")
			}
			return nil
		}
		if event.Key() == tcell.KeyBackspace || event.Key() == tcell.KeyBackspace2 {
			if state.phase == phaseList {
				folderUp()
			}
			return nil
		}
		return event
	})

	mainList.SetSelectedFunc(func(index int, mainText, secondaryText string, shortcut rune) {
		handleSelect()
	})

	if *serverURL != "" {
		state.serverURL = *serverURL
		state.status = "録画を読み込んでいます..."
		setStatus(state.status)
		state.currentFolder = "0"
		startBrowse(state.serverURL, "")
	} else {
		startDiscover()
	}

	if err := app.SetRoot(root, true).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
