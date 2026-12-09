// Package benchmark measures how well the writer's AI models handle Dhivehi,
// with the FENVARU tasks, Dhivehi OCR and a Writing Arena. Everything it stores lives under <appData>/benchmarks and it
// never reads or writes a vault.
package benchmark

import "edzet/internal/model"

// ProgressEventName is the Wails event that reports a run's progress.
const ProgressEventName = "benchmark:progress"

// TaskKind is one kind of benchmark task.
type TaskKind string

const (
	TaskMT             TaskKind = "mt"
	TaskClassification TaskKind = "classification"
	TaskNER            TaskKind = "ner"
	TaskQA             TaskKind = "qa"
	TaskOCR            TaskKind = "ocr"
	TaskWriting        TaskKind = "writing"
)

// allTasks is the order tasks are listed and run in.
var allTasks = []TaskKind{TaskMT, TaskClassification, TaskNER, TaskQA, TaskOCR, TaskWriting}

// RunSize picks how many items a run covers.
type RunSize string

const (
	SizeQuick    RunSize = "quick"
	SizeStandard RunSize = "standard"
	SizeFull     RunSize = "full"
)

// RunStatus is the state of a run.
type RunStatus string

const (
	StatusRunning   RunStatus = "running"
	StatusCompleted RunStatus = "completed"
	StatusCancelled RunStatus = "cancelled"
	StatusFailed    RunStatus = "failed"
)

// ProgressPhase says which step a progress event reports.
type ProgressPhase string

const (
	PhaseStarted       ProgressPhase = "started"
	PhaseItemStarted   ProgressPhase = "item_started"
	PhaseItemCompleted ProgressPhase = "item_completed"
	PhaseFinished      ProgressPhase = "finished"
)

// ArenaVote is the writer's verdict on a blind pair.
type ArenaVote string

const (
	VoteA       ArenaVote = "a"
	VoteB       ArenaVote = "b"
	VoteTie     ArenaVote = "tie"
	VoteBothBad ArenaVote = "both_bad"
)

// Target is one model under test.
type Target struct {
	Harness      string `json:"harness"`
	HarnessLabel string `json:"harnessLabel"`
	Model        string `json:"model"`
	ModelLabel   string `json:"modelLabel"`
	Effort       string `json:"effort"`
}

// Key identifies a target by harness, model and effort.
func (t Target) Key() string { return t.Harness + "|" + t.Model + "|" + t.Effort }

// RunConfig is what the writer asks a run to do.
type RunConfig struct {
	Name                string     `json:"name"`
	Targets             []Target   `json:"targets"`
	Tasks               []TaskKind `json:"tasks"`
	Size                RunSize    `json:"size"`
	AutoDownloadFenvaru bool       `json:"autoDownloadFenvaru"`
}

// NERToken is one token and its BIOES label.
type NERToken struct {
	Token string `json:"token"`
	Label string `json:"label"`
}

// Item is one benchmark question. Which fields are set depends on Task.
type Item struct {
	ID       string   `json:"id"`
	Task     TaskKind `json:"task"`
	Source   string   `json:"source"`
	Title    string   `json:"title"`
	Register string   `json:"register,omitempty"`
	// Difficulty, ImageRef and ImageDataURL are set for OCR items. Runs save
	// ImageRef; GetRun fills ImageDataURL.
	Difficulty   string `json:"difficulty,omitempty"`
	ImageRef     string `json:"imageRef,omitempty"`
	ImageDataURL string `json:"imageDataUrl,omitempty"`
	// Input is the English sentence (mt), the Dhivehi text (classification),
	// the sentence (ner) or the writing prompt (writing).
	Input    string `json:"input,omitempty"`
	Context  string `json:"context,omitempty"`
	Question string `json:"question,omitempty"`
	// Reference is the gold translation, answer or image text.
	Reference string     `json:"reference,omitempty"`
	Label     string     `json:"label,omitempty"`
	Tokens    []NERToken `json:"tokens,omitempty"`
}

// ThaanaMetrics describes the Thaana script hygiene of a text.
type ThaanaMetrics struct {
	ThaanaLetters    int     `json:"thaanaLetters"`
	ThaanaFili       int     `json:"thaanaFili"`
	ThaanaRatio      float64 `json:"thaanaRatio"`
	ForeignLeakCount int     `json:"foreignLeakCount"`
	ValidFiliRatio   float64 `json:"validFiliRatio"`
	HygieneScore     float64 `json:"hygieneScore"`
}

// ItemResult is what one target answered for one item, with its scores.
type ItemResult struct {
	TargetKey string   `json:"targetKey"`
	ItemID    string   `json:"itemId"`
	Task      TaskKind `json:"task"`
	Output    string   `json:"output"`
	// Error is set when the run failed; such a result has no scores.
	Error       string  `json:"error,omitempty"`
	Score       float64 `json:"score"`
	LatencyMs   int64   `json:"latencyMs"`
	Chars       int     `json:"chars"`
	CompletedAt string  `json:"completedAt"`

	Thaana           *ThaanaMetrics `json:"thaana,omitempty"`
	ChrfPP           float64        `json:"chrfPP,omitempty"`
	NormalizedChrfPP float64        `json:"normalizedChrfPP,omitempty"`
	PredictedLabel   string         `json:"predictedLabel,omitempty"`
	GoldLabel        string         `json:"goldLabel,omitempty"`
	JSONValid        bool           `json:"jsonValid,omitempty"`
	EntityF1         float64        `json:"entityF1,omitempty"`
	WeightedF1       float64        `json:"weightedF1,omitempty"`
	GoldTags         []string       `json:"goldTags,omitempty"`
	PredictedTags    []string       `json:"predictedTags,omitempty"`
	ExactMatch       float64        `json:"exactMatch,omitempty"`
	TokenF1          float64        `json:"tokenF1,omitempty"`
	// OCRNormScore ignores dotted letters and punctuation style; OCRWordScore
	// is word accuracy. Score is exact character accuracy.
	OCRNormScore float64 `json:"ocrNormScore,omitempty"`
	OCRWordScore float64 `json:"ocrWordScore,omitempty"`
}

// ModelScorecard aggregates one target's results. A nil score was not
// measured. Failed items are counted but left out of every score.
type ModelScorecard struct {
	TargetKey string `json:"targetKey"`
	Target    Target `json:"target"`

	OverallScore           *float64 `json:"overallScore"`
	MTScore                *float64 `json:"mtScore"`
	ClassificationScore    *float64 `json:"classificationScore"`
	ClassificationAccuracy *float64 `json:"classificationAccuracy"`
	NERScore               *float64 `json:"nerScore"`
	NERWeightedF1          *float64 `json:"nerWeightedF1"`
	QAScore                *float64 `json:"qaScore"`
	QAExactMatch           *float64 `json:"qaExactMatch"`
	OCRScore               *float64 `json:"ocrScore"`
	OCRNormScore           *float64 `json:"ocrNormScore"`
	OCRWordScore           *float64 `json:"ocrWordScore"`
	ThaanaHygiene          *float64 `json:"thaanaHygiene"`
	WritingHygiene         *float64 `json:"writingHygiene"`

	ArenaElo    float64 `json:"arenaElo"`
	ArenaWins   int     `json:"arenaWins"`
	ArenaLosses int     `json:"arenaLosses"`
	ArenaTies   int     `json:"arenaTies"`
	ArenaVotes  int     `json:"arenaVotes"`

	CompletedItems int     `json:"completedItems"`
	FailedItems    int     `json:"failedItems"`
	TotalItems     int     `json:"totalItems"`
	AvgLatencyMs   float64 `json:"avgLatencyMs"`
	AvgCharsPerSec float64 `json:"avgCharsPerSec"`
}

// ArenaPair is two anonymous writing outputs for one prompt. The target keys
// and labels stay empty until the pair has a vote.
type ArenaPair struct {
	PairID         string    `json:"pairId"`
	ItemID         string    `json:"itemId"`
	PromptTitle    string    `json:"promptTitle"`
	PromptText     string    `json:"promptText"`
	Register       string    `json:"register"`
	SideAText      string    `json:"sideAText"`
	SideBText      string    `json:"sideBText"`
	Vote           ArenaVote `json:"vote"`
	Revealed       bool      `json:"revealed"`
	SideATargetKey string    `json:"sideATargetKey,omitempty"`
	SideBTargetKey string    `json:"sideBTargetKey,omitempty"`
	SideALabel     string    `json:"sideALabel,omitempty"`
	SideBLabel     string    `json:"sideBLabel,omitempty"`
}

// RunSummary is one row of the run list.
type RunSummary struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Status     RunStatus  `json:"status"`
	Size       RunSize    `json:"size"`
	Tasks      []TaskKind `json:"tasks"`
	Targets    []Target   `json:"targets"`
	CreatedAt  string     `json:"createdAt"`
	UpdatedAt  string     `json:"updatedAt"`
	FinishedAt string     `json:"finishedAt,omitempty"`
	// Completed counts items that were answered, Failed those whose latest
	// attempt failed. Resume retries the failed ones.
	Completed  int              `json:"completed"`
	Failed     int              `json:"failed"`
	Total      int              `json:"total"`
	Resumable  bool             `json:"resumable"`
	ArenaPairs int              `json:"arenaPairs"`
	ArenaVotes int              `json:"arenaVotes"`
	Scorecards []ModelScorecard `json:"scorecards"`
	Error      string           `json:"error,omitempty"`
}

// RunDetail is a whole run.
type RunDetail struct {
	Summary RunSummary   `json:"summary"`
	Items   []Item       `json:"items"`
	Results []ItemResult `json:"results"`
	Arena   []ArenaPair  `json:"arena"`
}

// ProgressEvent is the payload of ProgressEventName.
type ProgressEvent struct {
	RunID           string        `json:"runId"`
	Status          RunStatus     `json:"status"`
	Phase           ProgressPhase `json:"phase"`
	ActiveTarget    *Target       `json:"activeTarget,omitempty"`
	ActiveTargetKey string        `json:"activeTargetKey,omitempty"`
	ActiveTask      TaskKind      `json:"activeTask,omitempty"`
	ActiveItemID    string        `json:"activeItemId,omitempty"`
	// Completed counts every item processed so far, failures included.
	Completed  int              `json:"completed"`
	Failed     int              `json:"failed"`
	Total      int              `json:"total"`
	Scorecards []ModelScorecard `json:"scorecards"`
	Error      string           `json:"error,omitempty"`
}

// TaskInfo describes a task in the catalog.
type TaskInfo struct {
	ID              TaskKind `json:"id"`
	Label           string   `json:"label"`
	Description     string   `json:"description"`
	RequiresFenvaru bool     `json:"requiresFenvaru"`
	// ItemCount is 0 for a FENVARU task that is not downloaded yet.
	ItemCount int `json:"itemCount"`
}

// SizeInfo describes a run size. PerTask is 0 when every item is used.
type SizeInfo struct {
	ID      RunSize `json:"id"`
	Label   string  `json:"label"`
	PerTask int     `json:"perTask"`
	Writing int     `json:"writing"`
	// OCR counts the built-in images; the writer's own are always added.
	OCR int `json:"ocr"`
}

// HarnessInfo is an AI provider the benchmark can run.
type HarnessInfo struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Available bool   `json:"available"`
}

// ModelInfo is a model of a provider.
type ModelInfo struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Efforts []string `json:"efforts,omitempty"`
}

// DatasetStatus reports the cached FENVARU dataset.
type DatasetStatus struct {
	Downloaded  bool           `json:"downloaded"`
	DatasetDir  string         `json:"datasetDir"`
	TotalItems  int            `json:"totalItems"`
	TaskCounts  map[string]int `json:"taskCounts"`
	FetchedAt   string         `json:"fetchedAt,omitempty"`
	Attribution string         `json:"attribution"`
	SourceURL   string         `json:"sourceUrl"`
	Error       string         `json:"error,omitempty"`
}

// Catalog is everything the setup screen needs.
type Catalog struct {
	Tasks     []TaskInfo    `json:"tasks"`
	Sizes     []SizeInfo    `json:"sizes"`
	Harnesses []HarnessInfo `json:"harnesses"`
	Fenvaru   DatasetStatus `json:"fenvaru"`
	// CustomOCR lists the writer's own OCR tests.
	CustomOCR []CustomOCRItem `json:"customOcr"`
	// ActiveRunID is the run in progress, if any.
	ActiveRunID string `json:"activeRunId,omitempty"`
}

func invalid(message string) error {
	return &model.Error{Code: model.ErrValidation, Message: message}
}

func notFound(message string) error {
	return &model.Error{Code: model.ErrNotFound, Message: message}
}

func unavailable(message string) error {
	return &model.Error{Code: model.ErrUnavailable, Message: message}
}
