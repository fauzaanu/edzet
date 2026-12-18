package remote

import (
	"container/list"
	"context"
	"sync"

	"edzet/internal/export"
)

const defaultRenderCacheBytes = 96 << 20

type fullPDFCacheKey struct {
	projectID string
	docID     string
	version   int
	mode      string
}

type pagePDFCacheKey struct {
	projectID string
	docID     string
	version   int
	mode      string
	pageIndex int
}

type pagesMetaCacheKey struct {
	projectID string
	docID     string
	version   int
	mode      string
}

type htmlCacheKey struct {
	projectID string
	docID     string
	version   int
	allowGzip bool
}

type canvasCacheKey struct {
	projectID string
	docID     string
	version   int64
	allowGzip bool
}

type workbookCacheKey struct {
	projectID string
	docID     string
	version   int
}

type metricCacheKey struct {
	projectID string
	docID     string
	version   int
}

type cachedPagePDF struct {
	data   []byte
	width  float64
	height float64
}

type cachedPagesMeta struct {
	pageCount int
	pages     []export.PageDim
}

type cachedCanvas struct {
	raw            []byte
	linkedVersions map[string]int
}

type cacheEntry struct {
	key  any
	val  any
	size int
}

// renderCache is a thread-safe bounded LRU cache for remote projections:
// full PDFs, single-page PDFs, page metadata, remote HTML, evaluated workbooks,
// and document list metrics.
type renderCache struct {
	mu       sync.Mutex
	maxBytes int
	curBytes int
	ll       *list.List
	entries  map[any]*list.Element

	jobsMu sync.Mutex
	jobs   map[pagesMetaCacheKey]*pageRenderJob
}

func newRenderCache(maxBytes int) *renderCache {
	if maxBytes <= 0 {
		maxBytes = defaultRenderCacheBytes
	}
	return &renderCache{
		maxBytes: maxBytes,
		ll:       list.New(),
		entries:  make(map[any]*list.Element),
		jobs:     make(map[pagesMetaCacheKey]*pageRenderJob),
	}
}

func (c *renderCache) Get(key any) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.entries[key]; ok {
		c.ll.MoveToFront(el)
		return el.Value.(*cacheEntry).val, true
	}
	return nil, false
}

func (c *renderCache) Put(key, val any, size int) {
	if size < 0 {
		size = 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if size > c.maxBytes {
		return
	}
	if el, ok := c.entries[key]; ok {
		entry := el.Value.(*cacheEntry)
		c.curBytes -= entry.size
		entry.val = val
		entry.size = size
		c.curBytes += size
		c.ll.MoveToFront(el)
	} else {
		el = c.ll.PushFront(&cacheEntry{key: key, val: val, size: size})
		c.entries[key] = el
		c.curBytes += size
	}
	for c.curBytes > c.maxBytes && c.ll.Len() > 0 {
		back := c.ll.Back()
		c.ll.Remove(back)
		entry := back.Value.(*cacheEntry)
		delete(c.entries, entry.key)
		c.curBytes -= entry.size
	}
}

func (c *renderCache) Size() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.curBytes
}

func (c *renderCache) Clear() {
	c.mu.Lock()
	c.ll.Init()
	c.entries = make(map[any]*list.Element)
	c.curBytes = 0
	c.mu.Unlock()

	c.jobsMu.Lock()
	jobs := c.jobs
	c.jobs = make(map[pagesMetaCacheKey]*pageRenderJob)
	c.jobsMu.Unlock()
	for _, job := range jobs {
		job.cancel()
	}
}

// pageRenderJob coordinates an active progressive render so concurrent `page`
// requests can wait on pages already being produced instead of duplicating work.
type pageRenderJob struct {
	key    pagesMetaCacheKey
	ctx    context.Context
	cancel context.CancelFunc

	mu        sync.Mutex
	notify    chan struct{}
	metaReady bool
	meta      cachedPagesMeta
	pages     map[int]cachedPagePDF
	done      bool
	err       error
}

func newPageRenderJob(key pagesMetaCacheKey, ctx context.Context, cancel context.CancelFunc) *pageRenderJob {
	return &pageRenderJob{
		key:    key,
		ctx:    ctx,
		cancel: cancel,
		notify: make(chan struct{}),
		pages:  make(map[int]cachedPagePDF),
	}
}

func (j *pageRenderJob) broadcastLocked() {
	close(j.notify)
	j.notify = make(chan struct{})
}

func (j *pageRenderJob) setMeta(meta cachedPagesMeta) {
	j.mu.Lock()
	j.metaReady = true
	j.meta = meta
	j.broadcastLocked()
	j.mu.Unlock()
}

func (j *pageRenderJob) setPage(index int, page cachedPagePDF) {
	j.mu.Lock()
	j.pages[index] = page
	j.broadcastLocked()
	j.mu.Unlock()
}

func (j *pageRenderJob) finish(err error) {
	j.mu.Lock()
	j.done = true
	j.err = err
	j.broadcastLocked()
	j.mu.Unlock()
}

func (j *pageRenderJob) waitForPage(ctx context.Context, index int) (cachedPagesMeta, cachedPagePDF, bool, error) {
	for {
		j.mu.Lock()
		meta := j.meta
		metaReady := j.metaReady
		page, hasPage := j.pages[index]
		done := j.done
		err := j.err
		ch := j.notify
		j.mu.Unlock()

		if metaReady && hasPage {
			return meta, page, true, nil
		}
		if done {
			return meta, cachedPagePDF{}, false, err
		}
		select {
		case <-ctx.Done():
			return cachedPagesMeta{}, cachedPagePDF{}, false, ctx.Err()
		case <-ch:
		}
	}
}
