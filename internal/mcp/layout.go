package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"edzet/internal/app"
	"edzet/internal/docmodel"
	"edzet/internal/model"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultFontLimit = 100
	maxFontLimit     = 500
)

// documentWithWarnings is a saved document and what its layout or body syntax
// got wrong.
type documentWithWarnings struct {
	model.Document
	Warnings []docmodel.Warning `json:"warnings,omitempty"`
}

func withWarnings(document model.Document) documentWithWarnings {
	result := documentWithWarnings{Document: document}
	if document.Kind == model.DocumentPresentation || document.Kind == model.DocumentSpreadsheet || document.Kind == model.DocumentBrowser || document.Kind == model.DocumentCanvas || document.Kind == model.DocumentDesign {
		return result
	}
	layout, warnings := docmodel.ParseLayoutJSON(model.LayoutJSON(document.Layout))
	parsed := docmodel.Parse(document.Body, layout, docmodel.Options{Direction: string(document.Direction)})
	result.Warnings = append(warnings, parsed.Warnings...)
	return result
}

type documentRef struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
}

// editResult is what a layout or block edit returns. It leaves the body out so
// editing a long document stays cheap.
type editResult struct {
	Document documentRef        `json:"document"`
	Warnings []docmodel.Warning `json:"warnings"`
	// RevisionID is the snapshot saved before an older document was upgraded
	// to the rich format.
	RevisionID string `json:"revisionId,omitempty"`
}

func editOf(edit app.DocumentEdit, err error) (editResult, error) {
	if err != nil {
		return editResult{}, err
	}
	return editResult{
		Document:   documentRef{ID: edit.Document.ID, Version: edit.Document.Version},
		Warnings:   append([]docmodel.Warning{}, edit.Warnings...),
		RevisionID: edit.RevisionID,
	}, nil
}

type syntaxResult struct {
	Topics []string `json:"topics"`
	Syntax string   `json:"syntax"`
}

type fontList struct {
	Items []model.SystemFont `json:"items"`
	// Total counts every match, including those past the limit.
	Total int `json:"total"`
}

func filterFonts(installed []model.SystemFont, script, query string, limit int) (fontList, error) {
	script = strings.ToLower(strings.TrimSpace(script))
	switch script {
	case "", "all", "thaana", "latin":
	default:
		return fontList{}, &model.Error{Code: model.ErrValidation, Message: "script must be thaana, latin or all"}
	}
	if limit < 0 || limit > maxFontLimit {
		return fontList{}, &model.Error{Code: model.ErrValidation, Message: fmt.Sprintf("limit must be 1 to %d", maxFontLimit)}
	}
	if limit == 0 {
		limit = defaultFontLimit
	}
	query = strings.ToLower(strings.TrimSpace(query))
	result := fontList{Items: []model.SystemFont{}}
	for _, font := range installed {
		if script == "thaana" && !font.Thaana || script == "latin" && !font.Latin ||
			!strings.Contains(strings.ToLower(font.Family), query) {
			continue
		}
		result.Total++
		if len(result.Items) < limit {
			result.Items = append(result.Items, font)
		}
	}
	return result, nil
}

// registerLayoutTools adds the rich document tools: page layout, block edits
// and the references that go with them.
func registerLayoutTools(cat *toolCatalog, w *app.Workspace) {
	tool(cat, "documents", "update_document_layout", "Change a document's page layout, style profile (english, dhivehi or a custom snapshot), fonts, named styles, headers, footers, watermark or numbering with a JSON merge patch (null deletes a key). Syntax: call edzet_get_document_syntax (topic page) through edzet_call_tool.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		model.VersionedID
		Patch map[string]any `json:"patch" jsonschema:"Merge patch over edzet_layout, such as {\"page\":{\"size\":\"A5\"},\"styles\":{\"Lead\":{\"size\":\"13pt\"}}}"`
	}) (editResult, error) {
		return editOf(w.UpdateDocumentLayout(ctx, in.ID, in.Version, in.Patch))
	})
	tool(cat, "documents", "edit_document_blocks", "Edit or format parts of a document without resending its body: up to 64 atomic operations on block refs from edzet_get_document_blocks. set_attributes {ref,attrs}; replace, insert_after, insert_before {ref,markdown}; delete {ref}; format_text {ref,match,occurrence,attrs}; make_merge_field {ref,match,occurrence,field,attrs}; wrap {from,to,container,attrs}. Syntax: edzet_get_document_syntax.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		model.VersionedID
		Operations []docmodel.EditOp `json:"operations" jsonschema:"1 to 64 operations. Refs belong to the given version. A null attribute removes it."`
	}) (editResult, error) {
		return editOf(w.EditDocumentBlocks(ctx, in.ID, in.Version, in.Operations))
	})
	tool(cat, "documents", "get_document_blocks", "List a document's blocks with the refs that edzet_edit_document_blocks takes, plus its version, layout and style names.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ID    string `json:"id"`
		From  int    `json:"from,omitempty" jsonschema:"Zero-based index of the first block"`
		Limit int    `json:"limit,omitempty" jsonschema:"Defaults to 200, at most 500"`
	}) (app.DocumentBlocks, error) {
		return w.GetDocumentBlocks(ctx, in.ID, in.From, in.Limit)
	})
	tool(cat, "documents", "get_document_report", "Check a document's formatting: syntax warnings, missing fonts, heading outline and style suggestions.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (app.DocumentReport, error) {
		return w.GetDocumentReport(ctx, in.ID)
	})
	tool(cat, "documents", "get_document_syntax", "Get the rich document syntax reference: page layout, styles, block and span formatting, tables, columns, fields, merge fields and right-to-left writing.", func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		Topic string `json:"topic,omitempty" jsonschema:"blocks, spans, tables, page, rtl or merge. Omit for all."`
	}) (syntaxResult, error) {
		text, err := docmodel.SyntaxReference(in.Topic)
		if err != nil {
			return syntaxResult{}, &model.Error{Code: model.ErrValidation, Message: err.Error()}
		}
		return syntaxResult{Topics: docmodel.SyntaxTopics(), Syntax: text}, nil
	})
	tool(cat, "documents", "list_fonts", "List installed fonts and whether each covers Thaana (Dhivehi) and Latin, for document fonts.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		Script string `json:"script,omitempty" jsonschema:"thaana, latin or all"`
		Query  string `json:"query,omitempty" jsonschema:"Part of a family name"`
		Limit  int    `json:"limit,omitempty" jsonschema:"Defaults to 100, at most 500"`
	}) (fontList, error) {
		installed, err := w.ListSystemFonts(ctx, false)
		if err != nil {
			return fontList{}, err
		}
		return filterFonts(installed, in.Script, in.Query, in.Limit)
	})
}

// layoutPatch is the payload of the update_document_layout batch operation.
type layoutPatch struct {
	model.VersionedID
	Patch map[string]any `json:"patch"`
}

type batchCommand struct {
	model.Command
	LayoutPatch *layoutPatch `json:"layoutPatch,omitempty" jsonschema:"Payload of update_document_layout: id, version and a merge patch over edzet_layout"`
}

// batchCommands turns MCP batch commands into workspace commands. A layout
// patch becomes a document update (after a snapshot when it upgrades an older
// document), so it commits in the batch's transaction and its version check
// runs there. indexes maps each workspace command to the command it came from.
func batchCommands(ctx context.Context, w *app.Workspace, input []batchCommand) (commands []model.Command, indexes []int, err error) {
	for index, item := range input {
		if item.Operation == "create_document" && item.Document != nil && item.Document.Kind == model.DocumentBrowser {
			if err := app.ValidateResearchTitle(item.Document.Title); err != nil {
				return nil, nil, commandError(index, err)
			}
		}
		if item.Operation != "update_document_layout" {
			if item.LayoutPatch != nil {
				return nil, nil, commandError(index, &model.Error{Code: model.ErrValidation, Message: "layoutPatch belongs to update_document_layout"})
			}
			commands, indexes = append(commands, item.Command), append(indexes, index)
			continue
		}
		expanded, err := layoutCommands(ctx, w, item)
		if err != nil {
			return nil, nil, commandError(index, err)
		}
		for _, command := range expanded {
			commands, indexes = append(commands, command), append(indexes, index)
		}
	}
	return commands, indexes, nil
}

func layoutCommands(ctx context.Context, w *app.Workspace, item batchCommand) ([]model.Command, error) {
	invalid := func(message string) error { return &model.Error{Code: model.ErrValidation, Message: message} }
	// Nothing but the operation and layoutPatch may be set.
	bare, err := json.Marshal(item.Command)
	if err != nil {
		return nil, err
	}
	if string(bare) != `{"operation":"update_document_layout"}` || item.LayoutPatch == nil || item.LayoutPatch.Patch == nil {
		return nil, invalid("update_document_layout takes only layoutPatch with id, version and patch")
	}
	in := item.LayoutPatch
	document, err := w.GetDocument(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	if document.Version != in.Version {
		return nil, &model.Error{Code: model.ErrConflict, Message: "document changed; read it again"}
	}
	if document.Kind == model.DocumentPresentation || document.Kind == model.DocumentSpreadsheet || document.Kind == model.DocumentBrowser || document.Kind == model.DocumentCanvas || document.Kind == model.DocumentDesign {
		return nil, invalid("presentations, spreadsheets, browser workspaces, canvases and designs have no document layout")
	}
	patchJSON, err := json.Marshal(in.Patch)
	if err != nil {
		return nil, invalid("layout patch must be JSON")
	}
	stored := model.LayoutJSON(document.Layout)
	var commands []model.Command
	// As in Workspace.UpdateDocumentLayout: a dialect-1 document is upgraded
	// unless the patch asks to stay on dialect 1.
	if dialect, set := in.Patch["dialect"]; docmodel.Dialect(stored) != 2 && (!set || dialect != float64(1)) {
		commands = append(commands, model.Command{Operation: "create_snapshot", Snapshot: &model.SnapshotRequest{
			VersionedID: in.VersionedID, Label: "Before format upgrade", Source: model.RevisionUser}})
		document.Body, _ = docmodel.Upgrade(document.Body)
		upgraded, err := docmodel.PatchLayout(stored, json.RawMessage(`{"dialect":2}`))
		if err != nil {
			// A stored layout that fails validation is kept and marked dialect 2.
			value := map[string]any{}
			for key, existing := range document.Layout {
				value[key] = existing
			}
			value["dialect"] = 2
			if upgraded, err = json.Marshal(value); err != nil {
				return nil, err
			}
		}
		stored = upgraded
	}
	merged, err := docmodel.PatchLayout(stored, patchJSON)
	if err != nil {
		return nil, invalid(err.Error())
	}
	if document.Layout, err = model.LayoutFromJSON(merged); err != nil {
		return nil, err
	}
	if document.Layout == nil {
		document.Layout = map[string]any{} // removes the layout
	}
	document.HTMLCSS = nil // keeps the saved design
	return append(commands, model.Command{Operation: "update_document", Version: in.Version, Document: &document}), nil
}

func commandError(index int, err error) error {
	var domain *model.Error
	if !errors.As(err, &domain) {
		return err
	}
	return &model.Error{Code: domain.Code, CommandIndex: &index, Message: fmt.Sprintf("command %d: %s", index, domain.Message)}
}

// originalIndex rewrites a batch error to name the caller's command, which
// differs once a layout patch has added a snapshot before it.
func originalIndex(err error, indexes []int) error {
	var domain *model.Error
	if !errors.As(err, &domain) || domain.CommandIndex == nil || *domain.CommandIndex >= len(indexes) {
		return err
	}
	index := indexes[*domain.CommandIndex]
	message := strings.TrimPrefix(domain.Message, fmt.Sprintf("command %d: ", *domain.CommandIndex))
	return &model.Error{Code: domain.Code, CommandIndex: &index, Message: fmt.Sprintf("command %d: %s", index, message)}
}
