package app

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"edzet/internal/ai"
	"edzet/internal/export"
	"edzet/internal/model"
	"edzet/internal/presentations"
	"edzet/internal/spreadsheets"
	"edzet/internal/store"
	"edzet/internal/vault"
)

type ChatRequest struct {
	Scope       ai.Scope            `json:"scope"`
	Harness     string              `json:"harness"`
	Model       string              `json:"model"`
	Effort      string              `json:"effort,omitempty"`
	SessionID   string              `json:"sessionId"`
	Message     string              `json:"message"`
	Attachments []ai.ChatAttachment `json:"attachments"`
	History     []ai.ChatMessage    `json:"history"`
	// SkillNames lists the skills loaded for this turn. Nil means every
	// available skill and an empty list means none. Unknown or unavailable
	// names are ignored.
	SkillNames *[]string `json:"skillNames,omitempty"`
	// SkillMode is "manual" (the default, also when empty) or "auto". Manual
	// loads only the skills named in SkillNames, none when it is nil, and puts
	// their instructions in the prompt. Auto lists the skills above and lets
	// the model read them.
	SkillMode string `json:"skillMode,omitempty"`
}

type InlineTarget struct {
	DocumentID string           `json:"documentId"`
	Version    int              `json:"version"`
	Selection  *InlineSelection `json:"selection"`
}

type inlineReviewTarget struct {
	target InlineTarget
	action string
}

type InlineSelection struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Text  string `json:"text"`
}

type InlineRequest struct {
	Scope            ai.Scope     `json:"scope"`
	Harness          string       `json:"harness"`
	Model            string       `json:"model"`
	Effort           string       `json:"effort,omitempty"`
	Action           string       `json:"action"`
	Language         string       `json:"language"`
	Instruction      string       `json:"instruction"`
	CustomPrompt     string       `json:"customPrompt,omitempty"`
	CustomSystemHint string       `json:"customSystemHint,omitempty"`
	ActionLabel      string       `json:"actionLabel,omitempty"`
	Target           InlineTarget `json:"target"`
}

type ApplyInlineRequest struct {
	RunID string `json:"runId"`
	Text  string `json:"text"`
	// ReplaceBody includes manual canvas edits outside the original selection.
	ReplaceBody bool `json:"replaceBody,omitempty"`
}

type AI struct {
	workspace *Workspace
	runner    *ai.Runner
	// skills lists currently enabled Level-1 skill summaries for prompt injection.
	skills func() []ai.SkillSummary
	// readSkill returns a skill's instructions for Manual mode chats.
	readSkill func(name string) (string, error)
}

// SetSkills supplies the currently enabled Level-1 skills injected into AI prompts.
func (a *AI) SetSkills(list func() []ai.SkillSummary) { a.skills = list }

// SetSkillReader supplies the SKILL.md body of a skill.
func (a *AI) SetSkillReader(read func(name string) (string, error)) { a.readSkill = read }

func NewAI(workspace *Workspace, runner *ai.Runner) *AI {
	return &AI{workspace: workspace, runner: runner}
}

func (a *AI) SetOpenRouterKey(key string) error { return a.runner.SetOpenRouterKey(key) }
func (a *AI) HasOpenRouterKey() bool            { return a.runner.HasOpenRouterKey() }
func (a *AI) ListHarnesses() []ai.Harness       { return a.runner.ListHarnesses() }
func (a *AI) ListModels(ctx context.Context, harness string) []ai.Model {
	return a.runner.ListModels(ctx, harness)
}

func (a *AI) PickChatAttachments(paths []string) ([]ai.ChatAttachment, error) {
	if len(paths) > ai.MaxChatAttachments {
		return nil, invalid("attach up to eight files per message")
	}
	files := make([]ai.ChatAttachment, 0, len(paths))
	for _, path := range paths {
		file, err := a.runner.StageAttachmentFile(path)
		if err != nil {
			return nil, err
		}
		files = append(files, file)
	}
	return files, nil
}

func (a *AI) StageChatAttachmentBytes(filename, dataBase64 string) (ai.ChatAttachment, error) {
	return a.runner.StageAttachmentBytes(filename, dataBase64)
}

func (a *AI) StartChat(ctx context.Context, request ChatRequest) (string, error) {
	if strings.TrimSpace(request.Message) == "" && len(request.Attachments) != 0 {
		request.Message = "Review the attached files."
	}
	if strings.TrimSpace(request.Message) == "" || len(request.Message) > 1<<20 {
		return "", invalid("enter a chat message up to 1 MiB")
	}
	run, err := a.chatRun(ctx, request)
	if err != nil {
		return "", err
	}
	return a.runner.Start(run)
}

// chatRun builds a chat turn. A chat sent without a project works in the open
// folder, so it is never scopeless while a folder is on screen.
func (a *AI) chatRun(ctx context.Context, request ChatRequest) (ai.Request, error) {
	mode := cmp.Or(strings.TrimSpace(request.SkillMode), ai.SkillModeManual)
	if mode != ai.SkillModeManual && mode != ai.SkillModeAuto {
		return ai.Request{}, invalid("skill mode must be manual or auto")
	}
	selected := request.SkillNames
	if mode == ai.SkillModeManual && selected == nil {
		selected = &[]string{}
	}
	scope := request.Scope
	if scope.ProjectID == "" {
		if scope.DocumentID != "" {
			doc, err := a.workspace.GetDocument(ctx, scope.DocumentID)
			if err != nil {
				return ai.Request{}, err
			}
			scope.ProjectID = doc.ProjectID
		} else if open, err := a.workspace.GetOpenFolder(ctx); err == nil {
			scope.ProjectID = open.Workspace.ID
		}
	}
	writing, err := a.writingContext(ctx, scope, selected)
	if err != nil {
		return ai.Request{}, err
	}
	writing.SkillMode = mode
	var allowed []string
	if mode == ai.SkillModeAuto {
		for _, skill := range writing.Skills {
			allowed = append(allowed, skill.Name)
		}
	} else if err := a.loadSkillBodies(writing.Skills); err != nil {
		return ai.Request{}, err
	}
	if folder, err := a.workspace.SidebarFolder(ctx, scope.ProjectID); err == nil {
		writing.Folder = &ai.ActiveFolder{Name: folder.Name, Path: folder.Path}
		writing.HTMLDesign = a.workspace.RequireHTMLDesign() == nil
	}
	run := ai.Request{Scope: scope, Harness: request.Harness, Model: request.Model, Effort: request.Effort, SessionID: request.SessionID,
		SkillMode: mode, AllowedSkills: allowed,
		Prompt: ai.ChatPrompt(writing, scope, request.Message), Attachments: request.Attachments, History: request.History}
	a.useVault(ctx, &run)
	return run, nil
}

// loadSkillBodies reads the instructions of the user's selected skills. A
// selected skill that cannot be read fails the turn instead of being dropped.
func (a *AI) loadSkillBodies(list []ai.SkillSummary) error {
	if a.readSkill == nil {
		return nil
	}
	for i := range list {
		body, err := a.readSkill(list[i].Name)
		if err != nil {
			return err
		}
		list[i].Body = body
	}
	return nil
}

// useVault runs the CLI in the folder of the run's project and lets Codex save
// generated images there. A project the user cannot see has neither.
func (a *AI) useVault(ctx context.Context, run *ai.Request) {
	folder, err := a.workspace.SidebarFolder(ctx, run.Scope.ProjectID)
	if err != nil {
		return
	}
	run.Dir = folder.Path
	if run.Harness == "codex" && run.SaveImage == nil {
		run.ImageStore = a.vaultImageWriter(folder.Path)
	}
}

// SidebarFolder returns the folder of a project the user can see in Edzet: the
// open vault or one of the sidebar's folder cards.
func (w *Workspace) SidebarFolder(ctx context.Context, projectID string) (model.OpenFolder, error) {
	hidden := &model.Error{Code: model.ErrNotFound, Message: "project is not a folder in the Edzet sidebar"}
	if projectID == "" {
		return model.OpenFolder{}, hidden
	}
	if open, err := w.GetOpenFolder(ctx); err == nil && open.Path != "" && open.Workspace.ID == projectID {
		return open, nil
	}
	roots, err := w.store.VaultRoots(ctx)
	if err != nil {
		return model.OpenFolder{}, err
	}
	cards, err := readVaultSetting[[]string](ctx, w.store, openVaultsKey)
	if err != nil {
		return model.OpenFolder{}, err
	}
	path := roots[projectID]
	if path == "" || !slices.Contains(cards, path) {
		return model.OpenFolder{}, hidden
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return model.OpenFolder{}, hidden
	}
	project, err := w.store.GetProject(ctx, projectID)
	if err != nil {
		return model.OpenFolder{}, err
	}
	return model.OpenFolder{Path: path, Name: filepath.Base(path), Workspace: project}, nil
}

// vaultImageWriter saves generated images into the assets of the vault that was
// open when the run started.
func (a *AI) vaultImageWriter(path string) func(context.Context, string, string) (string, error) {
	return func(ctx context.Context, filename, encoded string) (string, error) {
		return a.workspace.importMedia(path, func(disk *vault.Disk) (string, error) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			return disk.ImportMediaBytes(filename, encoded)
		})
	}
}

func (a *AI) StartInlineAction(ctx context.Context, request InlineRequest) (string, error) {
	switch request.Action {
	case "draft", "rewrite", "polish", "grammar", "continue":
	case "design_html":
		if err := a.workspace.RequireHTMLDesign(); err != nil {
			return "", err
		}
		request.Instruction = strings.TrimSpace(request.Instruction)
		if request.Instruction == "" || len(request.Instruction) > 16<<10 || !utf8.ValidString(request.Instruction) {
			return "", invalid("enter a design prompt up to 16 KiB")
		}
		if request.Target.Selection != nil {
			return "", invalid("HTML designs apply to the whole document")
		}
	case "translate":
		request.Language = strings.TrimSpace(request.Language)
		if request.Language == "" || !utf8.ValidString(request.Language) || utf8.RuneCountInString(request.Language) > 80 ||
			strings.ContainsFunc(request.Language, unicode.IsControl) {
			return "", invalid("enter a target language up to 80 characters")
		}
		selection := request.Target.Selection
		if selection == nil || selection.Start >= selection.End || strings.TrimSpace(selection.Text) == "" {
			return "", invalid("select text to translate")
		}
	case "insert", "imagine":
		selection := request.Target.Selection
		if selection == nil || selection.Start != selection.End || selection.Text != "" {
			return "", invalid("inline insertion requires a caret position")
		}
		if strings.TrimSpace(request.Instruction) == "" || len(request.Instruction) > 1<<20 {
			return "", invalid("enter an inline prompt up to 1 MiB")
		}
	default:
		if request.Action == "custom" || strings.HasPrefix(request.Action, "plugin:") {
			if strings.TrimSpace(request.CustomPrompt) == "" || len(request.CustomPrompt) > 1<<20 || !utf8.ValidString(request.CustomPrompt) {
				return "", invalid("custom inline action requires a prompt up to 1 MiB")
			}
		} else {
			return "", invalid("invalid inline action")
		}
	}
	if request.Scope.DocumentID != "" && request.Scope.DocumentID != request.Target.DocumentID {
		return "", invalid("inline target belongs to a different document")
	}
	d, source, err := inlineSource(ctx, a.workspace.store, request.Target)
	if err != nil {
		return "", err
	}
	scope := ai.Scope{ProjectID: d.ProjectID, DocumentID: d.ID}
	if request.Scope.ProjectID != "" && request.Scope.ProjectID != scope.ProjectID {
		return "", invalid("inline target belongs to a different project")
	}
	// Copy the selection before retaining it as the review target.
	target := request.Target
	if target.Selection != nil {
		selection := *target.Selection
		target.Selection = &selection
	}
	run := ai.Request{Scope: scope, Harness: request.Harness, Model: request.Model, Effort: request.Effort, ReadOnly: true,
		ReviewTarget: inlineReviewTarget{target: target, action: request.Action}}
	if request.Action == "design_html" {
		writingContext, err := a.writingContext(ctx, scope, nil)
		if err != nil {
			return "", err
		}
		run.Prompt = ai.HTMLDesignPrompt(writingContext, d.Kind, d.Title, request.Instruction)
	} else if request.Action == "imagine" {
		folder, err := a.workspace.GetOpenFolder(ctx)
		if err != nil || folder.Path == "" || folder.Workspace.ID != scope.ProjectID {
			return "", invalid("open the document's vault to generate an image")
		}
		run.Prompt = strings.TrimSpace(request.Instruction)
		run.Dir = folder.Path
		run.SaveImage = a.vaultImageWriter(folder.Path)
	} else {
		writingContext, err := a.writingContext(ctx, scope, nil)
		if err != nil {
			return "", err
		}
		if request.Action == "insert" {
			body := d.Body
			offset, _, _ := selectionBounds(body, request.Target.Selection.Start, request.Target.Selection.End)
			source = body[:offset] + "\n[Insert here]\n" + body[offset:]
		}
		run.Prompt = ai.InlinePromptWithOptions(writingContext, request.Action, request.Language, request.Instruction, source, ai.InlinePromptOptions{
			CustomPrompt:     request.CustomPrompt,
			CustomSystemHint: request.CustomSystemHint,
		})
	}
	if run.SaveImage == nil {
		a.useVault(ctx, &run)
	}
	return a.runner.Start(run)
}

func (a *AI) GetUsage(ctx context.Context) ([]ai.HarnessUsage, error) {
	return a.runner.Usage(ctx)
}

func (a *AI) CancelRun(id string) error        { return a.runner.Cancel(id) }
func (a *AI) GetRun(id string) (ai.Run, error) { return a.runner.Get(id) }

func (a *AI) ApplyInlineAction(ctx context.Context, request ApplyInlineRequest) (model.Document, error) {
	target, err := a.runner.ReviewTarget(request.RunID)
	if err != nil {
		return model.Document{}, err
	}
	reviewed, ok := target.(inlineReviewTarget)
	if !ok {
		return model.Document{}, invalid("AI run has no inline review")
	}
	if request.ReplaceBody {
		switch reviewed.action {
		case "translate":
			return model.Document{}, invalid("translation can replace only the selected text")
		case "imagine":
			return model.Document{}, invalid("image generation can only insert at the reviewed position")
		}
	}
	design := reviewed.action == "design_html"
	if design {
		if err := a.workspace.RequireHTMLDesign(); err != nil {
			return model.Document{}, err
		}
		css, err := export.SanitizeCSS(request.Text)
		if err != nil {
			return model.Document{}, err
		}
		request.Text = css
	}
	return a.workspace.applyInline(ctx, reviewed.target, request.Text, request.ReplaceBody, design)
}

func (w *Workspace) applyInline(ctx context.Context, target InlineTarget, accepted string, replaceBody, design bool) (model.Document, error) {
	var result model.Document
	if !utf8.ValidString(accepted) || len(accepted) > 2<<20 {
		return result, invalid("invalid replacement text")
	}
	err := w.mutate(ctx, "apply_inline_action", func(tx *store.Store, event *changeSet) error {
		doc, _, err := inlineSource(ctx, tx, target)
		if err != nil {
			return err
		}
		snapshot, err := tx.CreateSnapshot(ctx, doc.ID, target.Version, "Before inline AI edit", model.RevisionAI)
		if err != nil {
			return err
		}
		selection := target.Selection
		if replaceBody {
			selection = nil
		}
		if design {
			doc.HTMLCSS = &accepted
			result, err = tx.UpdateDocument(ctx, doc, target.Version)
		} else {
			doc.Body = replaceSelection(doc.Body, accepted, selection)
			result, err = tx.UpdateDocument(ctx, doc, target.Version)
		}
		if err != nil {
			return err
		}
		event.document(result)
		event.entity(snapshot.ID, 0)
		return nil
	})
	return result, err
}

func (a *AI) writingContext(ctx context.Context, scope ai.Scope, skillNames *[]string) (ai.WritingContext, error) {
	var c ai.WritingContext
	if scope.DocumentID != "" {
		doc, err := a.workspace.GetDocument(ctx, scope.DocumentID)
		if err != nil {
			return c, err
		}
		if doc.ProjectID != scope.ProjectID {
			return c, invalid("document belongs to a different project")
		}
		c.Kind = doc.Kind
		c.Open = openItem(doc)
	}
	if scope.ProjectID != "" {
		if _, err := a.workspace.GetProject(ctx, scope.ProjectID); err != nil {
			return c, err
		}
	}
	if a.skills != nil {
		c.Skills = slices.Clone(a.skills())
		if skillNames != nil {
			c.Skills = slices.DeleteFunc(c.Skills, func(skill ai.SkillSummary) bool {
				return !slices.Contains(*skillNames, skill.Name)
			})
		}
	}
	return c, nil
}

// openItem summarizes the scoped document for the chat prompt.
func openItem(doc model.Document) *ai.OpenItem {
	switch doc.Kind {
	case model.DocumentPresentation:
		item := &ai.OpenItem{ID: doc.ID, Title: doc.Title}
		if deck, err := presentations.Parse(doc.Body); err == nil {
			item.Slides = len(deck.Slides)
			item.Blank = blankDeck(deck)
		}
		return item
	case model.DocumentSpreadsheet:
		item := &ai.OpenItem{ID: doc.ID, Title: doc.Title, Sheets: []string{}}
		for _, sheet := range spreadsheets.FromStored(doc.Body).SheetInfos() {
			item.Sheets = append(item.Sheets, sheet.Name)
		}
		return item
	}
	return &ai.OpenItem{ID: doc.ID, Title: doc.Title}
}

// blankDeck reports a fresh deck: at most one slide, with no text, media or notes.
func blankDeck(deck presentations.Deck) bool {
	if len(deck.Slides) > 1 {
		return false
	}
	for _, slide := range deck.Slides {
		if strings.TrimSpace(slide.Notes) != "" {
			return false
		}
		for _, el := range slide.Elements {
			if el.Type != presentations.ElementText || strings.TrimSpace(el.Text) != "" {
				return false
			}
		}
	}
	return true
}

func inlineSource(ctx context.Context, db *store.Store, target InlineTarget) (model.Document, string, error) {
	doc, err := db.GetDocument(ctx, target.DocumentID)
	if err != nil {
		return doc, "", err
	}
	if doc.Version != target.Version {
		return doc, "", &model.Error{Code: model.ErrConflict, Message: "document changed since the inline target was captured"}
	}
	body := doc.Body
	if selection := target.Selection; selection != nil {
		start, end, ok := selectionBounds(body, selection.Start, selection.End)
		if !ok || textareaText(body[start:end]) != selection.Text {
			return doc, "", invalid("selection does not match the saved text")
		}
		body = body[start:end]
	}
	return doc, body, nil
}

func replaceSelection(body, text string, selection *InlineSelection) string {
	if selection == nil {
		return text
	}
	start, end, _ := selectionBounds(body, selection.Start, selection.End)
	return body[:start] + text + body[end:]
}

// Textarea selection offsets are UTF-16 code units. Reject offsets that split a surrogate pair.
func selectionBounds(text string, start, end int) (int, int, bool) {
	if start < 0 || end < start {
		return 0, 0, false
	}
	first, units := -1, 0
	for index := 0; index <= len(text); {
		if units == start {
			first = index
		}
		if units == end {
			return first, index, first >= 0
		}
		if index == len(text) {
			break
		}
		r, size := utf8.DecodeRuneInString(text[index:])
		if r == '\r' && index+size < len(text) && text[index+size] == '\n' {
			size++
		}
		index += size
		units++
		if r > 0xffff {
			units++
		}
	}
	return 0, 0, false
}

var textareaNewlines = strings.NewReplacer("\r\n", "\n", "\r", "\n")

func textareaText(text string) string { return textareaNewlines.Replace(text) }
