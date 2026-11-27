package model

import "encoding/json"

type DocumentKind string

const (
	DocumentLetter     DocumentKind = "letter"
	DocumentStory      DocumentKind = "story"
	DocumentEssay      DocumentKind = "essay"
	DocumentArticle    DocumentKind = "article"
	DocumentNote       DocumentKind = "note"
	DocumentKindCustom DocumentKind = "custom"
)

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

type ContentType struct {
	Record
	ProjectID   *string `json:"projectId"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
}

type Document struct {
	Record
	CustomTypeID *string      `json:"customTypeId"`
	ProjectID    string       `json:"projectId"`
	FolderID     *string      `json:"folderId"`
	Kind         DocumentKind `json:"kind"`
	Title        string       `json:"title"`
	Body         string       `json:"body"`
	HTMLCSS      *string      `json:"htmlCss,omitempty"`
	StyleID      *string      `json:"styleId"`
	Position     int          `json:"position"`
}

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
	CustomTypeID   *string         `json:"customTypeId,omitempty"`
	CustomTypeName string          `json:"customTypeName,omitempty"`
	Kind           DocumentKind    `json:"kind"`
	Title          string          `json:"title"`
	Body           string          `json:"body"`
	HTMLCSS        *string         `json:"htmlCss,omitempty"`
	StyleID        *string         `json:"styleId"`
	Letter         *LetterMetadata `json:"letter,omitempty"`
	Outline        *StoryOutline   `json:"outline,omitempty"`
	Sections       []Section       `json:"sections"`
}

type Revision struct {
	ID         string           `json:"id"`
	DocumentID string           `json:"documentId"`
	Version    int              `json:"version"`
	Label      string           `json:"label"`
	Source     RevisionSource   `json:"source"`
	Snapshot   DocumentSnapshot `json:"snapshot"`
	CreatedAt  string           `json:"createdAt"`
}

type StyleProfile struct {
	Record
	ProjectID    *string  `json:"projectId"`
	Name         string   `json:"name"`
	Register     Register `json:"register"`
	Instructions string   `json:"instructions"`
}

type GlossaryEntry struct {
	Record
	ProjectID         *string `json:"projectId"`
	Term              string  `json:"term"`
	PreferredSpelling string  `json:"preferredSpelling"`
	Definition        string  `json:"definition"`
	Example           string  `json:"example"`
}

type ReferenceNote struct {
	Record
	ProjectID   *string `json:"projectId"`
	Title       string  `json:"title"`
	SourceLabel string  `json:"sourceLabel"`
	Excerpt     string  `json:"excerpt"`
}

type Template struct {
	Record
	ProjectID *string         `json:"projectId"`
	Name      string          `json:"name"`
	Kind      DocumentKind    `json:"kind"`
	Content   json.RawMessage `json:"content"`
}
