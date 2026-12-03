package app

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"fusedocs/internal/ai"
	"fusedocs/internal/export"
	"fusedocs/internal/model"
	"fusedocs/internal/store"
	"fusedocs/internal/vault"
)

type ChatRequest struct {
	Scope       ai.Scope            `json:"scope"`
	Harness     string              `json:"harness"`
	Model       string              `json:"model"`
	SessionID   string              `json:"sessionId"`
	Message     string              `json:"message"`
	Attachments []ai.ChatAttachment `json:"attachments"`
	History     []ai.ChatMessage    `json:"history"`
}

type InlineTarget struct {
	DocumentID string           `json:"documentId"`
	SectionID  string           `json:"sectionId"`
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
	Scope       ai.Scope     `json:"scope"`
	Harness     string       `json:"harness"`
	Model       string       `json:"model"`
	Action      string       `json:"action"`
	Language    string       `json:"language"`
	Instruction string       `json:"instruction"`
	Target      InlineTarget `json:"target"`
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
	// pluginTools lists the plugin tools that chat can call right now.
	pluginTools func() []ai.PluginTool
}

// SetPluginTools supplies the live plugin tools named in chat prompts. Call
// it before the first chat starts.
func (a *AI) SetPluginTools(list func() []ai.PluginTool) { a.pluginTools = list }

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
	context, err := a.writingContext(ctx, request.Scope)
	if err != nil {
		return "", err
	}
	if a.pluginTools != nil {
		context.PluginTools = a.pluginTools()
	}
	return a.runner.Start(ai.Request{Scope: request.Scope, Harness: request.Harness, Model: request.Model, SessionID: request.SessionID,
		Prompt: ai.ChatPrompt(context, request.Scope, request.Message), Attachments: request.Attachments, History: request.History})
}

func (a *AI) StartInlineAction(ctx context.Context, request InlineRequest) (string, error) {
	switch request.Action {
	case "draft", "rewrite", "polish", "grammar", "continue":
	case "design_html":
		request.Instruction = strings.TrimSpace(request.Instruction)
		if request.Instruction == "" || len(request.Instruction) > 16<<10 || !utf8.ValidString(request.Instruction) {
			return "", invalid("enter a design prompt up to 16 KiB")
		}
		if request.Target.SectionID != "" || request.Target.Selection != nil {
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
		return "", invalid("invalid inline action")
	}
	if request.Scope.DocumentID != "" && request.Scope.DocumentID != request.Target.DocumentID {
		return "", invalid("inline target belongs to a different document")
	}
	d, section, source, err := inlineSource(ctx, a.workspace.store, request.Target)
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
	run := ai.Request{Scope: scope, Harness: request.Harness, Model: request.Model, ReadOnly: true,
		ReviewTarget: inlineReviewTarget{target: target, action: request.Action}}
	if request.Action == "design_html" {
		run.Prompt = ai.HTMLDesignPrompt(d.Kind, d.Title, request.Instruction)
	} else if request.Action == "imagine" {
		folder, err := a.workspace.GetOpenFolder(ctx)
		if err != nil || folder.Path == "" || folder.Workspace.ID != scope.ProjectID {
			return "", invalid("open the document's vault to generate an image")
		}
		run.Prompt = strings.TrimSpace(request.Instruction)
		run.SaveImage = func(ctx context.Context, filename, encoded string) (string, error) {
			return a.workspace.importMedia(folder.Path, func(disk *vault.Disk) (string, error) {
				if err := ctx.Err(); err != nil {
					return "", err
				}
				return disk.ImportMediaBytes(filename, encoded)
			})
		}
	} else {
		writingContext, err := a.writingContext(ctx, scope)
		if err != nil {
			return "", err
		}
		if request.Action == "insert" {
			body := d.Body
			if section != nil {
				body = section.Body
			}
			offset, _, _ := selectionBounds(body, request.Target.Selection.Start, request.Target.Selection.End)
			source = body[:offset] + "\n[Insert here]\n" + body[offset:]
		}
		run.Prompt = ai.InlinePrompt(writingContext, request.Action, request.Language, request.Instruction, source)
	}
	return a.runner.Start(run)
}

func (a *AI) GetUsage(ctx context.Context) ([]ai.HarnessUsage, error) {
	return a.runner.Usage(ctx, a.workspace.store)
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
		doc, section, _, err := inlineSource(ctx, tx, target)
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
		} else if section == nil {
			doc.Body = replaceSelection(doc.Body, accepted, selection)
			result, err = tx.UpdateDocument(ctx, doc, target.Version)
		} else {
			section.Body = replaceSelection(section.Body, accepted, selection)
			result, err = tx.UpdateSection(ctx, *section, target.Version)
			event.entity(section.ID, 0)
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

func (a *AI) writingContext(ctx context.Context, scope ai.Scope) (ai.WritingContext, error) {
	var c ai.WritingContext
	var styleID *string
	if scope.DocumentID != "" {
		doc, err := a.workspace.GetDocument(ctx, scope.DocumentID)
		if err != nil {
			return c, err
		}
		if doc.ProjectID != scope.ProjectID {
			return c, invalid("document belongs to a different project")
		}
		styleID = doc.StyleID
		if doc.CustomTypeID != nil {
			item, err := a.workspace.GetContentType(ctx, *doc.CustomTypeID)
			if err != nil {
				return c, err
			}
			c.ContentType = &item
		}
	}
	var projectID *string
	if scope.ProjectID != "" {
		project, err := a.workspace.GetProject(ctx, scope.ProjectID)
		if err != nil {
			return c, err
		}
		if styleID == nil {
			styleID = project.DefaultStyleID
		}
		projectID = &scope.ProjectID
	}
	if styleID != nil {
		style, err := a.workspace.GetStyle(ctx, *styleID)
		if err != nil {
			return c, err
		}
		c.Style = &style
	}
	var err error
	c.Glossary, err = a.workspace.ListGlossary(ctx, projectID)
	if err != nil {
		return c, err
	}
	c.References, err = a.workspace.ListReferences(ctx, projectID)
	return c, err
}

func inlineSource(ctx context.Context, db *store.Store, target InlineTarget) (model.Document, *model.Section, string, error) {
	doc, err := db.GetDocument(ctx, target.DocumentID)
	if err != nil {
		return doc, nil, "", err
	}
	if doc.Version != target.Version {
		return doc, nil, "", &model.Error{Code: model.ErrConflict, Message: "document changed since the inline target was captured"}
	}
	body := doc.Body
	var section *model.Section
	if target.SectionID != "" {
		s, err := db.GetSection(ctx, target.SectionID)
		if err != nil {
			return doc, nil, "", err
		}
		if s.DocumentID != doc.ID {
			return doc, nil, "", invalid("section belongs to a different document")
		}
		body = s.Body
		section = &s
	}
	if selection := target.Selection; selection != nil {
		start, end, ok := selectionBounds(body, selection.Start, selection.End)
		if !ok || textareaText(body[start:end]) != selection.Text {
			return doc, nil, "", invalid("selection does not match the saved text")
		}
		body = body[start:end]
	}
	return doc, section, body, nil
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
