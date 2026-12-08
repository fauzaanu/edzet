package app

import (
	"context"
	"encoding/json"

	"edzet/internal/model"
	"edzet/internal/updater"
)

// SetUpdater replaces the default updater, which the desktop does to receive
// progress and tests do to stay offline. Call it before the workspace is used.
func (w *Workspace) SetUpdater(u *updater.Updater) { w.updater = u }

// Updater returns the workspace's updater, creating the default one on first
// use.
func (w *Workspace) Updater() *updater.Updater {
	w.updaterOnce.Do(func() {
		if w.updater == nil {
			w.updater = updater.New(updater.Options{})
		}
	})
	return w.updater
}

// CheckForUpdates asks the official releases for a newer version. Failures,
// such as being offline, are reported in the result.
func (w *Workspace) CheckForUpdates(ctx context.Context) updater.CheckResult {
	return w.Updater().Check(ctx)
}

func (w *Workspace) withAutoCheck(ctx context.Context, status updater.Status) (updater.Status, error) {
	settings, err := w.GetSettings(ctx)
	if err != nil {
		return status, err
	}
	for _, setting := range settings {
		if setting.Key == model.SettingAutoCheckUpdates {
			err = json.Unmarshal(setting.Value, &status.AutoCheck)
		}
	}
	return status, err
}

func (w *Workspace) GetUpdateStatus(ctx context.Context) (updater.Status, error) {
	return w.withAutoCheck(ctx, w.Updater().Status())
}

// DownloadAndInstallUpdate starts installing the checked update in the
// background; progress follows on updater.ProgressEvent.
func (w *Workspace) DownloadAndInstallUpdate(ctx context.Context) (updater.Status, error) {
	status, err := w.Updater().Start()
	if err != nil {
		return status, &model.Error{Code: model.ErrUnavailable, Message: err.Error()}
	}
	return w.withAutoCheck(ctx, status)
}

func (w *Workspace) CancelUpdateDownload() { w.Updater().Cancel() }

// RestartToApplyUpdate arranges the relaunch; the desktop then quits.
func (w *Workspace) RestartToApplyUpdate() error {
	if err := w.Updater().Restart(); err != nil {
		return &model.Error{Code: model.ErrUnavailable, Message: err.Error()}
	}
	return nil
}
