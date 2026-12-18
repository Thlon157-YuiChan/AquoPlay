package recorder

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	dtcpip "github.com/Thlon157-YuiChan/libdtcpip/dtcpip"
)

// StreamProcess is a running stream whose Stdout yields the decoded MPEG-2 TS bytes.
type StreamProcess struct {
	Cmd    *exec.Cmd
	Stdout io.ReadCloser
	cancel context.CancelFunc
	clean  func()
	stop   chan struct{}
	done   chan struct{}
	once   sync.Once
}

// StartStream launches a DTCP-IP stream for the given recording and returns a
// handle whose Stdout is the decoded byte stream. The caller must call Close.
func StartStream(ctx context.Context, serverURL string, rec Recording) (*StreamProcess, error) {
	_ = serverURL
	store := dtcpip.NewDeviceStore("")
	creds, err := store.LoadCredentials("")
	if err != nil {
		return nil, err
	}
	srmPtr, _ := store.LoadSRM()
	var srm dtcpip.SRM
	if srmPtr != nil {
		srm = *srmPtr
	} else {
		srm = dtcpip.EmptySRM()
	}
	client := dtcpip.NewDTCPClient(creds, srm, func(s dtcpip.SRM) error { _ = store.SaveSRM(s); return nil }, 30*time.Second)
	// libdtcpip uses http.Client.Timeout as an overall request timeout, which
	// aborts long-running streams (and pauses) prematurely. Disable it.
	client.HTTPClient.Timeout = 0

	size := int(rec.Size)
	res := dtcpip.Resource{
		URL:           rec.URL,
		IsDTCP:        rec.Encrypted,
		CleartextSize: &size,
	}

	pr, pw := io.Pipe()
	sp := &StreamProcess{
		Stdout: pr,
		stop:   make(chan struct{}),
		done:   make(chan struct{}),
		clean:  func() {},
	}
	cctx, cancel := context.WithCancel(ctx)
	sp.cancel = cancel

	go func() {
		defer close(sp.done)
		defer pw.Close()
		_, err := client.Stream(res, func(data []byte) error {
			select {
			case <-sp.stop:
				return io.EOF
			case <-cctx.Done():
				return io.EOF
			default:
			}
			_, werr := pw.Write(data)
			return werr
		}, nil, nil)
		if err != nil {
			pw.CloseWithError(err)
		}
	}()

	return sp, nil
}

// Close terminates the stream and releases resources.
func (s *StreamProcess) Close() error {
	if s == nil {
		return nil
	}
	s.once.Do(func() {
		if s.cancel != nil {
			s.cancel()
		}
		close(s.stop)
		if s.Stdout != nil {
			s.Stdout.Close()
		}
		<-s.done
		if s.clean != nil {
			s.clean()
		}
	})
	return nil
}

// PlayCommand is retained for API compatibility but no longer supported.
func PlayCommand(serverURL string, rec Recording, playerBin, playerArgs string) (*exec.Cmd, func(), error) {
	return nil, func() {}, fmt.Errorf("PlayCommand is no longer supported; use StartStream")
}

// ShellQuote single-quotes a string for safe use in a shell command.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
