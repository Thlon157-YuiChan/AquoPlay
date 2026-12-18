package recorder

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/huin/goupnp/dcps/av1"
)

type cdClient interface {
	Browse(objectID, browseFlag, filter string, startingIndex, requestedCount uint32, sortCriteria string) (string, uint32, uint32, uint32, error)
}

func newCDClient(ctx context.Context, serverURL string) (cdClient, error) {
	u, err := url.Parse(serverURL)
	if err != nil {
		return nil, err
	}
	if cs, err := av1.NewContentDirectory1ClientsByURLCtx(ctx, u); err == nil && len(cs) > 0 {
		return cs[0], nil
	}
	if cs, err := av1.NewContentDirectory2ClientsByURLCtx(ctx, u); err == nil && len(cs) > 0 {
		return cs[0], nil
	}
	if cs, err := av1.NewContentDirectory3ClientsByURLCtx(ctx, u); err == nil && len(cs) > 0 {
		return cs[0], nil
	}
	return nil, fmt.Errorf("ContentDirectory service not found at %s", serverURL)
}

func discoverCD(ctx context.Context, timeoutSec int) ([]Server, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)
	defer cancel()

	seen := map[string]bool{}
	var servers []Server
	add := func(name, model, loc string) {
		if seen[loc] {
			return
		}
		seen[loc] = true
		servers = append(servers, Server{Name: name, Model: model, URL: loc})
	}

	if cs, _, err := av1.NewContentDirectory1ClientsCtx(ctx); err == nil {
		for _, c := range cs {
			add(c.RootDevice.Device.FriendlyName, c.RootDevice.Device.ModelName, c.Location.String())
		}
	}
	if cs, _, err := av1.NewContentDirectory2ClientsCtx(ctx); err == nil {
		for _, c := range cs {
			add(c.RootDevice.Device.FriendlyName, c.RootDevice.Device.ModelName, c.Location.String())
		}
	}
	if cs, _, err := av1.NewContentDirectory3ClientsCtx(ctx); err == nil {
		for _, c := range cs {
			add(c.RootDevice.Device.FriendlyName, c.RootDevice.Device.ModelName, c.Location.String())
		}
	}
	if len(servers) == 0 {
		return nil, fmt.Errorf("レコーダーが見つかりませんでした")
	}
	return servers, nil
}

// DIDL parsing helpers
type didlRes struct {
	URL          string `xml:",chardata"`
	ProtocolInfo string `xml:"protocolInfo,attr"`
	Duration     string `xml:"duration,attr"`
	Size         string `xml:"size,attr"`
}

type didlContainer struct {
	ID         string  `xml:"id,attr"`
	ParentID   string  `xml:"parentID,attr"`
	ChildCount *string `xml:"childCount,attr"`
	Title      string  `xml:"title"`
}

type didlItem struct {
	ID       string    `xml:"id,attr"`
	ParentID string    `xml:"parentID,attr"`
	Title    string    `xml:"title"`
	Date     string    `xml:"date"`
	Res      []didlRes `xml:"res"`
}

type didlRoot struct {
	Containers []didlContainer `xml:"container"`
	Items      []didlItem      `xml:"item"`
}

func parseDIDL(raw string, containerID string) ([]Folder, []Recording) {
	var root didlRoot
	if err := xml.Unmarshal([]byte(raw), &root); err != nil {
		return nil, nil
	}
	var folders []Folder
	var recs []Recording
	for _, c := range root.Containers {
		cc := (*int)(nil)
		if c.ChildCount != nil {
			if v, err := strconv.Atoi(*c.ChildCount); err == nil {
				vv := v
				cc = &vv
			}
		}
		pid := c.ParentID
		if pid == "" {
			pid = containerID
		}
		title := strings.TrimSpace(c.Title)
		if title == "" {
			title = c.ID
		}
		folders = append(folders, Folder{
			ID:         c.ID,
			Title:      title,
			ParentID:   pid,
			ChildCount: cc,
		})
	}
	for _, it := range root.Items {
		// select res
		var chosen *didlRes
		for i := range it.Res {
			r := &it.Res[i]
			if strings.Contains(strings.ToLower(r.ProtocolInfo), "dtcp") {
				chosen = r
				break
			}
		}
		if chosen == nil && len(it.Res) > 0 {
			chosen = &it.Res[0]
		}
		if chosen == nil {
			continue
		}
		encrypted := strings.Contains(strings.ToLower(chosen.ProtocolInfo), "dtcp")
		var size int64
		if chosen.Size != "" {
			if v, err := strconv.ParseInt(chosen.Size, 10, 64); err == nil {
				size = v
			}
		}
		pid := it.ParentID
		if pid == "" {
			pid = containerID
		}
		title := strings.TrimSpace(it.Title)
		if title == "" {
			title = it.ID
		}
		recs = append(recs, Recording{
			ID:        it.ID,
			ParentID:  pid,
			Title:     title,
			Date:      strings.TrimSpace(it.Date),
			Duration:  chosen.Duration,
			Size:      size,
			Encrypted: encrypted,
			URL:       strings.TrimSpace(chosen.URL),
		})
	}
	return folders, recs
}

func browseAll(ctx context.Context, client cdClient, rootID string) ([]Folder, []Recording, error) {
	visited := map[string]bool{}
	var allFolders []Folder
	var allRecs []Recording
	pending := []string{rootID}
	for len(pending) > 0 {
		cid := pending[0]
		pending = pending[1:]
		if visited[cid] {
			continue
		}
		visited[cid] = true

		start := uint32(0)
		for {
			res, num, total, _, err := client.Browse(cid, "BrowseDirectChildren", "*", start, 100, "")
			if err != nil {
				break
			}
			folders, recs := parseDIDL(res, cid)
			allFolders = append(allFolders, folders...)
			allRecs = append(allRecs, recs...)
			for _, f := range folders {
				pending = append(pending, f.ID)
			}
			if num == 0 {
				break
			}
			start += num
			if total > 0 && start >= total {
				break
			}
			if total == 0 && num < 100 {
				break
			}
		}
	}

	// dedup recordings by id
	seen := map[string]bool{}
	var unique []Recording
	for _, r := range allRecs {
		if seen[r.ID] {
			continue
		}
		seen[r.ID] = true
		unique = append(unique, r)
	}
	// sort by date desc then title
	// simple sort
	for i := 0; i < len(unique); i++ {
		for j := i + 1; j < len(unique); j++ {
			if unique[j].Date > unique[i].Date || (unique[j].Date == unique[i].Date && unique[j].Title < unique[i].Title) {
				unique[i], unique[j] = unique[j], unique[i]
			}
		}
	}
	return allFolders, unique, nil
}
