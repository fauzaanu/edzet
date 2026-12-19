package model

// RevisionPreview is a bounded, mode-aware preview of a saved revision.
// Spreadsheets are capped so large workbooks are never shipped raw to the UI.
type RevisionPreview struct {
	Revision  RevisionSummary   `json:"revision"`
	Kind      DocumentKind      `json:"kind"`
	Title     string            `json:"title"`
	Direction DocumentDirection `json:"direction,omitempty"`
	Body      string            `json:"body,omitempty"`
	Layout    map[string]any    `json:"layout,omitempty"`
	HTMLCSS   *string           `json:"htmlCss,omitempty"`
	Deck      *DeckPreview      `json:"deck,omitempty"`
	Workbook  *WorkbookPreview  `json:"workbook,omitempty"`
	Design    *DesignPreview    `json:"design,omitempty"`
	Canvas    *CanvasPreview    `json:"canvas,omitempty"`
}

// DeckPreview summarizes a presentation revision's theme and slides.
type DeckPreview struct {
	Design     int                `json:"design"`
	ThemeName  string             `json:"themeName,omitempty"`
	Size       string             `json:"size,omitempty"`
	SlideCount int                `json:"slideCount"`
	Slides     []SlidePreviewItem `json:"slides"`
}

// SlidePreviewItem summarizes one slide in a presentation revision preview.
type SlidePreviewItem struct {
	Index   int    `json:"index"`
	ID      string `json:"id"`
	Layout  string `json:"layout"`
	Title   string `json:"title"`
	Text    string `json:"text"`
	Notes   string `json:"notes,omitempty"`
	Hidden  bool   `json:"hidden,omitempty"`
	Section string `json:"section,omitempty"`
}

// WorkbookPreview is a bounded preview of a spreadsheet revision.
type WorkbookPreview struct {
	SheetCount int                `json:"sheetCount"`
	Sheets     []SheetPreviewItem `json:"sheets"`
}

// SheetPreviewItem holds bounded preview rows (at most 80 rows x 26 cols) for one sheet.
type SheetPreviewItem struct {
	Name        string     `json:"name"`
	RTL         bool       `json:"rtl,omitempty"`
	RowCount    int        `json:"rowCount"`
	ColCount    int        `json:"colCount"`
	PreviewRows [][]string `json:"previewRows"`
	Truncated   bool       `json:"truncated,omitempty"`
}

// RevisionDiff is a mode-aware comparison between two revisions (or between
// a revision and the live document when ToRevisionID is empty).
type RevisionDiff struct {
	DocumentID       string           `json:"documentId"`
	Kind             DocumentKind     `json:"kind"`
	FromRevisionID   string           `json:"fromRevisionId"`
	ToRevisionID     string           `json:"toRevisionId,omitempty"`
	TitleChanged     bool             `json:"titleChanged"`
	FromTitle        string           `json:"fromTitle"`
	ToTitle          string           `json:"toTitle"`
	DirectionChanged bool             `json:"directionChanged"`
	LayoutChanged    bool             `json:"layoutChanged"`
	CSSChanged       bool             `json:"cssChanged"`
	Doc              *DocumentDiff    `json:"doc,omitempty"`
	Slides           *DeckDiff        `json:"slides,omitempty"`
	Spreadsheet      *SpreadsheetDiff `json:"spreadsheet,omitempty"`
	Design           *DesignDiff      `json:"design,omitempty"`
	Canvas           *CanvasDiff      `json:"canvas,omitempty"`
}

// DocumentDiff holds Markdown document bodies and line-level diff stats.
type DocumentDiff struct {
	FromBody     string `json:"fromBody"`
	ToBody       string `json:"toBody"`
	AddedLines   int    `json:"addedLines"`
	RemovedLines int    `json:"removedLines"`
}

// DeckDiff holds a structured presentation comparison.
type DeckDiff struct {
	ThemeChanged   bool            `json:"themeChanged"`
	FromTheme      string          `json:"fromTheme,omitempty"`
	ToTheme        string          `json:"toTheme,omitempty"`
	FromSlideCount int             `json:"fromSlideCount"`
	ToSlideCount   int             `json:"toSlideCount"`
	AddedCount     int             `json:"addedCount"`
	RemovedCount   int             `json:"removedCount"`
	ModifiedCount  int             `json:"modifiedCount"`
	ReorderedCount int             `json:"reorderedCount"`
	UnchangedCount int             `json:"unchangedCount"`
	Slides         []SlideDiffItem `json:"slides"`
}

// SlideDiffItem describes how one slide changed between two deck states.
type SlideDiffItem struct {
	Status       string `json:"status"` // added, removed, modified, reordered, unchanged
	SlideID      string `json:"slideId,omitempty"`
	FromIndex    int    `json:"fromIndex"`
	ToIndex      int    `json:"toIndex"`
	Title        string `json:"title"`
	FromLayout   string `json:"fromLayout,omitempty"`
	ToLayout     string `json:"toLayout,omitempty"`
	FromText     string `json:"fromText,omitempty"`
	ToText       string `json:"toText,omitempty"`
	NotesChanged bool   `json:"notesChanged,omitempty"`
	FromNotes    string `json:"fromNotes,omitempty"`
	ToNotes      string `json:"toNotes,omitempty"`
}

// SpreadsheetDiff holds a structured workbook comparison with bounded cell diffs.
type SpreadsheetDiff struct {
	SheetsAdded            []string        `json:"sheetsAdded"`
	SheetsRemoved          []string        `json:"sheetsRemoved"`
	SheetsRenamed          []SheetRename   `json:"sheetsRenamed"`
	TotalChangedAnalyses   int             `json:"totalChangedAnalyses,omitempty"`
	TotalChangedCharts     int             `json:"totalChangedCharts,omitempty"`
	TotalChangedDashboards int             `json:"totalChangedDashboards,omitempty"`
	TotalChangedStories    int             `json:"totalChangedStories,omitempty"`
	TotalChangedCells      int             `json:"totalChangedCells"`
	Sheets                 []SheetDiffItem `json:"sheets"`
}

// SheetRename maps a sheet's prior name to its new name.
type SheetRename struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// SheetDiffItem holds cell-level diffs for one sheet (capped per sheet).
type SheetDiffItem struct {
	Name              string         `json:"name"`
	PreviousName      string         `json:"previousName,omitempty"`
	Status            string         `json:"status"` // added, removed, renamed, modified, unchanged
	ChangedAnalyses   int            `json:"changedAnalyses,omitempty"`
	AnalysisIDs       []string       `json:"analysisIds,omitempty"`
	ChangedCharts     int            `json:"changedCharts,omitempty"`
	ChartIDs          []string       `json:"chartIds,omitempty"`
	ChangedDashboards int            `json:"changedDashboards,omitempty"`
	DashboardIDs      []string       `json:"dashboardIds,omitempty"`
	ChangedStories    int            `json:"changedStories,omitempty"`
	StoryIDs          []string       `json:"storyIds,omitempty"`
	ChangedCells      int            `json:"changedCells"`
	Truncated         bool           `json:"truncated,omitempty"`
	Cells             []CellDiffItem `json:"cells"`
}

// CellDiffItem describes one changed cell in a spreadsheet comparison.
type CellDiffItem struct {
	CellRef string `json:"cellRef"`
	Before  string `json:"before"`
	After   string `json:"after"`
	Kind    string `json:"kind"` // value, formula, cleared
}

// CanvasPreview is a bounded summary of a canvas revision.
type CanvasPreview struct {
	SchemaVersion  int            `json:"schemaVersion"`
	ObjectCount    int            `json:"objectCount"`
	CountsByType   map[string]int `json:"countsByType"`
	ReadOnly       bool           `json:"readOnly,omitempty"`
	ReadOnlyReason string         `json:"readOnlyReason,omitempty"`
	Corrupt        bool           `json:"corrupt,omitempty"`
	Samples        []string       `json:"samples,omitempty"`
}

// CanvasDiff holds a structured, bounded comparison between two canvas revisions.
type CanvasDiff struct {
	FromObjectCount int              `json:"fromObjectCount"`
	ToObjectCount   int              `json:"toObjectCount"`
	AddedCount      int              `json:"addedCount"`
	RemovedCount    int              `json:"removedCount"`
	ModifiedCount   int              `json:"modifiedCount"`
	UnchangedCount  int              `json:"unchangedCount"`
	Truncated       bool             `json:"truncated,omitempty"`
	Items           []CanvasDiffItem `json:"items"`
}

// CanvasDiffItem describes one changed object in a canvas comparison.
type CanvasDiffItem struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Status  string `json:"status"` // added, removed, modified
	Summary string `json:"summary,omitempty"`
}

type DesignPreview struct {
	Width      float64 `json:"width"`
	Height     float64 `json:"height"`
	LayerCount int     `json:"layerCount"`
	Text       string  `json:"text"`
	Corrupt    bool    `json:"corrupt,omitempty"`
}
type DesignDiff struct {
	ArtboardChanged bool             `json:"artboardChanged"`
	ContextChanged  bool             `json:"contextChanged"`
	Items           []CanvasDiffItem `json:"items"`
}
