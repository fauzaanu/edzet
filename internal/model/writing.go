package model

import (
	"encoding/json"
	"regexp"
	"strings"
)

type DocumentDirection string

const (
	DirectionAuto DocumentDirection = "auto"
	DirectionRTL  DocumentDirection = "rtl"
	DirectionLTR  DocumentDirection = "ltr"
)

// NormalizeDirection canonicalizes a document direction string and reports whether it is valid.
func NormalizeDirection(value DocumentDirection) (DocumentDirection, bool) {
	switch DocumentDirection(strings.ToLower(strings.TrimSpace(string(value)))) {
	case "", DirectionAuto:
		return DirectionAuto, true
	case DirectionRTL:
		return DirectionRTL, true
	case DirectionLTR:
		return DirectionLTR, true
	default:
		return "", false
	}
}

type DocumentKind string

const (
	DocumentLetter     DocumentKind = "letter"
	DocumentStory      DocumentKind = "story"
	DocumentEssay      DocumentKind = "essay"
	DocumentArticle    DocumentKind = "article"
	DocumentNote       DocumentKind = "note"
	DocumentKindCustom DocumentKind = "custom"
	// DocumentPresentation is a slide deck stored as Marp-style Markdown
	// (see internal/presentations).
	DocumentPresentation DocumentKind = "presentation"
	// DocumentSpreadsheet is a workbook: its body is a stored workbook (see
	// internal/spreadsheets), not Markdown.
	DocumentSpreadsheet DocumentKind = "spreadsheet"
	// DocumentBrowser is a File-over-App research browser workspace stored as
	// Trail and Annotations Markdown (see internal/browser/trail).
	DocumentBrowser DocumentKind = "browser"
	// DocumentCanvas is an infinite canvas board stored as a fenced edzet-canvas
	// JSON block inside Markdown (see internal/canvas).
	DocumentCanvas DocumentKind = "canvas"
	DocumentDesign DocumentKind = "design"
)

// BuiltinDocumentKinds lists the core document kinds shipped with Edzet.
var BuiltinDocumentKinds = []DocumentKind{
	DocumentLetter,
	DocumentStory,
	DocumentEssay,
	DocumentArticle,
	DocumentNote,
	DocumentKindCustom,
	DocumentPresentation,
	DocumentSpreadsheet,
	DocumentBrowser,
	DocumentCanvas,
	DocumentDesign,
}

var documentKindPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,47}$`)

// IsValidDocumentKind reports whether kind is a built-in document kind or a
// valid custom slug identifier (lowercase ASCII letter followed by up to 47
// lowercase letters, digits, underscores, or hyphens).
func IsValidDocumentKind(kind string) bool {
	return documentKindPattern.MatchString(kind)
}

// NormalizeDocumentKind canonicalizes a document kind string, returning the
// trimmed lowercased kind when valid or DocumentNote otherwise.
func NormalizeDocumentKind(kind string) DocumentKind {
	normalized := strings.ToLower(strings.TrimSpace(kind))
	if IsValidDocumentKind(normalized) {
		return DocumentKind(normalized)
	}
	return DocumentNote
}

type LetterVariant string

const (
	LetterOfficial LetterVariant = "official"
	LetterPersonal LetterVariant = "personal"
)

type SectionKind string

const (
	SectionChapter SectionKind = "chapter"
	SectionPlain   SectionKind = "section"
)

// Register survives only for the seeded rows of the inert legacy
// style_profiles table. Writing styles are now the writing-styles skill.
type Register string

const (
	RegisterHighest  Register = "highest"
	RegisterFormal   Register = "formal"
	RegisterOrdinary Register = "ordinary"
	RegisterLiterary Register = "literary"
)

type RevisionSource string

const (
	RevisionUser    RevisionSource = "user"
	RevisionAI      RevisionSource = "ai"
	RevisionMCP     RevisionSource = "mcp"
	RevisionRestore RevisionSource = "restore"
)

type RevisionKind string

const (
	RevisionKindManual         RevisionKind = "manual"
	RevisionKindAutoHuman      RevisionKind = "auto_human"
	RevisionKindAIBefore       RevisionKind = "ai_before"
	RevisionKindAIAfter        RevisionKind = "ai_after"
	RevisionKindMCPBefore      RevisionKind = "mcp_before"
	RevisionKindRestoreBefore  RevisionKind = "restore_before"
	RevisionKindRestoreAfter   RevisionKind = "restore_after"
	RevisionKindUpgrade        RevisionKind = "upgrade"
	RevisionKindExternalBefore RevisionKind = "external_before"
)

// ContentType is a legacy custom document type. Existing rows stay readable so
// older documents and revisions keep their kind; new types are not created.
type ContentType struct {
	Record
	ProjectID   *string `json:"projectId"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
}

type Document struct {
	Record
	CustomTypeID *string           `json:"customTypeId"`
	ProjectID    string            `json:"projectId"`
	FolderID     *string           `json:"folderId"`
	Kind         DocumentKind      `json:"kind"`
	Title        string            `json:"title"`
	Body         string            `json:"body"`
	HTMLCSS      *string           `json:"htmlCss,omitempty"`
	Direction    DocumentDirection `json:"direction,omitempty"`
	// Layout is the edzet_layout frontmatter: page setup, named styles,
	// bands and the body dialect (internal/docmodel). Nil means no layout
	// (dialect 1). On update, nil keeps the saved layout and an empty map
	// removes it.
	Layout map[string]any `json:"layout,omitempty"`
	// Preset names a built-in layout preset for a new document. Only
	// creating a document reads it; it is never stored.
	Preset   string  `json:"preset,omitempty"`
	StyleID  *string `json:"styleId"`
	Position int     `json:"position"`
}

// LetterMetadata, StoryOutline and Section are legacy details kept inside
// revisions, templates and fuse_details frontmatter so older files and
// databases round-trip without data loss. They have no editing services.
type LetterMetadata struct {
	DocumentID string        `json:"documentId"`
	Variant    LetterVariant `json:"variant"`
	Sender     string        `json:"sender"`
	Recipient  string        `json:"recipient"`
	LetterDate string        `json:"letterDate"`
	Subject    string        `json:"subject"`
	Closing    string        `json:"closing"`
}

type StoryOutline struct {
	DocumentID string `json:"documentId"`
	Plot       string `json:"plot"`
	Outline    string `json:"outline"`
}

type Section struct {
	ID         string      `json:"id"`
	DocumentID string      `json:"documentId"`
	Kind       SectionKind `json:"kind"`
	Title      string      `json:"title"`
	Body       string      `json:"body"`
	Position   int         `json:"position"`
	CreatedAt  string      `json:"createdAt"`
	UpdatedAt  string      `json:"updatedAt"`
	DeletedAt  *string     `json:"deletedAt"`
}

type DocumentSnapshot struct {
	CustomTypeID   *string           `json:"customTypeId,omitempty"`
	CustomTypeName string            `json:"customTypeName,omitempty"`
	Kind           DocumentKind      `json:"kind"`
	Title          string            `json:"title"`
	Body           string            `json:"body"`
	HTMLCSS        *string           `json:"htmlCss,omitempty"`
	Direction      DocumentDirection `json:"direction,omitempty"`
	Layout         map[string]any    `json:"layout,omitempty"`
	StyleID        *string           `json:"styleId,omitempty"`
	Letter         *LetterMetadata   `json:"letter,omitempty"`
	Outline        *StoryOutline     `json:"outline,omitempty"`
	Sections       []Section         `json:"sections"`
}

type Revision struct {
	ID          string           `json:"id"`
	DocumentID  string           `json:"documentId"`
	Version     int              `json:"version"`
	Label       string           `json:"label"`
	Source      RevisionSource   `json:"source"`
	Kind        RevisionKind     `json:"kind"`
	RunID       string           `json:"runId,omitempty"`
	ThreadID    string           `json:"threadId,omitempty"`
	ParentRunID string           `json:"parentRunId,omitempty"`
	Harness     string           `json:"harness,omitempty"`
	Model       string           `json:"model,omitempty"`
	Summary     string           `json:"summary,omitempty"`
	Tools       []string         `json:"tools,omitempty"`
	ContentHash string           `json:"contentHash,omitempty"`
	ByteSize    int64            `json:"byteSize,omitempty"`
	Snapshot    DocumentSnapshot `json:"snapshot"`
	CreatedAt   string           `json:"createdAt"`
}

// RevisionSummary carries a revision's metadata without its snapshot payload.
type RevisionSummary struct {
	ID          string         `json:"id"`
	DocumentID  string         `json:"documentId"`
	Version     int            `json:"version"`
	Label       string         `json:"label"`
	Source      RevisionSource `json:"source"`
	Kind        RevisionKind   `json:"kind"`
	RunID       string         `json:"runId,omitempty"`
	ThreadID    string         `json:"threadId,omitempty"`
	ParentRunID string         `json:"parentRunId,omitempty"`
	Harness     string         `json:"harness,omitempty"`
	Model       string         `json:"model,omitempty"`
	Summary     string         `json:"summary,omitempty"`
	Tools       []string       `json:"tools,omitempty"`
	ContentHash string         `json:"contentHash,omitempty"`
	ByteSize    int64          `json:"byteSize,omitempty"`
	CreatedAt   string         `json:"createdAt"`
}

// ToSummary strips the snapshot payload from a Revision.
func (r Revision) ToSummary() RevisionSummary {
	return RevisionSummary{
		ID: r.ID, DocumentID: r.DocumentID, Version: r.Version, Label: r.Label,
		Source: r.Source, Kind: r.Kind, RunID: r.RunID, ThreadID: r.ThreadID,
		ParentRunID: r.ParentRunID, Harness: r.Harness, Model: r.Model,
		Summary: r.Summary, Tools: r.Tools, ContentHash: r.ContentHash,
		ByteSize: r.ByteSize, CreatedAt: r.CreatedAt,
	}
}

// RevisionMeta configures metadata when creating a revision snapshot.
type RevisionMeta struct {
	Label       string         `json:"label,omitempty"`
	Source      RevisionSource `json:"source,omitempty"`
	Kind        RevisionKind   `json:"kind,omitempty"`
	RunID       string         `json:"runId,omitempty"`
	ThreadID    string         `json:"threadId,omitempty"`
	ParentRunID string         `json:"parentRunId,omitempty"`
	Harness     string         `json:"harness,omitempty"`
	Model       string         `json:"model,omitempty"`
	Summary     string         `json:"summary,omitempty"`
	Tools       []string       `json:"tools,omitempty"`
	// CreatedAt optionally overrides the timestamp (for deterministic tests).
	CreatedAt string `json:"-"`
}

type Template struct {
	Record
	ProjectID *string         `json:"projectId"`
	Name      string          `json:"name"`
	Kind      DocumentKind    `json:"kind"`
	Content   json.RawMessage `json:"content"`
}

// DocumentMatch is a compact search hit. Snippet holds body text around the
// first match, or the start of the body when only the title matches.
type DocumentMatch struct {
	ID         string       `json:"id"`
	ProjectID  string       `json:"projectId"`
	FolderID   *string      `json:"folderId"`
	Kind       DocumentKind `json:"kind"`
	Title      string       `json:"title"`
	Version    int          `json:"version"`
	UpdatedAt  string       `json:"updatedAt"`
	TitleMatch bool         `json:"titleMatch"`
	BodyMatch  bool         `json:"bodyMatch"`
	Matches    int          `json:"matches"`
	Snippet    string       `json:"snippet"`
	LayerID    string       `json:"layerId,omitempty"`
	ObjectID   string       `json:"objectId,omitempty"`
}

// MediaItem describes one file in the vault assets folder.
type MediaItem struct {
	Path        string   `json:"path"`
	Name        string   `json:"name"`
	Size        int64    `json:"size"`
	Kind        string   `json:"kind"`
	MIME        string   `json:"mime"`
	ModifiedAt  string   `json:"modifiedAt"`
	DocumentIDs []string `json:"documentIds"`
	Orphan      bool     `json:"orphan"`
}

// LayoutJSON encodes a document layout as compact JSON with sorted keys, or
// nil when there is none.
func LayoutJSON(layout map[string]any) json.RawMessage {
	if len(layout) == 0 {
		return nil
	}
	data, err := json.Marshal(layout)
	if err != nil {
		return nil
	}
	return data
}

// LayoutFromJSON decodes layout JSON. Empty input and JSON null give nil; any
// other value must be a JSON object.
func LayoutFromJSON(raw json.RawMessage) (map[string]any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	if value == nil {
		return nil, nil
	}
	layout, ok := value.(map[string]any)
	if !ok {
		return nil, &Error{Code: ErrValidation, Message: "layout must be a JSON object"}
	}
	return layout, nil
}
