package app

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"edzet/internal/ai"
	"edzet/internal/browser/trail"
	"edzet/internal/canvas"
	"edzet/internal/design"
	"edzet/internal/model"
	"edzet/internal/presentations"
	"edzet/internal/spreadsheets"
	"edzet/internal/store"
)

const (
	humanSnapshotWindow         = 5 * time.Minute
	humanSignificantDeltaWindow = 60 * time.Second
	humanSignificantDeltaBytes  = 500
	mcpBurstCoalesceWindow      = 30 * time.Second
	maxPromptSummaryRunes       = 120
)

type turnCheckpoint struct {
	docID       string
	projectID   string
	beforeRevID string
	beforeHash  string
	actor       model.MutationActor
	tools       []string
}

type activeRunInfo struct {
	actor      model.MutationActor
	projectID  string
	documentID string
	startedAt  time.Time
}

type historyState struct {
	mu             sync.Mutex
	runCheckpoints map[string]map[string]*turnCheckpoint
	activeRuns     map[string]*activeRunInfo
	clock          func() time.Time
}

func newHistoryState() *historyState {
	return &historyState{
		runCheckpoints: map[string]map[string]*turnCheckpoint{},
		activeRuns:     map[string]*activeRunInfo{},
	}
}

func (w *Workspace) ensureHistory() *historyState {
	if w.history == nil {
		w.history = newHistoryState()
	}
	return w.history
}

// SetClock overrides the wall clock used for automatic snapshot timestamps and
// coalescing windows. Intended for tests.
func (w *Workspace) SetClock(fn func() time.Time) {
	h := w.ensureHistory()
	h.mu.Lock()
	h.clock = fn
	h.mu.Unlock()
}

func (w *Workspace) now() time.Time {
	h := w.ensureHistory()
	h.mu.Lock()
	fn := h.clock
	h.mu.Unlock()
	if fn != nil {
		return fn().UTC()
	}
	return time.Now().UTC()
}

func (w *Workspace) nowTimestamp() string {
	return w.now().Format("2006-01-02T15:04:05.000000000Z")
}

// BeginAIRun marks an AI run as actively able to edit projectID/documentID so
// direct vault file edits observed by resyncVault can be attributed to it.
func (w *Workspace) BeginAIRun(actor model.MutationActor, projectID, documentID string) {
	if actor.RunID == "" {
		return
	}
	startedAt := w.now()
	h := w.ensureHistory()
	h.mu.Lock()
	h.activeRuns[actor.RunID] = &activeRunInfo{
		actor:      actor,
		projectID:  projectID,
		documentID: documentID,
		startedAt:  startedAt,
	}
	h.mu.Unlock()
}

// UnregisterActiveRun removes runID from active vault-edit attribution without
// discarding pending turn checkpoints (which FinishAIRun finalizes).
func (w *Workspace) UnregisterActiveRun(runID string) {
	if runID == "" {
		return
	}
	h := w.ensureHistory()
	h.mu.Lock()
	delete(h.activeRuns, runID)
	h.mu.Unlock()
}

func (w *Workspace) activeRunFor(projectID, documentID string) (activeRunInfo, bool) {
	h := w.ensureHistory()
	h.mu.Lock()
	defer h.mu.Unlock()
	var fallback *activeRunInfo
	for _, info := range h.activeRuns {
		if documentID != "" && info.documentID == documentID {
			return *info, true
		}
		if projectID != "" && (info.projectID == projectID || info.projectID == "") {
			if fallback == nil || info.startedAt.After(fallback.startedAt) {
				fallback = info
			}
		}
	}
	if fallback != nil {
		return *fallback, true
	}
	return activeRunInfo{}, false
}

// FinishAIRun finalizes turn checkpoints for an ended AI run, capturing one
// ai_after revision per mutated document whose content changed since ai_before.
func (w *Workspace) FinishAIRun(ended ai.Terminal) {
	runID := ended.Run.RunID
	if runID == "" {
		return
	}
	h := w.ensureHistory()
	h.mu.Lock()
	delete(h.activeRuns, runID)
	byDoc := h.runCheckpoints[runID]
	delete(h.runCheckpoints, runID)
	h.mu.Unlock()

	if len(byDoc) == 0 {
		return
	}
	docIDs := make([]string, 0, len(byDoc))
	for docID := range byDoc {
		docIDs = append(docIDs, docID)
	}
	slices.Sort(docIDs)

	label := "AI edit"
	switch ended.Run.Status {
	case "cancelled":
		label = "AI edit (stopped)"
	case "failed":
		label = "AI edit (partial)"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	createdAny := false
	event := change("ai_checkpoint")
	err := w.atomic(ctx, func(tx *store.Store, _ *fileChanges) error {
		for _, docID := range docIDs {
			cp := byDoc[docID]
			current, err := tx.GetDocument(ctx, docID)
			if errors.Is(err, model.ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			currentHash, err := tx.DocumentSnapshotHash(ctx, current)
			if err != nil {
				return err
			}
			if currentHash == cp.beforeHash {
				continue
			}
			rev, err := tx.CreateSnapshotWithMeta(ctx, current.ID, current.Version, model.RevisionMeta{
				Label:       label,
				Source:      model.RevisionAI,
				Kind:        model.RevisionKindAIAfter,
				RunID:       cp.actor.RunID,
				ThreadID:    cp.actor.ThreadID,
				ParentRunID: cp.actor.ParentRunID,
				Harness:     cp.actor.Harness,
				Model:       cp.actor.Model,
				Summary:     cp.actor.Prompt,
				Tools:       slices.Clone(cp.tools),
				CreatedAt:   w.nowTimestamp(),
			})
			if err != nil {
				return err
			}
			createdAny = true
			event.document(current)
			event.entity(rev.ID, 0)
		}
		return nil
	})
	if err != nil {
		log.Printf("Edzet could not save post-AI revision checkpoint for run %s: %v", runID, err)
		return
	}
	if createdAny {
		w.emit(event)
	}
}

type autoSnapshotPlan struct {
	captureAfterHuman bool
	rollbacks         []func()
}

func (p *autoSnapshotPlan) addRollback(fn func()) {
	if fn != nil {
		p.rollbacks = append(p.rollbacks, fn)
	}
}

func (p *autoSnapshotPlan) rollback() {
	for i := len(p.rollbacks) - 1; i >= 0; i-- {
		p.rollbacks[i]()
	}
	p.rollbacks = nil
}

func mutationActor(ctx context.Context) model.MutationActor {
	if actor, ok := model.MutationActorFromContext(ctx); ok {
		if actor.Source == "" {
			actor.Source = model.RevisionUser
		}
		return actor
	}
	return model.MutationActor{Source: model.RevisionUser, Kind: "human"}
}

func actorSourceOrUser(ctx context.Context) model.RevisionSource {
	return mutationActor(ctx).Source
}

func (w *Workspace) ensureRunBeforeCheckpoint(ctx context.Context, tx *store.Store, event *changeSet, current model.Document, actor model.MutationActor) (func(), error) {
	h := w.ensureHistory()
	h.mu.Lock()
	byDoc := h.runCheckpoints[actor.RunID]
	if cp := byDoc[current.ID]; cp != nil {
		var rollback func()
		tool := strings.TrimSpace(actor.ToolName)
		if tool != "" && !slices.Contains(cp.tools, tool) {
			cp.tools = append(cp.tools, tool)
			rollback = func() {
				h.mu.Lock()
				if cur := h.runCheckpoints[actor.RunID][current.ID]; cur != nil {
					cur.tools = slices.DeleteFunc(cur.tools, func(s string) bool { return s == tool })
				}
				h.mu.Unlock()
			}
		}
		h.mu.Unlock()
		return rollback, nil
	}
	h.mu.Unlock()

	var tools []string
	if tool := strings.TrimSpace(actor.ToolName); tool != "" {
		tools = []string{tool}
	}
	rev, err := tx.CreateSnapshotWithMeta(ctx, current.ID, current.Version, model.RevisionMeta{
		Label:       "Before AI edit",
		Source:      model.RevisionAI,
		Kind:        model.RevisionKindAIBefore,
		RunID:       actor.RunID,
		ThreadID:    actor.ThreadID,
		ParentRunID: actor.ParentRunID,
		Harness:     actor.Harness,
		Model:       actor.Model,
		Summary:     actor.Prompt,
		Tools:       tools,
		CreatedAt:   w.nowTimestamp(),
	})
	if err != nil {
		return nil, err
	}
	event.entity(rev.ID, 0)

	cp := &turnCheckpoint{
		docID:       current.ID,
		projectID:   current.ProjectID,
		beforeRevID: rev.ID,
		beforeHash:  rev.ContentHash,
		actor:       actor,
		tools:       slices.Clone(tools),
	}
	h.mu.Lock()
	if h.runCheckpoints[actor.RunID] == nil {
		h.runCheckpoints[actor.RunID] = map[string]*turnCheckpoint{}
	}
	h.runCheckpoints[actor.RunID][current.ID] = cp
	h.mu.Unlock()

	return func() {
		h.mu.Lock()
		if m := h.runCheckpoints[actor.RunID]; m != nil {
			if m[current.ID] == cp {
				delete(m, current.ID)
			}
			if len(m) == 0 {
				delete(h.runCheckpoints, actor.RunID)
			}
		}
		h.mu.Unlock()
	}, nil
}

// beforeDocumentMutation runs inside a document update transaction before
// documents is updated. It guarantees automatic safety snapshots across AI
// turns, external MCP edits, v1->v2 presentation upgrades, and human sessions.
func (w *Workspace) beforeDocumentMutation(ctx context.Context, tx *store.Store, event *changeSet, current, next model.Document, preCapturedUpgrade bool) (autoSnapshotPlan, error) {
	var plan autoSnapshotPlan
	if documentContentEqual(current, next) {
		return plan, nil
	}
	actor := mutationActor(ctx)

	// Detect direct v1 -> v2 presentation upgrades (e.g. from DeckEditor.applyTheme).
	capturedUpgrade := preCapturedUpgrade
	if !capturedUpgrade && current.Kind == model.DocumentPresentation && next.Kind == model.DocumentPresentation &&
		isPresentationV1ToV2Upgrade(current.Body, next.Body) {
		latest, hasLatest, err := tx.LatestRevisionSummary(ctx, current.ID)
		if err != nil {
			return plan, err
		}
		currentHash, err := tx.DocumentSnapshotHash(ctx, current)
		if err != nil {
			return plan, err
		}
		if !(hasLatest && latest.Kind == model.RevisionKindUpgrade && latest.ContentHash == currentHash) {
			rev, err := tx.CreateSnapshotWithMeta(ctx, current.ID, current.Version, model.RevisionMeta{
				Label:     presentationUpgradeLabel,
				Source:    actor.Source,
				Kind:      model.RevisionKindUpgrade,
				CreatedAt: w.nowTimestamp(),
			})
			if err != nil {
				return plan, err
			}
			event.entity(rev.ID, 0)
		}
		capturedUpgrade = true
	}

	switch {
	case actor.Source == model.RevisionAI && actor.RunID != "":
		rb, err := w.ensureRunBeforeCheckpoint(ctx, tx, event, current, actor)
		if err != nil {
			return plan, err
		}
		plan.addRollback(rb)
		return plan, nil

	case actor.Source == model.RevisionMCP:
		latest, hasLatest, err := tx.LatestRevisionSummary(ctx, current.ID)
		if err != nil {
			return plan, err
		}
		currentHash, err := tx.DocumentSnapshotHash(ctx, current)
		if err != nil {
			return plan, err
		}
		now := w.now()
		if hasLatest && latest.ContentHash == currentHash {
			return plan, nil
		}
		if hasLatest && latest.Kind == model.RevisionKindMCPBefore {
			if latestAt, ok := parseStoreTime(latest.CreatedAt); ok && now.Sub(latestAt) < mcpBurstCoalesceWindow {
				return plan, nil
			}
		}
		var tools []string
		if tool := strings.TrimSpace(actor.ToolName); tool != "" {
			tools = []string{tool}
		}
		rev, err := tx.CreateSnapshotWithMeta(ctx, current.ID, current.Version, model.RevisionMeta{
			Label:     "Before MCP edit",
			Source:    model.RevisionMCP,
			Kind:      model.RevisionKindMCPBefore,
			Tools:     tools,
			CreatedAt: w.nowTimestamp(),
		})
		if err != nil {
			return plan, err
		}
		event.entity(rev.ID, 0)
		return plan, nil

	case actor.Source == model.RevisionUser:
		if capturedUpgrade {
			return plan, nil
		}
		latest, hasLatest, err := tx.LatestRevisionSummary(ctx, current.ID)
		if err != nil {
			return plan, err
		}
		currentHash, err := tx.DocumentSnapshotHash(ctx, current)
		if err != nil {
			return plan, err
		}
		now := w.now()
		sigDelta := isSignificantDelta(current, next)

		if !hasLatest {
			if strings.TrimSpace(current.Body) != "" {
				docAge := time.Duration(0)
				if createdAt, ok := parseStoreTime(current.CreatedAt); ok {
					docAge = now.Sub(createdAt)
				}
				if docAge >= humanSignificantDeltaWindow || sigDelta || len(current.Body) >= humanSignificantDeltaBytes {
					rev, err := tx.CreateSnapshotWithMeta(ctx, current.ID, current.Version, model.RevisionMeta{
						Label:     "Earlier version",
						Source:    model.RevisionUser,
						Kind:      model.RevisionKindAutoHuman,
						CreatedAt: w.nowTimestamp(),
					})
					if err != nil {
						return plan, err
					}
					event.entity(rev.ID, 0)
				}
			}
			return plan, nil
		}

		// Transition from an AI or MCP state whose current body has not yet been snapshotted.
		isAgentRevision := latest.Kind == model.RevisionKindAIAfter || latest.Kind == model.RevisionKindAIBefore || latest.Kind == model.RevisionKindMCPBefore
		if isAgentRevision && latest.ContentHash != currentHash {
			rev, err := tx.CreateSnapshotWithMeta(ctx, current.ID, current.Version, model.RevisionMeta{
				Label:     "Auto-saved",
				Source:    model.RevisionUser,
				Kind:      model.RevisionKindAutoHuman,
				CreatedAt: w.nowTimestamp(),
			})
			if err != nil {
				return plan, err
			}
			event.entity(rev.ID, 0)
			return plan, nil
		}

		elapsed := time.Duration(0)
		if latestAt, ok := parseStoreTime(latest.CreatedAt); ok {
			elapsed = now.Sub(latestAt)
		}
		shouldCheckpoint := elapsed >= humanSnapshotWindow || (elapsed >= humanSignificantDeltaWindow && sigDelta)
		if !shouldCheckpoint {
			return plan, nil
		}
		if latest.ContentHash != currentHash {
			rev, err := tx.CreateSnapshotWithMeta(ctx, current.ID, current.Version, model.RevisionMeta{
				Label:     "Auto-saved",
				Source:    model.RevisionUser,
				Kind:      model.RevisionKindAutoHuman,
				CreatedAt: w.nowTimestamp(),
			})
			if err != nil {
				return plan, err
			}
			event.entity(rev.ID, 0)
		} else {
			plan.captureAfterHuman = true
		}
		return plan, nil
	}

	return plan, nil
}

func (w *Workspace) afterDocumentMutation(ctx context.Context, tx *store.Store, event *changeSet, updated model.Document, plan autoSnapshotPlan) error {
	if !plan.captureAfterHuman {
		return nil
	}
	latest, hasLatest, err := tx.LatestRevisionSummary(ctx, updated.ID)
	if err != nil {
		return err
	}
	updatedHash, err := tx.DocumentSnapshotHash(ctx, updated)
	if err != nil {
		return err
	}
	if hasLatest && latest.ContentHash == updatedHash {
		return nil
	}
	rev, err := tx.CreateSnapshotWithMeta(ctx, updated.ID, updated.Version, model.RevisionMeta{
		Label:     "Auto-saved",
		Source:    model.RevisionUser,
		Kind:      model.RevisionKindAutoHuman,
		CreatedAt: w.nowTimestamp(),
	})
	if err != nil {
		return err
	}
	event.entity(rev.ID, 0)
	return nil
}

func effectiveUpdatedDocument(current, incoming model.Document) model.Document {
	next := current
	next.FolderID = incoming.FolderID
	next.Title = incoming.Title
	next.Body = incoming.Body
	next.Position = incoming.Position
	if incoming.Kind != "" {
		next.Kind = incoming.Kind
	}
	next.CustomTypeID = incoming.CustomTypeID
	if incoming.HTMLCSS != nil {
		if *incoming.HTMLCSS == "" {
			next.HTMLCSS = nil
		} else {
			v := *incoming.HTMLCSS
			next.HTMLCSS = &v
		}
	}
	if incoming.Direction != "" {
		if norm, ok := model.NormalizeDirection(incoming.Direction); ok {
			next.Direction = norm
		}
	}
	if incoming.Layout != nil {
		if len(incoming.Layout) == 0 {
			next.Layout = nil
		} else {
			next.Layout = incoming.Layout
		}
	}
	return next
}

func documentContentEqual(a, b model.Document) bool {
	if a.Kind != b.Kind || a.Title != b.Title || a.Body != b.Body || a.Direction != b.Direction {
		return false
	}
	if !equalStringPtr(a.HTMLCSS, b.HTMLCSS) || !equalStringPtr(a.CustomTypeID, b.CustomTypeID) {
		return false
	}
	return string(model.LayoutJSON(a.Layout)) == string(model.LayoutJSON(b.Layout))
}

func equalStringPtr(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func isPresentationV1ToV2Upgrade(currentBody, nextBody string) bool {
	curSettings, _, errCur := presentations.SplitBody(currentBody)
	if errCur != nil || curSettings.Design >= 2 {
		return false
	}
	nextSettings, _, errNext := presentations.SplitBody(nextBody)
	if errNext != nil {
		return false
	}
	return nextSettings.Design >= 2
}

func isSignificantDelta(current, next model.Document) bool {
	if current.Kind != next.Kind {
		return true
	}
	diff := len(next.Body) - len(current.Body)
	if diff < 0 {
		diff = -diff
	}
	if diff >= humanSignificantDeltaBytes {
		return true
	}
	switch current.Kind {
	case model.DocumentPresentation:
		curDeck, errA := presentations.Parse(current.Body)
		nextDeck, errB := presentations.Parse(next.Body)
		if errA == nil && errB == nil {
			if len(curDeck.Slides) != len(nextDeck.Slides) {
				return true
			}
			curTheme, _ := json.Marshal(curDeck.Settings.Theme)
			nextTheme, _ := json.Marshal(nextDeck.Settings.Theme)
			if string(curTheme) != string(nextTheme) {
				return true
			}
		}
	case model.DocumentSpreadsheet:
		curMeta, _ := spreadsheets.SplitStored(current.Body)
		nextMeta, _ := spreadsheets.SplitStored(next.Body)
		if len(curMeta.Sheets) != len(nextMeta.Sheets) {
			return true
		}
		for i, sheet := range curMeta.Sheets {
			nextSheet := nextMeta.Sheets[i]
			if !reflect.DeepEqual(sheet.Charts, nextSheet.Charts) ||
				!reflect.DeepEqual(sheet.Analyses, nextSheet.Analyses) ||
				!reflect.DeepEqual(sheet.Dashboards, nextSheet.Dashboards) ||
				!reflect.DeepEqual(sheet.Stories, nextSheet.Stories) {
				return true
			}
		}
	case model.DocumentBrowser:
		curDoc, errA := trail.Parse(current.Body)
		nextDoc, errB := trail.Parse(next.Body)
		if errA == nil && errB == nil {
			if len(curDoc.Nodes) != len(nextDoc.Nodes) || len(curDoc.Annotations) != len(nextDoc.Annotations) {
				return true
			}
		}
	case model.DocumentDesign:
		return design.BuildPreview(current.Body).LayerCount != design.BuildPreview(next.Body).LayerCount
	case model.DocumentCanvas:
		curCanvas := canvas.ParseBody(current.Body)
		nextCanvas := canvas.ParseBody(next.Body)
		if !curCanvas.Corrupt && !nextCanvas.Corrupt {
			if len(curCanvas.Scene.Objects) != len(nextCanvas.Scene.Objects) {
				return true
			}
		}
	}
	return false
}

func parseStoreTime(value string) (time.Time, bool) {
	if value == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return t.UTC(), true
	}
	return time.Time{}, false
}

// summarizePrompt condenses a user prompt or sub-agent title into a compact,
// single-line summary for revision metadata.
func summarizePrompt(text string) string {
	cleaned := strings.Join(strings.Fields(strings.TrimSpace(text)), " ")
	if cleaned == "" {
		return ""
	}
	if utf8.RuneCountInString(cleaned) <= maxPromptSummaryRunes {
		return cleaned
	}
	runes := []rune(cleaned)
	return strings.TrimSpace(string(runes[:maxPromptSummaryRunes-1])) + "…"
}

// ensureExternalVaultBefore protects an existing indexed document before
// resyncVault overwrites it from disk.
func (w *Workspace) ensureExternalVaultBefore(ctx context.Context, tx *store.Store, event *changeSet, projectID string, existing, incoming model.Document) (func(), error) {
	if documentContentEqual(existing, incoming) {
		return nil, nil
	}
	if active, ok := w.activeRunFor(projectID, existing.ID); ok && active.actor.RunID != "" {
		actor := active.actor
		if actor.ToolName == "" {
			actor.ToolName = "vault_file_edit"
		}
		return w.ensureRunBeforeCheckpoint(ctx, tx, event, existing, actor)
	}
	latest, hasLatest, err := tx.LatestRevisionSummary(ctx, existing.ID)
	if err != nil {
		return nil, err
	}
	existingHash, err := tx.DocumentSnapshotHash(ctx, existing)
	if err != nil {
		return nil, err
	}
	if hasLatest && latest.ContentHash == existingHash {
		return nil, nil
	}
	rev, err := tx.CreateSnapshotWithMeta(ctx, existing.ID, existing.Version, model.RevisionMeta{
		Label:     "Before external file change",
		Source:    model.RevisionUser,
		Kind:      model.RevisionKindExternalBefore,
		CreatedAt: w.nowTimestamp(),
	})
	if err != nil {
		return nil, err
	}
	event.entity(rev.ID, 0)
	return nil, nil
}

// cloneMapShallow keeps maps imported cleanly for any future use.
var _ = maps.Clone[map[string]any]
