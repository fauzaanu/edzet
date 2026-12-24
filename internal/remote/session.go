// Package remote projects a live view of one running Edzet desktop across
// its workspaces. Pairing is device-scoped and includes Chat, project
// switching, and live Browser pages.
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

var serverCaps = []string{"gzip", "bin", "mux", "pages_v2", "wb_v2", "chat_delta", "browser_v2", "projects", "canvas_v1", "push", "parity_v1"}

type peerCaps struct {
	gzip      bool
	bin       bool
	mux       bool
	pagesV2   bool
	wbV2      bool
	chatDelta bool
	browserV2 bool
	projects  bool
	canvasV1  bool
	push      bool
	parityV1  bool
}

type activeProject struct {
	path    string
	project model.Project
}

type Session struct {
	access        *access
	workspace     *app.Workspace
	navigate      Navigate
	switchProject ProjectSwitcher
	sidebarReader SidebarReader
	browser       BrowserDisplay
	browserMu     sync.Mutex
	lastFrame     browserTarget
	lastFrameHash map[context.Context]string
	viewportPeer  map[context.Context]string // peer -> tabID with active viewport override
	mu            sync.Mutex
	lastProjectID string
	lastPath      string
	pages         *pageTransfer
	cache         *renderCache
	caps          map[context.Context]peerCaps
	push          *pushHub
}

// NewSession creates a device-scoped remote session that follows whichever
// project is active on the desktop (including when no project is open).
func NewSession(workspace *app.Workspace, navigate Navigate) (*Session, error) {
	if workspace == nil || navigate == nil {
		return nil, errors.New("Edzet Remote requires an initialized workspace")
	}
	path, proj, ok := workspace.ActiveProjectSnapshot()
	s := &Session{
		workspace: workspace,
		navigate:  navigate,
		cache:     newRenderCache(defaultRenderCacheBytes),
		push:      newPushHub(),
	}
	if ok {
		s.lastPath = path
		s.lastProjectID = proj.ID
	}
	return s, nil
}

// SyncActiveProject detects transitions between active desktop projects and
// clears project-scoped caches, transfers, browser state, and transient
// uploads while preserving the pairing grant and active AI chat runs.
func (s *Session) SyncActiveProject(path, projectID string) {
	s.mu.Lock()
	if s.lastPath == path && s.lastProjectID == projectID {
		s.mu.Unlock()
		return
	}
	s.lastPath = path
	s.lastProjectID = projectID
	acc := s.access
	s.mu.Unlock()

	s.clearCache()
	s.dropAllPages()
	s.resetBrowserState()
	if acc != nil {
		acc.onProjectChanged()
	}
}

func (s *Session) currentProject(ctx context.Context) (activeProject, bool) {
	if ctx.Err() != nil {
		return activeProject{}, false
	}
	path, proj, ok := s.workspace.ActiveProjectSnapshot()
	if !ok {
		s.SyncActiveProject("", "")
		return activeProject{}, false
	}
	s.SyncActiveProject(path, proj.ID)
	return activeProject{path: path, project: proj}, true
}

func (s *Session) stillActive(ctx context.Context, ap activeProject) bool {
	if ctx.Err() != nil {
		return false
	}
	path, proj, ok := s.workspace.ActiveProjectSnapshot()
	if !ok || path != ap.path || proj.ID != ap.project.ID {
		if ok {
			s.SyncActiveProject(path, proj.ID)
		} else {
			s.SyncActiveProject("", "")
		}
		return false
	}
	return true
}

func (s *Session) projectMismatchReply(ctx context.Context) []byte {
	if s.capsFor(ctx).projects {
		return failure("project_changed")
	}
	return failure("denied")
}

func (s *Session) requireProject(ctx context.Context, requestedID string) (activeProject, []byte) {
	if requestedID == "" {
		return activeProject{}, failure("denied")
	}
	ap, ok := s.currentProject(ctx)
	if !ok || ap.project.ID != requestedID {
		return activeProject{}, s.projectMismatchReply(ctx)
	}
	return ap, nil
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
		case "projects":
			c.projects = true
		case "canvas_v1":
			c.canvasV1 = true
		case "push":
			c.push = true
		case "parity_v1":
			c.parityV1 = true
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
	case "source", "html", "preview", "pages", "design", "workbook", "canvas", "open":
		s.clearPages(ctx)
	}
	switch req.Op {
	case "projects":
		if req.Version != 0 || req.Offset != 0 {
			return failure("invalid")
		}
		return s.handleProjects(ctx, req)
	case "switchProject":
		if req.Version != 0 || req.Offset != 0 {
			return failure("invalid")
		}
		return s.handleSwitchProject(ctx, req)
	case "rename", "duplicate", "move", "reorder", "canvasAction":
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
		if req.DocumentID == "" {
			return failure("denied")
		}
		ap, fail := s.requireProject(ctx, req.ProjectID)
		if fail != nil {
			return fail
		}
		return s.getPageV2(ctx, ap, req)
	}
	if req.Op != "chunk" && (req.Version != 0 || req.Offset != 0) {
		return failure("invalid")
	}
	switch req.Op {
	case "subscribe":
		return s.handleSubscribe(ctx, req)
	case "usage":
		return s.handleUsage(ctx, req)
	case "threads", "newChat", "messages", "send", "stop", "create",
		"chatSettings", "chatRename", "chatArchive", "chatRestore", "chatArchived",
		"steer", "queue", "cancelQueued",
		"subagents", "subagentMessages", "cancelSubagent",
		"schedules", "cancelSchedule":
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
		ap, ok := s.currentProject(ctx)
		if !ok {
			return s.handleNoProjectList(req)
		}
		return s.handleList(ctx, ap, req)
	case "search":
		if req.DocumentID != "" {
			return failure("denied")
		}
		ap, fail := s.requireProject(ctx, req.ProjectID)
		if fail != nil {
			return fail
		}
		docs, err := s.workspace.ListProjectDocuments(ctx, ap.project.ID)
		if err != nil {
			return failure("unavailable")
		}
		if !s.stillActive(ctx, ap) {
			return s.projectMismatchReply(ctx)
		}
		return s.searchFiles(ctx, ap, docs, req.Message)
	case "docState":
		if req.DocumentID == "" {
			return failure("denied")
		}
		ap, fail := s.requireProject(ctx, req.ProjectID)
		if fail != nil {
			return fail
		}
		return s.docState(ctx, ap, req.DocumentID)
	case "canvas":
		return s.handleCanvas(ctx, req)
	case "open", "source", "html", "workbook", "workbookSlice", "preview", "pages", "design", "pagesStart", "chunk":
		if req.DocumentID == "" {
			s.clearPages(ctx)
			return failure("denied")
		}
		ap, fail := s.requireProject(ctx, req.ProjectID)
		if fail != nil {
			s.clearPages(ctx)
			return fail
		}
		if req.Op == "chunk" {
			return s.nextPages(ctx, ap, req.DocumentID, req.Version, req.Offset)
		}
		d, ok := s.visibleDocument(ctx, ap.project.ID, req.DocumentID)
		if !ok {
			if !s.stillActive(ctx, ap) {
				return s.projectMismatchReply(ctx)
			}
			return failure("denied")
		}
		if !s.stillActive(ctx, ap) {
			return s.projectMismatchReply(ctx)
		}
		if req.Op == "pagesStart" {
			return s.startPagesV2(ctx, ap, d, req.Mode)
		}
		if req.Op == "design" && !s.hasDesign(d) {
			return failure("denied")
		}
		if req.Op == "design" || req.Op == "pages" {
			if d.Kind == model.DocumentPresentation && req.Op == "pages" {
				return s.startSlidesLegacy(ctx, ap, d)
			}
			if req.Op == "pages" {
				d.HTMLCSS = nil
			}
			return s.startPages(ctx, ap, d, req.Op)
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
				reply = s.htmlPreview(ctx, ap, d)
			case "workbook":
				if d.Kind != model.DocumentSpreadsheet {
					return failure("denied")
				}
				reply = s.startWorkbook(ctx, ap, d)
			case "workbookSlice":
				if d.Kind != model.DocumentSpreadsheet {
					return failure("denied")
				}
				reply = s.workbookSlice(ctx, ap, d, req)
			default:
				return failure("invalid")
			}
			// A renderer can finish after an edit, deletion or project switch.
			if !s.stillActive(ctx, ap) {
				return s.projectMismatchReply(ctx)
			}
			current, visible := s.visibleDocumentVersion(ctx, ap.project.ID, d.ID)
			if !visible || current.Version != d.Version || current.Kind != d.Kind {
				return failure("denied")
			}
			return reply
		}
		if s.navigate(ctx, ap.project.ID, d.ID) != nil {
			return failure("blocked")
		}
		if !s.stillActive(ctx, ap) {
			return s.projectMismatchReply(ctx)
		}
		return []byte(`{"ok":true}`)
	default:
		return failure("invalid")
	}
}

func (s *Session) handleNoProjectList(req command) []byte {
	allowed := s.allowed()
	rev := noProjectListRev(allowed)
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
		"noProject":   true,
		"projectId":   "",
		"projectName": "",
		"actions":     allowed,
		"chats":       0,
		"folders":     []map[string]any{},
		"files":       []file{},
	})
}

func noProjectListRev(allowed bool) string {
	h := fnv.New64a()
	fmt.Fprintf(h, "noproject|%t|", allowed)
	return fmt.Sprintf("%016x", h.Sum64())
}

func (s *Session) handleList(ctx context.Context, ap activeProject, req command) []byte {
	projectID := ap.project.ID
	docs, err := s.workspace.ListProjectDocumentSummaries(ctx, projectID)
	if err != nil {
		return failure("unavailable")
	}
	counts, _ := s.workspace.FileChatCounts(ctx, projectID)
	folders, err := s.workspace.ListFolders(ctx, projectID, nil)
	if err != nil {
		return failure("unavailable")
	}
	names := make(map[string]string, len(folders))
	folderRows := make([]map[string]any, 0, len(folders))
	for _, folder := range folders {
		if folder.ProjectID == projectID && folder.ParentID == nil && folder.DeletedAt == nil {
			names[folder.ID] = folder.Name
			folderRows = append(folderRows, map[string]any{"id": folder.ID, "name": folder.Name, "version": folder.Version})
		}
	}
	files := make([]file, 0, len(docs))
	for _, d := range docs {
		if d.ProjectID != projectID || d.DeletedAt != nil || !supported(d.Kind) {
			continue
		}
		item := file{
			Metric:    s.cachedMetric(ctx, projectID, d),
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
	summary, _ := s.workspace.ProjectCounts(ctx, []string{projectID})
	if !s.stillActive(ctx, ap) {
		return s.projectMismatchReply(ctx)
	}
	projectChats := summary[projectID].Chats
	allowed := s.allowed()
	rev := listRev(projectID, ap.project.Name, allowed, projectChats, folderRows, files)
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
		"projectId":   projectID,
		"projectName": ap.project.Name,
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

func (s *Session) docState(ctx context.Context, ap activeProject, id string) []byte {
	if !s.stillActive(ctx, ap) {
		return s.projectMismatchReply(ctx)
	}
	info, ok := s.visibleDocumentVersion(ctx, ap.project.ID, id)
	if !ok {
		if !s.stillActive(ctx, ap) {
			return s.projectMismatchReply(ctx)
		}
		return failure("denied")
	}
	if !s.stillActive(ctx, ap) {
		return s.projectMismatchReply(ctx)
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

func (s *Session) visibleDocument(ctx context.Context, projectID, id string) (model.Document, bool) {
	d, err := s.workspace.GetDocument(ctx, id)
	if err != nil || d.ProjectID != projectID || d.DeletedAt != nil || !supported(d.Kind) {
		return model.Document{}, false
	}
	if d.FolderID != nil {
		f, err := s.workspace.GetFolder(ctx, *d.FolderID)
		if err != nil || f.ProjectID != projectID || f.ParentID != nil || f.DeletedAt != nil {
			return model.Document{}, false
		}
	}
	return d, true
}

func (s *Session) visibleDocumentVersion(ctx context.Context, projectID, id string) (model.Document, bool) {
	info, err := s.workspace.GetDocumentVersion(ctx, id)
	if err != nil || info.ProjectID != projectID || !supported(info.Kind) {
		return model.Document{}, false
	}
	if info.FolderID != nil {
		f, err := s.workspace.GetFolder(ctx, *info.FolderID)
		if err != nil || f.ProjectID != projectID || f.ParentID != nil || f.DeletedAt != nil {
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
