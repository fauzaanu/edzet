// Package dhivehi provides offline Thaana orthography linting, Dhivehi
// morphology/lemma resolution, and an on-demand Radheef/Wiktionary SQLite
// dictionary with personal and per-vault custom glossaries.
package dhivehi

// ProgressEventName is the Wails event emitted while downloading or importing
// a Dhivehi dictionary pack.
const ProgressEventName = "dhivehi:progress"

// ProgressEvent reports download or import progress for a dictionary pack.
type ProgressEvent struct {
	PackID          string `json:"packId"`
	Stage           string `json:"stage"`
	DownloadedBytes int64  `json:"downloadedBytes"`
	TotalBytes      int64  `json:"totalBytes"`
	Percent         int    `json:"percent"`
	EntryCount      int    `json:"entryCount"`
	Error           string `json:"error,omitempty"`
}

// DatasetInfo describes an installable or installed dictionary dataset.
type DatasetInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Installed   bool   `json:"installed"`
	EntryCount  int    `json:"entryCount"`
	FetchedAt   string `json:"fetchedAt,omitempty"`
	Attribution string `json:"attribution"`
	SourceURL   string `json:"sourceUrl"`
	License     string `json:"license"`
	SizeHint    string `json:"sizeHint"`
}

// Status summarizes installed dictionaries and custom word counts.
type Status struct {
	Radheef           DatasetInfo `json:"radheef"`
	Wiktionary        DatasetInfo `json:"wiktionary"`
	CustomPackCount   int         `json:"customPackCount"`
	TotalEntries      int         `json:"totalEntries"`
	PersonalWordCount int         `json:"personalWordCount"`
	VaultWordCount    int         `json:"vaultWordCount"`
}

// Entry is one dictionary entry stored in edzet_radheef.db or a custom glossary.
type Entry struct {
	Word     string `json:"word"`
	NormWord string `json:"normWord"`
	POS      string `json:"pos,omitempty"`
	DefDV    string `json:"defDv,omitempty"`
	DefEN    string `json:"defEn,omitempty"`
	Register string `json:"register,omitempty"`
	Source   string `json:"source"`
}

// CustomWord is a user-added entry in the personal dictionary or a vault glossary.
type CustomWord struct {
	Word       string `json:"word"`
	Definition string `json:"definition,omitempty"`
	Note       string `json:"note,omitempty"`
	AddedAt    string `json:"addedAt"`
}

// IssueKind identifies a Thaana orthography or spell-check issue.
type IssueKind string

const (
	IssueMissingFili      IssueKind = "missing_fili"
	IssueStackedFili      IssueKind = "stacked_fili"
	IssueOrphanFili       IssueKind = "orphan_fili"
	IssueForeignLeak      IssueKind = "foreign_leak"
	IssueASCIIPunctuation IssueKind = "ascii_punctuation"
	IssueInvisibleBidi    IssueKind = "invisible_bidi"
	IssueUnknownWord      IssueKind = "unknown_word"
)

// Severity classifies the editor highlight level for an issue.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
	SeverityInfo    Severity = "info"
)

// Fix is a one-click replacement for an Issue's [Start, End) UTF-16 range.
type Fix struct {
	Label string `json:"label"`
	Text  string `json:"text"`
}

// Issue is a diagnostic anchored by UTF-16 code-unit offsets [Start, End).
type Issue struct {
	Kind     IssueKind `json:"kind"`
	Severity Severity  `json:"severity"`
	Start    int       `json:"start"`
	End      int       `json:"end"`
	Word     string    `json:"word,omitempty"`
	Message  string    `json:"message"`
	Fixes    []Fix     `json:"fixes,omitempty"`
}

// CheckOptions configures CheckText.
type CheckOptions struct {
	CheckOrthography  bool `json:"checkOrthography"`
	CheckUnknownWords bool `json:"checkUnknownWords"`
	CheckPunctuation  bool `json:"checkPunctuation"`
	MaxIssues         int  `json:"maxIssues,omitempty"`
}

// CheckSummary aggregates counts for a CheckText run.
type CheckSummary struct {
	Total             int `json:"total"`
	Errors            int `json:"errors"`
	Warnings          int `json:"warnings"`
	Info              int `json:"info"`
	OrthographyIssues int `json:"orthographyIssues"`
	UnknownWords      int `json:"unknownWords"`
	ThaanaWords       int `json:"thaanaWords"`
}

// CheckResult is returned by CheckText.
type CheckResult struct {
	Issues          []Issue      `json:"issues"`
	Summary         CheckSummary `json:"summary"`
	DictionaryReady bool         `json:"dictionaryReady"`
}

// LookupResult is returned by LookupWord.
type LookupResult struct {
	Word            string   `json:"word"`
	MatchedLemma    string   `json:"matchedLemma,omitempty"`
	Found           bool     `json:"found"`
	Entries         []Entry  `json:"entries,omitempty"`
	InPersonalDict  bool     `json:"inPersonalDict"`
	InVaultGlossary bool     `json:"inVaultGlossary"`
	Issues          []Issue  `json:"issues,omitempty"`
	Suggestions     []string `json:"suggestions,omitempty"`
	DictionaryReady bool     `json:"dictionaryReady"`
}

// AITarget selects the AI harness, model, and reasoning effort for an explicit
// on-demand Dhivehi AI request.
type AITarget struct {
	Harness string `json:"harness,omitempty"`
	Model   string `json:"model,omitempty"`
	Effort  string `json:"effort,omitempty"`
}

// ExplainWordRequest configures an explicit on-demand AI contextual explanation
// of a Dhivehi word in its surrounding sentence.
type ExplainWordRequest struct {
	Word          string `json:"word"`
	Sentence      string `json:"sentence,omitempty"`
	DocumentTitle string `json:"documentTitle,omitempty"`
	ProjectID     string `json:"projectId,omitempty"`
	Register      string `json:"register,omitempty"`
	Harness       string `json:"harness,omitempty"`
	Model         string `json:"model,omitempty"`
	Effort        string `json:"effort,omitempty"`
	SkipCache     bool   `json:"skipCache,omitempty"`
	RunID         string `json:"runId,omitempty"`
}

// PhraseAlternative is a full-phrase alternative suggestion grounded verbatim
// in the surrounding sentence.
type PhraseAlternative struct {
	Original    string `json:"original"`
	Replacement string `json:"replacement"`
	Register    string `json:"register,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

// ExplainWordResult is returned by ExplainWordAI and GetCachedWordAI.
type ExplainWordResult struct {
	Word         string              `json:"word"`
	Phrase       string              `json:"phrase"`
	Root         string              `json:"root,omitempty"`
	Category     string              `json:"category"` // "dhivehi" | "inflected" | "loanword" | "proper_noun" | "typo"
	MeaningDV    string              `json:"meaningDv"`
	MeaningEN    string              `json:"meaningEn"`
	Register     string              `json:"register,omitempty"`
	Verdict      string              `json:"verdict"` // "keep" | "optional_alternative" | "fix_error"
	Note         string              `json:"note,omitempty"`
	Example      string              `json:"example,omitempty"`
	Alternatives []PhraseAlternative `json:"alternatives"`
	Cached       bool                `json:"cached"`
	Model        string              `json:"model,omitempty"`
}

// ReviewTextRequest configures an explicit on-demand AI language review of a
// Dhivehi document or selection.
type ReviewTextRequest struct {
	Text      string `json:"text"`
	ProjectID string `json:"projectId,omitempty"`
	Register  string `json:"register,omitempty"`
	Focus     string `json:"focus,omitempty"` // "all" | "spelling" | "phrasing" | "register"
	Harness   string `json:"harness,omitempty"`
	Model     string `json:"model,omitempty"`
	Effort    string `json:"effort,omitempty"`
	RunID     string `json:"runId,omitempty"`
}

// ReviewSuggestion is a single UTF-16 anchored AI review finding.
type ReviewSuggestion struct {
	ID          string `json:"id"`
	Category    string `json:"category"` // "spelling" | "grammar" | "phrasing" | "register" | "clarity"
	Severity    string `json:"severity"` // "error" | "suggestion"
	Start       int    `json:"start"`    // UTF-16 code-unit offset in req.Text
	End         int    `json:"end"`      // UTF-16 code-unit offset in req.Text
	Original    string `json:"original"`
	Replacement string `json:"replacement"`
	Reason      string `json:"reason"`
}

// ReviewTextResult is returned by ReviewTextAI.
type ReviewTextResult struct {
	DetectedRegister string             `json:"detectedRegister,omitempty"`
	Summary          string             `json:"summary"`
	Suggestions      []ReviewSuggestion `json:"suggestions"`
	Model            string             `json:"model,omitempty"`
}
