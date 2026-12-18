// Package recorder provides a reusable Go frontend for pydtcpip: discovery of
// DTCP-IP recorders, browsing of their folder/recording trees, and streaming
// of a selected recording as a decoded MPEG-2 TS byte stream.
//
// The package uses goupnp for DLNA discovery/browsing and libdtcpip for
// DTCP-IP streaming.
package recorder

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// Server describes a discovered DTCP-IP recorder.
type Server struct {
	Name  string
	Model string
	URL   string
}

// Folder describes a container in the recorder's content tree.
type Folder struct {
	ID         string
	Title      string
	ParentID   string
	ChildCount *int
}

// Recording describes a single recording item.
type Recording struct {
	ID        string
	ParentID  string
	Title     string
	Date      string
	Duration  string
	Size      int64
	Encrypted bool
	URL       string
	Broadcast bool
}

// BrowseResult is the full content tree of a recorder.
type BrowseResult struct {
	Folders    []Folder
	Recordings []Recording
}

// Discover runs `pydtcpip discover` and parses its table output.
// Discover finds DTCP-IP / DLNA media servers on the network.
func Discover(ctx context.Context, timeoutSec int) ([]Server, error) {
	return discoverCD(ctx, timeoutSec)
}

// ParseServers parses the table printed by `pydtcpip discover`.
func ParseServers(out string) []Server {
	var servers []Server
	for _, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, "│") {
			continue
		}
		parts := strings.Split(line, "│")
		if len(parts) < 6 {
			continue
		}
		url := strings.TrimSpace(parts[5])
		if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
			continue
		}
		servers = append(servers, Server{
			Name:  strings.TrimSpace(parts[1]),
			Model: strings.TrimSpace(parts[3]),
			URL:   url,
		})
	}
	return servers
}

// Browse enumerates folders and recordings on a recorder.
// Browse enumerates folders and recordings on a recorder.
func Browse(ctx context.Context, serverURL string) (BrowseResult, error) {
	client, err := newCDClient(ctx, serverURL)
	if err != nil {
		return BrowseResult{}, err
	}
	folders, recs, err := browseAll(ctx, client, "0")
	if err != nil {
		return BrowseResult{}, err
	}
	if len(recs) == 0 && len(folders) == 0 {
		return BrowseResult{}, fmt.Errorf("録画が見つかりませんでした")
	}
	return BrowseResult{Folders: folders, Recordings: recs}, nil
}

// browseFolder is the JSON shape emitted by browse.py.
type browseFolder struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	ParentID   string `json:"parent_id"`
	ChildCount *int   `json:"child_count"`
}

// browseRecording is the JSON shape emitted by browse.py.
type browseRecording struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	ParentID  string `json:"parent_id"`
	Date      string `json:"date"`
	Duration  string `json:"duration"`
	Size      int64  `json:"size"`
	Encrypted bool   `json:"encrypted"`
	URL       string `json:"url"`
	Broadcast bool   `json:"broadcast"`
}

// browseResultJSON is the top-level JSON emitted by browse.py.
type browseResultJSON struct {
	Folders    []browseFolder    `json:"folders"`
	Recordings []browseRecording `json:"recordings"`
}

// ParseBrowseResult parses the JSON output of browse.py.
func ParseBrowseResult(data []byte) (BrowseResult, error) {
	var result browseResultJSON
	if err := json.Unmarshal(data, &result); err != nil {
		return BrowseResult{}, err
	}
	var folders []Folder
	for _, f := range result.Folders {
		folders = append(folders, Folder{
			ID:         f.ID,
			Title:      f.Title,
			ParentID:   f.ParentID,
			ChildCount: f.ChildCount,
		})
	}
	var recs []Recording
	for _, item := range result.Recordings {
		rec := Recording{
			ID:        item.ID,
			ParentID:  item.ParentID,
			Title:     strings.TrimSpace(item.Title),
			Date:      strings.TrimSpace(item.Date),
			Duration:  item.Duration,
			Size:      item.Size,
			Encrypted: item.Encrypted,
			URL:       item.URL,
			Broadcast: item.Broadcast,
		}
		if rec.Title == "" {
			rec.Title = filepath.Base(item.ID)
		}
		recs = append(recs, rec)
	}
	sort.SliceStable(recs, func(i, j int) bool {
		if recs[i].Date == recs[j].Date {
			return recs[i].Title < recs[j].Title
		}
		return recs[i].Date > recs[j].Date
	})
	return BrowseResult{Folders: folders, Recordings: recs}, nil
}
