package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"edzet/internal/ai"
	"edzet/internal/model"
	"edzet/internal/spreadsheets"
	"github.com/google/uuid"
)

// A desktop session owns one pool. One heavy operation and up to two page
// reads share two workers. Idle handles cannot keep snapshots alive forever.
const (
	maxChartJobs       = 32
	chartCacheBudget   = 32 << 20
	chartWorkingBudget = 128 << 20
	chartJobTTL        = 2 * time.Minute
)

type ChartCellDelta struct {
	Sheet string `json:"sheet,omitempty"`
	Ref   string `json:"ref"`
	Raw   string `json:"raw"`
}

// Supply either an existing chart ID or a full transient spec. Deltas default
// to the target sheet and can include precedents on another sheet.
type ChartJobRequest struct {
	ID      string              `json:"id"`
	Version int                 `json:"version"`
	Sheet   string              `json:"sheet,omitempty"`
	ChartID string              `json:"chartId,omitempty"`
	Spec    *spreadsheets.Chart `json:"spec,omitempty"`
	Deltas  []ChartCellDelta    `json:"deltas,omitempty"`
}

type ChartJobRef struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
	Handle  string `json:"handle"`
}

type ChartJobInfo struct {
	ChartJobRef
	Sheet     string                     `json:"sheet"`
	ExpiresAt int64                      `json:"expiresAt"`
	Profile   *spreadsheets.ChartPreview `json:"profile"`
}

type ChartPageRequest struct {
	ChartJobRef
	Sequence int `json:"sequence"`
	Offset   int `json:"offset"`
	Limit    int `json:"limit"`
}

type ChartGraphPageRequest struct {
	ChartJobRef
	Sequence int `json:"sequence"`
	Offset   int `json:"offset"`
}

type ChartMapPageRequest struct {
	ChartJobRef
	Sequence int `json:"sequence"`
	Offset   int `json:"offset"`
}

type ChartHierarchyPageRequest struct {
	ChartJobRef
	Sequence int `json:"sequence"`
	Offset   int `json:"offset"`
}

type chartSnapshot struct {
	wb    *spreadsheets.Workbook
	bytes int64
	rows  int64
}

type chartJob struct {
	ref      ChartJobRef
	snapshot *chartSnapshot
	preview  *spreadsheets.ChartPreview
	bytes    int64
	sheet    string
	key      [32]byte
	expires  time.Time
	timer    *time.Timer
}

// ChartJobs is scoped to one desktop service. No process-wide cache or handle
// lookup crosses workspace or service boundaries.
type ChartJobs struct {
	workspace *Workspace
	mu        sync.Mutex
	jobs      map[string]*chartJob
	opening   chan struct{}
	workers   chan struct{}
	ttl       time.Duration
}

func NewChartJobs(w *Workspace) *ChartJobs {
	return &ChartJobs{workspace: w, jobs: make(map[string]*chartJob), opening: make(chan struct{}, 1), workers: make(chan struct{}, 2), ttl: chartJobTTL}
}

func (m *ChartJobs) check(ctx context.Context, id string, version int) (string, int, error) {
	if err := ctx.Err(); err != nil {
		return "", 0, err
	}
	project, current, size, err := m.workspace.store.ChartSourceRevision(ctx, id)
	if err != nil {
		return "", 0, err
	}
	if grant, ok := ai.GrantOptionsFromContext(ctx); ok && grant.ProjectID != "" && grant.ProjectID != project {
		return "", 0, invalid("spreadsheet is outside this run's project")
	}
	if _, err := m.workspace.SidebarFolder(ctx, project); err != nil {
		if allowed, fallbackErr := m.workspace.UnboundProject(ctx, project); fallbackErr != nil || !allowed {
			return "", 0, err
		}
	}
	if current != version {
		return "", 0, chartConflict()
	}
	return project, size, nil
}

func (m *ChartJobs) removeLocked(job *chartJob) {
	delete(m.jobs, job.ref.Handle)
	job.timer.Stop()
}

// Shared snapshots and identical jobs are charged once. The small fixed
// handle limit keeps this accounting independent of workbook dimensions.
func (m *ChartJobs) retainedLocked() int64 {
	books := map[*chartSnapshot]bool{}
	previews := map[*spreadsheets.ChartPreview]bool{}
	var used int64
	for _, j := range m.jobs {
		if !books[j.snapshot] {
			used += j.snapshot.bytes
			books[j.snapshot] = true
		}
		if !previews[j.preview] {
			used += j.bytes
			previews[j.preview] = true
		}
	}
	return used
}

func (m *ChartJobs) snapshot(ctx context.Context, in ChartJobRequest, size int, remaining int64) (*chartSnapshot, error) {
	if size > MaxSpreadsheetBytes || int64(size)*2 > remaining {
		return nil, invalid("chart snapshot exceeds the cache budget, close other previews or reduce the workbook")
	}
	doc, err := m.workspace.GetDocument(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	if doc.Version != in.Version || len(doc.Body) != size {
		return nil, chartConflict()
	}
	// Charge for retained input, unescaped text, sparse maps and decoded
	// frontmatter before expanding the stored document.
	meta, _, _ := strings.Cut(doc.Body, "\n")
	lines := int64(strings.Count(doc.Body, "\n"))
	estimate := (64 << 10) + int64(size)*2 + lines*128 + int64(len(meta))*24
	if estimate > remaining {
		return nil, invalid("chart snapshot exceeds the cache budget, close other previews or reduce the workbook")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &chartSnapshot{wb: spreadsheets.FromStored(doc.Body), bytes: estimate, rows: lines}, nil
}

func applyChartDeltas(ctx context.Context, source *spreadsheets.Workbook, target int, deltas []ChartCellDelta) (*spreadsheets.Workbook, error) {
	if len(deltas) == 0 {
		return source, nil
	}
	wb := *source
	wb.Sheets = slices.Clone(source.Sheets)
	changed := make(map[int]map[string]bool)
	for i, d := range deltas {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		index := target
		if d.Sheet != "" {
			_, index = source.Sheet(d.Sheet)
		}
		cell, err := spreadsheets.ParseCell(d.Ref)
		if index < 0 || err != nil || !utf8.ValidString(d.Raw) || utf8.RuneCountInString(d.Raw) > spreadsheets.MaxCellText {
			return nil, invalid("invalid chart delta at index %d", i)
		}
		if changed[index] == nil {
			sheet := *source.Sheets[index]
			sheet.Cells = maps.Clone(sheet.Cells)
			if sheet.Cells == nil {
				sheet.Cells = map[string]string{}
			}
			wb.Sheets[index] = &sheet
			changed[index] = map[string]bool{}
		}
		ref := cell.String()
		if changed[index][ref] {
			return nil, invalid("duplicate chart delta at index %d", i)
		}
		changed[index][ref] = true
		if d.Raw == "" {
			delete(wb.Sheets[index].Cells, ref)
		} else {
			wb.Sheets[index].Cells[ref] = d.Raw
		}
	}
	return &wb, nil
}

func (m *ChartJobs) Open(ctx context.Context, in ChartJobRequest) (ChartJobInfo, error) {
	if in.ID == "" || in.Version < 1 || (in.Spec == nil) == (in.ChartID == "") || len(in.Deltas) > 1024 {
		return ChartJobInfo{}, invalid("a chart job requires a document and version, one chart ID or spec, and at most 1024 cell edits")
	}
	// Avoid allocating a second unbounded copy just to check encoded size.
	budget := maxChartResponse
	for _, d := range in.Deltas {
		budget -= len(d.Raw) + len(d.Ref) + len(d.Sheet)
		if budget < 0 {
			return ChartJobInfo{}, invalid("save large cell edits before previewing")
		}
	}
	// Only one operation may decode a workbook or compute a profile at once.
	select {
	case m.opening <- struct{}{}:
		defer func() { <-m.opening }()
	case <-ctx.Done():
		return ChartJobInfo{}, ctx.Err()
	}
	select {
	case m.workers <- struct{}{}:
		defer func() { <-m.workers }()
	case <-ctx.Done():
		return ChartJobInfo{}, ctx.Err()
	}
	raw, err := json.Marshal(in)
	if err != nil || len(raw) > maxChartResponse {
		return ChartJobInfo{}, invalid("chart request exceeds the bridge budget, save edits before previewing")
	}
	project, size, err := m.check(ctx, in.ID, in.Version)
	if err != nil {
		return ChartJobInfo{}, err
	}
	job := &chartJob{ref: ChartJobRef{ID: in.ID, Version: in.Version, Handle: uuid.NewString()}, key: sha256.Sum256(raw)}
	m.mu.Lock()
	for _, j := range m.jobs {
		if !time.Now().Before(j.expires) || (j.ref.ID == in.ID && j.ref.Version != in.Version) {
			m.removeLocked(j)
			continue
		}
		if j.ref.ID == in.ID {
			job.snapshot = j.snapshot
			if j.key == job.key {
				job.preview, job.sheet, job.bytes = j.preview, j.sheet, j.bytes
			}
		}
	}
	remaining := int64(chartCacheBudget) - m.retainedLocked()
	full := len(m.jobs) >= maxChartJobs
	m.mu.Unlock()
	if full {
		return ChartJobInfo{}, invalid("close another chart preview before opening a new one")
	}
	if job.snapshot == nil {
		job.snapshot, err = m.snapshot(ctx, in, size, remaining)
		if err != nil {
			return ChartJobInfo{}, err
		}
		remaining -= job.snapshot.bytes
	}
	if job.preview == nil {
		// Reserve the cache, page copy space and rectangular vectors plus room
		// for a sparse evaluator index and a copy of each dirty sheet's cell map.
		if chartCacheBudget+(32<<20)+(8<<20)+job.snapshot.rows*320 > chartWorkingBudget {
			return ChartJobInfo{}, invalid("chart computation exceeds its working budget, reduce populated cells")
		}
		source := job.snapshot.wb
		sheet, index, err := source.SheetOrActive(in.Sheet)
		if err != nil {
			return ChartJobInfo{}, invalid("%s", err)
		}
		job.sheet = sheet.Name
		spec := in.Spec
		if spec == nil {
			i := chartIndex(sheet, in.ChartID)
			if i < 0 {
				return ChartJobInfo{}, invalid("chartId was not found in this sheet")
			}
			spec = &sheet.Charts[i]
		}
		snapshot, err := applyChartDeltas(ctx, source, index, in.Deltas)
		if err != nil {
			return ChartJobInfo{}, err
		}
		job.preview, err = spreadsheets.PreviewChartContext(m.workspace.withMapAssetLoader(ctx, project), snapshot, snapshot.Sheets[index], *spec)
		if err != nil {
			if ctx.Err() != nil {
				return ChartJobInfo{}, ctx.Err()
			}
			return ChartJobInfo{}, invalid("%s", err)
		}
		job.bytes = job.preview.CacheBytes()
		if job.bytes > remaining {
			return ChartJobInfo{}, invalid("chart cache is full, release a preview or select a smaller range")
		}
	}
	// A save while computing must never publish a superseded handle.
	if _, _, err := m.check(ctx, in.ID, in.Version); err != nil {
		return ChartJobInfo{}, err
	}
	job.expires = time.Now().Add(m.ttl)
	out := ChartJobInfo{ChartJobRef: job.ref, Sheet: job.sheet, ExpiresAt: job.expires.UnixMilli(), Profile: job.preview.ProfileOnly()}
	if raw, err := json.Marshal(out); err != nil || len(raw) > maxChartResponse {
		return ChartJobInfo{}, invalid("chart summary is too large, select fewer series")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return ChartJobInfo{}, err
	}
	m.jobs[job.ref.Handle] = job
	job.timer = time.AfterFunc(time.Until(job.expires), func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		delete(m.jobs, job.ref.Handle)
	})
	return out, nil
}

func (m *ChartJobs) Page(ctx context.Context, in ChartPageRequest) (spreadsheets.ChartPage, error) {
	if err := ctx.Err(); err != nil {
		return spreadsheets.ChartPage{}, err
	}
	m.mu.Lock()
	job := m.jobs[in.Handle]
	m.mu.Unlock()
	if job == nil || job.ref != in.ChartJobRef || !time.Now().Before(job.expires) {
		return spreadsheets.ChartPage{}, chartConflict()
	}
	select {
	case m.workers <- struct{}{}:
		defer func() { <-m.workers }()
	default:
		return spreadsheets.ChartPage{}, &model.Error{Code: model.ErrUnavailable, Message: "wait for a chart page before requesting another"}
	}
	page, err := job.preview.Page(ctx, in.Sequence, in.Offset, in.Limit)
	if err != nil {
		if ctx.Err() != nil {
			return spreadsheets.ChartPage{}, ctx.Err()
		}
		return spreadsheets.ChartPage{}, invalid("%s", err)
	}
	// Check visibility and revision immediately before delivery. A concurrent
	// release or timeout also invalidates an already-computed page.
	_, _, err = m.check(ctx, in.ID, in.Version)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.jobs[in.Handle] != job || !time.Now().Before(job.expires) {
		return spreadsheets.ChartPage{}, chartConflict()
	}
	if err != nil {
		if errors.Is(err, model.ErrConflict) || errors.Is(err, model.ErrNotFound) {
			m.removeLocked(job)
		}
		return spreadsheets.ChartPage{}, err
	}
	if err := ctx.Err(); err != nil {
		return spreadsheets.ChartPage{}, err
	}
	return page, nil
}

func (m *ChartJobs) GraphPage(ctx context.Context, in ChartGraphPageRequest) (spreadsheets.GraphScenePage, error) {
	if err := ctx.Err(); err != nil {
		return spreadsheets.GraphScenePage{}, err
	}
	m.mu.Lock()
	job := m.jobs[in.Handle]
	m.mu.Unlock()
	if job == nil || job.ref != in.ChartJobRef || !time.Now().Before(job.expires) {
		return spreadsheets.GraphScenePage{}, chartConflict()
	}
	select {
	case m.workers <- struct{}{}:
		defer func() { <-m.workers }()
	default:
		return spreadsheets.GraphScenePage{}, &model.Error{Code: model.ErrUnavailable, Message: "wait for a chart page before requesting another"}
	}
	page, err := job.preview.GraphPage(ctx, in.Sequence, in.Offset)
	if err != nil {
		if ctx.Err() != nil {
			return spreadsheets.GraphScenePage{}, ctx.Err()
		}
		return spreadsheets.GraphScenePage{}, invalid("%s", err)
	}
	_, _, err = m.check(ctx, in.ID, in.Version)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.jobs[in.Handle] != job || !time.Now().Before(job.expires) {
		return spreadsheets.GraphScenePage{}, chartConflict()
	}
	if err != nil {
		if errors.Is(err, model.ErrConflict) || errors.Is(err, model.ErrNotFound) {
			m.removeLocked(job)
		}
		return spreadsheets.GraphScenePage{}, err
	}
	if err := ctx.Err(); err != nil {
		return spreadsheets.GraphScenePage{}, err
	}
	return page, nil
}

func (m *ChartJobs) MapPage(ctx context.Context, in ChartMapPageRequest) (spreadsheets.MapScenePage, error) {
	if err := ctx.Err(); err != nil {
		return spreadsheets.MapScenePage{}, err
	}
	m.mu.Lock()
	job := m.jobs[in.Handle]
	m.mu.Unlock()
	if job == nil || job.ref != in.ChartJobRef || !time.Now().Before(job.expires) {
		return spreadsheets.MapScenePage{}, chartConflict()
	}
	select {
	case m.workers <- struct{}{}:
		defer func() { <-m.workers }()
	default:
		return spreadsheets.MapScenePage{}, &model.Error{Code: model.ErrUnavailable, Message: "wait for a chart page before requesting another"}
	}
	page, err := job.preview.MapPage(ctx, in.Sequence, in.Offset)
	if err != nil {
		if ctx.Err() != nil {
			return spreadsheets.MapScenePage{}, ctx.Err()
		}
		return spreadsheets.MapScenePage{}, invalid("%s", err)
	}
	_, _, err = m.check(ctx, in.ID, in.Version)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.jobs[in.Handle] != job || !time.Now().Before(job.expires) {
		return spreadsheets.MapScenePage{}, chartConflict()
	}
	if err != nil {
		if errors.Is(err, model.ErrConflict) || errors.Is(err, model.ErrNotFound) {
			m.removeLocked(job)
		}
		return spreadsheets.MapScenePage{}, err
	}
	if err := ctx.Err(); err != nil {
		return spreadsheets.MapScenePage{}, err
	}
	return page, nil
}

func (m *ChartJobs) HierarchyPage(ctx context.Context, in ChartHierarchyPageRequest) (spreadsheets.HierarchyScenePage, error) {
	if err := ctx.Err(); err != nil {
		return spreadsheets.HierarchyScenePage{}, err
	}
	m.mu.Lock()
	job := m.jobs[in.Handle]
	m.mu.Unlock()
	if job == nil || job.ref != in.ChartJobRef || !time.Now().Before(job.expires) {
		return spreadsheets.HierarchyScenePage{}, chartConflict()
	}
	select {
	case m.workers <- struct{}{}:
		defer func() { <-m.workers }()
	default:
		return spreadsheets.HierarchyScenePage{}, &model.Error{Code: model.ErrUnavailable, Message: "wait for a chart page before requesting another"}
	}
	page, err := job.preview.HierarchyPage(ctx, in.Sequence, in.Offset)
	if err != nil {
		if ctx.Err() != nil {
			return spreadsheets.HierarchyScenePage{}, ctx.Err()
		}
		return spreadsheets.HierarchyScenePage{}, invalid("%s", err)
	}
	_, _, err = m.check(ctx, in.ID, in.Version)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.jobs[in.Handle] != job || !time.Now().Before(job.expires) {
		return spreadsheets.HierarchyScenePage{}, chartConflict()
	}
	if err != nil {
		if errors.Is(err, model.ErrConflict) || errors.Is(err, model.ErrNotFound) {
			m.removeLocked(job)
		}
		return spreadsheets.HierarchyScenePage{}, err
	}
	if err := ctx.Err(); err != nil {
		return spreadsheets.HierarchyScenePage{}, err
	}
	return page, nil
}

func (m *ChartJobs) Release(ref ChartJobRef) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	job := m.jobs[ref.Handle]
	if job == nil || job.ref != ref {
		return chartConflict()
	}
	m.removeLocked(job)
	return nil
}
