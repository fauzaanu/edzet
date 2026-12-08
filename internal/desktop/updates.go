package desktop

import (
	"context"

	"edzet/internal/app"
	"edzet/internal/updater"
)

// UpdateService exposes in-app updates to the desktop webview.
type UpdateService struct {
	core
	workspace *app.Workspace
	quit      func()
}

func NewUpdateService(gate *CoreGate, workspace *app.Workspace, quit func()) *UpdateService {
	return &UpdateService{core: core{gate}, workspace: workspace, quit: quit}
}

func (s *UpdateService) CheckForUpdates(ctx context.Context) updater.CheckResult {
	if err := s.check(ctx); err != nil {
		return updater.CheckResult{}
	}
	return s.workspace.CheckForUpdates(ctx)
}

func (s *UpdateService) GetUpdateStatus(ctx context.Context) (updater.Status, error) {
	if err := s.check(ctx); err != nil {
		return updater.Status{}, err
	}
	return s.workspace.GetUpdateStatus(ctx)
}

// DownloadAndInstallUpdate returns once the download has started, so a slow
// connection never times out the webview call.
func (s *UpdateService) DownloadAndInstallUpdate(ctx context.Context) (updater.Status, error) {
	if err := s.check(ctx); err != nil {
		return updater.Status{}, err
	}
	return s.workspace.DownloadAndInstallUpdate(ctx)
}

func (s *UpdateService) CancelUpdateDownload(ctx context.Context) {
	if err := s.check(ctx); err != nil {
		return
	}
	s.workspace.CancelUpdateDownload()
}

// RestartToApplyUpdate quits Edzet; the updated app then opens.
func (s *UpdateService) RestartToApplyUpdate(ctx context.Context) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	if err := s.workspace.RestartToApplyUpdate(); err != nil {
		return err
	}
	if s.quit != nil {
		go s.quit()
	}
	return nil
}
