package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"edzet/internal/browser/trail"
	"edzet/internal/canvas"
	"edzet/internal/design"
	"edzet/internal/model"
	"edzet/internal/presentations"
	"edzet/internal/spreadsheets"
	"edzet/internal/store"
	"edzet/internal/vault"
)

// CanvasDocument is an open canvas board: document metadata plus parsed scene
// and read-only/corrupt diagnostics. RawBody is populated when read-only or
// corrupt so the UI can offer inspection or recovery without losing bytes.
type CanvasDocument struct {
	ID             string       `json:"id"`
	ProjectID      string       `json:"projectId"`
	FolderID       *string      `json:"folderId"`
	Title          string       `json:"title"`
	Version        int64        `json:"version"`
	UpdatedAt      string       `json:"updatedAt"`
	Scene          canvas.Scene `json:"scene"`
	RawBody        string       `json:"rawBody,omitempty"`
	ReadOnly       bool         `json:"readOnly"`
	ReadOnlyReason string       `json:"readOnlyReason,omitempty"`
	Corrupt        bool         `json:"corrupt"`
	ErrorMessage   string       `json:"errorMessage,omitempty"`
	FlushError     string       `json:"flushError,omitempty"`
}

// CanvasSaved is the compact result of saving a canvas board.
type CanvasSaved struct {
	ID         string `json:"id"`
	Version    int64  `json:"version"`
	UpdatedAt  string `json:"updatedAt"`
	FlushError string `json:"flushError,omitempty"`
}

// CanvasOpResult is the result of applying atomic typed ops to a canvas board.
type CanvasOpResult struct {
	ID        string       `json:"id"`
	Version   int64        `json:"version"`
	UpdatedAt string       `json:"updatedAt"`
	OpID      string       `json:"opId,omitempty"`
	Inverse   []canvas.Op  `json:"inverse,omitempty"`
	Scene     canvas.Scene `json:"scene"`
}

// CanvasSummaryItem summarizes one canvas board for workspace/MCP listings.
type CanvasSummaryItem struct {
	ID          string              `json:"id"`
	ProjectID   string              `json:"projectId"`
	FolderID    *string             `json:"folderId"`
	Title       string              `json:"title"`
	Version     int64               `json:"version"`
	UpdatedAt   string              `json:"updatedAt"`
	ObjectCount int                 `json:"objectCount"`
	Summary     canvas.SceneSummary `json:"summary"`
}

// CardPreview status values.
const (
	CardStatusOK            = "ok"
	CardStatusMissingSource = "missing_source"
	CardStatusMissingTarget = "missing_target"
	CardStatusUnavailable   = "unavailable"
)

// CardPreview is a bounded, read-only live preview for one linked canvas card.
type CardPreview struct {
	Design       *design.Scene            `json:"design,omitempty"`
	Status       string                   `json:"status"`
	Message      string                   `json:"message,omitempty"`
	CardKind     string                   `json:"cardKind"`
	DocID        string                   `json:"docId,omitempty"`
	Title        string                   `json:"title,omitempty"`
	Presentation *PresentationCardPreview `json:"presentation,omitempty"`
	Document     *DocumentCardPreview     `json:"document,omitempty"`
	Spreadsheet  *SpreadsheetCardPreview  `json:"spreadsheet,omitempty"`
	Media        *MediaCardPreview        `json:"media,omitempty"`
	URL          *URLCardPreview          `json:"url,omitempty"`
	Browser      *BrowserCardPreview      `json:"browser,omitempty"`
}

// PresentationCardPreview renders a single cover or pinned slide from a deck.
type PresentationCardPreview struct {
	SlideCount      int                 `json:"slideCount"`
	SlideIndex      int                 `json:"slideIndex"`
	ResolvedSlideID string              `json:"resolvedSlideId"`
	SlideTitle      string              `json:"slideTitle"`
	SlideLayout     string              `json:"slideLayout"`
	SlideText       string              `json:"slideText,omitempty"`
	Size            string              `json:"size,omitempty"`
	DeckBody        string              `json:"deckBody"`
	Deck            *presentations.Deck `json:"deck,omitempty"`
	Slides          []CardSlideOption   `json:"slides,omitempty"`
}

// CardHeadingOption identifies one heading in a document.
type CardHeadingOption struct {
	Slug  string `json:"slug"`
	Text  string `json:"text"`
	Level int    `json:"level"`
	Line  int    `json:"line"`
}

// DocumentCardPreview renders a bounded excerpt from a document start or heading.
type DocumentCardPreview struct {
	Title             string              `json:"title"`
	HeadingText       string              `json:"headingText,omitempty"`
	HeadingSlug       string              `json:"headingSlug,omitempty"`
	Excerpt           string              `json:"excerpt"`
	Direction         string              `json:"direction"`
	AmbiguousHeadings []CardHeadingOption `json:"ambiguousHeadings,omitempty"`
	Headings          []CardHeadingOption `json:"headings,omitempty"`
}

// SpreadsheetPreviewCell holds display text and formula/error metadata for one cell.
type SpreadsheetPreviewCell struct {
	Display   string `json:"display"`
	Formula   string `json:"formula,omitempty"`
	IsFormula bool   `json:"isFormula,omitempty"`
	IsError   bool   `json:"isError,omitempty"`
	IsEmpty   bool   `json:"isEmpty,omitempty"`
}

// CardChartOption identifies one chart in a spreadsheet for target selection.
type CardChartOption struct {
	ID        string `json:"id"`
	SheetName string `json:"sheetName"`
	Type      string `json:"type"`
	Range     string `json:"range"`
	Title     string `json:"title,omitempty"`
}

// SpreadsheetChartSeries holds one numeric series evaluated for a chart card.
// Nil entries represent missing, non-numeric, or error cells so charts render
// gaps faithfully instead of plotting false zeros.
type SpreadsheetChartSeries struct {
	Name   string     `json:"name"`
	Values []*float64 `json:"values"`
}

// SpreadsheetChartPreview holds evaluated chart data ready for ChartView rendering.
type SpreadsheetChartPreview struct {
	ChartID   string                   `json:"chartId"`
	Type      string                   `json:"type"`
	Title     string                   `json:"title,omitempty"`
	RangeRef  string                   `json:"rangeRef"`
	SheetName string                   `json:"sheetName"`
	Labels    []string                 `json:"labels"`
	Series    []SpreadsheetChartSeries `json:"series"`
	RTL       bool                     `json:"rtl,omitempty"`
}

// SpreadsheetCardPreview renders a bounded slice of a worksheet with actual A1 labels,
// or an evaluated live chart when the card targets a chart.
type SpreadsheetCardPreview struct {
	SheetName  string                     `json:"sheetName"`
	RangeRef   string                     `json:"rangeRef"`
	ColLabels  []string                   `json:"colLabels"`
	RowLabels  []string                   `json:"rowLabels"`
	Cells      [][]SpreadsheetPreviewCell `json:"cells"`
	RTL        bool                       `json:"rtl,omitempty"`
	Truncated  bool                       `json:"truncated,omitempty"`
	SheetNames []string                   `json:"sheetNames,omitempty"`
	Charts     []CardChartOption          `json:"charts,omitempty"`
	Chart      *SpreadsheetChartPreview   `json:"chart,omitempty"`
}

// MediaCardPreview describes a validated vault media file inside assets/.
type MediaCardPreview struct {
	MediaKind string `json:"mediaKind"`
	MIME      string `json:"mime"`
	Filename  string `json:"filename"`
	Asset     string `json:"asset"`
	MediaURL  string `json:"mediaUrl"`
	SizeBytes int64  `json:"sizeBytes"`
	PosterURL string `json:"posterUrl,omitempty"`
}

// URLCardPreview describes an inert external link card (never fetched), optionally
// enriched with a vault-saved browser snapshot, trail link, or annotation excerpt.
type URLCardPreview struct {
	URL           string `json:"url"`
	Host          string `json:"host,omitempty"`
	Scheme        string `json:"scheme,omitempty"`
	BrowserDocID  string `json:"browserDocId,omitempty"`
	TrailNodeID   string `json:"trailNodeId,omitempty"`
	AnnotationID  string `json:"annotationId,omitempty"`
	FaviconURL    string `json:"faviconUrl,omitempty"`
	SnapshotAsset string `json:"snapshotAsset,omitempty"`
	SnapshotURL   string `json:"snapshotUrl,omitempty"`
	CapturedAt    string `json:"capturedAt,omitempty"`
	Excerpt       string `json:"excerpt,omitempty"`
	AnchorColor   string `json:"anchorColor,omitempty"`
}

// CardTrailNodeOption identifies one visited page inside a kind: browser trail document.
type CardTrailNodeOption struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	Active bool   `json:"active,omitempty"`
}

// CardAnnotationOption identifies one highlight or note inside a kind: browser trail document.
type CardAnnotationOption struct {
	ID     string `json:"id"`
	NodeID string `json:"nodeId"`
	Quote  string `json:"quote,omitempty"`
	Body   string `json:"body,omitempty"`
	Color  string `json:"color,omitempty"`
}

// BrowserCardPreview describes a linked browser trail document or web snapshot card.
type BrowserCardPreview struct {
	URL             string                `json:"url,omitempty"`
	Host            string                `json:"host,omitempty"`
	Scheme          string                `json:"scheme,omitempty"`
	BrowserDocID    string                `json:"browserDocId,omitempty"`
	TrailNodeID     string                `json:"trailNodeId,omitempty"`
	TrailTitle      string                `json:"trailTitle,omitempty"`
	AnnotationID    string                `json:"annotationId,omitempty"`
	FaviconURL      string                `json:"faviconUrl,omitempty"`
	SnapshotAsset   string                `json:"snapshotAsset,omitempty"`
	SnapshotURL     string                `json:"snapshotUrl,omitempty"`
	CapturedAt      string                `json:"capturedAt,omitempty"`
	Excerpt         string                `json:"excerpt,omitempty"`
	AnchorColor     string                `json:"anchorColor,omitempty"`
	NodeCount       int                   `json:"nodeCount,omitempty"`
	AnnotationCount int                   `json:"annotationCount,omitempty"`
	Nodes           []CardTrailNodeOption `json:"nodes,omitempty"`
}

// CardSlideOption identifies one slide in a presentation for target selection.
type CardSlideOption struct {
	ID     string `json:"id"`
	Index  int    `json:"index"`
	Title  string `json:"title"`
	Layout string `json:"layout"`
}

// CardSheetOption identifies one sheet in a spreadsheet for target selection.
type CardSheetOption struct {
	Name      string `json:"name"`
	UsedRange string `json:"usedRange"`
	RowCount  int    `json:"rowCount"`
	ColCount  int    `json:"colCount"`
	RTL       bool   `json:"rtl,omitempty"`
}

// CardTargetOptions lists selectable sub-targets for linking a vault document.
type CardTargetOptions struct {
	DocID       string                 `json:"docId"`
	Title       string                 `json:"title"`
	Kind        model.DocumentKind     `json:"kind"`
	Slides      []CardSlideOption      `json:"slides,omitempty"`
	Headings    []CardHeadingOption    `json:"headings,omitempty"`
	Sheets      []CardSheetOption      `json:"sheets,omitempty"`
	Charts      []CardChartOption      `json:"charts,omitempty"`
	TrailNodes  []CardTrailNodeOption  `json:"trailNodes,omitempty"`
	Annotations []CardAnnotationOption `json:"annotations,omitempty"`
}

// JSONCanvasImportResult returns the newly created board and any import diagnostics.
type JSONCanvasImportResult struct {
	Document        CanvasDocument `json:"document"`
	Warnings        []string       `json:"warnings"`
	UnresolvedPaths []string       `json:"unresolvedPaths"`
	DanglingEdges   []string       `json:"danglingEdges"`
}

const (
	maxCardDocExcerptRunes = 600
	maxCardDocExcerptLines = 12
	maxCardSheetRows       = 24
	maxCardSheetCols       = 12
	maxCardChartPoints     = 200
	maxCardChartCols       = 13
)

// ListCanvases lists all canvas boards in projectID (or the open vault when
// projectID is empty), returning lightweight object-count summaries.
func (w *Workspace) ListCanvases(ctx context.Context, projectID string) ([]CanvasSummaryItem, error) {
	if strings.TrimSpace(projectID) == "" {
		opened, err := w.GetOpenFolder(ctx)
		if err != nil {
			return nil, err
		}
		projectID = opened.Workspace.ID
	}
	docs, err := w.ListProjectDocuments(ctx, projectID)
	if err != nil {
		return nil, err
	}
	items := make([]CanvasSummaryItem, 0)
	cs := w.getCanvasSync()
	for _, d := range docs {
		if d.Kind != model.DocumentCanvas {
			continue
		}
		var scene canvas.Scene
		ver := int64(d.Version)
		updatedAt := d.UpdatedAt
		if cs != nil {
			if entry := cs.get(d.ID); entry != nil {
				entry.mu.Lock()
				if !entry.externalConflict && (entry.dirty || int64(d.Version) == entry.version) {
					scene = entry.scene
					ver = entry.version
					if entry.updatedAt != "" {
						updatedAt = entry.updatedAt
					}
					entry.mu.Unlock()
					summary := canvas.Summary(scene)
					items = append(items, CanvasSummaryItem{
						ID:          d.ID,
						ProjectID:   d.ProjectID,
						FolderID:    d.FolderID,
						Title:       d.Title,
						Version:     ver,
						UpdatedAt:   updatedAt,
						ObjectCount: summary.ObjectCount,
						Summary:     summary,
					})
					continue
				}
				entry.mu.Unlock()
			}
		}
		parsed := canvas.ParseBody(d.Body)
		summary := canvas.Summary(parsed.Scene)
		items = append(items, CanvasSummaryItem{
			ID:          d.ID,
			ProjectID:   d.ProjectID,
			FolderID:    d.FolderID,
			Title:       d.Title,
			Version:     ver,
			UpdatedAt:   updatedAt,
			ObjectCount: summary.ObjectCount,
			Summary:     summary,
		})
	}
	return items, nil
}

func notCanvas() error {
	return invalid("the document is not a canvas")
}

func (w *Workspace) canvasDoc(ctx context.Context, id string) (model.Document, error) {
	if strings.TrimSpace(id) == "" {
		return model.Document{}, invalid("canvas id is required")
	}
	doc, err := w.GetDocument(ctx, id)
	if err != nil {
		return model.Document{}, err
	}
	if doc.Kind != model.DocumentCanvas {
		return model.Document{}, notCanvas()
	}
	return doc, nil
}

func (w *Workspace) canvasDocRaw(ctx context.Context, id string) (model.Document, error) {
	if strings.TrimSpace(id) == "" {
		return model.Document{}, invalid("canvas id is required")
	}
	doc, err := w.store.GetDocument(ctx, id)
	if err != nil {
		return model.Document{}, err
	}
	if doc.Kind != model.DocumentCanvas {
		return model.Document{}, notCanvas()
	}
	return doc, nil
}

func toCanvasDocument(doc model.Document, parsed canvas.ParseResult) CanvasDocument {
	out := CanvasDocument{
		ID:             doc.ID,
		ProjectID:      doc.ProjectID,
		FolderID:       doc.FolderID,
		Title:          doc.Title,
		Version:        int64(doc.Version),
		UpdatedAt:      doc.UpdatedAt,
		Scene:          parsed.Scene,
		ReadOnly:       parsed.ReadOnly,
		ReadOnlyReason: parsed.ReadOnlyReason,
		Corrupt:        parsed.Corrupt,
		ErrorMessage:   parsed.ErrorMessage,
	}
	if parsed.ReadOnly || parsed.Corrupt {
		out.RawBody = doc.Body
	}
	return out
}

func checkCanvasVersionInt(v int64) (int, error) {
	if v < 0 || v > int64(math.MaxInt) {
		return 0, invalid("invalid canvas version")
	}
	return int(v), nil
}

// CreateCanvas creates a new empty version-1 canvas board in projectID (or the
// open vault when projectID is empty).
func (w *Workspace) CreateCanvas(ctx context.Context, projectID string, folderID *string, title string) (CanvasDocument, error) {
	return w.createCanvasWithScene(ctx, projectID, folderID, title, canvas.NewScene())
}

func (w *Workspace) createCanvasWithScene(ctx context.Context, projectID string, folderID *string, title string, scene canvas.Scene) (CanvasDocument, error) {
	if projectID == "" {
		opened, err := w.GetOpenFolder(ctx)
		if err != nil {
			return CanvasDocument{}, err
		}
		projectID = opened.Workspace.ID
	}
	if strings.TrimSpace(title) == "" {
		title = "Untitled canvas"
	}
	stored, err := canvas.Serialize(scene)
	if err != nil {
		return CanvasDocument{}, invalid("%s", err)
	}
	siblings, err := w.ListDocuments(ctx, projectID, folderID)
	if err != nil {
		return CanvasDocument{}, err
	}
	position := 0
	for _, sibling := range siblings {
		position = max(position, sibling.Position+1)
	}
	doc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID,
		FolderID:  folderID,
		Kind:      model.DocumentCanvas,
		Title:     title,
		Body:      stored,
		Direction: model.DirectionAuto,
		Position:  position,
	})
	if err != nil {
		return CanvasDocument{}, err
	}
	parsed := canvas.ParseBody(doc.Body)
	if cs := w.getCanvasSync(); cs != nil && !parsed.ReadOnly && !parsed.Corrupt {
		cs.seedEntry(doc, parsed.Scene)
	}
	return toCanvasDocument(doc, parsed), nil
}

// GetCanvas loads and parses a canvas board, reporting read-only/corrupt state
// without mutating or replacing the stored file. When the board is hot in
// memory, GetCanvas returns the authoritative in-memory scene immediately.
func (w *Workspace) GetCanvas(ctx context.Context, id string) (CanvasDocument, error) {
	if strings.TrimSpace(id) == "" {
		return CanvasDocument{}, invalid("canvas id is required")
	}
	cs := w.getCanvasSync()
	if cs != nil {
		if entry := cs.get(id); entry != nil {
			entry.mu.Lock()
			dirty := entry.dirty
			extConflict := entry.externalConflict
			diskVer := entry.diskVersion
			if dirty && !extConflict {
				out := entry.snapshotDocumentLocked()
				entry.mu.Unlock()
				return out, nil
			}
			entry.mu.Unlock()

			if !extConflict {
				verInfo, err := w.store.GetDocumentVersion(ctx, id)
				if err != nil {
					if errors.Is(err, model.ErrNotFound) {
						w.canvasSyncAfterDelete(id, 0)
					}
					return CanvasDocument{}, err
				}
				if verInfo.Kind != model.DocumentCanvas {
					return CanvasDocument{}, notCanvas()
				}
				if int64(verInfo.Version) == diskVer {
					entry.mu.Lock()
					if !entry.externalConflict && (entry.dirty || entry.diskVersion == diskVer) {
						out := entry.snapshotDocumentLocked()
						entry.mu.Unlock()
						return out, nil
					}
					entry.mu.Unlock()
				}
			}
		}

		doc, err := w.canvasDocRaw(ctx, id)
		if err != nil {
			return CanvasDocument{}, err
		}
		parsed := canvas.ParseBody(doc.Body)
		if parsed.ReadOnly || parsed.Corrupt {
			doc.Version = int(cs.effectiveVersionForDB(doc.ID, int64(doc.Version)))
			return toCanvasDocument(doc, parsed), nil
		}
		entry, _ := cs.seedEntry(doc, parsed.Scene)
		entry.mu.Lock()
		out := entry.snapshotDocumentLocked()
		entry.mu.Unlock()
		return out, nil
	}

	doc, err := w.canvasDoc(ctx, id)
	if err != nil {
		return CanvasDocument{}, err
	}
	return toCanvasDocument(doc, canvas.ParseBody(doc.Body)), nil
}

// SaveCanvas replaces a canvas scene at expected version. It refuses stale
// versions (ErrConflict), rejects overwriting read-only or corrupt boards,
// enforces size and geometry limits, preserves unknown Extra keys, and buffers
// hot edits in memory with coalesced background disk/SQLite persistence.
func (w *Workspace) SaveCanvas(ctx context.Context, id string, version int64, scene canvas.Scene) (CanvasSaved, error) {
	if strings.TrimSpace(id) == "" {
		return CanvasSaved{}, invalid("canvas id is required")
	}
	expected, err := checkCanvasVersionInt(version)
	if err != nil {
		return CanvasSaved{}, err
	}
	if scene.Version == 0 {
		scene.Version = canvas.CurrentSchemaVersion
	}
	if scene.Objects == nil {
		scene.Objects = []canvas.Object{}
	}
	if err := canvas.ValidateScene(scene); err != nil {
		return CanvasSaved{}, invalid("%s", err)
	}
	if estimateCanvasSceneBytes(scene) >= canvasSyncSizeCheckBytes {
		if _, err := canvas.Serialize(scene); err != nil {
			return CanvasSaved{}, invalid("%s", err)
		}
	}

	cs := w.getCanvasSync()
	if cs == nil {
		doc, err := w.canvasDoc(ctx, id)
		if err != nil {
			return CanvasSaved{}, err
		}
		current := canvas.ParseBody(doc.Body)
		if current.ReadOnly || current.Corrupt {
			return CanvasSaved{}, invalid("cannot overwrite a read-only or corrupt canvas (%s)", current.ReadOnlyReason)
		}
		if doc.Version != expected {
			return CanvasSaved{}, &model.Error{Code: model.ErrConflict, Message: "the canvas changed since it was opened"}
		}
		merged := canvas.MergePreservedExtra(current.Scene, scene)
		stored, err := canvas.Serialize(merged)
		if err != nil {
			return CanvasSaved{}, invalid("%s", err)
		}
		doc.Body = stored
		updated, err := w.UpdateDocument(ctx, doc, expected)
		if err != nil {
			return CanvasSaved{}, err
		}
		return CanvasSaved{
			ID:        updated.ID,
			Version:   int64(updated.Version),
			UpdatedAt: updated.UpdatedAt,
		}, nil
	}

	for {
		entry := cs.get(id)
		if entry == nil {
			doc, err := w.canvasDocRaw(ctx, id)
			if err != nil {
				return CanvasSaved{}, err
			}
			current := canvas.ParseBody(doc.Body)
			if current.ReadOnly || current.Corrupt {
				return CanvasSaved{}, invalid("cannot overwrite a read-only or corrupt canvas (%s)", current.ReadOnlyReason)
			}
			entry, _ = cs.seedEntry(doc, current.Scene)
		}

		closed, debounce, maxWait := cs.flushConfig()
		entry.mu.Lock()
		if waitCh := entry.opDone; waitCh != nil {
			entry.mu.Unlock()
			select {
			case <-waitCh:
				continue
			case <-ctx.Done():
				return CanvasSaved{}, ctx.Err()
			}
		}
		if entry.externalConflict || entry.version != int64(expected) {
			entry.mu.Unlock()
			return CanvasSaved{}, &model.Error{Code: model.ErrConflict, Message: "the canvas changed since it was opened"}
		}
		merged := canvas.MergePreservedExtra(entry.preservedBase, scene)
		nowTS := store.NowTimestamp()
		entry.scene = merged
		entry.preservedBase = merged
		entry.version++
		entry.gen++
		entry.updatedAt = nowTS
		entry.dirty = true
		// Preserve any unrecovered background flush error until persistence
		// actually succeeds so UI never falsely reports "Saved".
		flushErrMsg := flushErrMessage(entry.lastFlushErr)
		if entry.firstDirtyAt.IsZero() {
			entry.firstDirtyAt = time.Now()
		}
		if !closed {
			w.scheduleCanvasFlushLocked(entry, debounce, maxWait, 0)
		}
		saved := CanvasSaved{
			ID:         entry.id,
			Version:    entry.version,
			UpdatedAt:  entry.updatedAt,
			FlushError: flushErrMsg,
		}
		entry.mu.Unlock()
		return saved, nil
	}
}

// ApplyCanvasOps applies typed atomic operations at expected version, returning
// the updated scene, new version, and inverse ops for undo. When the board has
// unsaved in-memory edits, ops are applied cleanly on top of the latest live
// scene and persisted immediately so search, backlinks, and live UI updates stay
// authoritative.
func (w *Workspace) ApplyCanvasOps(ctx context.Context, id string, version int64, opID string, ops []canvas.Op) (CanvasOpResult, error) {
	if strings.TrimSpace(id) == "" {
		return CanvasOpResult{}, invalid("canvas id is required")
	}
	expected, err := checkCanvasVersionInt(version)
	if err != nil {
		return CanvasOpResult{}, err
	}
	cs := w.getCanvasSync()
	if cs == nil {
		doc, err := w.canvasDoc(ctx, id)
		if err != nil {
			return CanvasOpResult{}, err
		}
		current := canvas.ParseBody(doc.Body)
		if current.ReadOnly || current.Corrupt {
			return CanvasOpResult{}, invalid("cannot edit a read-only or corrupt canvas (%s)", current.ReadOnlyReason)
		}
		if doc.Version != expected {
			return CanvasOpResult{}, &model.Error{Code: model.ErrConflict, Message: "the canvas changed: read it again and retry at the new version"}
		}
		nextScene, inverse, err := canvas.ApplyOps(current.Scene, ops)
		if err != nil {
			return CanvasOpResult{}, invalid("%s", err)
		}
		stored, err := canvas.Serialize(nextScene)
		if err != nil {
			return CanvasOpResult{}, invalid("%s", err)
		}
		doc.Body = stored
		updated, err := w.UpdateDocument(ctx, doc, expected)
		if err != nil {
			return CanvasOpResult{}, err
		}
		return CanvasOpResult{
			ID:        updated.ID,
			Version:   int64(updated.Version),
			UpdatedAt: updated.UpdatedAt,
			OpID:      opID,
			Inverse:   inverse,
			Scene:     nextScene,
		}, nil
	}

	var entry *hotCanvasEntry
	for {
		entry = cs.get(id)
		if entry == nil {
			doc, err := w.canvasDocRaw(ctx, id)
			if err != nil {
				return CanvasOpResult{}, err
			}
			current := canvas.ParseBody(doc.Body)
			if current.ReadOnly || current.Corrupt {
				return CanvasOpResult{}, invalid("cannot edit a read-only or corrupt canvas (%s)", current.ReadOnlyReason)
			}
			entry, _ = cs.seedEntry(doc, current.Scene)
		}

		entry.flushMu.Lock()
		if cs.get(id) == entry {
			break
		}
		entry.flushMu.Unlock()
	}
	defer entry.flushMu.Unlock()

	// If not dirty, verify SQLite hasn't advanced externally before applying ops.
	entry.mu.Lock()
	needFreshCheck := !entry.dirty && !entry.externalConflict
	knownDiskVer := entry.diskVersion
	entry.mu.Unlock()
	if needFreshCheck {
		if verInfo, verErr := w.store.GetDocumentVersion(ctx, id); verErr == nil && int64(verInfo.Version) != knownDiskVer {
			doc, docErr := w.canvasDocRaw(ctx, id)
			if docErr != nil {
				return CanvasOpResult{}, docErr
			}
			parsed := canvas.ParseBody(doc.Body)
			if parsed.ReadOnly || parsed.Corrupt {
				return CanvasOpResult{}, invalid("cannot edit a read-only or corrupt canvas (%s)", parsed.ReadOnlyReason)
			}
			entry, _ = cs.seedEntry(doc, parsed.Scene)
		}
	}

	entry.mu.Lock()
	if entry.externalConflict || entry.version != int64(expected) {
		entry.mu.Unlock()
		return CanvasOpResult{}, &model.Error{Code: model.ErrConflict, Message: "the canvas changed: read it again and retry at the new version"}
	}
	entry.stopTimerLocked()
	opDone := make(chan struct{})
	entry.opDone = opDone
	baseScene := entry.scene
	projectID := entry.projectID
	targetVersion := entry.version + 1
	expectedDBVersion := entry.diskVersion
	entry.mu.Unlock()

	committed := false
	releaseOpGate := func() {
		if opDone == nil {
			return
		}
		closed, debounce, maxWait := cs.flushConfig()
		entry.mu.Lock()
		if entry.opDone == opDone {
			entry.opDone = nil
		}
		close(opDone)
		opDone = nil
		if !committed && entry.dirty && !entry.externalConflict && !closed && !entry.closed && entry.timer == nil {
			w.scheduleCanvasFlushLocked(entry, debounce, maxWait, 0)
		}
		entry.mu.Unlock()
	}
	defer releaseOpGate()

	nextScene, inverse, err := canvas.ApplyOps(baseScene, ops)
	if err != nil {
		return CanvasOpResult{}, invalid("%s", err)
	}
	stored, err := canvas.Serialize(nextScene)
	if err != nil {
		return CanvasOpResult{}, invalid("%s", err)
	}

	updatedAt := store.NowTimestamp()
	updated, event, syncedSnapshot, err := w.persistCanvasBody(ctx, id, stored, int(expectedDBVersion), updatedAt, int(targetVersion))
	if err != nil {
		entry.mu.Lock()
		entry.lastFlushErr = err
		if errors.Is(err, model.ErrConflict) {
			entry.externalConflict = true
		}
		entry.mu.Unlock()
		w.emitCanvasFlushError(projectID, id, targetVersion, err)
		return CanvasOpResult{}, err
	}

	cs.flushCount.Add(1)

	cs.mu.Lock()
	entry.mu.Lock()
	newDBVer := int64(updated.Version)
	newOffset := targetVersion - newDBVer
	if newOffset < 0 {
		newOffset = 0
	}
	cs.offsets[id] = newOffset
	entry.diskVersion = newDBVer
	entry.title = updated.Title
	entry.folderID = cloneOptionalString(updated.FolderID)
	entry.direction = updated.Direction
	entry.position = updated.Position
	entry.externalConflict = false
	entry.lastFlushErr = nil
	cloned := nextScene.Clone()
	entry.scene = cloned
	entry.preservedBase = cloned
	entry.version = targetVersion
	entry.updatedAt = updated.UpdatedAt
	entry.dirty = false
	entry.firstDirtyAt = time.Time{}
	entry.gen++
	entry.cachedBody = stored
	entry.cachedBodyGen = entry.gen
	if entry.opDone == opDone {
		entry.opDone = nil
	}
	close(opDone)
	opDone = nil
	committed = true
	entry.mu.Unlock()
	cs.mu.Unlock()

	if syncedSnapshot {
		w.publish(event)
	} else {
		w.emit(event)
	}

	return CanvasOpResult{
		ID:        updated.ID,
		Version:   targetVersion,
		UpdatedAt: updated.UpdatedAt,
		OpID:      opID,
		Inverse:   inverse,
		Scene:     nextScene,
	}, nil
}

// ResolveCardPreview resolves a safe, bounded live preview for one card on canvasID.
// It enforces vault isolation, blocks recursive canvas-in-canvas previews, never
// mutates source documents, never fetches URLs, and strictly validates media paths.
func (w *Workspace) ResolveCardPreview(ctx context.Context, canvasID string, card canvas.Object) (CardPreview, error) {
	canvasDoc, err := w.canvasDoc(ctx, canvasID)
	if err != nil {
		return CardPreview{}, err
	}
	rawKind := card.CardKind
	kind := strings.ToLower(canvas.NormalizeCardKind(rawKind))
	if canvas.IsChartCardKindAlias(rawKind) {
		if card.Target == nil {
			card.Target = &canvas.CardTarget{Mode: "chart"}
		} else if strings.TrimSpace(card.Target.Mode) == "" {
			t := *card.Target
			t.Mode = "chart"
			card.Target = &t
		}
	}
	if kind == "" {
		switch {
		case card.URL != "":
			kind = canvas.CardURL
		case card.Asset != "":
			kind = canvas.CardMedia
		default:
			kind = canvas.CardDocument
		}
	}

	switch kind {
	case canvas.CardURL:
		return w.resolveURLCardPreview(canvasDoc, card), nil
	case canvas.CardBrowser:
		if strings.TrimSpace(card.DocID) != "" {
			return w.resolveLinkedDocCardPreview(ctx, canvasDoc, card, kind)
		}
		return w.resolveBrowserOnlyCardPreview(canvasDoc, card), nil
	case canvas.CardMedia:
		return w.resolveMediaCardPreview(canvasDoc, card), nil
	case canvas.CardDesign, canvas.CardPresentation, canvas.CardDocument, canvas.CardSpreadsheet:
		return w.resolveLinkedDocCardPreview(ctx, canvasDoc, card, kind)
	default:
		return CardPreview{
			Status:   CardStatusUnavailable,
			Message:  fmt.Sprintf("unsupported card kind %q", card.CardKind),
			CardKind: kind,
			Title:    card.Title,
		}, nil
	}
}

func (w *Workspace) resolveVaultAssetURL(canvasDoc model.Document, asset string) string {
	asset = strings.TrimSpace(asset)
	if asset == "" {
		return ""
	}
	if _, err := vault.MediaName(asset); err != nil {
		return ""
	}
	w.vaultMu.Lock()
	activeProject := w.activeProject
	disk, err := w.openMediaVault()
	w.vaultMu.Unlock()
	if err != nil || activeProject != canvasDoc.ProjectID {
		if disk != nil {
			_ = disk.Close()
		}
		return ""
	}
	defer disk.Close()
	f, _, err := disk.OpenMedia(asset)
	if err != nil {
		return ""
	}
	_ = f.Close()
	return vault.MediaPrefix + vault.MediaURL(asset)
}

func (w *Workspace) resolveURLCardPreview(canvasDoc model.Document, card canvas.Object) CardPreview {
	rawURL := strings.TrimSpace(card.URL)
	if rawURL == "" {
		return CardPreview{
			Status:   CardStatusMissingSource,
			Message:  "link card has no URL",
			CardKind: canvas.CardURL,
			Title:    card.Title,
		}
	}
	if !canvas.IsSafeCardURL(rawURL) {
		return CardPreview{
			Status:   CardStatusUnavailable,
			Message:  "unsupported URL scheme (only http:// and https:// links are allowed)",
			CardKind: canvas.CardURL,
			Title:    card.Title,
		}
	}
	var host, scheme string
	if u, err := url.Parse(rawURL); err == nil {
		host = u.Host
		scheme = u.Scheme
	}
	title := card.Title
	if title == "" {
		title = host
	}
	if title == "" {
		title = rawURL
	}
	up := &URLCardPreview{
		URL:    rawURL,
		Host:   host,
		Scheme: scheme,
	}
	if card.Target != nil {
		up.BrowserDocID = strings.TrimSpace(card.Target.BrowserDocID)
		up.TrailNodeID = strings.TrimSpace(card.Target.TrailNodeID)
		up.AnnotationID = strings.TrimSpace(card.Target.AnnotationID)
		up.FaviconURL = strings.TrimSpace(card.Target.FaviconURL)
		up.SnapshotAsset = strings.TrimSpace(card.Target.SnapshotAsset)
		up.CapturedAt = strings.TrimSpace(card.Target.CapturedAt)
		up.Excerpt = strings.TrimSpace(card.Target.Excerpt)
		up.AnchorColor = strings.TrimSpace(card.Target.AnchorColor)
		if up.SnapshotAsset != "" {
			up.SnapshotURL = w.resolveVaultAssetURL(canvasDoc, up.SnapshotAsset)
		}
	}
	return CardPreview{
		Status:   CardStatusOK,
		CardKind: canvas.CardURL,
		Title:    title,
		URL:      up,
	}
}

func (w *Workspace) resolveBrowserOnlyCardPreview(canvasDoc model.Document, card canvas.Object) CardPreview {
	rawURL := strings.TrimSpace(card.URL)
	if rawURL != "" && !canvas.IsSafeCardURL(rawURL) {
		return CardPreview{
			Status:   CardStatusUnavailable,
			Message:  "unsupported URL scheme (only http:// and https:// links are allowed)",
			CardKind: canvas.CardBrowser,
			Title:    card.Title,
		}
	}
	var host, scheme string
	if rawURL != "" {
		if u, err := url.Parse(rawURL); err == nil {
			host = u.Host
			scheme = u.Scheme
		}
	}
	title := card.Title
	if title == "" {
		title = host
	}
	if title == "" {
		title = rawURL
	}
	bp := &BrowserCardPreview{
		URL:    rawURL,
		Host:   host,
		Scheme: scheme,
	}
	if card.Target != nil {
		bp.BrowserDocID = strings.TrimSpace(card.Target.BrowserDocID)
		bp.TrailNodeID = strings.TrimSpace(card.Target.TrailNodeID)
		bp.AnnotationID = strings.TrimSpace(card.Target.AnnotationID)
		bp.FaviconURL = strings.TrimSpace(card.Target.FaviconURL)
		bp.SnapshotAsset = strings.TrimSpace(card.Target.SnapshotAsset)
		bp.CapturedAt = strings.TrimSpace(card.Target.CapturedAt)
		bp.Excerpt = strings.TrimSpace(card.Target.Excerpt)
		bp.AnchorColor = strings.TrimSpace(card.Target.AnchorColor)
		if bp.SnapshotAsset != "" {
			bp.SnapshotURL = w.resolveVaultAssetURL(canvasDoc, bp.SnapshotAsset)
		}
	}
	if rawURL == "" && bp.BrowserDocID == "" && bp.SnapshotAsset == "" {
		return CardPreview{
			Status:   CardStatusMissingSource,
			Message:  "browser card has no URL or trail document",
			CardKind: canvas.CardBrowser,
			Title:    title,
		}
	}
	return CardPreview{
		Status:   CardStatusOK,
		CardKind: canvas.CardBrowser,
		Title:    title,
		Browser:  bp,
	}
}

func (w *Workspace) resolveMediaCardPreview(canvasDoc model.Document, card canvas.Object) CardPreview {
	asset := strings.TrimSpace(card.Asset)
	if asset == "" {
		return CardPreview{
			Status:   CardStatusMissingSource,
			Message:  "media card has no asset path",
			CardKind: canvas.CardMedia,
			Title:    card.Title,
		}
	}
	if _, err := vault.MediaName(asset); err != nil {
		return CardPreview{
			Status:   CardStatusUnavailable,
			Message:  "unsafe or unsupported media asset path",
			CardKind: canvas.CardMedia,
			Title:    card.Title,
		}
	}
	w.vaultMu.Lock()
	activeProject := w.activeProject
	disk, err := w.openMediaVault()
	w.vaultMu.Unlock()
	if err != nil || activeProject != canvasDoc.ProjectID {
		if disk != nil {
			_ = disk.Close()
		}
		return CardPreview{
			Status:   CardStatusUnavailable,
			Message:  "open the board's vault to preview local media",
			CardKind: canvas.CardMedia,
			Title:    card.Title,
		}
	}
	defer disk.Close()

	file, mediaType, err := disk.OpenMedia(asset)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return CardPreview{
				Status:   CardStatusMissingSource,
				Message:  "media file is missing from assets/",
				CardKind: canvas.CardMedia,
				Title:    card.Title,
			}
		}
		return CardPreview{
			Status:   CardStatusUnavailable,
			Message:  "media file could not be opened safely",
			CardKind: canvas.CardMedia,
			Title:    card.Title,
		}
	}
	info, statErr := file.Stat()
	_ = file.Close()
	if statErr != nil {
		return CardPreview{
			Status:   CardStatusUnavailable,
			Message:  "media file metadata is unavailable",
			CardKind: canvas.CardMedia,
			Title:    card.Title,
		}
	}

	var posterURL string
	if card.Target != nil && strings.TrimSpace(card.Target.Poster) != "" {
		poster := strings.TrimSpace(card.Target.Poster)
		if _, err := vault.MediaName(poster); err == nil {
			if pf, _, err := disk.OpenMedia(poster); err == nil {
				_ = pf.Close()
				posterURL = vault.MediaPrefix + vault.MediaURL(poster)
			}
		}
	}

	filename := filepath.Base(asset)
	title := card.Title
	if title == "" {
		title = filename
	}
	return CardPreview{
		Status:   CardStatusOK,
		CardKind: canvas.CardMedia,
		Title:    title,
		Media: &MediaCardPreview{
			MediaKind: mediaType.Kind,
			MIME:      mediaType.MIME,
			Filename:  filename,
			Asset:     asset,
			MediaURL:  vault.MediaPrefix + vault.MediaURL(asset),
			SizeBytes: info.Size(),
			PosterURL: posterURL,
		},
	}
}

func (w *Workspace) resolveLinkedDocCardPreview(ctx context.Context, canvasDoc model.Document, card canvas.Object, requestedKind string) (CardPreview, error) {
	docID := strings.TrimSpace(card.DocID)
	if docID == "" {
		return CardPreview{
			Status:   CardStatusMissingSource,
			Message:  "linked document reference is empty",
			CardKind: requestedKind,
			Title:    card.Title,
		}, nil
	}
	if docID == canvasDoc.ID {
		return CardPreview{
			Status:   CardStatusUnavailable,
			Message:  "a canvas cannot preview itself recursively",
			CardKind: requestedKind,
			DocID:    docID,
			Title:    card.Title,
		}, nil
	}
	targetDoc, err := w.store.GetDocument(ctx, docID)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return CardPreview{
				Status:   CardStatusMissingSource,
				Message:  "linked document was deleted or moved out of the vault",
				CardKind: requestedKind,
				DocID:    docID,
				Title:    card.Title,
			}, nil
		}
		return CardPreview{}, err
	}
	if targetDoc.DeletedAt != nil {
		return CardPreview{
			Status:   CardStatusMissingSource,
			Message:  "linked document was deleted",
			CardKind: requestedKind,
			DocID:    docID,
			Title:    card.Title,
		}, nil
	}
	if targetDoc.ProjectID != canvasDoc.ProjectID {
		return CardPreview{
			Status:   CardStatusUnavailable,
			Message:  "linked document belongs to a different vault",
			CardKind: requestedKind,
			DocID:    docID,
			Title:    card.Title,
		}, nil
	}
	if targetDoc.Kind == model.DocumentCanvas {
		return CardPreview{
			Status:   CardStatusUnavailable,
			Message:  "recursive canvas previews are not supported",
			CardKind: requestedKind,
			DocID:    docID,
			Title:    targetDoc.Title,
		}, nil
	}

	switch targetDoc.Kind {
	case model.DocumentDesign:
		scene, err := design.ParseBody(targetDoc.Body)
		result := CardPreview{Status: CardStatusOK, CardKind: canvas.CardDesign, DocID: targetDoc.ID, Title: targetDoc.Title, Design: &scene}
		if err != nil {
			result.Status = CardStatusUnavailable
			result.Message = "Cannot read design"
			result.Design = nil
		}
		return result, nil
	case model.DocumentPresentation:
		return resolvePresentationCardPreview(targetDoc, card.Target), nil
	case model.DocumentSpreadsheet:
		return resolveSpreadsheetCardPreview(targetDoc, card.Target, card.Title), nil
	case model.DocumentBrowser:
		return w.resolveBrowserDocCardPreview(canvasDoc, targetDoc, card), nil
	default:
		return resolveDocumentCardPreview(targetDoc, card.Target), nil
	}
}

func (w *Workspace) resolveBrowserDocCardPreview(canvasDoc, doc model.Document, card canvas.Object) CardPreview {
	parsed, err := trail.Parse(doc.Body)
	if err != nil {
		parsed = trail.NewDocument()
	}
	nodes := make([]CardTrailNodeOption, 0, len(parsed.Nodes))
	for _, n := range parsed.Nodes {
		nodes = append(nodes, CardTrailNodeOption{
			ID:     n.ID,
			Title:  n.Title,
			URL:    n.URL,
			Active: n.Active,
		})
	}
	var chosenNode *trail.TrailNode
	wantNodeID := ""
	wantAnnID := ""
	if card.Target != nil {
		wantNodeID = strings.TrimSpace(card.Target.TrailNodeID)
		wantAnnID = strings.TrimSpace(card.Target.AnnotationID)
	}
	if wantNodeID != "" {
		chosenNode = parsed.FindNode(wantNodeID)
	}
	if chosenNode == nil {
		chosenNode = parsed.ActiveNode()
	}
	if chosenNode == nil && len(parsed.Nodes) > 0 {
		chosenNode = &parsed.Nodes[0]
	}

	rawURL := strings.TrimSpace(card.URL)
	trailTitle := doc.Title
	if chosenNode != nil {
		if chosenNode.URL != "" {
			rawURL = chosenNode.URL
		}
		if chosenNode.Title != "" {
			trailTitle = chosenNode.Title
		}
	}
	var host, scheme string
	if rawURL != "" {
		if !canvas.IsSafeCardURL(rawURL) {
			return CardPreview{
				Status:   CardStatusUnavailable,
				Message:  "unsupported URL scheme (only http:// and https:// links are allowed)",
				CardKind: canvas.CardBrowser,
				DocID:    doc.ID,
				Title:    card.Title,
			}
		}
		if u, err := url.Parse(rawURL); err == nil {
			host = u.Host
			scheme = u.Scheme
		}
	}

	excerpt := ""
	anchorColor := ""
	if wantAnnID != "" {
		for _, ann := range parsed.Annotations {
			if ann.ID == wantAnnID {
				if ann.Quote != "" {
					excerpt = ann.Quote
				} else if ann.Body != "" {
					excerpt = ann.Body
				}
				anchorColor = ann.Color
				if chosenNode == nil && ann.NodeID != "" {
					if n := parsed.FindNode(ann.NodeID); n != nil {
						chosenNode = n
						if n.URL != "" {
							rawURL = n.URL
							if u, err := url.Parse(rawURL); err == nil {
								host = u.Host
								scheme = u.Scheme
							}
						}
					}
				}
				break
			}
		}
	}
	if card.Target != nil {
		if excerpt == "" {
			excerpt = strings.TrimSpace(card.Target.Excerpt)
		}
		if anchorColor == "" {
			anchorColor = strings.TrimSpace(card.Target.AnchorColor)
		}
	}

	bp := &BrowserCardPreview{
		URL:             rawURL,
		Host:            host,
		Scheme:          scheme,
		BrowserDocID:    doc.ID,
		TrailTitle:      trailTitle,
		AnnotationID:    wantAnnID,
		Excerpt:         excerpt,
		AnchorColor:     anchorColor,
		NodeCount:       len(parsed.Nodes),
		AnnotationCount: len(parsed.Annotations),
		Nodes:           nodes,
	}
	if chosenNode != nil {
		bp.TrailNodeID = chosenNode.ID
	}
	if card.Target != nil {
		bp.FaviconURL = strings.TrimSpace(card.Target.FaviconURL)
		bp.SnapshotAsset = strings.TrimSpace(card.Target.SnapshotAsset)
		bp.CapturedAt = strings.TrimSpace(card.Target.CapturedAt)
		if bp.SnapshotAsset != "" {
			bp.SnapshotURL = w.resolveVaultAssetURL(canvasDoc, bp.SnapshotAsset)
		}
	}

	title := card.Title
	if title == "" {
		title = trailTitle
	}
	if title == "" {
		title = doc.Title
	}
	return CardPreview{
		Status:   CardStatusOK,
		CardKind: canvas.CardBrowser,
		DocID:    doc.ID,
		Title:    title,
		Browser:  bp,
	}
}

func resolvePresentationCardPreview(doc model.Document, target *canvas.CardTarget) CardPreview {
	deck, err := presentations.Parse(doc.Body)
	if err != nil {
		return CardPreview{
			Status:   CardStatusUnavailable,
			Message:  "presentation could not be parsed",
			CardKind: canvas.CardPresentation,
			DocID:    doc.ID,
			Title:    doc.Title,
		}
	}
	if len(deck.Slides) == 0 {
		return CardPreview{
			Status:   CardStatusMissingTarget,
			Message:  "presentation has no slides",
			CardKind: canvas.CardPresentation,
			DocID:    doc.ID,
			Title:    doc.Title,
		}
	}

	slides := make([]CardSlideOption, 0, len(deck.Slides))
	for i, s := range deck.Slides {
		slides = append(slides, CardSlideOption{
			ID:     s.ID,
			Index:  i,
			Title:  presentations.SlideTitle(s),
			Layout: s.Layout,
		})
	}

	slideIndex := 0
	if target != nil && target.Mode == "slide" {
		if wantID := strings.TrimSpace(target.SlideID); wantID != "" {
			matchedIdx := -1
			matches := 0
			for i, s := range deck.Slides {
				if s.ID == wantID {
					matchedIdx = i
					matches++
				}
			}
			if matches == 0 {
				return CardPreview{
					Status:   CardStatusMissingTarget,
					Message:  fmt.Sprintf("pinned slide %q was removed", wantID),
					CardKind: canvas.CardPresentation,
					DocID:    doc.ID,
					Title:    doc.Title,
					Presentation: &PresentationCardPreview{
						SlideCount: len(deck.Slides),
						Slides:     slides,
					},
				}
			}
			if matches > 1 {
				return CardPreview{
					Status:   CardStatusMissingTarget,
					Message:  fmt.Sprintf("pinned slide %q matches multiple slides", wantID),
					CardKind: canvas.CardPresentation,
					DocID:    doc.ID,
					Title:    doc.Title,
					Presentation: &PresentationCardPreview{
						SlideCount: len(deck.Slides),
						Slides:     slides,
					},
				}
			}
			slideIndex = matchedIdx
		} else if wantTitle := strings.TrimSpace(target.SlideTitle); wantTitle != "" {
			matchedIdx := -1
			matches := 0
			for i, s := range deck.Slides {
				if strings.EqualFold(strings.TrimSpace(presentations.SlideTitle(s)), wantTitle) {
					matchedIdx = i
					matches++
				}
			}
			if matches == 0 {
				return CardPreview{
					Status:   CardStatusMissingTarget,
					Message:  fmt.Sprintf("pinned slide %q was removed", wantTitle),
					CardKind: canvas.CardPresentation,
					DocID:    doc.ID,
					Title:    doc.Title,
					Presentation: &PresentationCardPreview{
						SlideCount: len(deck.Slides),
						Slides:     slides,
					},
				}
			}
			if matches > 1 {
				return CardPreview{
					Status:   CardStatusMissingTarget,
					Message:  fmt.Sprintf("pinned slide %q matches multiple slides", wantTitle),
					CardKind: canvas.CardPresentation,
					DocID:    doc.ID,
					Title:    doc.Title,
					Presentation: &PresentationCardPreview{
						SlideCount: len(deck.Slides),
						Slides:     slides,
					},
				}
			}
			slideIndex = matchedIdx
		}
	}

	slide := deck.Slides[slideIndex]
	title, text := presentations.SlideSummaryText(slide)
	subset := presentations.Deck{
		Settings: deck.Settings,
		Slides:   []presentations.Slide{slide},
	}
	return CardPreview{
		Status:   CardStatusOK,
		CardKind: canvas.CardPresentation,
		DocID:    doc.ID,
		Title:    doc.Title,
		Presentation: &PresentationCardPreview{
			SlideCount:      len(deck.Slides),
			SlideIndex:      slideIndex,
			ResolvedSlideID: slide.ID,
			SlideTitle:      title,
			SlideLayout:     slide.Layout,
			SlideText:       text,
			Size:            deck.Settings.Size,
			DeckBody:        presentations.Serialize(subset),
			Slides:          slides,
		},
	}
}

func resolveSpreadsheetCardPreview(doc model.Document, target *canvas.CardTarget, cardTitle string) CardPreview {
	wb := spreadsheets.FromStored(doc.Body)
	if len(wb.Sheets) == 0 {
		return CardPreview{
			Status:   CardStatusMissingTarget,
			Message:  "spreadsheet has no sheets",
			CardKind: canvas.CardSpreadsheet,
			DocID:    doc.ID,
			Title:    doc.Title,
		}
	}

	sheetNames := make([]string, 0, len(wb.Sheets))
	allCharts := make([]CardChartOption, 0)
	for _, s := range wb.Sheets {
		if s == nil {
			continue
		}
		sheetNames = append(sheetNames, s.Name)
		for _, ch := range s.Charts {
			allCharts = append(allCharts, CardChartOption{
				ID:        ch.ID,
				SheetName: s.Name,
				Type:      ch.Type,
				Range:     ch.Range,
				Title:     ch.Title,
			})
		}
	}

	sheetName := ""
	rangeRef := ""
	chartID := ""
	wantChart := false
	if target != nil {
		sheetName = strings.TrimSpace(target.SheetName)
		rangeRef = strings.TrimSpace(target.RangeRef)
		chartID = strings.TrimSpace(target.ChartID)
		wantChart = strings.EqualFold(strings.TrimSpace(target.Mode), "chart") || chartID != ""
	}

	if wantChart && (chartID != "" || len(allCharts) > 0) {
		return resolveSpreadsheetChartCardPreview(doc, wb, sheetName, chartID, cardTitle, sheetNames, allCharts)
	}

	if sheetName != "" {
		if sheet, _ := wb.Sheet(sheetName); sheet == nil {
			return CardPreview{
				Status:   CardStatusMissingTarget,
				Message:  fmt.Sprintf("sheet %q was renamed or deleted", sheetName),
				CardKind: canvas.CardSpreadsheet,
				DocID:    doc.ID,
				Title:    doc.Title,
				Spreadsheet: &SpreadsheetCardPreview{
					SheetNames: sheetNames,
					Charts:     allCharts,
				},
			}
		}
	}

	sheetIdx, r, err := spreadsheets.ResolveRange(wb, sheetName, rangeRef)
	if err != nil {
		return CardPreview{
			Status:   CardStatusMissingTarget,
			Message:  err.Error(),
			CardKind: canvas.CardSpreadsheet,
			DocID:    doc.ID,
			Title:    doc.Title,
			Spreadsheet: &SpreadsheetCardPreview{
				SheetNames: sheetNames,
				Charts:     allCharts,
			},
		}
	}

	sheet := wb.Sheets[sheetIdx]
	truncated := false
	if r.Cols() > maxCardSheetCols {
		r.End.Col = r.Start.Col + maxCardSheetCols - 1
		truncated = true
	}
	if r.Rows() > maxCardSheetRows {
		r.End.Row = r.Start.Row + maxCardSheetRows - 1
		truncated = true
	}

	colLabels := make([]string, r.Cols())
	for c := r.Start.Col; c <= r.End.Col; c++ {
		colLabels[c-r.Start.Col] = spreadsheets.ColumnName(c)
	}
	rowLabels := make([]string, r.Rows())
	for row := r.Start.Row; row <= r.End.Row; row++ {
		rowLabels[row-r.Start.Row] = strconv.Itoa(row + 1)
	}

	eval := spreadsheets.NewEvaluator(wb)
	cells := make([][]SpreadsheetPreviewCell, r.Rows())
	for row := r.Start.Row; row <= r.End.Row; row++ {
		line := make([]SpreadsheetPreviewCell, r.Cols())
		for col := r.Start.Col; col <= r.End.Col; col++ {
			pos := spreadsheets.Cell{Row: row, Col: col}
			raw := sheet.Cells[pos.String()]
			if raw == "" {
				line[col-r.Start.Col] = SpreadsheetPreviewCell{IsEmpty: true}
				continue
			}
			val := eval.Value(sheetIdx, pos)
			item := SpreadsheetPreviewCell{
				Display:   val.String(),
				IsFormula: spreadsheets.IsFormula(raw),
				IsError:   val.Kind == spreadsheets.KindError,
			}
			if item.IsFormula {
				item.Formula = raw
			}
			line[col-r.Start.Col] = item
		}
		cells[row-r.Start.Row] = line
	}

	return CardPreview{
		Status:   CardStatusOK,
		CardKind: canvas.CardSpreadsheet,
		DocID:    doc.ID,
		Title:    doc.Title,
		Spreadsheet: &SpreadsheetCardPreview{
			SheetName:  sheet.Name,
			RangeRef:   r.String(),
			ColLabels:  colLabels,
			RowLabels:  rowLabels,
			Cells:      cells,
			RTL:        sheet.RTL,
			Truncated:  truncated,
			SheetNames: sheetNames,
			Charts:     allCharts,
		},
	}
}

func resolveSpreadsheetChartCardPreview(
	doc model.Document,
	wb *spreadsheets.Workbook,
	sheetName string,
	chartID string,
	cardTitle string,
	sheetNames []string,
	allCharts []CardChartOption,
) CardPreview {
	foundIdx := -1
	var foundChart *spreadsheets.Chart

	matchChart := func(pred func(spreadsheets.Chart) bool) {
		if foundChart != nil {
			return
		}
		if sheetName != "" {
			if s, idx := wb.Sheet(sheetName); s != nil {
				for i := range s.Charts {
					if pred(s.Charts[i]) {
						foundIdx = idx
						foundChart = &s.Charts[i]
						return
					}
				}
			}
		}
		for idx, s := range wb.Sheets {
			if s == nil {
				continue
			}
			for i := range s.Charts {
				if pred(s.Charts[i]) {
					foundIdx = idx
					foundChart = &s.Charts[i]
					return
				}
			}
		}
	}

	if chartID != "" {
		// 1. Exact chart ID match (specified sheet first, then workbook-wide fallback for renamed sheets).
		matchChart(func(ch spreadsheets.Chart) bool { return ch.ID == chartID })
		// 2. Fallback: case-insensitive chart title match if caller passed the chart title in chartId.
		matchChart(func(ch spreadsheets.Chart) bool {
			return strings.TrimSpace(ch.Title) != "" && strings.EqualFold(strings.TrimSpace(ch.Title), chartID)
		})
	} else {
		// 1. When no chartId was specified, prefer a chart whose title matches the card title.
		if trimmedTitle := strings.TrimSpace(cardTitle); trimmedTitle != "" {
			matchChart(func(ch spreadsheets.Chart) bool {
				return strings.TrimSpace(ch.Title) != "" && strings.EqualFold(strings.TrimSpace(ch.Title), trimmedTitle)
			})
		}
		// 2. Otherwise auto-select the first chart (on the specified sheet if present, else workbook-wide).
		matchChart(func(spreadsheets.Chart) bool { return true })
	}
	if foundChart == nil {
		return CardPreview{
			Status:   CardStatusMissingTarget,
			Message:  "linked chart was removed",
			CardKind: canvas.CardSpreadsheet,
			DocID:    doc.ID,
			Title:    doc.Title,
			Spreadsheet: &SpreadsheetCardPreview{
				SheetNames: sheetNames,
				Charts:     allCharts,
			},
		}
	}

	sheet := wb.Sheets[foundIdx]
	sourceSheetName := sheet.Name
	if sName := strings.TrimSpace(foundChart.SourceSheet); sName != "" {
		sourceSheetName = sName
	}
	chartSheetIdx, r, err := spreadsheets.ResolveRange(wb, sourceSheetName, foundChart.Range)
	if err != nil {
		return CardPreview{
			Status:   CardStatusMissingTarget,
			Message:  err.Error(),
			CardKind: canvas.CardSpreadsheet,
			DocID:    doc.ID,
			Title:    doc.Title,
			Spreadsheet: &SpreadsheetCardPreview{
				SheetName:  sheet.Name,
				SheetNames: sheetNames,
				Charts:     allCharts,
			},
		}
	}

	chartType := strings.ToLower(strings.TrimSpace(foundChart.Type))
	if chartType == "" {
		chartType = "bar"
	}

	// Mirror frontend/src/lib/spreadsheets/chart.ts (chartData)
	rows := min(r.Rows(), maxCardChartPoints+1)
	cols := min(r.Cols(), maxCardChartCols)
	eval := spreadsheets.NewEvaluator(wb)
	cellAt := func(dr, dc int) spreadsheets.Value {
		return eval.Value(chartSheetIdx, spreadsheets.Cell{Row: r.Start.Row + dr, Col: r.Start.Col + dc})
	}
	single := cols == 1
	xy := chartType == "scatter" || chartType == "bubble"
	distribution := chartType == "histogram" || chartType == "pareto" || chartType == "box"
	startCol := 1
	if single || xy || distribution {
		startCol = 0
	}
	header := false
	switch strings.ToLower(strings.TrimSpace(foundChart.Headers)) {
	case "first":
		header = rows > 1
	case "none":
		header = false
	default:
		if rows > 1 {
			for c := startCol; c < cols; c++ {
				if cellAt(0, c).Kind == spreadsheets.KindText {
					header = true
					break
				}
			}
		}
	}
	first := 0
	if header {
		first = 1
	}
	labels := make([]string, 0, max(0, rows-first))
	for dr := first; dr < rows; dr++ {
		if startCol == 0 {
			labels = append(labels, strconv.Itoa(dr-first+1))
		} else {
			labels = append(labels, cellAt(dr, 0).String())
		}
	}
	series := make([]SpreadsheetChartSeries, 0, max(0, cols-startCol))
	for c := startCol; c < cols; c++ {
		vals := make([]*float64, 0, max(0, rows-first))
		for dr := first; dr < rows; dr++ {
			v := cellAt(dr, c)
			if v.Kind == spreadsheets.KindNumber && !math.IsNaN(v.Num) && !math.IsInf(v.Num, 0) {
				num := v.Num
				vals = append(vals, &num)
			} else {
				vals = append(vals, nil)
			}
		}
		name := fmt.Sprintf("Series %d", len(series)+1)
		if header {
			if h := cellAt(0, c).String(); h != "" {
				name = h
			}
		}
		series = append(series, SpreadsheetChartSeries{Name: name, Values: vals})
	}
	return CardPreview{
		Status:   CardStatusOK,
		CardKind: canvas.CardSpreadsheet,
		DocID:    doc.ID,
		Title:    doc.Title,
		Spreadsheet: &SpreadsheetCardPreview{
			SheetName:  wb.Sheets[chartSheetIdx].Name,
			RangeRef:   r.String(),
			RTL:        wb.Sheets[chartSheetIdx].RTL,
			SheetNames: sheetNames,
			Charts:     allCharts,
			Chart: &SpreadsheetChartPreview{
				ChartID:   foundChart.ID,
				Type:      chartType,
				Title:     foundChart.Title,
				RangeRef:  r.String(),
				SheetName: wb.Sheets[chartSheetIdx].Name,
				Labels:    labels,
				Series:    series,
				RTL:       wb.Sheets[chartSheetIdx].RTL,
			},
		},
	}
}

func resolveDocumentCardPreview(doc model.Document, target *canvas.CardTarget) CardPreview {
	body := doc.Body
	if doc.Kind == model.DocumentBrowser {
		_, body, _ = trail.SplitStored(body)
	}
	dir := string(doc.Direction)
	if dir == "" {
		dir = string(model.DirectionAuto)
	}
	parsedIndex := vault.ParseIndex(body)
	headings := make([]CardHeadingOption, 0, len(parsedIndex.Headings))
	for _, h := range parsedIndex.Headings {
		headings = append(headings, CardHeadingOption{Slug: h.Slug, Text: h.Text, Level: h.Level, Line: h.Line})
	}

	if target != nil && target.Mode == "heading" {
		wantSlug := strings.ToLower(strings.TrimSpace(target.HeadingSlug))
		wantText := strings.TrimSpace(target.HeadingText)
		if wantSlug == "" && wantText != "" {
			wantSlug = vault.HeadingSlug(wantText)
		}
		var matches []model.DocumentHeading
		for _, h := range parsedIndex.Headings {
			if (wantSlug != "" && strings.EqualFold(h.Slug, wantSlug)) ||
				(wantText != "" && strings.EqualFold(strings.TrimSpace(h.Text), wantText)) {
				matches = append(matches, h)
			}
		}
		if len(matches) == 0 {
			return CardPreview{
				Status:   CardStatusMissingTarget,
				Message:  "pinned heading was removed or renamed",
				CardKind: canvas.CardDocument,
				DocID:    doc.ID,
				Title:    doc.Title,
				Document: &DocumentCardPreview{
					Title:     doc.Title,
					Direction: dir,
					Headings:  headings,
				},
			}
		}
		if len(matches) > 1 {
			ambiguous := make([]CardHeadingOption, len(matches))
			for i, h := range matches {
				ambiguous[i] = CardHeadingOption{Slug: h.Slug, Text: h.Text, Level: h.Level, Line: h.Line}
			}
			return CardPreview{
				Status:   CardStatusMissingTarget,
				Message:  "multiple identical headings match target; choose one",
				CardKind: canvas.CardDocument,
				DocID:    doc.ID,
				Title:    doc.Title,
				Document: &DocumentCardPreview{
					Title:             doc.Title,
					Direction:         dir,
					AmbiguousHeadings: ambiguous,
					Headings:          headings,
				},
			}
		}
		chosen := matches[0]
		section := extractHeadingSection(body, parsedIndex.Headings, chosen)
		return CardPreview{
			Status:   CardStatusOK,
			CardKind: canvas.CardDocument,
			DocID:    doc.ID,
			Title:    doc.Title,
			Document: &DocumentCardPreview{
				Title:       doc.Title,
				HeadingText: chosen.Text,
				HeadingSlug: chosen.Slug,
				Excerpt:     clipExcerpt(section, maxCardDocExcerptRunes, maxCardDocExcerptLines),
				Direction:   dir,
				Headings:    headings,
			},
		}
	}

	return CardPreview{
		Status:   CardStatusOK,
		CardKind: canvas.CardDocument,
		DocID:    doc.ID,
		Title:    doc.Title,
		Document: &DocumentCardPreview{
			Title:     doc.Title,
			Excerpt:   clipExcerpt(body, maxCardDocExcerptRunes, maxCardDocExcerptLines),
			Direction: dir,
			Headings:  headings,
		},
	}
}

func extractHeadingSection(body string, allHeadings []model.DocumentHeading, chosen model.DocumentHeading) string {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	startLine := max(0, chosen.Line-1)
	if startLine >= len(lines) {
		return ""
	}
	endLine := len(lines)
	for _, h := range allHeadings {
		if h.Line > chosen.Line && h.Level <= chosen.Level {
			endLine = min(endLine, h.Line-1)
			break
		}
	}
	return strings.TrimSpace(strings.Join(lines[startLine:endLine], "\n"))
}

func clipExcerpt(text string, maxRunes, maxLines int) string {
	lines := strings.Split(strings.ReplaceAll(strings.TrimSpace(text), "\r\n", "\n"), "\n")
	var kept []string
	truncated := false
	for _, line := range lines {
		if len(kept) >= maxLines {
			truncated = true
			break
		}
		kept = append(kept, line)
	}
	joined := strings.TrimSpace(strings.Join(kept, "\n"))
	runes := []rune(joined)
	if len(runes) > maxRunes {
		return strings.TrimSpace(string(runes[:maxRunes-1])) + "…"
	}
	if truncated && joined != "" {
		return joined + "…"
	}
	return joined
}

// ListCardTargets returns selectable sub-targets (slides, headings, or sheets)
// for a vault document when inserting or repairing a linked card.
func (w *Workspace) ListCardTargets(ctx context.Context, docID string) (CardTargetOptions, error) {
	if strings.TrimSpace(docID) == "" {
		return CardTargetOptions{}, invalid("docId is required")
	}
	doc, err := w.GetDocument(ctx, docID)
	if err != nil {
		return CardTargetOptions{}, err
	}
	if doc.DeletedAt != nil {
		return CardTargetOptions{}, &model.Error{Code: model.ErrNotFound, Message: "document not found"}
	}
	w.vaultMu.Lock()
	activeProject := w.activeProject
	w.vaultMu.Unlock()
	if activeProject != "" && doc.ProjectID != activeProject {
		return CardTargetOptions{}, &model.Error{Code: model.ErrNotFound, Message: "document not found in active workspace"}
	}
	if doc.Kind == model.DocumentCanvas {
		return CardTargetOptions{}, invalid("canvas boards cannot be linked recursively inside another canvas")
	}
	opts := CardTargetOptions{
		DocID: doc.ID,
		Title: doc.Title,
		Kind:  doc.Kind,
	}
	switch doc.Kind {
	case model.DocumentPresentation:
		deck, err := presentations.Parse(doc.Body)
		if err != nil {
			return opts, nil
		}
		opts.Slides = make([]CardSlideOption, 0, len(deck.Slides))
		for i, s := range deck.Slides {
			opts.Slides = append(opts.Slides, CardSlideOption{
				ID:     s.ID,
				Index:  i,
				Title:  presentations.SlideTitle(s),
				Layout: s.Layout,
			})
		}
	case model.DocumentSpreadsheet:
		wb := spreadsheets.FromStored(doc.Body)
		infos := wb.SheetInfos()
		opts.Sheets = make([]CardSheetOption, 0, len(infos))
		for _, info := range infos {
			opts.Sheets = append(opts.Sheets, CardSheetOption{
				Name:      info.Name,
				UsedRange: info.UsedRange,
				RowCount:  info.Rows,
				ColCount:  info.Cols,
				RTL:       info.RTL,
			})
		}
		opts.Charts = make([]CardChartOption, 0)
		for _, s := range wb.Sheets {
			if s == nil {
				continue
			}
			for _, ch := range s.Charts {
				opts.Charts = append(opts.Charts, CardChartOption{
					ID:        ch.ID,
					SheetName: s.Name,
					Type:      ch.Type,
					Range:     ch.Range,
					Title:     ch.Title,
				})
			}
		}
	case model.DocumentBrowser:
		parsed, err := trail.Parse(doc.Body)
		if err == nil {
			opts.TrailNodes = make([]CardTrailNodeOption, 0, len(parsed.Nodes))
			for _, n := range parsed.Nodes {
				opts.TrailNodes = append(opts.TrailNodes, CardTrailNodeOption{
					ID:     n.ID,
					Title:  n.Title,
					URL:    n.URL,
					Active: n.Active,
				})
			}
			opts.Annotations = make([]CardAnnotationOption, 0, len(parsed.Annotations))
			for _, a := range parsed.Annotations {
				opts.Annotations = append(opts.Annotations, CardAnnotationOption{
					ID:     a.ID,
					NodeID: a.NodeID,
					Quote:  a.Quote,
					Body:   a.Body,
					Color:  a.Color,
				})
			}
		}
	default:
		parsed := vault.ParseIndex(doc.Body)
		opts.Headings = make([]CardHeadingOption, 0, len(parsed.Headings))
		for _, h := range parsed.Headings {
			opts.Headings = append(opts.Headings, CardHeadingOption{
				Slug:  h.Slug,
				Text:  h.Text,
				Level: h.Level,
				Line:  h.Line,
			})
		}
	}
	return opts, nil
}

// ImportJSONCanvas imports a JSON Canvas 1.0 (.canvas) payload into a new
// native .edzet canvas board in projectID (or the active open vault).
func (w *Workspace) ImportJSONCanvas(ctx context.Context, projectID string, folderID *string, title string, rawJSON string) (JSONCanvasImportResult, error) {
	if projectID == "" {
		opened, err := w.GetOpenFolder(ctx)
		if err != nil {
			return JSONCanvasImportResult{}, err
		}
		projectID = opened.Workspace.ID
	}
	if strings.TrimSpace(title) == "" {
		title = "Imported canvas"
	}

	resolver := w.buildJSONCanvasImportResolver(ctx, projectID)
	scene, report, err := canvas.ImportJSONCanvas([]byte(rawJSON), resolver)
	if err != nil {
		return JSONCanvasImportResult{}, invalid("%s", err)
	}
	doc, err := w.createCanvasWithScene(ctx, projectID, folderID, title, scene)
	if err != nil {
		return JSONCanvasImportResult{}, err
	}
	return JSONCanvasImportResult{
		Document:        doc,
		Warnings:        report.Warnings,
		UnresolvedPaths: report.UnresolvedPaths,
		DanglingEdges:   report.DanglingEdges,
	}, nil
}

func (w *Workspace) buildJSONCanvasImportResolver(ctx context.Context, projectID string) func(string) (string, string, string, bool) {
	docs, _ := w.ListProjectDocuments(ctx, projectID)
	docByID := make(map[string]model.Document, len(docs))
	docByTitle := make(map[string]model.Document, len(docs))
	ambiguousTitles := make(map[string]bool)
	for _, d := range docs {
		if d.Kind == model.DocumentCanvas {
			continue
		}
		docByID[d.ID] = d
		key := strings.ToLower(strings.TrimSpace(d.Title))
		if key == "" {
			continue
		}
		if _, exists := docByTitle[key]; exists {
			ambiguousTitles[key] = true
		} else {
			docByTitle[key] = d
		}
	}
	for key := range ambiguousTitles {
		delete(docByTitle, key)
	}

	docByPath := make(map[string]model.Document)
	if entries, err := w.store.VaultEntries(ctx, projectID); err == nil {
		for _, e := range entries {
			if e.Directory {
				continue
			}
			if d, ok := docByID[e.ID]; ok {
				slashed := strings.ToLower(filepath.ToSlash(e.Path))
				docByPath[slashed] = d
				withoutExt := strings.TrimSuffix(slashed, path.Ext(slashed))
				if _, exists := docByPath[withoutExt]; !exists {
					docByPath[withoutExt] = d
				}
			}
		}
	}

	mediaByPath := make(map[string]string)
	mediaByName := make(map[string]string)
	ambiguousMedia := make(map[string]bool)
	w.vaultMu.Lock()
	activeProject := w.activeProject
	var disk *vault.Disk
	if activeProject == projectID {
		disk, _ = w.openMediaVault()
	}
	w.vaultMu.Unlock()
	if disk != nil {
		if files, err := disk.ListMedia(); err == nil {
			for _, f := range files {
				mediaByPath[strings.ToLower(f.Path)] = f.Path
				nameKey := strings.ToLower(f.Name)
				if _, exists := mediaByName[nameKey]; exists {
					ambiguousMedia[nameKey] = true
				} else {
					mediaByName[nameKey] = f.Path
				}
			}
		}
		_ = disk.Close()
	}
	for key := range ambiguousMedia {
		delete(mediaByName, key)
	}

	cardKindFor := func(kind model.DocumentKind) string {
		switch kind {
		case model.DocumentDesign:
			return canvas.CardDesign
		case model.DocumentPresentation:
			return canvas.CardPresentation
		case model.DocumentSpreadsheet:
			return canvas.CardSpreadsheet
		case model.DocumentBrowser:
			return canvas.CardBrowser
		default:
			return canvas.CardDocument
		}
	}

	isForeignOrTraversingPath := func(p string) bool {
		if strings.HasPrefix(p, "/") {
			return true
		}
		// Reject Windows drive-letter paths like C:/...
		if len(p) >= 2 && ((p[0] >= 'a' && p[0] <= 'z') || (p[0] >= 'A' && p[0] <= 'Z')) && p[1] == ':' {
			return true
		}
		for _, seg := range strings.Split(p, "/") {
			if seg == ".." {
				return true
			}
		}
		return false
	}

	return func(filePath string) (string, string, string, bool) {
		norm := strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(filePath), "\\", "/"), "./")
		if norm == "" || isForeignOrTraversingPath(norm) {
			return "", "", "", false
		}
		lower := strings.ToLower(norm)
		if asset, ok := mediaByPath[lower]; ok {
			return "", canvas.CardMedia, asset, true
		}
		if !strings.Contains(norm, "/") {
			if asset, ok := mediaByName[lower]; ok {
				return "", canvas.CardMedia, asset, true
			}
		}
		if d, ok := docByPath[lower]; ok {
			return d.ID, cardKindFor(d.Kind), "", true
		}
		noExt := strings.TrimSuffix(lower, path.Ext(lower))
		if d, ok := docByPath[noExt]; ok {
			return d.ID, cardKindFor(d.Kind), "", true
		}
		// Only allow unambiguous basename-to-title fallback when no directory prefix was given.
		if !strings.Contains(norm, "/") {
			baseNoExt := strings.TrimSuffix(lower, path.Ext(lower))
			if d, ok := docByTitle[baseNoExt]; ok {
				return d.ID, cardKindFor(d.Kind), "", true
			}
		}
		return "", "", "", false
	}
}

// InspectJSONCanvasExport analyzes a canvas board for JSON Canvas 1.0 export
// fidelity without writing or modifying the board.
func (w *Workspace) InspectJSONCanvasExport(ctx context.Context, id string) (canvas.JSONCanvasExportReport, error) {
	doc, err := w.GetCanvas(ctx, id)
	if err != nil {
		return canvas.JSONCanvasExportReport{}, err
	}
	if doc.Corrupt {
		return canvas.JSONCanvasExportReport{}, invalid("cannot export a corrupt canvas: %s", doc.ErrorMessage)
	}
	return canvas.InspectJSONCanvasExport(doc.Scene), nil
}

// ExportJSONCanvas renders a canvas board to JSON Canvas 1.0 text without
// altering the native .edzet scene. When the export is lossy and acceptLossy is
// false, it returns an ErrValidation error so callers confirm first.
func (w *Workspace) ExportJSONCanvas(ctx context.Context, id string, acceptLossy bool) (string, error) {
	doc, err := w.GetCanvas(ctx, id)
	if err != nil {
		return "", err
	}
	if doc.Corrupt {
		return "", invalid("cannot export a corrupt canvas: %s", doc.ErrorMessage)
	}
	paths := make(map[string]string)
	entries, err := w.store.VaultEntries(ctx, doc.ProjectID)
	if err != nil {
		return "", fmt.Errorf("resolve vault entries for JSON Canvas export: %w", err)
	}
	for _, e := range entries {
		if !e.Directory {
			paths[e.ID] = filepath.ToSlash(e.Path)
		}
	}
	data, report, err := canvas.ExportJSONCanvasWithResolver(doc.Scene, func(docID string) string {
		return paths[docID]
	})
	if err != nil {
		return "", invalid("%s", err)
	}
	if report.Lossy && !acceptLossy {
		return "", invalid("exporting this canvas to JSON Canvas 1.0 is lossy; pass acceptLossy=true to confirm")
	}
	return string(data), nil
}
