package remote

import (
	"context"
	"encoding/json"
	"time"

	"edzet/internal/export"
	"edzet/internal/model"
	"edzet/internal/remote/transport"
)

const (
	pageChunk       = 512 << 10
	binaryPageChunk = 850 << 10
	maxPagesBytes   = 32 << 20
)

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

func (s *Session) clearPages(ctx context.Context) {
	peer := peerOf(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.pages; p != nil && p.peer == peer {
		s.dropPages()
	}
}

func (s *Session) dropAllPages() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pages != nil {
		s.dropPages()
	}
}

func (s *Session) dropPages() {
	p := s.pages
	s.pages = nil
	p.stop()
	p.expiry.Stop()
}

func (s *Session) startPages(ctx context.Context, ap activeProject, d model.Document, mode string) []byte {
	if d.Kind == model.DocumentBrowser || d.Kind == model.DocumentPresentation || d.Kind == model.DocumentSpreadsheet || d.Kind == model.DocumentCanvas || d.Kind == model.DocumentDesign {
		return failure("denied")
	}
	if len(d.Body) > 2<<20 {
		return failure("too_large")
	}
	cache := s.getCache()
	key := fullPDFCacheKey{projectID: ap.project.ID, docID: d.ID, version: d.Version, mode: mode}
	if cached, ok := cache.Get(key); ok {
		if data, ok := cached.([]byte); ok && len(data) > 0 {
			return s.transferPages(ctx, ap, d, data)
		}
	}
	rctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	data, err := s.workspace.RenderRemotePages(rctx, ap.path, d)
	if err != nil || len(data) == 0 {
		if ctx.Err() != nil {
			return failure("cancelled")
		}
		return failure("unavailable")
	}
	if !s.stillActive(ctx, ap) {
		return s.projectMismatchReply(ctx)
	}
	cache.Put(key, data, len(data))
	return s.transferPages(ctx, ap, d, data)
}

func (s *Session) startSlidesLegacy(ctx context.Context, ap activeProject, d model.Document) []byte {
	cache := s.getCache()
	key := fullPDFCacheKey{projectID: ap.project.ID, docID: d.ID, version: d.Version, mode: "pages"}
	if cached, ok := cache.Get(key); ok {
		if data, ok := cached.([]byte); ok && len(data) > 0 {
			return s.transferPages(ctx, ap, d, data)
		}
	}
	data, err := s.workspace.RemoteSlides(ctx, ap.project.ID, d.ID, d.Version)
	if err != nil || len(data) == 0 {
		if ctx.Err() != nil {
			return failure("cancelled")
		}
		return failure("unavailable")
	}
	if !s.stillActive(ctx, ap) {
		return s.projectMismatchReply(ctx)
	}
	cache.Put(key, data, len(data))
	return s.transferPages(ctx, ap, d, data)
}

func (s *Session) transferPages(ctx context.Context, ap activeProject, d model.Document, data []byte) []byte {
	if len(data) > maxPagesBytes {
		return failure("too_large")
	}
	if !s.stillActive(ctx, ap) {
		return s.projectMismatchReply(ctx)
	}
	peer := peerOf(ctx)
	p := &pageTransfer{peer: peer, id: d.ID, version: d.Version, data: data}
	s.mu.Lock()
	if peer.Err() != nil || ctx.Err() != nil {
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
	return s.nextPages(ctx, ap, d.ID, d.Version, 0)
}

func (s *Session) nextPages(ctx context.Context, ap activeProject, id string, version, offset int) []byte {
	peer := peerOf(ctx)
	if !s.stillActive(ctx, ap) {
		return s.projectMismatchReply(ctx)
	}
	s.mu.Lock()
	p := s.pages
	if p == nil || p.peer != peer {
		s.mu.Unlock()
		return failure("denied")
	}
	if p.id != id || version != p.version || offset != p.offset {
		s.dropPages()
		s.mu.Unlock()
		return failure("denied")
	}
	info, err := s.workspace.GetDocumentVersion(ctx, id)
	snapPath, snapProj, snapOK := s.workspace.ActiveProjectSnapshot()
	if !snapOK || snapPath != ap.path || snapProj.ID != ap.project.ID {
		s.dropPages()
		s.mu.Unlock()
		if snapOK {
			s.SyncActiveProject(snapPath, snapProj.ID)
		} else {
			s.SyncActiveProject("", "")
		}
		return s.projectMismatchReply(ctx)
	}
	if err != nil || info.ProjectID != ap.project.ID || info.Version != version || !supported(info.Kind) {
		s.dropPages()
		s.mu.Unlock()
		return failure("denied")
	}
	if info.FolderID != nil {
		f, err := s.workspace.GetFolder(ctx, *info.FolderID)
		if err != nil || f.ProjectID != ap.project.ID || f.ParentID != nil || f.DeletedAt != nil {
			s.dropPages()
			s.mu.Unlock()
			return failure("denied")
		}
	}
	caps := s.capsForLocked(peer)
	chunkSize := pageChunk
	if caps.bin {
		chunkSize = binaryPageChunk
	}
	end := min(len(p.data), offset+chunkSize)
	chunkBytes := p.data[offset:end]
	var reply []byte
	if caps.bin {
		hdr, err := json.Marshal(map[string]any{
			"ok":         true,
			"format":     transferFormat(info.Kind),
			"projectId":  ap.project.ID,
			"documentId": id,
			"version":    version,
			"offset":     offset,
			"size":       len(p.data),
			"binary":     true,
		})
		if err != nil {
			s.mu.Unlock()
			return failure("too_large")
		}
		// Compress workbook JSON chunks when gzip is negotiated; PDFs are already compressed.
		allowGzip := caps.gzip && info.Kind == model.DocumentSpreadsheet
		frame, ok := transport.PackBinary(hdr, chunkBytes, allowGzip)
		if !ok {
			s.mu.Unlock()
			return failure("too_large")
		}
		reply = frame
	} else {
		reply = encode(map[string]any{
			"ok":         true,
			"format":     transferFormat(info.Kind),
			"projectId":  ap.project.ID,
			"documentId": id,
			"version":    version,
			"offset":     offset,
			"size":       len(p.data),
			"data":       chunkBytes,
		})
	}
	p.offset = end
	if end == len(p.data) {
		s.dropPages()
	}
	s.mu.Unlock()
	return reply
}

// startPagesV2 handles op:"pagesStart". Returns Page 0 + pageCount + page
// dimensions as fast as possible while filling pages 1..N-1 in background.
func (s *Session) startPagesV2(ctx context.Context, ap activeProject, d model.Document, mode string) []byte {
	if mode == "" {
		mode = "pages"
	}
	if mode != "pages" && mode != "design" {
		return failure("invalid")
	}
	if d.Kind == model.DocumentBrowser || d.Kind == model.DocumentSpreadsheet || d.Kind == model.DocumentCanvas || d.Kind == model.DocumentDesign {
		return failure("denied")
	}
	if d.Kind == model.DocumentPresentation {
		if mode != "pages" {
			return failure("denied")
		}
		return s.startSlidesV2(ctx, ap, d)
	}
	if mode == "design" && !s.hasDesign(d) {
		return failure("denied")
	}
	if len(d.Body) > 2<<20 {
		return failure("too_large")
	}
	if mode == "pages" {
		d.HTMLCSS = nil
	}

	cache := s.getCache()
	metaKey := pagesMetaCacheKey{projectID: ap.project.ID, docID: d.ID, version: d.Version, mode: mode}
	p0Key := pagePDFCacheKey{projectID: ap.project.ID, docID: d.ID, version: d.Version, mode: mode, pageIndex: 0}
	if mVal, ok := cache.Get(metaKey); ok {
		if pVal, ok2 := cache.Get(p0Key); ok2 {
			meta := mVal.(cachedPagesMeta)
			page0 := pVal.(cachedPagePDF)
			return s.encodePageStartReply(ctx, d.ID, d.Version, mode, meta, page0)
		}
	}

	job := s.startOrJoinDocJob(ctx, ap, d, mode, metaKey)
	meta, page0, ok, err := job.waitForPage(ctx, 0)
	if !ok || err != nil {
		if ctx.Err() != nil {
			return failure("cancelled")
		}
		if !s.stillActive(ctx, ap) {
			return s.projectMismatchReply(ctx)
		}
		return failure("unavailable")
	}
	if !s.stillActive(ctx, ap) {
		return s.projectMismatchReply(ctx)
	}
	return s.encodePageStartReply(ctx, d.ID, d.Version, mode, meta, page0)
}

func (s *Session) startSlidesV2(ctx context.Context, ap activeProject, d model.Document) []byte {
	cache := s.getCache()
	metaKey := pagesMetaCacheKey{projectID: ap.project.ID, docID: d.ID, version: d.Version, mode: "pages"}
	p0Key := pagePDFCacheKey{projectID: ap.project.ID, docID: d.ID, version: d.Version, mode: "pages", pageIndex: 0}
	if mVal, ok := cache.Get(metaKey); ok {
		if pVal, ok2 := cache.Get(p0Key); ok2 {
			meta := mVal.(cachedPagesMeta)
			page0 := pVal.(cachedPagePDF)
			if meta.pageCount > 1 {
				s.prefetchSlides(peerOf(ctx), ap, d.ID, d.Version, 1, meta.pageCount)
			}
			return s.encodePageStartReply(ctx, d.ID, d.Version, "pages", meta, page0)
		}
	}

	pdf, count, dim, err := s.workspace.RemoteSlideSingle(ctx, ap.project.ID, d.ID, d.Version, 0)
	if err != nil || len(pdf) == 0 || count < 1 {
		if ctx.Err() != nil {
			return failure("cancelled")
		}
		if !s.stillActive(ctx, ap) {
			return s.projectMismatchReply(ctx)
		}
		return failure("unavailable")
	}
	if !s.stillActive(ctx, ap) {
		return s.projectMismatchReply(ctx)
	}
	dims := make([]export.PageDim, count)
	for i := range dims {
		dims[i] = dim
	}
	meta := cachedPagesMeta{pageCount: count, pages: dims}
	page0 := cachedPagePDF{data: pdf, width: dim.Width, height: dim.Height}
	cache.Put(metaKey, meta, count*16+64)
	cache.Put(p0Key, page0, len(pdf))

	if count > 1 {
		s.prefetchSlides(peerOf(ctx), ap, d.ID, d.Version, 1, count)
	}
	return s.encodePageStartReply(ctx, d.ID, d.Version, "pages", meta, page0)
}

func (s *Session) prefetchSlides(peer context.Context, ap activeProject, docID string, version, startIndex, total int) {
	if peer == nil || peer.Err() != nil || startIndex >= total {
		return
	}
	cache := s.getCache()
	metaKey := pagesMetaCacheKey{projectID: ap.project.ID, docID: docID, version: version, mode: "pages"}

	cache.jobsMu.Lock()
	if existing, exists := cache.jobs[metaKey]; exists {
		if existing.ctx == nil || existing.ctx.Err() == nil {
			cache.jobsMu.Unlock()
			return
		}
		delete(cache.jobs, metaKey)
	}
	jobCtx, jobCancel := context.WithCancel(peer)
	job := newPageRenderJob(metaKey, jobCtx, jobCancel)
	if mVal, ok := cache.Get(metaKey); ok {
		job.setMeta(mVal.(cachedPagesMeta))
	}
	cache.jobs[metaKey] = job
	cache.jobsMu.Unlock()

	go func() {
		defer func() {
			job.finish(nil)
			jobCancel()
			cache.jobsMu.Lock()
			if cache.jobs[metaKey] == job {
				delete(cache.jobs, metaKey)
			}
			cache.jobsMu.Unlock()
		}()
		for i := startIndex; i < total; i++ {
			if jobCtx.Err() != nil {
				return
			}
			if !s.stillActive(jobCtx, ap) {
				return
			}
			pKey := pagePDFCacheKey{projectID: ap.project.ID, docID: docID, version: version, mode: "pages", pageIndex: i}
			if existing, ok := cache.Get(pKey); ok {
				job.setPage(i, existing.(cachedPagePDF))
				continue
			}
			pdf, _, dim, err := s.workspace.RemoteSlideSingle(jobCtx, ap.project.ID, docID, version, i)
			if err != nil || len(pdf) == 0 {
				return
			}
			if !s.stillActive(jobCtx, ap) {
				return
			}
			cp := cachedPagePDF{data: pdf, width: dim.Width, height: dim.Height}
			cache.Put(pKey, cp, len(pdf))
			job.setPage(i, cp)
		}
	}()
}

func (s *Session) startOrJoinDocJob(ctx context.Context, ap activeProject, d model.Document, mode string, metaKey pagesMetaCacheKey) *pageRenderJob {
	cache := s.getCache()
	peer := peerOf(ctx)

	cache.jobsMu.Lock()
	if existing, ok := cache.jobs[metaKey]; ok {
		if existing.ctx == nil || existing.ctx.Err() == nil {
			cache.jobsMu.Unlock()
			return existing
		}
		delete(cache.jobs, metaKey)
	}
	// Tie background pagination to peer connection lifetime (not the single
	// pagesStart request ctx) so pages 1..N-1 keep populating cache after
	// pagesStart returns Page 0!
	jobCtx, jobCancel := context.WithCancel(peer)
	job := newPageRenderJob(metaKey, jobCtx, jobCancel)
	cache.jobs[metaKey] = job
	cache.jobsMu.Unlock()

	go func() {
		var renderErr error
		defer func() {
			job.finish(renderErr)
			jobCancel()
			cache.jobsMu.Lock()
			if cache.jobs[metaKey] == job {
				delete(cache.jobs, metaKey)
			}
			cache.jobsMu.Unlock()
		}()
		rctx, rcancel := context.WithTimeout(jobCtx, 90*time.Second)
		defer rcancel()
		renderErr = s.workspace.RenderRemotePagesProgressive(rctx, ap.path, d,
			func(pageCount int, pages []export.PageDim) {
				if !s.stillActive(rctx, ap) {
					return
				}
				meta := cachedPagesMeta{pageCount: pageCount, pages: pages}
				cache.Put(metaKey, meta, pageCount*16+64)
				job.setMeta(meta)
			},
			func(p export.ProgressivePage) {
				if !s.stillActive(rctx, ap) {
					return
				}
				cp := cachedPagePDF{data: p.PDF, width: p.Width, height: p.Height}
				pKey := pagePDFCacheKey{
					projectID: ap.project.ID,
					docID:     d.ID,
					version:   d.Version,
					mode:      mode,
					pageIndex: p.Index,
				}
				cache.Put(pKey, cp, len(p.PDF))
				job.setPage(p.Index, cp)
			},
		)
	}()
	return job
}

// getPageV2 handles op:"page". Returns a single-page PDF from LRU cache,
// waiting on an active background render or rendering on-demand on a cache miss.
func (s *Session) getPageV2(ctx context.Context, ap activeProject, req command) []byte {
	mode := req.Mode
	if mode == "" {
		mode = "pages"
	}
	if mode != "pages" && mode != "design" || req.Index < 0 {
		return failure("invalid")
	}
	if !s.stillActive(ctx, ap) {
		return s.projectMismatchReply(ctx)
	}
	info, err := s.workspace.GetDocumentVersion(ctx, req.DocumentID)
	if err != nil || info.ProjectID != ap.project.ID || !supported(info.Kind) {
		if !s.stillActive(ctx, ap) {
			return s.projectMismatchReply(ctx)
		}
		return failure("denied")
	}
	if info.FolderID != nil {
		f, err := s.workspace.GetFolder(ctx, *info.FolderID)
		if err != nil || f.ProjectID != ap.project.ID || f.ParentID != nil || f.DeletedAt != nil {
			return failure("denied")
		}
	}
	if req.Version > 0 && info.Version != req.Version {
		return failure("denied")
	}
	if info.Kind == model.DocumentBrowser || info.Kind == model.DocumentSpreadsheet || info.Kind == model.DocumentCanvas || info.Kind == model.DocumentDesign {
		return failure("denied")
	}
	if info.Kind == model.DocumentPresentation && mode != "pages" {
		return failure("denied")
	}
	if mode == "design" && (!info.HasHTMLCSS || !s.workspace.HTMLDesignEnabled()) {
		return failure("denied")
	}

	version := info.Version
	cache := s.getCache()
	metaKey := pagesMetaCacheKey{projectID: ap.project.ID, docID: info.ID, version: version, mode: mode}
	pKey := pagePDFCacheKey{projectID: ap.project.ID, docID: info.ID, version: version, mode: mode, pageIndex: req.Index}

	// Fast path: cache hit (<1ms).
	if pVal, ok := cache.Get(pKey); ok {
		page := pVal.(cachedPagePDF)
		pageCount := req.Index + 1
		if mVal, ok2 := cache.Get(metaKey); ok2 {
			meta := mVal.(cachedPagesMeta)
			pageCount = meta.pageCount
			if req.Index >= pageCount {
				return failure("invalid")
			}
			if info.Kind == model.DocumentPresentation && req.Index+1 < pageCount {
				s.prefetchSlides(peerOf(ctx), ap, info.ID, version, req.Index+1, pageCount)
			}
		}
		if !s.stillActive(ctx, ap) {
			return s.projectMismatchReply(ctx)
		}
		return s.encodeSinglePageReply(ctx, info.ID, version, req.Index, pageCount, page)
	}

	// Check if an active background render job is producing this document.
	cache.jobsMu.Lock()
	job := cache.jobs[metaKey]
	if job != nil && job.ctx != nil && job.ctx.Err() != nil {
		delete(cache.jobs, metaKey)
		job = nil
	}
	cache.jobsMu.Unlock()
	if job != nil {
		meta, page, ok, err := job.waitForPage(ctx, req.Index)
		if ok && err == nil {
			if !s.stillActive(ctx, ap) {
				return s.projectMismatchReply(ctx)
			}
			return s.encodeSinglePageReply(ctx, info.ID, version, req.Index, meta.pageCount, page)
		}
		if ctx.Err() != nil {
			return failure("cancelled")
		}
		if !s.stillActive(ctx, ap) {
			return s.projectMismatchReply(ctx)
		}
	}

	// On-demand render (cache miss or evicted page).
	if info.Kind == model.DocumentPresentation {
		pdf, count, dim, err := s.workspace.RemoteSlideSingle(ctx, ap.project.ID, info.ID, version, req.Index)
		if err != nil || len(pdf) == 0 {
			if ctx.Err() != nil {
				return failure("cancelled")
			}
			if !s.stillActive(ctx, ap) {
				return s.projectMismatchReply(ctx)
			}
			return failure("unavailable")
		}
		if !s.stillActive(ctx, ap) {
			return s.projectMismatchReply(ctx)
		}
		dims := make([]export.PageDim, count)
		for i := range dims {
			dims[i] = dim
		}
		meta := cachedPagesMeta{pageCount: count, pages: dims}
		cp := cachedPagePDF{data: pdf, width: dim.Width, height: dim.Height}
		cache.Put(metaKey, meta, count*16+64)
		cache.Put(pKey, cp, len(pdf))
		if req.Index+1 < count {
			s.prefetchSlides(peerOf(ctx), ap, info.ID, version, req.Index+1, count)
		}
		return s.encodeSinglePageReply(ctx, info.ID, version, req.Index, count, cp)
	}

	d, ok := s.visibleDocument(ctx, ap.project.ID, info.ID)
	if !ok || d.Version != version {
		if !s.stillActive(ctx, ap) {
			return s.projectMismatchReply(ctx)
		}
		return failure("denied")
	}
	if mode == "design" && !s.hasDesign(d) {
		return failure("denied")
	}
	if mode == "pages" {
		d.HTMLCSS = nil
	}
	job = s.startOrJoinDocJob(ctx, ap, d, mode, metaKey)
	meta, page, ok, err := job.waitForPage(ctx, req.Index)
	if !ok || err != nil {
		if ctx.Err() != nil {
			return failure("cancelled")
		}
		if !s.stillActive(ctx, ap) {
			return s.projectMismatchReply(ctx)
		}
		if meta.pageCount > 0 && req.Index >= meta.pageCount {
			return failure("invalid")
		}
		return failure("unavailable")
	}
	if !s.stillActive(ctx, ap) {
		return s.projectMismatchReply(ctx)
	}
	return s.encodeSinglePageReply(ctx, info.ID, version, req.Index, meta.pageCount, page)
}

func (s *Session) encodePageStartReply(ctx context.Context, docID string, version int, mode string, meta cachedPagesMeta, page0 cachedPagePDF) []byte {
	caps := s.capsFor(ctx)
	if caps.bin {
		hdr, err := json.Marshal(map[string]any{
			"ok":         true,
			"format":     "pages_v2",
			"documentId": docID,
			"version":    version,
			"mode":       mode,
			"pageCount":  meta.pageCount,
			"pageIndex":  0,
			"mime":       "application/pdf",
			"pages":      meta.pages,
		})
		if err != nil {
			return failure("too_large")
		}
		// Leave 64 bytes headroom so EnsureRID can always inject "rid":<int64>.
		if frame, ok := transport.PackBinary(hdr, page0.data, false); ok && len(frame) <= transport.MaxFramePayload-64 {
			return frame
		}
		if caps.gzip {
			if frame, ok := transport.PackBinary(hdr, page0.data, true); ok && len(frame) <= transport.MaxFramePayload-64 {
				return frame
			}
		}
		return failure("too_large")
	}
	return encode(map[string]any{
		"ok":         true,
		"format":     "pages_v2",
		"documentId": docID,
		"version":    version,
		"mode":       mode,
		"pageCount":  meta.pageCount,
		"pageIndex":  0,
		"mime":       "application/pdf",
		"pages":      meta.pages,
		"data":       page0.data,
	})
}

func (s *Session) encodeSinglePageReply(ctx context.Context, docID string, version, index, pageCount int, page cachedPagePDF) []byte {
	caps := s.capsFor(ctx)
	if caps.bin {
		hdr, err := json.Marshal(map[string]any{
			"ok":         true,
			"format":     "page_v2",
			"documentId": docID,
			"version":    version,
			"pageIndex":  index,
			"pageCount":  pageCount,
			"width":      page.width,
			"height":     page.height,
			"mime":       "application/pdf",
		})
		if err != nil {
			return failure("too_large")
		}
		// Leave 64 bytes headroom so EnsureRID can always inject "rid":<int64>.
		if frame, ok := transport.PackBinary(hdr, page.data, false); ok && len(frame) <= transport.MaxFramePayload-64 {
			return frame
		}
		if caps.gzip {
			if frame, ok := transport.PackBinary(hdr, page.data, true); ok && len(frame) <= transport.MaxFramePayload-64 {
				return frame
			}
		}
		return failure("too_large")
	}
	return encode(map[string]any{
		"ok":         true,
		"format":     "page_v2",
		"documentId": docID,
		"version":    version,
		"pageIndex":  index,
		"pageCount":  pageCount,
		"width":      page.width,
		"height":     page.height,
		"mime":       "application/pdf",
		"data":       page.data,
	})
}
