package remote

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"image/jpeg"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"edzet/internal/browser"
	"edzet/internal/model"
	"edzet/internal/remote/transport"
	"golang.org/x/image/webp"
)

// BrowserDisplay is the desktop's embedded viewport. The phone cannot name
// a tab, pass a URL or script, or request a capture of the desktop.
type BrowserDisplay interface {
	ActiveTabID() string
	GetTab(string) (browser.TabState, error)
	RemoteFrame(context.Context, string) (browser.RemoteViewport, error)
	RemoteInput(context.Context, string, browser.TabState, string, float64, float64, float64, float64) error
}

type browserDisplayV2 interface {
	RemoteFrameWithOptions(context.Context, string, browser.CaptureOptions) (browser.RemoteViewport, error)
	RemoteViewportSet(context.Context, string, browser.TabState, browser.RemoteViewportOverride) error
	RemoteViewportClear(context.Context, string) error
	RemoteKeyInput(context.Context, string, browser.TabState, string, string) error
}

// Keep just the identity of the last frame, never its pixels or page metadata.
type browserTarget struct {
	peer          context.Context
	document, tab string
	epoch         uint64
}

var allowedBrowserInputKeys = map[string]bool{
	"Enter":      true,
	"Backspace":  true,
	"Tab":        true,
	"Escape":     true,
	"ArrowUp":    true,
	"ArrowDown":  true,
	"ArrowLeft":  true,
	"ArrowRight": true,
}

func browserAction(req command) (action string, x, y, dx, dy float64, ok bool) {
	if len(req.Value) > 64 {
		return
	}
	switch req.Kind {
	case "tap":
		if req.Value != "" {
			a, b, found := strings.Cut(req.Value, ",")
			x, errX := strconv.ParseFloat(a, 64)
			y, errY := strconv.ParseFloat(b, 64)
			return "click", x, y, 0, 0, found && errX == nil && errY == nil && !math.IsNaN(x) && !math.IsNaN(y) && x >= 0 && x <= 1 && y >= 0 && y <= 1
		}
		if req.X != nil && req.Y != nil {
			vx, vy := *req.X, *req.Y
			return "click", vx, vy, 0, 0, !math.IsNaN(vx) && !math.IsNaN(vy) && vx >= 0 && vx <= 1 && vy >= 0 && vy <= 1
		}
		return
	case "scroll":
		if req.Value != "" {
			delta, err := strconv.ParseFloat(req.Value, 64)
			return req.Kind, 0.5, 0.5, 0, delta, err == nil && !math.IsNaN(delta) && delta != 0 && math.Abs(delta) <= 4096
		}
		vx, vy := 0.5, 0.5
		if req.X != nil {
			vx = *req.X
		}
		if req.Y != nil {
			vy = *req.Y
		}
		vdx, vdy := 0.0, 0.0
		if req.DX != nil {
			vdx = *req.DX
		}
		if req.DY != nil {
			vdy = *req.DY
		}
		valid := !math.IsNaN(vx) && !math.IsNaN(vy) && vx >= 0 && vx <= 1 && vy >= 0 && vy <= 1 &&
			!math.IsNaN(vdx) && !math.IsNaN(vdy) && (vdx != 0 || vdy != 0) && math.Abs(vdx) <= 4096 && math.Abs(vdy) <= 4096
		return req.Kind, vx, vy, vdx, vdy, valid
	case "open", "frame":
		ok = req.Value == ""
	case "back", "forward", "reload":
		action, ok = req.Kind, req.Value == ""
	case "viewport":
		if req.Value != "" {
			return
		}
		if req.Reset {
			return "viewport", 0, 0, 0, 0, true
		}
		dpr := req.DPR
		if dpr == 0 {
			dpr = 1
		}
		valid := req.Width >= 280 && req.Width <= 1920 &&
			req.Height >= 320 && req.Height <= 2400 &&
			!math.IsNaN(dpr) && dpr >= 1 && dpr <= 3
		return "viewport", 0, 0, 0, 0, valid
	case "input":
		if req.Value != "" || (req.Text == "" && req.Key == "") {
			return
		}
		if req.Text != "" {
			if len(req.Text) > 512 || !utf8.ValidString(req.Text) || strings.ContainsFunc(req.Text, unicode.IsControl) {
				return
			}
		}
		if req.Key != "" && !allowedBrowserInputKeys[req.Key] {
			return
		}
		return "input", 0, 0, 0, 0, true
	}
	return
}

// resetBrowserState clears cached browser frame state and releases any active
// peer viewport override when the desktop switches projects.
func (s *Session) resetBrowserState() {
	s.browserMu.Lock()
	s.lastFrame = browserTarget{}
	s.lastFrameHash = nil
	var tabs []string
	for _, tabID := range s.viewportPeer {
		if tabID != "" {
			tabs = append(tabs, tabID)
		}
	}
	s.viewportPeer = nil
	disp := s.browser
	s.browserMu.Unlock()
	if len(tabs) > 0 {
		if v2, ok := disp.(browserDisplayV2); ok {
			for _, tabID := range tabs {
				go func(id string) { _ = v2.RemoteViewportClear(context.Background(), id) }(tabID)
			}
		}
	}
}

// Resolve one visible file per poll without loading every body in the vault.
// Caller holds s.browserMu, so never call SyncActiveProject directly here;
// return the new (path, projectID) so browserDisplay syncs after unlocking.
func (s *Session) browserFile(ctx context.Context, ap activeProject, id string) (ok bool, changed bool, nextPath string, nextID string) {
	if ctx.Err() != nil {
		return false, false, "", ""
	}
	path, proj, snapOK := s.workspace.ActiveProjectSnapshot()
	if !snapOK || path != ap.path || proj.ID != ap.project.ID {
		if snapOK {
			return false, true, path, proj.ID
		}
		return false, true, "", ""
	}
	d, visible := s.visibleDocumentVersion(ctx, ap.project.ID, id)
	return visible && d.Kind == model.DocumentBrowser, false, "", ""
}

func (s *Session) browserTab(ap activeProject, document string) (browser.TabState, string) {
	id := s.browser.ActiveTabID()
	if id == "" {
		return browser.TabState{}, "no_page"
	}
	tab, err := s.browser.GetTab(id)
	if err != nil || tab.ID != id || !tab.Active || !tab.Visible {
		return browser.TabState{}, "no_page"
	}
	if tab.ProjectID != ap.project.ID || tab.DocumentID != document {
		return browser.TabState{}, "denied"
	}
	return tab, ""
}

func (s *Session) clearPeerViewportLocked(peer context.Context, currentTab string) {
	if s.viewportPeer == nil {
		return
	}
	prevTab, ok := s.viewportPeer[peer]
	if !ok || prevTab == "" || prevTab == currentTab {
		return
	}
	delete(s.viewportPeer, peer)
	if v2, ok := s.browser.(browserDisplayV2); ok {
		go func(id string) { _ = v2.RemoteViewportClear(context.Background(), id) }(prevTab)
	}
}

func (s *Session) trackPeerViewportLocked(peer context.Context, tabID string, reset bool) {
	if s.viewportPeer == nil {
		s.viewportPeer = make(map[context.Context]string)
	}
	if reset {
		delete(s.viewportPeer, peer)
		return
	}
	_, alreadyTracked := s.viewportPeer[peer]
	s.viewportPeer[peer] = tabID
	if !alreadyTracked && peer != nil && peer.Done() != nil {
		context.AfterFunc(peer, func() {
			s.browserMu.Lock()
			id := s.viewportPeer[peer]
			delete(s.viewportPeer, peer)
			delete(s.lastFrameHash, peer)
			disp := s.browser
			s.browserMu.Unlock()
			if id != "" {
				if v2, ok := disp.(browserDisplayV2); ok {
					_ = v2.RemoteViewportClear(context.Background(), id)
				}
			}
		})
	}
}

func (s *Session) browserDisplay(ctx context.Context, req command) []byte {
	if req.DocumentID == "" {
		return failure("denied")
	}
	action, x, y, dx, dy, valid := browserAction(req)
	if !valid || !req.onlyBrowserFields() {
		return failure("invalid")
	}
	if req.Format != "" && req.Format != "webp" && req.Format != "jpeg" {
		return failure("invalid")
	}
	if req.Quality != 0 && (req.Quality < 40 || req.Quality > 90) {
		return failure("invalid")
	}
	if req.MaxWidth < 0 || req.MaxHeight < 0 || req.MaxWidth > 4096 || req.MaxHeight > 4096 {
		return failure("invalid")
	}
	ap, fail := s.requireProject(ctx, req.ProjectID)
	if fail != nil {
		return fail
	}
	peer := peerOf(ctx)
	caps := s.capsFor(ctx)
	isV2 := caps.browserV2 || req.Format != "" || req.LastHash != "" || req.Quality != 0 || req.MaxWidth != 0 || req.MaxHeight != 0 ||
		req.Kind == "viewport" || req.Kind == "input"

	var syncAfter func()
	defer func() {
		if syncAfter != nil {
			syncAfter()
		}
	}()

	s.browserMu.Lock()
	defer s.browserMu.Unlock()
	checkFile := func(c context.Context, docID string) []byte {
		ok, changed, nextPath, nextID := s.browserFile(c, ap, docID)
		if ok {
			return nil
		}
		if changed {
			syncAfter = func() { s.SyncActiveProject(nextPath, nextID) }
			return s.projectMismatchReply(ctx)
		}
		return failure("denied")
	}
	doc := req.DocumentID
	if failReply := checkFile(ctx, doc); failReply != nil {
		return failReply
	}
	if s.browser == nil {
		return failure("unavailable")
	}
	if req.Kind == "open" {
		s.lastFrame = browserTarget{}
		if s.lastFrameHash != nil {
			delete(s.lastFrameHash, peer)
		}
		if s.navigate(ctx, ap.project.ID, doc) != nil {
			return failure("blocked")
		}
		if failReply := checkFile(ctx, doc); failReply != nil {
			return failReply
		}
	}
	rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tab, code := s.browserTab(ap, doc)
	// The editor acknowledges the file selection after mounting Browser.
	// Native viewport visibility can arrive one render later.
	if req.Kind == "open" && code == "no_page" {
		ready := time.NewTicker(40 * time.Millisecond)
		defer ready.Stop()
		for i := 0; i < 15 && code == "no_page"; i++ {
			select {
			case <-rctx.Done():
				return failure("denied")
			case <-ready.C:
				tab, code = s.browserTab(ap, doc)
			}
		}
		if failReply := checkFile(rctx, doc); failReply != nil {
			return failReply
		}
	}
	if code != "" {
		return failure(code)
	}
	// If peer switched tabs while holding a viewport override on another tab, restore it.
	s.clearPeerViewportLocked(peer, tab.ID)

	if action == "viewport" {
		v2, ok := s.browser.(browserDisplayV2)
		if !ok {
			return failure("unavailable")
		}
		dpr := req.DPR
		if dpr == 0 {
			dpr = 1
		}
		ov := browser.RemoteViewportOverride{
			Width:  req.Width,
			Height: req.Height,
			DPR:    dpr,
			Mobile: req.Mobile,
			Reset:  req.Reset,
		}
		if err := v2.RemoteViewportSet(rctx, doc, tab, ov); err != nil {
			return failure("unavailable")
		}
		s.trackPeerViewportLocked(peer, tab.ID, req.Reset)
		if s.lastFrameHash != nil {
			delete(s.lastFrameHash, peer)
		}
	} else if action == "input" {
		if s.lastFrame != (browserTarget{peer, doc, tab.ID, tab.Epoch}) {
			return failure("stale")
		}
		v2, ok := s.browser.(browserDisplayV2)
		if !ok {
			return failure("unavailable")
		}
		s.lastFrame = browserTarget{}
		if err := v2.RemoteKeyInput(rctx, doc, tab, req.Text, req.Key); err != nil {
			return failure("unavailable")
		}
		next, code := s.browserTab(ap, doc)
		if code != "" || next.ID != tab.ID {
			return failure("stale")
		}
		tab = next
	} else if action != "" {
		if s.lastFrame != (browserTarget{peer, doc, tab.ID, tab.Epoch}) {
			return failure("stale")
		}
		// Consume the frame before dispatch. A failed capture must not allow
		// another tap against a page that may already have changed.
		s.lastFrame = browserTarget{}
		if err := s.browser.RemoteInput(rctx, doc, tab, action, x, y, dx, dy); err != nil {
			return failure("unavailable")
		}
		next, code := s.browserTab(ap, doc)
		if code != "" || next.ID != tab.ID {
			return failure("stale")
		}
		tab = next // Back, forward and reload can advance the navigation epoch.
	}

	captureOpts := browser.CaptureOptions{
		Format:    req.Format,
		Quality:   req.Quality,
		MaxWidth:  req.MaxWidth,
		MaxHeight: req.MaxHeight,
	}
	if captureOpts.Format == "" {
		if isV2 {
			captureOpts.Format = "webp"
		} else {
			captureOpts.Format = "jpeg"
		}
	}

	capture := func() (browser.RemoteViewport, error) {
		if v2, ok := s.browser.(browserDisplayV2); ok && isV2 {
			return v2.RemoteFrameWithOptions(rctx, doc, captureOpts)
		}
		return s.browser.RemoteFrame(rctx, doc)
	}

	frame, err := capture()
	if failReply := checkFile(ctx, doc); failReply != nil {
		return failReply
	}
	current, code := s.browserTab(ap, doc)
	if code != "" {
		return failure(code)
	}
	// For browser_v2 frame polls, seamlessly adopt a new navigation epoch
	// instead of returning failure("stale") and disconnecting the stream.
	if isV2 && req.Kind == "frame" && current.ID == tab.ID && (current.Epoch != tab.Epoch || (err == nil && frame.Epoch != current.Epoch)) {
		tab = current
		frame, err = capture()
		if failReply := checkFile(ctx, doc); failReply != nil {
			return failReply
		}
		current, code = s.browserTab(ap, doc)
		if code != "" {
			return failure(code)
		}
		tab = current
	}
	if current.ID != tab.ID || current.Epoch != tab.Epoch {
		return failure("stale")
	}
	if err != nil || rctx.Err() != nil {
		return failure("unavailable")
	}
	imgBytes := frame.Data
	if len(imgBytes) == 0 {
		imgBytes = frame.JPEG
	}
	if len(imgBytes) == 0 {
		return failure("no_page")
	}
	if frame.TabID != tab.ID || frame.Epoch != tab.Epoch {
		return failure("stale")
	}
	format := frame.Format
	if format == "" {
		format = "jpeg"
	}
	if !caps.bin && base64.StdEncoding.EncodedLen(len(imgBytes)) > (1<<20)-256 {
		return failure("too_large")
	}
	if caps.bin && len(imgBytes) > (1<<20)-512 {
		return failure("too_large")
	}
	var imgW, imgH int
	if format == "webp" {
		cfg, decErr := webp.DecodeConfig(bytes.NewReader(imgBytes))
		if decErr != nil {
			return failure("unavailable")
		}
		imgW, imgH = cfg.Width, cfg.Height
	} else {
		cfg, decErr := jpeg.DecodeConfig(bytes.NewReader(imgBytes))
		if decErr != nil {
			return failure("unavailable")
		}
		imgW, imgH = cfg.Width, cfg.Height
	}
	if imgW != frame.Width || imgH != frame.Height || imgW <= 0 || imgH <= 0 {
		return failure("unavailable")
	}
	prevTarget := s.lastFrame
	s.lastFrame = browserTarget{peer, doc, tab.ID, tab.Epoch}

	if !isV2 {
		return encodeBrowserFrame(frame)
	}

	hash := fnv64aHex(imgBytes)
	prevHash := ""
	if s.lastFrameHash != nil && prevTarget == s.lastFrame {
		prevHash = s.lastFrameHash[peer]
	}
	if req.Kind == "frame" && ((req.LastHash != "" && req.LastHash == hash) || (prevHash != "" && prevHash == hash)) {
		return encode(map[string]any{
			"ok":         true,
			"format":     "browser",
			"epoch":      tab.Epoch,
			"unchanged":  true,
			"hash":       hash,
			"canBack":    tab.CanGoBack || frame.CanBack,
			"canForward": tab.CanGoForward || frame.CanForward,
		})
	}
	if s.lastFrameHash == nil {
		s.lastFrameHash = make(map[context.Context]string)
	}
	s.lastFrameHash[peer] = hash

	cssW, cssH := frame.CSSWidth, frame.CSSHeight
	if cssW <= 0 || cssH <= 0 {
		cssW, cssH = frame.Width, frame.Height
	}
	mime := "image/jpeg"
	if format == "webp" {
		mime = "image/webp"
	}
	canBack := tab.CanGoBack || frame.CanBack
	canForward := tab.CanGoForward || frame.CanForward
	if caps.bin {
		hdr, err := json.Marshal(map[string]any{
			"ok":         true,
			"format":     "browser",
			"mime":       mime,
			"width":      frame.Width,
			"height":     frame.Height,
			"cssWidth":   cssW,
			"cssHeight":  cssH,
			"epoch":      tab.Epoch,
			"hash":       hash,
			"canBack":    canBack,
			"canForward": canForward,
		})
		if err != nil {
			return failure("too_large")
		}
		if packed, ok := transport.PackBinary(hdr, imgBytes, false); ok {
			return packed
		}
		return failure("too_large")
	}
	return encode(map[string]any{
		"ok":         true,
		"format":     "browser",
		"mime":       mime,
		"width":      frame.Width,
		"height":     frame.Height,
		"cssWidth":   cssW,
		"cssHeight":  cssH,
		"epoch":      tab.Epoch,
		"hash":       hash,
		"canBack":    canBack,
		"canForward": canForward,
		"image":      imgBytes,
	})
}

func fnv64aHex(data []byte) string {
	h := fnv.New64a()
	_, _ = h.Write(data)
	return fmt.Sprintf("%016x", h.Sum64())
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
