package api

import (
	"bufio"
	"os"
	"path/filepath"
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

func (h *logHub) Subscribe(deploymentID string) chan string {
	ch := make(chan string, 128)
	h.mu.Lock()
	if h.subs[deploymentID] == nil {
		h.subs[deploymentID] = map[chan string]bool{}
	}
	h.subs[deploymentID][ch] = true
	h.mu.Unlock()
	return ch
}

func (h *logHub) Unsubscribe(deploymentID string, ch chan string) {
	h.mu.Lock()
	delete(h.subs[deploymentID], ch)
	h.mu.Unlock()
}

func (h *logHub) Delete(deploymentID string) {
	os.Remove(h.path(deploymentID))
}
