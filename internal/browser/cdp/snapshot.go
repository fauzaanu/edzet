package cdp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

const (
	// MaxVisibleTextBytes is the strict upper bound on visible page text extracted in Snapshot.
	MaxVisibleTextBytes = 20_000

	defaultMaxAXNodes = 4_000
	ariaRefPrefix     = "aria-ref="
)

var (
	// ErrStaleRef indicates that an aria-ref belongs to an invalidated generation.
	ErrStaleRef = errors.New("cdp: stale aria-ref")
	// ErrRefNotFound indicates that an aria-ref does not exist in the current generation.
	ErrRefNotFound = errors.New("cdp: aria-ref not found")
	// ErrInvalidRef indicates a syntactically malformed aria-ref string.
	ErrInvalidRef = errors.New("cdp: invalid aria-ref format")
)

// RefTarget maps a short aria-ref back to its CDP session and backend DOM node.
type RefTarget struct {
	Ref              string `json:"ref"`
	SessionID        string `json:"sessionId,omitempty"`
	FrameID          string `json:"frameId,omitempty"`
	BackendDOMNodeID int64  `json:"backendDOMNodeId"`
	Role             string `json:"role"`
	Name             string `json:"name,omitempty"`
	Generation       uint64 `json:"generation"`
}

type nodeKey struct {
	sessionID        string
	backendDOMNodeID int64
}

// RefStore is a generation-scoped registry of aria-ref=<ns>-<gen>-<seq> identifiers.
type RefStore struct {
	mu         sync.RWMutex
	namespace  string
	generation uint64
	seq        uint64
	refs       map[string]RefTarget
	byNode     map[nodeKey]string
}

// NewRefStore creates a RefStore starting at generation 1 with the given namespace.
func NewRefStore(namespace string) *RefStore {
	ns := sanitizeRefNamespace(namespace)
	return &RefStore{
		namespace:  ns,
		generation: 1,
		refs:       make(map[string]RefTarget),
		byNode:     make(map[nodeKey]string),
	}
}

func sanitizeRefNamespace(ns string) string {
	ns = strings.TrimSpace(ns)
	if ns == "" {
		return "p"
	}
	var b strings.Builder
	for _, r := range ns {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "p"
	}
	return b.String()
}

// Generation returns the active ref generation number.
func (r *RefStore) Generation() uint64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.generation
}

// Invalidate bumps the generation counter and clears all registered refs.
func (r *RefStore) Invalidate() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.generation++
	r.seq = 0
	r.refs = make(map[string]RefTarget)
	r.byNode = make(map[nodeKey]string)
	return r.generation
}

// Register assigns (or reuses within the current generation) an aria-ref for a backend DOM node.
func (r *RefStore) Register(sessionID, frameID string, backendDOMNodeID int64, role, name string) string {
	r.mu.Lock()
	defer r.mu.Unlock()

	key := nodeKey{sessionID: sessionID, backendDOMNodeID: backendDOMNodeID}
	if existing, ok := r.byNode[key]; ok {
		target := r.refs[existing]
		target.Role = role
		target.Name = name
		if frameID != "" {
			target.FrameID = frameID
		}
		r.refs[existing] = target
		return existing
	}

	r.seq++
	ref := fmt.Sprintf("%s%s-%d-%d", ariaRefPrefix, r.namespace, r.generation, r.seq)
	r.refs[ref] = RefTarget{
		Ref:              ref,
		SessionID:        sessionID,
		FrameID:          frameID,
		BackendDOMNodeID: backendDOMNodeID,
		Role:             role,
		Name:             name,
		Generation:       r.generation,
	}
	r.byNode[key] = ref
	return ref
}

// Resolve looks up ref in the active generation. If ref belongs to an older or different
// generation of this store, ErrStaleRef is returned.
func (r *RefStore) Resolve(ref string) (RefTarget, error) {
	canonical, ns, gen, ok := parseAriaRef(ref)
	if !ok {
		return RefTarget{}, fmt.Errorf("%w: %q", ErrInvalidRef, ref)
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	if ns == r.namespace && gen != r.generation {
		return RefTarget{}, fmt.Errorf("%w: %s belongs to generation %d (current generation is %d)", ErrStaleRef, canonical, gen, r.generation)
	}
	if target, exists := r.refs[canonical]; exists {
		return target, nil
	}
	if ns != r.namespace {
		return RefTarget{}, fmt.Errorf("%w: %s (expected namespace %q)", ErrRefNotFound, canonical, r.namespace)
	}
	return RefTarget{}, fmt.Errorf("%w: %s", ErrRefNotFound, canonical)
}

// Count returns the number of currently active refs.
func (r *RefStore) Count() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.refs)
}

func parseAriaRef(raw string) (canonical string, ns string, gen uint64, ok bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", 0, false
	}
	body := trimmed
	if strings.HasPrefix(body, ariaRefPrefix) {
		body = strings.TrimPrefix(body, ariaRefPrefix)
	}

	lastDash := strings.LastIndexByte(body, '-')
	if lastDash <= 0 || lastDash == len(body)-1 {
		return "", "", 0, false
	}
	seqStr := body[lastDash+1:]
	if _, err := strconv.ParseUint(seqStr, 10, 64); err != nil {
		return "", "", 0, false
	}

	prefix := body[:lastDash]
	genDash := strings.LastIndexByte(prefix, '-')
	if genDash <= 0 || genDash == len(prefix)-1 {
		return "", "", 0, false
	}
	ns = prefix[:genDash]
	genStr := prefix[genDash+1:]
	g, err := strconv.ParseUint(genStr, 10, 64)
	if err != nil || g == 0 {
		return "", "", 0, false
	}

	return ariaRefPrefix + body, ns, g, true
}

// Viewport describes the current browser viewport dimensions.
type Viewport struct {
	Width             int     `json:"width"`
	Height            int     `json:"height"`
	DeviceScaleFactor float64 `json:"deviceScaleFactor,omitempty"`
}

// AXNode is a pruned, structured accessibility tree node.
type AXNode struct {
	Ref              string   `json:"ref,omitempty"`
	Role             string   `json:"role"`
	Name             string   `json:"name,omitempty"`
	Value            string   `json:"value,omitempty"`
	Description      string   `json:"description,omitempty"`
	SessionID        string   `json:"sessionId,omitempty"`
	FrameID          string   `json:"frameId,omitempty"`
	BackendDOMNodeID int64    `json:"backendDOMNodeId,omitempty"`
	Focused          bool     `json:"focused,omitempty"`
	Disabled         bool     `json:"disabled,omitempty"`
	Checked          string   `json:"checked,omitempty"`
	Expanded         *bool    `json:"expanded,omitempty"`
	Selected         bool     `json:"selected,omitempty"`
	Required         bool     `json:"required,omitempty"`
	Level            int      `json:"level,omitempty"`
	Children         []AXNode `json:"children,omitempty"`
}

// SnapshotOptions controls what PageSession.Snapshot collects.
type SnapshotOptions struct {
	IncludeImage  bool
	SavePath      string
	ImageFormat   string // "png" (default) or "jpeg"
	ImageQuality  int    // 1-100 for jpeg
	FullPage      bool
	MaxTextBytes  int
	MaxNodes      int
	IncludeHidden bool
}

// SnapshotResult captures the structured page state for automation and inspection.
type SnapshotResult struct {
	URL         string         `json:"url"`
	Title       string         `json:"title"`
	ContentType string         `json:"contentType,omitempty"`
	IsPDF       bool           `json:"isPdf,omitempty"`
	PDFURL      string         `json:"pdfUrl,omitempty"`
	Viewport    Viewport       `json:"viewport"`
	Generation  uint64         `json:"generation"`
	Tree        []AXNode       `json:"tree"`
	TreeText    string         `json:"treeText"`
	Text        string         `json:"text"`
	Truncated   bool           `json:"truncated"`
	Dialog      *DialogInfo    `json:"dialog,omitempty"`
	Console     []ConsoleEntry `json:"console,omitempty"`
	Network     []NetworkEntry `json:"network,omitempty"`
	Image       []byte         `json:"image,omitempty"`
	ImageFormat string         `json:"imageFormat,omitempty"`
	SavedPath   string         `json:"savedPath,omitempty"`
}

type cdpAXValue struct {
	Type  string          `json:"type"`
	Value json.RawMessage `json:"value"`
}

func (v *cdpAXValue) asString() string {
	if v == nil || len(v.Value) == 0 || string(v.Value) == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(v.Value, &s); err == nil {
		return s
	}
	return strings.TrimSpace(string(v.Value))
}

func (v *cdpAXValue) asBool() (bool, bool) {
	if v == nil || len(v.Value) == 0 {
		return false, false
	}
	var b bool
	if err := json.Unmarshal(v.Value, &b); err == nil {
		return b, true
	}
	s := strings.ToLower(v.asString())
	if s == "true" {
		return true, true
	}
	if s == "false" {
		return false, true
	}
	return false, false
}

func (v *cdpAXValue) asInt() (int, bool) {
	if v == nil || len(v.Value) == 0 {
		return 0, false
	}
	var n int
	if err := json.Unmarshal(v.Value, &n); err == nil {
		return n, true
	}
	return 0, false
}

type cdpAXProperty struct {
	Name  string     `json:"name"`
	Value cdpAXValue `json:"value"`
}

type cdpAXNode struct {
	NodeID           string          `json:"nodeId"`
	Ignored          bool            `json:"ignored"`
	Role             *cdpAXValue     `json:"role"`
	Name             *cdpAXValue     `json:"name"`
	Value            *cdpAXValue     `json:"value"`
	Description      *cdpAXValue     `json:"description"`
	Properties       []cdpAXProperty `json:"properties"`
	ChildIDs         []string        `json:"childIds"`
	BackendDOMNodeID int64           `json:"backendDOMNodeId"`
	FrameID          string          `json:"frameId"`
}

// Snapshot fetches the accessibility tree across the main frame and attached child iframes,
// assigns generation-scoped aria-refs, extracts bounded visible page text, gathers page
// metadata and diagnostics, and optionally captures a PNG/JPEG screenshot.
func (s *PageSession) Snapshot(ctx context.Context, opts SnapshotOptions) (SnapshotResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	maxText := opts.MaxTextBytes
	if maxText <= 0 || maxText > MaxVisibleTextBytes {
		maxText = MaxVisibleTextBytes
	}
	maxNodes := opts.MaxNodes
	if maxNodes <= 0 {
		maxNodes = defaultMaxAXNodes
	}

	mainRaw, err := s.fetchAXTree(ctx, s.sessionID)
	if err != nil {
		return SnapshotResult{}, fmt.Errorf("cdp: fetch main AX tree: %w", err)
	}

	budget := maxNodes
	mainTree := s.buildAXTree(mainRaw, s.sessionID, "", opts.IncludeHidden, &budget)

	// Fetch and merge attached child iframe AX trees.
	children := s.ChildSessions()
	for _, child := range children {
		if budget <= 0 {
			break
		}
		childRaw, childErr := s.fetchAXTree(ctx, child.SessionID)
		if childErr != nil {
			continue
		}
		childNodes := s.buildAXTree(childRaw, child.SessionID, child.FrameID, opts.IncludeHidden, &budget)
		if len(childNodes) == 0 {
			continue
		}
		if !attachChildTree(mainTree, child.FrameID, childNodes) {
			iframeName := child.Title
			if iframeName == "" {
				iframeName = RedactURL(child.URL)
			}
			mainTree = append(mainTree, AXNode{
				Role:      "iframe",
				Name:      iframeName,
				SessionID: child.SessionID,
				FrameID:   child.FrameID,
				Children:  childNodes,
			})
		}
	}

	// Extract URL, title, viewport, and visible text in a single Runtime.evaluate round-trip.
	meta, err := s.extractPageMetadata(ctx)
	if err != nil {
		// Fall back to tracked URL if Runtime.evaluate is unavailable (e.g. blocked by dialog).
		s.mu.RLock()
		meta.URL = s.currentURL
		s.mu.RUnlock()
	}

	text, truncated := truncateUTF8Bytes(meta.Text, maxText)
	isPDF, pdfURL := detectPDFPage(meta, children)

	res := SnapshotResult{
		URL:         meta.URL,
		Title:       meta.Title,
		ContentType: meta.ContentType,
		IsPDF:       isPDF,
		PDFURL:      pdfURL,
		Viewport:    meta.Viewport,
		Generation:  s.refs.Generation(),
		Tree:        mainTree,
		TreeText:    formatAXTree(mainTree),
		Text:        text,
		Truncated:   truncated,
		Dialog:      s.OpenDialog(),
		Console:     s.ConsoleEntries(),
		Network:     s.NetworkEntries(),
	}

	if opts.IncludeImage || opts.SavePath != "" {
		format := strings.ToLower(strings.TrimSpace(opts.ImageFormat))
		if format == "" {
			format = "png"
		}
		if format != "png" && format != "jpeg" {
			return SnapshotResult{}, fmt.Errorf("cdp: unsupported screenshot format %q (expected png or jpeg)", format)
		}
		params := map[string]any{
			"format": format,
		}
		if format == "jpeg" && opts.ImageQuality > 0 {
			q := opts.ImageQuality
			if q > 100 {
				q = 100
			}
			params["quality"] = q
		}
		if opts.FullPage {
			params["captureBeyondViewport"] = true
		}

		var shotResp struct {
			Data string `json:"data"`
		}
		if err := s.client.Call(ctx, s.sessionID, "Page.captureScreenshot", params, &shotResp); err != nil {
			return SnapshotResult{}, fmt.Errorf("cdp: Page.captureScreenshot: %w", err)
		}
		imgBytes, err := base64.StdEncoding.DecodeString(shotResp.Data)
		if err != nil {
			return SnapshotResult{}, fmt.Errorf("cdp: decode screenshot base64: %w", err)
		}
		res.ImageFormat = format
		if opts.IncludeImage {
			res.Image = imgBytes
		}
		if opts.SavePath != "" {
			if dir := filepath.Dir(opts.SavePath); dir != "" && dir != "." {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					return SnapshotResult{}, fmt.Errorf("cdp: create screenshot dir: %w", err)
				}
			}
			if err := os.WriteFile(opts.SavePath, imgBytes, 0o644); err != nil {
				return SnapshotResult{}, fmt.Errorf("cdp: save screenshot: %w", err)
			}
			res.SavedPath = opts.SavePath
		}
	}

	return res, nil
}

func (s *PageSession) fetchAXTree(ctx context.Context, sessionID string) ([]cdpAXNode, error) {
	var resp struct {
		Nodes []cdpAXNode `json:"nodes"`
	}
	if err := s.client.Call(ctx, sessionID, "Accessibility.getFullAXTree", nil, &resp); err != nil {
		return nil, err
	}
	return resp.Nodes, nil
}

const (
	pdfViewerExtensionPrefix = "chrome-extension://mhjfbmdgcfjbbpaeojofohoefgiehjai"
	pdfDOMTextThreshold      = 200
)

type pageMetadata struct {
	URL         string
	Title       string
	ContentType string
	HasPDFEmbed bool
	PDFSrc      string
	Viewport    Viewport
	Text        string
}

const pageMetadataExpr = `(() => {
	const doc = typeof document !== 'undefined' ? document : null;
	const href = typeof location !== 'undefined' ? String(location.href || '') : '';
	const contentType = doc ? String(doc.contentType || '') : '';
	let hasPdfEmbed = false;
	let pdfSrc = '';
	if (doc && typeof doc.querySelector === 'function') {
		const embed = doc.querySelector('embed[type="application/pdf"], embed[type="application/x-google-chrome-pdf"], object[type="application/pdf"], iframe[src^="chrome-extension://mhjfbmdgcfjbbpaeojofohoefgiehjai"]');
		if (embed) {
			hasPdfEmbed = true;
			const raw = String(embed.getAttribute('original-url') || embed.getAttribute('src') || embed.getAttribute('data') || '').trim();
			if (raw && raw !== 'about:blank') {
				try {
					pdfSrc = new URL(raw, href || undefined).href;
				} catch {
					pdfSrc = raw;
				}
			}
		}
	}
	return {
		url: href,
		title: doc ? String(doc.title || '') : '',
		contentType,
		hasPdfEmbed,
		pdfSrc,
		width: typeof window !== 'undefined' ? Number(window.innerWidth || 0) : 0,
		height: typeof window !== 'undefined' ? Number(window.innerHeight || 0) : 0,
		dpr: typeof window !== 'undefined' ? Number(window.devicePixelRatio || 1) : 1,
		text: (typeof document !== 'undefined' && document.body) ? String(document.body.innerText || '') : ''
	};
})()`

func (s *PageSession) extractPageMetadata(ctx context.Context) (pageMetadata, error) {
	var resp struct {
		Result struct {
			Value struct {
				URL         string  `json:"url"`
				Title       string  `json:"title"`
				ContentType string  `json:"contentType"`
				HasPDFEmbed bool    `json:"hasPdfEmbed"`
				PDFSrc      string  `json:"pdfSrc"`
				Width       int     `json:"width"`
				Height      int     `json:"height"`
				DPR         float64 `json:"dpr"`
				Text        string  `json:"text"`
			} `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := s.client.Call(ctx, s.sessionID, "Runtime.evaluate", map[string]any{
		"expression":    pageMetadataExpr,
		"returnByValue": true,
		"awaitPromise":  false,
	}, &resp); err != nil {
		return pageMetadata{}, err
	}
	if resp.ExceptionDetails != nil {
		return pageMetadata{}, errors.New(resp.ExceptionDetails.Text)
	}
	return pageMetadata{
		URL:         resp.Result.Value.URL,
		Title:       resp.Result.Value.Title,
		ContentType: resp.Result.Value.ContentType,
		HasPDFEmbed: resp.Result.Value.HasPDFEmbed,
		PDFSrc:      resp.Result.Value.PDFSrc,
		Viewport: Viewport{
			Width:             resp.Result.Value.Width,
			Height:            resp.Result.Value.Height,
			DeviceScaleFactor: resp.Result.Value.DPR,
		},
		Text: resp.Result.Value.Text,
	}, nil
}

func detectPDFPage(meta pageMetadata, children []FrameSessionInfo) (bool, string) {
	ct := strings.ToLower(strings.TrimSpace(meta.ContentType))
	if semi := strings.IndexByte(ct, ';'); semi >= 0 {
		ct = strings.TrimSpace(ct[:semi])
	}
	if ct == "application/pdf" {
		return true, firstHTTPURL(meta.URL, meta.PDFSrc)
	}

	domText := strings.TrimSpace(meta.Text)
	hasViewerChild := false
	for _, child := range children {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(child.URL)), pdfViewerExtensionPrefix) {
			hasViewerChild = true
			break
		}
	}
	if (meta.HasPDFEmbed || hasViewerChild) && len(domText) < pdfDOMTextThreshold {
		return true, firstHTTPURL(meta.PDFSrc, meta.URL)
	}
	if domText == "" && urlPathEndsWithPDF(meta.URL) {
		return true, firstHTTPURL(meta.URL, meta.PDFSrc)
	}
	return false, ""
}

func firstHTTPURL(candidates ...string) string {
	for _, raw := range candidates {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		u, err := url.Parse(trimmed)
		if err != nil {
			continue
		}
		scheme := strings.ToLower(u.Scheme)
		if (scheme == "http" || scheme == "https") && u.Host != "" {
			return trimmed
		}
	}
	return ""
}

func urlPathEndsWithPDF(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	return strings.HasSuffix(strings.ToLower(u.Path), ".pdf")
}

func (s *PageSession) buildAXTree(raw []cdpAXNode, sessionID, defaultFrameID string, includeHidden bool, budget *int) []AXNode {
	if len(raw) == 0 || *budget <= 0 {
		return nil
	}

	byID := make(map[string]*cdpAXNode, len(raw))
	hasParent := make(map[string]bool, len(raw))
	for i := range raw {
		n := &raw[i]
		byID[n.NodeID] = n
	}
	for i := range raw {
		for _, cid := range raw[i].ChildIDs {
			hasParent[cid] = true
		}
	}

	visited := make(map[string]bool, len(raw))
	var roots []*cdpAXNode
	for i := range raw {
		if !hasParent[raw[i].NodeID] {
			roots = append(roots, &raw[i])
		}
	}
	if len(roots) == 0 {
		roots = append(roots, &raw[0])
	}

	var out []AXNode
	for _, root := range roots {
		out = append(out, s.convertAXNode(root, byID, visited, sessionID, defaultFrameID, includeHidden, budget)...)
	}
	return out
}

func (s *PageSession) convertAXNode(
	n *cdpAXNode,
	byID map[string]*cdpAXNode,
	visited map[string]bool,
	sessionID string,
	defaultFrameID string,
	includeHidden bool,
	budget *int,
) []AXNode {
	if n == nil || *budget <= 0 || visited[n.NodeID] {
		return nil
	}
	visited[n.NodeID] = true

	role := strings.TrimSpace(n.Role.asString())
	lowerRole := strings.ToLower(role)

	// Always skip InlineTextBox noise nodes.
	if lowerRole == "inlinetextbox" {
		return nil
	}

	// Recursively collect pruned children first so hoisting preserves interactive descendants.
	var children []AXNode
	for _, cid := range n.ChildIDs {
		if *budget <= 0 {
			break
		}
		if child, ok := byID[cid]; ok {
			children = append(children, s.convertAXNode(child, byID, visited, sessionID, defaultFrameID, includeHidden, budget)...)
		}
	}

	// Ignored nodes are omitted while hoisting their non-ignored children.
	if n.Ignored && !includeHidden {
		return children
	}

	name := strings.TrimSpace(n.Name.asString())
	value := strings.TrimSpace(n.Value.asString())
	desc := strings.TrimSpace(n.Description.asString())

	// Skip empty StaticText nodes.
	if lowerRole == "statictext" && name == "" && value == "" {
		return nil
	}

	var (
		focused   bool
		disabled  bool
		focusable bool
		editable  bool
		checked   string
		expanded  *bool
		selected  bool
		required  bool
		level     int
	)
	for _, prop := range n.Properties {
		switch strings.ToLower(prop.Name) {
		case "focused":
			if b, ok := prop.Value.asBool(); ok {
				focused = b
			}
		case "disabled":
			if b, ok := prop.Value.asBool(); ok {
				disabled = b
			}
		case "focusable":
			if b, ok := prop.Value.asBool(); ok {
				focusable = b
			}
		case "editable":
			if v := strings.ToLower(prop.Value.asString()); v != "" && v != "false" {
				editable = true
			}
		case "checked":
			if v := strings.ToLower(prop.Value.asString()); v == "true" || v == "false" || v == "mixed" {
				checked = v
			}
		case "expanded":
			if b, ok := prop.Value.asBool(); ok {
				v := b
				expanded = &v
			}
		case "selected":
			if b, ok := prop.Value.asBool(); ok {
				selected = b
			}
		case "required":
			if b, ok := prop.Value.asBool(); ok {
				required = b
			}
		case "level":
			if l, ok := prop.Value.asInt(); ok && l > 0 {
				level = l
			}
		}
	}

	// Prune unnamed structural wrappers by hoisting their children.
	if isNoiseWrapperRole(lowerRole) && name == "" && value == "" && !focusable && !editable && !focused {
		return children
	}
	if role == "" && name == "" && value == "" {
		return children
	}

	frameID := n.FrameID
	if frameID == "" {
		frameID = defaultFrameID
	}

	node := AXNode{
		Role:             role,
		Name:             name,
		Value:            value,
		Description:      desc,
		SessionID:        sessionID,
		FrameID:          frameID,
		BackendDOMNodeID: n.BackendDOMNodeID,
		Focused:          focused,
		Disabled:         disabled,
		Checked:          checked,
		Expanded:         expanded,
		Selected:         selected,
		Required:         required,
		Level:            level,
		Children:         children,
	}

	if n.BackendDOMNodeID > 0 && (isReferenceableRole(lowerRole) || focusable || editable) {
		node.Ref = s.refs.Register(sessionID, frameID, n.BackendDOMNodeID, role, name)
	}

	*budget--
	return []AXNode{node}
}

func isNoiseWrapperRole(lowerRole string) bool {
	switch lowerRole {
	case "none", "presentation", "generic", "genericcontainer", "inlinetextbox", "linebreak":
		return true
	default:
		return false
	}
}

func isReferenceableRole(lowerRole string) bool {
	switch lowerRole {
	case
		// Interactive controls
		"button", "link", "textbox", "searchbox", "combobox", "listbox", "option",
		"checkbox", "radio", "switch", "slider", "spinbutton", "tab", "tabpanel",
		"menuitem", "menuitemcheckbox", "menuitemradio", "treeitem",
		"gridcell", "row", "columnheader", "rowheader", "summary",
		"menu", "menubar", "tablist", "toolbar", "radiogroup", "tree",
		"select", "textarea", "input",
		// Landmarks and key structural elements
		"navigation", "main", "banner", "contentinfo", "complementary",
		"form", "search", "region", "dialog", "alertdialog", "alert", "status",
		"article", "heading", "img", "table", "iframe":
		return true
	default:
		return false
	}
}

func attachChildTree(nodes []AXNode, frameID string, childNodes []AXNode) bool {
	if frameID == "" {
		return false
	}
	for i := range nodes {
		if strings.EqualFold(nodes[i].Role, "iframe") && nodes[i].FrameID == frameID {
			nodes[i].Children = append(nodes[i].Children, childNodes...)
			return true
		}
		if attachChildTree(nodes[i].Children, frameID, childNodes) {
			return true
		}
	}
	return false
}

func formatAXTree(nodes []AXNode) string {
	var b strings.Builder
	writeAXNodes(&b, nodes, 0)
	return strings.TrimRight(b.String(), "\n")
}

func writeAXNodes(b *strings.Builder, nodes []AXNode, depth int) {
	indent := strings.Repeat("  ", depth)
	for _, n := range nodes {
		b.WriteString(indent)
		b.WriteString("- ")
		if n.Role != "" {
			b.WriteString(n.Role)
		} else {
			b.WriteString("node")
		}
		if n.Name != "" {
			b.WriteByte(' ')
			b.WriteString(strconv.Quote(n.Name))
		}
		if n.Value != "" && n.Value != n.Name {
			b.WriteString(" value=")
			b.WriteString(strconv.Quote(n.Value))
		}
		var attrs []string
		if n.Level > 0 {
			attrs = append(attrs, fmt.Sprintf("level=%d", n.Level))
		}
		if n.Focused {
			attrs = append(attrs, "focused")
		}
		if n.Disabled {
			attrs = append(attrs, "disabled")
		}
		if n.Checked != "" {
			attrs = append(attrs, "checked="+n.Checked)
		}
		if n.Expanded != nil {
			attrs = append(attrs, fmt.Sprintf("expanded=%t", *n.Expanded))
		}
		if n.Selected {
			attrs = append(attrs, "selected")
		}
		if n.Required {
			attrs = append(attrs, "required")
		}
		if len(attrs) > 0 {
			b.WriteString(" (")
			b.WriteString(strings.Join(attrs, ", "))
			b.WriteByte(')')
		}
		if n.Ref != "" {
			b.WriteString(" [")
			b.WriteString(n.Ref)
			b.WriteByte(']')
		}
		b.WriteByte('\n')
		if len(n.Children) > 0 {
			writeAXNodes(b, n.Children, depth+1)
		}
	}
}

func truncateUTF8Bytes(s string, maxBytes int) (string, bool) {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s, false
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut], true
}
