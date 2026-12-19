package app

import (
	"context"
	"encoding/base64"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"edzet/internal/canvas"
	"edzet/internal/convert"
	"edzet/internal/design"
	"edzet/internal/model"
	"edzet/internal/vault"
)

type DesignReference struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Path  string `json:"path"`
}

type DesignDocument struct {
	ID          string            `json:"id"`
	ProjectID   string            `json:"projectId"`
	FolderID    *string           `json:"folderId"`
	Title       string            `json:"title"`
	Version     int               `json:"version"`
	Scene       design.Scene      `json:"scene"`
	ContextDocs []DesignReference `json:"contextDocs"`
	Inverse     []design.Op       `json:"inverse,omitempty"`
}

type DesignSummary struct {
	ID       string               `json:"id"`
	Title    string               `json:"title"`
	Version  int                  `json:"version"`
	FolderID *string              `json:"folderId"`
	Preview  *model.DesignPreview `json:"preview"`
}

func (w *Workspace) ListDesigns(ctx context.Context, project string) ([]DesignSummary, error) {
	if project == "" {
		open, err := w.GetOpenFolder(ctx)
		if err != nil {
			return nil, err
		}
		project = open.Workspace.ID
	}
	docs, err := w.ListProjectDocuments(ctx, project)
	if err != nil {
		return nil, err
	}
	out := []DesignSummary{}
	for _, d := range docs {
		if d.Kind == model.DocumentDesign {
			out = append(out, DesignSummary{d.ID, d.Title, d.Version, d.FolderID, design.BuildPreview(d.Body)})
		}
	}
	return out, nil
}

func (w *Workspace) designRefs(ctx context.Context, project, id string, ids []string, strict bool) ([]DesignReference, error) {
	if len(ids) > 100 {
		return nil, invalid("at most 100 context documents")
	}
	out := []DesignReference{}
	for i, ref := range ids {
		d, err := w.GetDocument(ctx, ref)
		if err != nil || d.ProjectID != project || ref == id || slices.Contains(ids[:i], ref) {
			if strict {
				return nil, invalid("select distinct context documents from this project")
			}
			continue
		}
		entry, _ := w.store.VaultDocumentEntry(ctx, project, ref)
		out = append(out, DesignReference{ref, d.Title, filepath.ToSlash(entry.Path)})
	}
	return out, nil
}

func (w *Workspace) designResult(ctx context.Context, d model.Document, inv []design.Op) (DesignDocument, error) {
	if d.Kind != model.DocumentDesign {
		return DesignDocument{}, invalid("expected a design document")
	}
	s, err := design.ParseBody(d.Body)
	if err != nil {
		return DesignDocument{}, invalid("%s", err)
	}
	refs, err := w.designRefs(ctx, d.ProjectID, d.ID, s.ContextDocs, false)
	return DesignDocument{ID: d.ID, Title: d.Title, ProjectID: d.ProjectID, FolderID: d.FolderID, Version: d.Version, Scene: s, ContextDocs: refs, Inverse: inv}, err
}

func (w *Workspace) CreateDesign(ctx context.Context, project string, folder *string, title string, s design.Scene) (DesignDocument, error) {
	if project == "" {
		o, err := w.GetOpenFolder(ctx)
		if err != nil {
			return DesignDocument{}, err
		}
		project = o.Workspace.ID
	}
	if strings.TrimSpace(title) == "" {
		title = "Untitled design"
	}
	if _, err := w.designRefs(ctx, project, "", s.ContextDocs, true); err != nil {
		return DesignDocument{}, err
	}
	body, err := design.Serialize(s)
	if err != nil {
		return DesignDocument{}, invalid("%s", err)
	}
	siblings, err := w.ListDocuments(ctx, project, folder)
	if err != nil {
		return DesignDocument{}, err
	}
	pos := 0
	for _, d := range siblings {
		pos = max(pos, d.Position+1)
	}
	d, err := w.CreateDocument(ctx, model.Document{Kind: model.DocumentDesign, Title: title, ProjectID: project, FolderID: folder, Position: pos, Body: body, Direction: model.DirectionAuto})
	if err != nil {
		return DesignDocument{}, err
	}
	return w.designResult(ctx, d, nil)
}

func (w *Workspace) GetDesign(ctx context.Context, id string) (DesignDocument, error) {
	d, err := w.GetDocument(ctx, id)
	if err != nil {
		return DesignDocument{}, err
	}
	return w.designResult(ctx, d, nil)
}

func (w *Workspace) editDesign(ctx context.Context, id string, version int, change func(design.Scene) (design.Scene, error)) (DesignDocument, error) {
	d, err := w.GetDocument(ctx, id)
	if err != nil {
		return DesignDocument{}, err
	}
	if d.Kind != model.DocumentDesign {
		return DesignDocument{}, invalid("expected design")
	}
	if d.Version != version {
		return DesignDocument{}, &model.Error{Code: model.ErrConflict, Message: "Design changed. Read the latest version before editing."}
	}
	s, err := design.ParseBody(d.Body)
	if err != nil {
		return DesignDocument{}, invalid("%s", err)
	}
	next, err := change(s)
	if err != nil {
		return DesignDocument{}, invalid("%s", err)
	}
	if !slices.Equal(s.ContextDocs, next.ContextDocs) {
		if _, err = w.designRefs(ctx, d.ProjectID, id, next.ContextDocs, true); err != nil {
			return DesignDocument{}, err
		}
	}
	d.Body, err = design.Serialize(next)
	if err != nil {
		return DesignDocument{}, invalid("%s", err)
	}
	d, err = w.UpdateDocument(ctx, d, version)
	if err != nil {
		return DesignDocument{}, err
	}
	return w.designResult(ctx, d, []design.Op{{Op: "restore_scene", Scene: &s}})
}

func (w *Workspace) ApplyDesignOps(ctx context.Context, id string, version int, ops []design.Op) (DesignDocument, error) {
	return w.editDesign(ctx, id, version, func(s design.Scene) (design.Scene, error) { next, _, err := design.ApplyOps(s, ops); return next, err })
}

func (w *Workspace) ResizeDesign(ctx context.Context, id string, version int, preset string, width, height float64) (DesignDocument, error) {
	return w.editDesign(ctx, id, version, func(s design.Scene) (design.Scene, error) { return design.ResizeArtboard(s, preset, width, height) })
}

func (w *Workspace) SetDesignContextDocs(ctx context.Context, id string, version int, ids []string) (DesignDocument, error) {
	return w.editDesign(ctx, id, version, func(s design.Scene) (design.Scene, error) { s.ContextDocs = ids; return s, nil })
}

func (w *Workspace) LintDesign(ctx context.Context, id string) ([]design.Finding, error) {
	d, err := w.GetDesign(ctx, id)
	if err != nil {
		return nil, err
	}
	return design.Lint(d.Scene), nil
}

func (w *Workspace) renderDesign(ctx context.Context, d DesignDocument, format string, scale int, transparent, zones bool, maxSide int) ([]byte, error) {
	if err := design.ValidateRender(d.Scene, format, scale); err != nil {
		return nil, invalid("%s", err)
	}
	disk, err := w.designDisk(ctx, d)
	if err != nil {
		return nil, err
	}
	if disk != nil {
		defer disk.Close()
	}
	if b := w.designRenderer; b != nil {
		data, err := b.render(ctx, designRenderRequest{Scene: d.Scene, Format: format, Scale: scale, Transparent: transparent && format != "jpeg", Zones: zones, MaxSide: maxSide}, disk)
		if !errors.Is(err, errWebPUnavailable) {
			return data, err
		}
	}
	return renderHeadlessDesign(ctx, d, disk, format, scale, transparent, zones, maxSide)
}

func (w *Workspace) designDisk(ctx context.Context, d DesignDocument) (*vault.Disk, error) {
	if len(d.Scene.AssetPaths()) == 0 {
		return nil, nil
	}

	folder, err := w.SidebarFolder(ctx, d.ProjectID)
	if err != nil {
		return nil, err
	}
	return vault.Open(folder.Path)
}

func renderHeadlessDesign(ctx context.Context, d DesignDocument, disk *vault.Disk, format string, scale int, transparent, zones bool, maxSide int) ([]byte, error) {
	markup, err := design.RenderHTMLSized(d.Scene, disk, format, scale, transparent, zones, maxSide)
	if err != nil {
		return nil, invalid("%s", err)
	}
	return convert.RenderDesignImage(ctx, markup, format)
}

// RenderDesignWebP is the fallback for desktop WebViews without a WebP encoder.
func (w *Workspace) RenderDesignWebP(ctx context.Context, d DesignDocument, scale int, transparent bool) ([]byte, error) {
	disk, err := w.designDisk(ctx, d)
	if err != nil {
		return nil, err
	}
	if disk != nil {
		defer disk.Close()
	}
	return renderHeadlessDesign(ctx, d, disk, "webp", scale, transparent, false, 0)
}

func (w *Workspace) RenderDesignPNG(ctx context.Context, id string, zones bool) ([]byte, error) {
	d, err := w.GetDesign(ctx, id)
	if err != nil {
		return nil, err
	}
	return w.PreviewDesign(ctx, d, zones)
}

func (w *Workspace) PreviewDesign(ctx context.Context, d DesignDocument, zones bool) ([]byte, error) {
	return w.renderDesign(ctx, d, "png", 1, false, zones, 1200)
}

func (e *Exports) ExportDesignFile(ctx context.Context, id, format, destination string, scale int, transparent bool) (model.ExportResult, error) {
	d, err := e.workspace.GetDesign(ctx, id)
	if err != nil {
		return model.ExportResult{}, err
	}
	if format == "" {
		format = "png"
	}
	if scale == 0 {
		scale = 1
	}
	ext := "." + format
	mime := "image/" + format
	imageFormat := format
	if format == "pdf" {
		mime = "application/pdf"
		imageFormat = "jpeg"
	}
	if format == "jpeg" && strings.EqualFold(filepath.Ext(destination), ".jpg") {
		ext = ".jpg"
	}
	if destination != "" && (!safeRelative(destination) || !strings.EqualFold(filepath.Ext(destination), ext)) {
		return model.ExportResult{}, invalid("use a relative export path ending in %s", ext)
	}
	data, err := e.workspace.renderDesign(ctx, d, imageFormat, scale, transparent, false, 0)
	if err != nil {
		return model.ExportResult{}, err
	}
	if format == "pdf" {
		data, err = canvas.BuildImagePDF(data, int(d.Scene.Artboard.Width)*scale, int(d.Scene.Artboard.Height)*scale, "canvas")
		if err != nil {
			return model.ExportResult{}, err
		}
	}
	result := model.ExportResult{Format: model.ExportFormat(format), MediaType: mime, Filename: suggestedName(d.Title) + ext, Path: destination}
	if destination != "" {
		result.Filename = filepath.Base(destination)
		return result, e.writeWorkspaceExport(destination, data)
	}
	if len(data) > MaxInlineExport {
		return model.ExportResult{}, invalid("provide a destination for large exports")
	}
	result.Content = base64.StdEncoding.EncodeToString(data)
	result.Encoding = "base64"
	return result, nil
}
