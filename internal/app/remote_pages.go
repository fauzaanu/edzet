package app

import (
	"context"
	"time"

	"edzet/internal/export"
	"edzet/internal/model"
)

func (w *Workspace) prepareRemoteDoc(ctx context.Context, path string, d model.Document) (export.Document, func(), error) {
	w.vaultMu.Lock()
	if w.opened != path || w.activeProject != d.ProjectID {
		w.vaultMu.Unlock()
		return export.Document{}, nil, &model.Error{Code: model.ErrUnavailable, Message: "Project changed"}
	}
	disk, err := w.openMediaVault()
	w.vaultMu.Unlock()
	if err != nil {
		return export.Document{}, nil, err
	}
	doc := export.FromSnapshot(model.DocumentSnapshot{Kind: d.Kind, Title: d.Title, Body: d.Body, Direction: d.Direction, Layout: d.Layout, HTMLCSS: d.HTMLCSS})
	doc.Media = disk
	doc.Date = time.Now().Format("2006-01-02")
	doc.Typography = export.Typography{
		Dhivehi:    readFontSetting(ctx, w, model.SettingDhivehiFontFamily),
		English:    readFontSetting(ctx, w, model.SettingEnglishFontFamily),
		LineHeight: readNumberSetting(ctx, w, model.SettingLineHeight),
	}
	if !w.HTMLDesignEnabled() {
		doc.HTMLCSS = nil
	}
	return doc, func() { _ = disk.Close() }, nil
}

// RenderRemotePages accepts the already authorized saved row. Do not include
// outlines, sections, plugin output or any other fields from a full snapshot.
func (w *Workspace) RenderRemotePages(ctx context.Context, path string, d model.Document) ([]byte, error) {
	doc, cleanup, err := w.prepareRemoteDoc(ctx, path, d)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	return export.RemotePages(ctx, doc)
}

// RenderRemotePagesProgressive renders a remote document page-by-page,
// invoking onMeta as soon as pagination finishes and onPage as each
// single-page PDF becomes ready.
func (w *Workspace) RenderRemotePagesProgressive(ctx context.Context, path string, d model.Document, onMeta func(int, []export.PageDim), onPage func(export.ProgressivePage)) error {
	doc, cleanup, err := w.prepareRemoteDoc(ctx, path, d)
	if err != nil {
		return err
	}
	defer cleanup()
	return export.RemotePagesProgressive(ctx, doc, onMeta, onPage)
}
