package api

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/prashantshirk/sitehost/internal/secrets"
)

// logHub stores deployment logs on disk (latest 10 per project enforced by
// worker cleanup) and fans out live lines to SSE subscribers.
type logHub struct {
	dir  string
	mu   sync.Mutex
	subs map[string]map[chan string]bool
}

func newLogHub(dir string) *logHub {
	os.MkdirAll(dir, 0o755)
	return &logHub{dir: dir, subs: map[string]map[chan string]bool{}}
}

func (h *logHub) path(deploymentID string) string {
	return filepath.Join(h.dir, deploymentID+".log")
}

func (h *logHub) Append(deploymentID, line string, knownSecrets ...string) {
	// One physical line per log entry: strip embedded newlines/control
	// chars so build output cannot forge platform log lines.
	line = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if r < 0x20 {
			return -1
		}
		return r
	}, line)
	if len(line) > 8192 {
		line = line[:8192] + "…[truncated]"
	}
	line = secrets.Redact(line, knownSecrets...)
	stamped := time.Now().UTC().Format("15:04:05") + " " + line
	h.mu.Lock()
	if f, err := os.OpenFile(h.path(deploymentID), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		// Cap stored log size at ~2 MB per deployment.
		if info, err := f.Stat(); err == nil && info.Size() < 2<<20 {
			f.WriteString(stamped + "\n")
		}
		f.Close()
	}
	for ch := range h.subs[deploymentID] {
		select {
		case ch <- stamped:
		default: // slow subscriber: drop rather than block the build
		}
	}
	h.mu.Unlock()
}

func (h *logHub) Lines(deploymentID string) []string {
	f, err := os.Open(h.path(deploymentID))
	if err != nil {
		return []string{}
	}
	defer f.Close()
	lines := []string{}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	return lines
}

// Subscribe snapshots stored lines and registers under one lock, so no line
// is missed or repeated. The channel is nil when caps are hit (20 per deployment, 200 total)
// so log streaming cannot exhaust file descriptors.
func (h *logHub) Subscribe(deploymentID string) ([]string, chan string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	total := 0
	for _, m := range h.subs {
		total += len(m)
	}
	if total >= 200 || len(h.subs[deploymentID]) >= 20 {
		return nil, nil
	}
	ch := make(chan string, 512)
	if h.subs[deploymentID] == nil {
		h.subs[deploymentID] = map[chan string]bool{}
	}
	h.subs[deploymentID][ch] = true
	return h.Lines(deploymentID), ch
}

func (h *logHub) Unsubscribe(deploymentID string, ch chan string) {
	h.mu.Lock()
	delete(h.subs[deploymentID], ch)
	h.mu.Unlock()
}

func (h *logHub) Delete(deploymentID string) {
	os.Remove(h.path(deploymentID))
}
