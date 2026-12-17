package remote

import (
	"bytes"
	"context"
	"encoding/base64"
	"image/jpeg"
	"math"
	"strconv"
	"strings"
	"time"

	"edzet/internal/browser"
	"edzet/internal/model"
)

// BrowserDisplay is the desktop's embedded viewport. The phone cannot name
// a tab, pass a URL or script, or request a capture of the desktop.
type BrowserDisplay interface {
	ActiveTabID() string
	GetTab(string) (browser.TabState, error)
	RemoteFrame(context.Context, string) (browser.RemoteViewport, error)
	RemoteInput(context.Context, string, browser.TabState, string, float64, float64, float64, float64) error
}

// Keep just the identity of the last frame, never its pixels or page metadata.
type browserTarget struct {
	peer          context.Context
	document, tab string
	epoch         uint64
}

func browserAction(kind, value string) (action string, x, y, dy float64, ok bool) {
	if len(value) > 64 {
		return
	}
	switch kind {
	case "tap":
		a, b, found := strings.Cut(value, ",")
		x, errX := strconv.ParseFloat(a, 64)
		y, errY := strconv.ParseFloat(b, 64)
		return "click", x, y, 0, found && errX == nil && errY == nil && x >= 0 && x <= 1 && y >= 0 && y <= 1
	case "scroll":
		delta, err := strconv.ParseFloat(value, 64)
		return kind, 0.5, 0.5, delta, err == nil && delta != 0 && math.Abs(delta) <= 4096
	case "open", "frame":
		ok = value == ""
	case "back", "forward", "reload":
		action, ok = kind, value == ""
	}
	return
}

// Resolve one visible file per poll without loading every body in the vault.
func (s *Session) browserFile(ctx context.Context, id string) bool {
	if _, ok := s.active(ctx); !ok {
		return false
	}
	d, ok := s.visibleDocument(ctx, id)
	return ok && d.Kind == model.DocumentBrowser
}

func (s *Session) browserTab(document string) (browser.TabState, string) {
	id := s.browser.ActiveTabID()
	if id == "" {
		return browser.TabState{}, "no_page"
	}
	tab, err := s.browser.GetTab(id)
	if err != nil || tab.ID != id || !tab.Active || !tab.Visible {
		return browser.TabState{}, "no_page"
	}
	if tab.ProjectID != s.projectID || tab.DocumentID != document {
		return browser.TabState{}, "denied"
	}
	return tab, ""
}

func (s *Session) browserDisplay(peer context.Context, req command) []byte {
	if req.ProjectID != s.projectID || req.DocumentID == "" {
		return failure("denied")
	}
	action, x, y, dy, valid := browserAction(req.Kind, req.Value)
	if !valid || req != (command{request: req.request, Kind: req.Kind, Value: req.Value}) {
		return failure("invalid")
	}
	s.browserMu.Lock()
	defer s.browserMu.Unlock()
	doc := req.DocumentID
	if !s.browserFile(peer, doc) {
		return failure("denied")
	}
	if s.browser == nil {
		return failure("unavailable")
	}
	if req.Kind == "open" {
		s.lastFrame = browserTarget{}
		if s.navigate(peer, s.projectID, doc) != nil {
			return failure("blocked")
		}
		if !s.browserFile(peer, doc) {
			return failure("denied")
		}
	}
	ctx, cancel := context.WithTimeout(peer, 5*time.Second)
	defer cancel()
	tab, code := s.browserTab(doc)
	// The editor acknowledges the file selection after mounting Browser.
	// Native viewport visibility can arrive one render later.
	if req.Kind == "open" && code == "no_page" {
		ready := time.NewTicker(40 * time.Millisecond)
		defer ready.Stop()
		for i := 0; i < 15 && code == "no_page"; i++ {
			select {
			case <-ctx.Done():
				return failure("denied")
			case <-ready.C:
				tab, code = s.browserTab(doc)
			}
		}
		if !s.browserFile(ctx, doc) {
			return failure("denied")
		}
	}
	if code != "" {
		return failure(code)
	}
	if action != "" {
		if s.lastFrame != (browserTarget{peer, doc, tab.ID, tab.Epoch}) {
			return failure("stale")
		}
		// Consume the frame before dispatch. A failed capture must not allow
		// another tap against a page that may already have changed.
		s.lastFrame = browserTarget{}
		if err := s.browser.RemoteInput(ctx, doc, tab, action, x, y, 0, dy); err != nil {
			return failure("unavailable")
		}
		next, code := s.browserTab(doc)
		if code != "" || next.ID != tab.ID {
			return failure("stale")
		}
		tab = next // Back, forward and reload can advance the navigation epoch.
	}
	frame, err := s.browser.RemoteFrame(ctx, doc)
	if !s.browserFile(peer, doc) {
		return failure("denied")
	}
	current, code := s.browserTab(doc)
	if code != "" {
		return failure(code)
	}
	if current.ID != tab.ID || current.Epoch != tab.Epoch {
		return failure("stale")
	}
	if err != nil || ctx.Err() != nil {
		return failure("unavailable")
	}
	if len(frame.JPEG) == 0 {
		return failure("no_page")
	}
	if frame.TabID != tab.ID || frame.Epoch != tab.Epoch {
		return failure("stale")
	}
	if base64.StdEncoding.EncodedLen(len(frame.JPEG)) > (1<<20)-128 {
		return failure("too_large")
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(frame.JPEG))
	if err != nil || cfg.Width != frame.Width || cfg.Height != frame.Height || cfg.Width <= 0 || cfg.Height <= 0 {
		return failure("unavailable")
	}
	s.lastFrame = browserTarget{peer, doc, tab.ID, tab.Epoch}
	return encodeBrowserFrame(frame)
}

// The caller has validated the JPEG dimensions and encoded size.
func encodeBrowserFrame(frame browser.RemoteViewport) []byte {
	// Base64 and decimal dimensions need no JSON escaping. Append directly
	// to avoid copying the full frame out of a JSON encoder on every poll.
	reply := make([]byte, 0, base64.StdEncoding.EncodedLen(len(frame.JPEG))+128)
	reply = append(reply, `{"format":"browser","height":`...)
	reply = strconv.AppendInt(reply, int64(frame.Height), 10)
	reply = append(reply, `,"image":"`...)
	reply = base64.StdEncoding.AppendEncode(reply, frame.JPEG)
	reply = append(reply, `","ok":true,"width":`...)
	reply = strconv.AppendInt(reply, int64(frame.Width), 10)
	reply = append(reply, '}')
	return reply
}
