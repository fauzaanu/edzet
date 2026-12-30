package ai

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// idleTimeout ends a run whose provider sends nothing at all for this long.
// Any provider frame, streamed text, thinking update or Edzet MCP activity
// resets it, so a long run that keeps working is never cut off. Thinking
// that streams nothing at all for ten minutes counts as stalled.
var idleTimeout = 10 * time.Minute

var (
	errRunCancelled = errors.New("AI run cancelled")
	errRunIdle      = errors.New("AI run stopped responding")
)

func idleFailure() string {
	return idleFailureFor(idleTimeout)
}

func idleFailureFor(d time.Duration) string {
	if d <= 0 {
		d = idleTimeout
	}
	return fmt.Sprintf("The AI provider sent nothing for %s, so Edzet stopped the run. Try again.", idleLabel(d))
}

func idleLabel(d time.Duration) string {
	if d >= time.Minute && d%time.Minute == 0 {
		if d == time.Minute {
			return "1 minute"
		}
		return fmt.Sprintf("%d minutes", d/time.Minute)
	}
	return d.String()
}

// idleWatchdog calls expire once no activity arrives within the timeout.
type idleWatchdog struct {
	mu      sync.Mutex
	timer   *time.Timer
	timeout time.Duration
	paused  bool
	stopped bool
}

func newIdleWatchdog(timeout time.Duration, expire func()) *idleWatchdog {
	return &idleWatchdog{timer: time.AfterFunc(timeout, expire), timeout: timeout}
}

// touch records activity and restarts the countdown.
func (w *idleWatchdog) touch() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.paused && !w.stopped {
		w.timer.Reset(w.timeout)
	}
}

// pause holds the countdown while the run waits on another run, which has
// its own watchdog.
func (w *idleWatchdog) pause() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.paused = true
	w.timer.Stop()
}

func (w *idleWatchdog) resume() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.paused = false
	if !w.stopped {
		w.timer.Reset(w.timeout)
	}
}

func (w *idleWatchdog) stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stopped = true
	w.timer.Stop()
}

// tailBuffer keeps the last bytes a CLI wrote to stderr.
type tailBuffer struct {
	mu    sync.Mutex
	data  []byte
	limit int
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.data = append(b.data, p...)
	if len(b.data) > b.limit {
		b.data = append(b.data[:0], b.data[len(b.data)-b.limit:]...)
	}
	return len(p), nil
}

// lastLine returns the last non-empty stderr line, the CLI's usual summary
// of why it exited.
func (b *tailBuffer) lastLine() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	lines := strings.Split(strings.ToValidUTF8(string(b.data), ""), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			return line
		}
	}
	return ""
}
