// Package remote projects a scoped view of one running Edzet
// workspace. Pairing includes Chat and project changes within that vault.
package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"sync"

	"edzet/internal/app"
	"edzet/internal/model"
	"edzet/internal/remote/transport"
)

type Navigate func(ctx context.Context, projectID, documentID string) error

var serverCaps = []string{"gzip", "bin", "mux", "pages_v2", "wb_v2", "chat_delta", "browser_v2"}

type peerCaps struct {
	gzip      bool
	bin       bool
	mux       bool
	pagesV2   bool
	wbV2      bool
	chatDelta bool
	browserV2 bool
}

type Session struct {
	access        *access
	workspace     *app.Workspace
	projectID     string
	path          string
	navigate      Navigate
	sidebarReader SidebarReader
	browser       BrowserDisplay
	browserMu     sync.Mutex
	lastFrame     browserTarget
	lastFrameHash map[context.Context]string
	viewportPeer  map[context.Context]string // peer -> tabID with active viewport override
	mu            sync.Mutex
	pages         *pageTransfer
	cache         *renderCache
	caps          map[context.Context]peerCaps
}

// NewSession pins the grant before a phone can connect. A phone never chooses
// the vault, even on reconnect.
func NewSession(ctx context.Context, workspace *app.Workspace, path string, navigate Navigate) (*Session, error) {
	folder, err := workspace.GetOpenFolder(ctx)
	if err != nil || path == "" || folder.Path != path || folder.Workspace.ID == "" || navigate == nil {
		return nil, errors.New("Edzet Remote requires the authorized vault to be open")
	}
	return &Session{
		workspace: workspace,
		projectID: folder.Workspace.ID,
		path:      path,
		navigate:  navigate,
		cache:     newRenderCache(defaultRenderCacheBytes),
	}, nil
}

func peerOf(ctx context.Context) context.Context {
	return transport.PeerContext(ctx)
}

func (s *Session) getCache() *renderCache {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cache == nil {
		s.cache = newRenderCache(defaultRenderCacheBytes)
	}
	return s.cache
}

func (s *Session) clearCache() {
	s.mu.Lock()
	c := s.cache
	s.mu.Unlock()
	if c != nil {
		c.Clear()
	}
}

func (s *Session) setCaps(ctx context.Context, list []string) {
	peer := peerOf(ctx)
	var c peerCaps
	for _, capName := range list {
		switch capName {
		case "gzip":
			c.gzip = true
		case "bin":
			c.bin = true
		case "mux":
			c.mux = true
		case "pages_v2":
			c.pagesV2 = true
		case "wb_v2":
			c.wbV2 = true
		case "chat_delta":
			c.chatDelta = true
		case "browser_v2":
			c.browserV2 = true
		}
	}
	s.mu.Lock()
	if s.caps == nil {
		s.caps = make(map[context.Context]peerCaps)
	}
	_, existed := s.caps[peer]
	s.caps[peer] = c
	s.mu.Unlock()
	if !existed && peer != nil && peer.Done() != nil {
		context.AfterFunc(peer, func() {
			s.mu.Lock()
			delete(s.caps, peer)
			s.mu.Unlock()
		})
	}
}

func (s *Session) capsFor(ctx context.Context) peerCaps {
	peer := peerOf(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.capsForLocked(peer)
}

func (s *Session) capsForLocked(peer context.Context) peerCaps {
	if s.caps == nil {
		return peerCaps{}
	}
	return s.caps[peer]
}

func (s *Session) packJSON(ctx context.Context, raw []byte) []byte {
	if len(raw) == 0 || raw[0] != transport.FrameJSON {
		return raw
	}
	caps := s.capsFor(ctx)
	if !caps.gzip || len(raw) < transport.GzipThreshold {
		if len(raw) > transport.MaxFramePayload {
			return failure("too_large")
		}
		return raw
	}
	packed := transport.PackJSON(raw, true)
	if len(packed) > transport.MaxFramePayload {
		return failure("too_large")
	}
	return packed
}

type request struct {
	Op         string `json:"op"`
	ProjectID  string `json:"projectId"`
	DocumentID string `json:"documentId"`
}

type file struct {
	Metric    string             `json:"metric"`
	Language  string             `json:"language"`
	Chats     int                `json:"chats"`
	Design    bool               `json:"design"`
	ID        string             `json:"id"`
	Title     string             `json:"title"`
	Kind      model.DocumentKind `json:"kind"`
	Version   int                `json:"version"`
	FolderID  string             `json:"folderId,omitempty"`
	Folder    string             `json:"folder,omitempty"`
	UpdatedAt string             `json:"updatedAt"`
}

func encode(v any) []byte {
	data, err := json.Marshal(v)
	if err != nil || len(data) > 1<<20 {
		return failure("too_large")
	}
	return data
}

func failure(code string) []byte {
	data, _ := json.Marshal(map[string]any{"ok": false, "error": code})
	return data
}

func supported(kind model.DocumentKind) bool {
	return model.IsValidDocumentKind(string(kind))
}

func (s *Session) active(ctx context.Context) (model.Project, bool) {
	if ctx.Err() != nil {
		return model.Project{}, false
	}
	path, proj, ok := s.workspace.ActiveProjectSnapshot()
	if ok && path == s.path && proj.ID == s.projectID {
		return proj, true
	}
	s.clearCache()
	return model.Project{}, false
}

func (s *Session) Handle(ctx context.Context, data []byte) []byte {
	maxIn := transport.MaxJSONRequest
	if len(data) > 0 && (data[0] == transport.FrameBinary || data[0] == transport.FrameGzipBinary) {
		maxIn = transport.MaxBinaryRequest
	}
	hdrJSON, bin, _, err := transport.UnpackFrame(data, maxIn)
	if err != nil || len(hdrJSON) > transport.MaxJSONRequest {
		return failure("invalid")
	}
	var req command
	dec := json.NewDecoder(bytes.NewReader(hdrJSON))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
		return failure("invalid")
	}
	if len(bin) > 0 && req.Op != "chatUpload" {
		return failure("invalid")
	}
	reply := s.handleCommand(ctx, req, bin)
	return s.finalizeReply(ctx, req, reply)
}

func (s *Session) finalizeReply(ctx context.Context, req command, reply []byte) []byte {
	if len(reply) == 0 {
		return reply
	}
	if req.RID != nil {
		switch reply[0] {
		case transport.FrameJSON:
			reply = transport.InjectRIDJSON(reply, *req.RID)
		case transport.FrameBinary, transport.FrameGzipBinary:
			reply = transport.EnsureRID(reply, *req.RID)
		case transport.FrameGzipJSON:
			// Unpack, inject rid, re-pack cleanly.
			if raw, _, _, err := transport.UnpackFrame(reply, (8<<20)+1024); err == nil {
				raw = transport.InjectRIDJSON(raw, *req.RID)
				reply = transport.PackJSON(raw, true)
			}
		}
	}
	if reply[0] == transport.FrameJSON {
		caps := s.capsFor(ctx)
		if caps.gzip && len(reply) >= transport.GzipThreshold && !bytes.Contains(reply, []byte(`"resumeKey"`)) {
			reply = transport.PackJSON(reply, true)
		}
	}
	if len(reply) > transport.MaxFramePayload {
		reply = failure("too_large")
		if req.RID != nil {
			reply = transport.InjectRIDJSON(reply, *req.RID)
		}
	}
	return reply
}

func (s *Session) handleCommand(ctx context.Context, req command, bin []byte) []byte {
	// Only clear legacy chunked page transfers on commands that actually
	// start/replace a document view or legacy transfer; concurrent multiplexed
	// background ops (list, sidebar, messages, search, browser, workbookSlice)
	// must never abort an in-progress chunk transfer.
	switch req.Op {
	case "source", "html", "preview", "pages", "design", "workbook", "open":
		s.clearPages(ctx)
	}
	switch req.Op {
	case "rename", "duplicate", "move", "reorder":
		if req.Offset != 0 || req.Version <= 0 {
			return failure("invalid")
		}
		return s.action(ctx, req, nil)
	}
	if req.Op == "chatUpload" && req.Version == 0 {
		return s.action(ctx, req, bin)
	}
	if req.Op == "page" {
		if req.Offset != 0 || req.Version < 0 {
			return failure("invalid")
		}
		if req.ProjectID != s.projectID || req.DocumentID == "" {
			return failure("denied")
		}
		return s.getPageV2(ctx, req)
	}
	if req.Op != "chunk" && (req.Version != 0 || req.Offset != 0) {
		return failure("invalid")
	}
	switch req.Op {
	case "threads", "newChat", "messages", "send", "stop", "create",
		"chatSettings", "chatRename", "chatArchive", "chatRestore", "chatArchived":
		return s.action(ctx, req, nil)
	case "browser":
		return s.browserDisplay(ctx, req)
	case "sidebar":
		return s.sidebar(ctx, req, s.sidebarReader)
	case "list":
		if req.ProjectID != "" || req.DocumentID != "" {
			return failure("invalid")
		}
		if len(req.Caps) > 0 {
			s.setCaps(ctx, req.Caps)
		}
	case "search":
		if req.ProjectID != s.projectID || req.DocumentID != "" {
			return failure("denied")
		}
	case "docState":
		if req.ProjectID != s.projectID || req.DocumentID == "" {
			return failure("denied")
		}
		return s.docState(ctx, req.DocumentID)
	case "open", "source", "html", "workbook", "workbookSlice", "preview", "pages", "design", "pagesStart", "chunk":
		if req.ProjectID != s.projectID || req.DocumentID == "" {
			s.clearPages(ctx)
			return failure("denied")
		}
	default:
		return failure("invalid")
	}
	project, ok := s.active(ctx)
	if !ok {
		s.clearPages(ctx)
		return failure("denied")
	}
	if req.Op == "chunk" {
		return s.nextPages(ctx, req.DocumentID, req.Version, req.Offset)
	}
	if req.Op == "list" {
		return s.handleList(ctx, project, req)
	}
	if req.Op == "search" {
		docs, err := s.workspace.ListProjectDocuments(ctx, s.projectID)
		if err != nil {
			return failure("unavailable")
		}
		if _, ok := s.active(ctx); !ok {
			return failure("denied")
		}
		return s.searchFiles(ctx, docs, req.Message)
	}

	d, ok := s.visibleDocument(ctx, req.DocumentID)
	if !ok {
		return failure("denied")
	}
	if _, ok := s.active(ctx); !ok {
		return failure("denied")
	}
	if req.Op == "pagesStart" {
		return s.startPagesV2(ctx, d, req.Mode)
	}
	if req.Op == "design" && !s.hasDesign(d) {
		return failure("denied")
	}
	if req.Op == "design" || req.Op == "pages" {
		if d.Kind == model.DocumentPresentation && req.Op == "pages" {
			return s.startSlidesLegacy(ctx, d)
		}
		if req.Op == "pages" {
			d.HTMLCSS = nil
		}
		return s.startPages(ctx, d, req.Op)
	}
	if req.Op != "open" {
		var reply []byte
		switch req.Op {
		case "preview":
			if d.Kind == model.DocumentBrowser {
				reply = browserPreview(d)
			} else {
				reply = preview(ctx, d)
			}
		case "source":
			reply = markdownSource(d)
		case "html":
			reply = s.htmlPreview(ctx, d)
		case "workbook":
			if d.Kind != model.DocumentSpreadsheet {
				return failure("denied")
			}
			reply = s.startWorkbook(ctx, d)
		case "workbookSlice":
			if d.Kind != model.DocumentSpreadsheet {
				return failure("denied")
			}
			reply = s.workbookSlice(ctx, d, req)
		default:
			return failure("invalid")
		}
		// A renderer can finish after an edit, deletion or project switch.
		current, visible := s.visibleDocumentVersion(ctx, d.ID)
		if _, ok := s.active(ctx); !ok || !visible || current.Version != d.Version || current.Kind != d.Kind {
			return failure("denied")
		}
		return reply
	}
	if s.navigate(ctx, s.projectID, d.ID) != nil {
		return failure("blocked")
	}
	if _, ok := s.active(ctx); !ok {
		return failure("denied")
	}
	return []byte(`{"ok":true}`)
}

func (s *Session) handleList(ctx context.Context, project model.Project, req command) []byte {
	docs, err := s.workspace.ListProjectDocumentSummaries(ctx, s.projectID)
	if err != nil {
		return failure("unavailable")
	}
	counts, _ := s.workspace.FileChatCounts(ctx, s.projectID)
	folders, err := s.workspace.ListFolders(ctx, s.projectID, nil)
	if err != nil {
		return failure("unavailable")
	}
	names := make(map[string]string, len(folders))
	folderRows := make([]map[string]any, 0, len(folders))
	for _, folder := range folders {
		if folder.ProjectID == s.projectID && folder.ParentID == nil && folder.DeletedAt == nil {
			names[folder.ID] = folder.Name
			folderRows = append(folderRows, map[string]any{"id": folder.ID, "name": folder.Name, "version": folder.Version})
		}
	}
	files := make([]file, 0, len(docs))
	for _, d := range docs {
		if d.ProjectID != s.projectID || d.DeletedAt != nil || !supported(d.Kind) {
			continue
		}
		item := file{
			Metric:    s.cachedMetric(ctx, d),
			Language:  language(d),
			Chats:     counts[d.ID],
			Design:    s.hasDesign(d),
			ID:        d.ID,
			Title:     d.Title,
			Kind:      d.Kind,
			Version:   d.Version,
			UpdatedAt: d.UpdatedAt,
		}
		if d.FolderID != nil {
			item.FolderID = *d.FolderID
			item.Folder = names[*d.FolderID]
		}
		files = append(files, item)
	}
	summary, _ := s.workspace.ProjectCounts(ctx, []string{s.projectID})
	if _, ok := s.active(ctx); !ok {
		return failure("denied")
	}
	projectChats := summary[s.projectID].Chats
	allowed := s.allowed()
	rev := listRev(s.projectID, project.Name, allowed, projectChats, folderRows, files)
	if req.Rev != "" && req.Rev == rev {
		return encode(map[string]any{
			"ok":        true,
			"unchanged": true,
			"rev":       rev,
			"caps":      serverCaps,
		})
	}
	return encode(map[string]any{
		"ok":          true,
		"rev":         rev,
		"caps":        serverCaps,
		"chats":       projectChats,
		"projectId":   s.projectID,
		"projectName": project.Name,
		"actions":     allowed,
		"folders":     folderRows,
		"files":       files,
	})
}

func listRev(projectID, projectName string, allowed bool, projectChats int, folders []map[string]any, files []file) string {
	h := fnv.New64a()
	fmt.Fprintf(h, "%s|%s|%t|%d|", projectID, projectName, allowed, projectChats)
	for _, f := range folders {
		fmt.Fprintf(h, "F:%v:%v:%v|", f["id"], f["name"], f["version"])
	}
	for _, item := range files {
		fmt.Fprintf(h, "D:%s:%s:%s:%d:%s:%s:%d:%t:%s|",
			item.ID, item.Title, item.Kind, item.Version, item.FolderID, item.UpdatedAt, item.Chats, item.Design, item.Metric)
	}
	return fmt.Sprintf("%016x", h.Sum64())
}

func (s *Session) docState(ctx context.Context, id string) []byte {
	if _, ok := s.active(ctx); !ok {
		return failure("denied")
	}
	info, ok := s.visibleDocumentVersion(ctx, id)
	if !ok {
		return failure("denied")
	}
	if _, ok := s.active(ctx); !ok {
		return failure("denied")
	}
	return encode(map[string]any{
		"ok":         true,
		"exists":     true,
		"documentId": info.ID,
		"version":    info.Version,
		"updatedAt":  info.UpdatedAt,
		"title":      info.Title,
		"kind":       info.Kind,
		"design":     s.hasDesign(info),
	})
}

func (s *Session) hasDesign(d model.Document) bool {
	return markdownKind(d.Kind) && d.HTMLCSS != nil && s.workspace.HTMLDesignEnabled()
}

func (s *Session) visibleDocument(ctx context.Context, id string) (model.Document, bool) {
	d, err := s.workspace.GetDocument(ctx, id)
	if err != nil || d.ProjectID != s.projectID || d.DeletedAt != nil || !supported(d.Kind) {
		return model.Document{}, false
	}
	if d.FolderID != nil {
		f, err := s.workspace.GetFolder(ctx, *d.FolderID)
		if err != nil || f.ProjectID != s.projectID || f.ParentID != nil || f.DeletedAt != nil {
			return model.Document{}, false
		}
	}
	return d, true
}

func (s *Session) visibleDocumentVersion(ctx context.Context, id string) (model.Document, bool) {
	info, err := s.workspace.GetDocumentVersion(ctx, id)
	if err != nil || info.ProjectID != s.projectID || !supported(info.Kind) {
		return model.Document{}, false
	}
	if info.FolderID != nil {
		f, err := s.workspace.GetFolder(ctx, *info.FolderID)
		if err != nil || f.ProjectID != s.projectID || f.ParentID != nil || f.DeletedAt != nil {
			return model.Document{}, false
		}
	}
	var css *string
	if info.HasHTMLCSS {
		empty := ""
		css = &empty
	}
	return model.Document{
		Record:    model.Record{ID: info.ID, Version: info.Version, UpdatedAt: info.UpdatedAt},
		ProjectID: info.ProjectID,
		FolderID:  info.FolderID,
		Kind:      info.Kind,
		Title:     info.Title,
		Direction: info.Direction,
		HTMLCSS:   css,
	}, true
}
