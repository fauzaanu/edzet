package app

import (
	"context"
	"time"

	"edzet/internal/export"
	"edzet/internal/model"
)

// RenderRemotePages accepts the already authorized saved row. Do not include
// outlines, sections, plugin output or any other fields from a full snapshot.
func (w *Workspace) RenderRemotePages(ctx context.Context, path string, d model.Document) ([]byte, error) {
	w.vaultMu.Lock()
	if w.opened != path || w.activeProject != d.ProjectID {
		w.vaultMu.Unlock()
		return nil, &model.Error{Code: model.ErrUnavailable, Message: "Project changed"}
	}
	disk, err := w.openMediaVault()
	w.vaultMu.Unlock()
	if err != nil {
		return nil, err
	}
	defer disk.Close()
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
	return export.RemotePages(ctx, doc)
}
