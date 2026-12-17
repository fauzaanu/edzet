package remote

import (
	"context"
	"time"

	"edzet/internal/model"
)

const pageChunk = 512 << 10
const maxPagesBytes = 32 << 20

// One sequential transfer per authenticated connection. The connection
// context is unique even if the phone reconnects to the same grant.
type pageTransfer struct {
	peer            context.Context
	id              string
	version, offset int
	data            []byte
	stop            func() bool
	expiry          *time.Timer
}

func (s *Session) clearPages(peer context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.pages; p != nil && p.peer == peer {
		s.dropPages()
	}
}

func (s *Session) dropPages() {
	p := s.pages
	s.pages = nil
	p.stop()
	p.expiry.Stop()
}

func (s *Session) startPages(peer context.Context, d model.Document) []byte {
	if d.Kind == model.DocumentBrowser || d.Kind == model.DocumentPresentation || d.Kind == model.DocumentSpreadsheet {
		return failure("denied")
	}
	if len(d.Body) > 2<<20 {
		return failure("too_large")
	}
	ctx, cancel := context.WithTimeout(peer, 45*time.Second)
	defer cancel()
	data, err := s.workspace.RenderRemotePages(ctx, s.path, d)
	if err != nil || len(data) == 0 {
		return failure("unavailable")
	}
	return s.transferPages(peer, d, data)
}

func (s *Session) transferPages(peer context.Context, d model.Document, data []byte) []byte {
	if len(data) > maxPagesBytes {
		return failure("too_large")
	}
	p := &pageTransfer{peer: peer, id: d.ID, version: d.Version, data: data}
	s.mu.Lock()
	if peer.Err() != nil {
		s.mu.Unlock()
		return failure("denied")
	}
	if s.pages != nil {
		s.dropPages()
	}
	s.pages = p
	cleanup := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.pages == p {
			s.dropPages()
		}
	}
	p.stop = context.AfterFunc(peer, cleanup)
	p.expiry = time.AfterFunc(2*time.Minute, cleanup)
	s.mu.Unlock()
	return s.nextPages(peer, d.ID, d.Version, 0)
}

func (s *Session) nextPages(ctx context.Context, id string, version, offset int) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.pages
	if p == nil || p.peer != ctx {
		return failure("denied")
	}
	if p.id != id || version != p.version || offset != p.offset {
		s.dropPages()
		return failure("denied")
	}
	d, err := s.workspace.GetDocument(ctx, id)
	_, active := s.active(ctx)
	if !active || err != nil || d.ProjectID != s.projectID || d.Version != version || !supported(d.Kind) {
		s.dropPages()
		return failure("denied")
	}
	end := min(len(p.data), offset+pageChunk)
	reply := encode(map[string]any{"ok": true, "format": transferFormat(d.Kind), "projectId": s.projectID, "documentId": id, "version": version, "offset": offset, "size": len(p.data), "data": p.data[offset:end]})
	p.offset = end
	if end == len(p.data) {
		s.dropPages()
	}
	return reply
}
