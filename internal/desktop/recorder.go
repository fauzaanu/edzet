package desktop

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"edzet/internal/app"
	"edzet/internal/export"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/recorder"
)

// RecorderService exposes Edzet's screen recorder to the desktop webview,
// strictly behind CoreGate.
type RecorderService struct {
	core
	manager       *recorder.Manager
	plugins       *plugins.Manager
	choose        app.SaveDialog
	onStateChange func(recorder.RecorderState)
	revealFn      func(path string) error
	mu            sync.RWMutex
	exported      map[string]bool
}

// NewRecorderService constructs a RecorderService bound behind gate.
func NewRecorderService(gate *CoreGate, manager *recorder.Manager, pluginsMgr *plugins.Manager, choose app.SaveDialog, onStateChange func(recorder.RecorderState)) *RecorderService {
	return &RecorderService{
		core:          core{gate},
		manager:       manager,
		plugins:       pluginsMgr,
		choose:        choose,
		onStateChange: onStateChange,
		exported:      make(map[string]bool),
	}
}

func (s *RecorderService) requireManager() (*recorder.Manager, error) {
	if s.manager == nil {
		return nil, &model.Error{Code: model.ErrUnavailable, Message: "screen recorder is unavailable"}
	}
	return s.manager, nil
}

func (s *RecorderService) requireEnabled() error {
	if s.plugins != nil && !s.plugins.RecorderEnabled() {
		return &model.Error{Code: model.ErrUnavailable, Message: "screen recorder plugin is disabled"}
	}
	return nil
}

func (s *RecorderService) rememberExport(path string) {
	clean := filepath.Clean(strings.TrimSpace(path))
	if clean == "" || clean == "." || !filepath.IsAbs(clean) {
		return
	}
	s.mu.Lock()
	if s.exported == nil {
		s.exported = make(map[string]bool)
	}
	s.exported[clean] = true
	s.mu.Unlock()
}

func (s *RecorderService) notifyState(mgr *recorder.Manager) {
	if s.onStateChange != nil && mgr != nil {
		s.onStateChange(mgr.State())
	}
}

func (s *RecorderService) GetCapabilities(ctx context.Context) (recorder.Capabilities, error) {
	if err := s.check(ctx); err != nil {
		return recorder.Capabilities{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.Capabilities{}, err
	}
	return mgr.Capabilities(), nil
}

func (s *RecorderService) GetState(ctx context.Context) (recorder.RecorderState, error) {
	if err := s.check(ctx); err != nil {
		return recorder.RecorderState{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.RecorderState{}, err
	}
	return mgr.State(), nil
}

func (s *RecorderService) CheckPermissions(ctx context.Context) (recorder.PermissionStatus, error) {
	if err := s.check(ctx); err != nil {
		return recorder.PermissionStatus{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.PermissionStatus{}, err
	}
	return mgr.CheckPermissions(ctx)
}

func (s *RecorderService) OpenScreenRecordingSettings(ctx context.Context) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	if err := s.requireEnabled(); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.OpenScreenRecordingSettings()
}

func (s *RecorderService) StartRecording(ctx context.Context, opts recorder.StartOptions) (recorder.TakeSummary, error) {
	if err := s.check(ctx); err != nil {
		return recorder.TakeSummary{}, err
	}
	if err := s.requireEnabled(); err != nil {
		return recorder.TakeSummary{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.TakeSummary{}, err
	}
	summary, err := mgr.StartRecording(ctx, opts)
	if err != nil {
		return recorder.TakeSummary{}, err
	}
	s.notifyState(mgr)
	return summary, nil
}

func (s *RecorderService) PauseRecording(ctx context.Context) (recorder.RecorderState, error) {
	if err := s.check(ctx); err != nil {
		return recorder.RecorderState{}, err
	}
	if err := s.requireEnabled(); err != nil {
		return recorder.RecorderState{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.RecorderState{}, err
	}
	st, err := mgr.PauseRecording()
	if err != nil {
		return recorder.RecorderState{}, err
	}
	if s.onStateChange != nil {
		s.onStateChange(st)
	}
	return st, nil
}

func (s *RecorderService) ResumeRecording(ctx context.Context) (recorder.RecorderState, error) {
	if err := s.check(ctx); err != nil {
		return recorder.RecorderState{}, err
	}
	if err := s.requireEnabled(); err != nil {
		return recorder.RecorderState{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.RecorderState{}, err
	}
	st, err := mgr.ResumeRecording()
	if err != nil {
		return recorder.RecorderState{}, err
	}
	if s.onStateChange != nil {
		s.onStateChange(st)
	}
	return st, nil
}

func (s *RecorderService) StopRecording(ctx context.Context) (recorder.TakeDetail, error) {
	if err := s.check(ctx); err != nil {
		return recorder.TakeDetail{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.TakeDetail{}, err
	}
	detail, err := mgr.StopRecording()
	s.notifyState(mgr)
	if err != nil {
		return recorder.TakeDetail{}, err
	}
	return detail, nil
}

func (s *RecorderService) CancelRecording(ctx context.Context) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	err = mgr.CancelRecording()
	s.notifyState(mgr)
	return err
}

func (s *RecorderService) DropManualMarker(ctx context.Context, label string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	if err := s.requireEnabled(); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.DropManualMarker(label)
}

func (s *RecorderService) SyncClock(ctx context.Context) (int64, error) {
	if err := s.check(ctx); err != nil {
		return 0, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return 0, err
	}
	return mgr.SyncClock(), nil
}

func (s *RecorderService) IngestMarkers(ctx context.Context, takeID string, batch []recorder.MarkerInput) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	if err := s.requireEnabled(); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.IngestMarkers(takeID, batch)
}

func (s *RecorderService) ListTakes(ctx context.Context) ([]recorder.TakeSummary, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return nil, err
	}
	return mgr.ListTakes()
}

func (s *RecorderService) GetTake(ctx context.Context, takeID string) (recorder.TakeDetail, error) {
	if err := s.check(ctx); err != nil {
		return recorder.TakeDetail{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.TakeDetail{}, err
	}
	return mgr.GetTake(takeID)
}

func (s *RecorderService) GetPreviewURL(ctx context.Context, takeID string) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return "", err
	}
	return mgr.GetPreviewURL(takeID)
}

func (s *RecorderService) SaveCuts(ctx context.Context, takeID string, cuts recorder.CutsSpec) (recorder.CutsSpec, error) {
	if err := s.check(ctx); err != nil {
		return recorder.CutsSpec{}, err
	}
	if err := s.requireEnabled(); err != nil {
		return recorder.CutsSpec{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.CutsSpec{}, err
	}
	return mgr.SaveCuts(takeID, cuts)
}

func (s *RecorderService) AutoTrim(ctx context.Context, takeID string, opts recorder.AutoTrimOptions) (recorder.CutsSpec, error) {
	if err := s.check(ctx); err != nil {
		return recorder.CutsSpec{}, err
	}
	if err := s.requireEnabled(); err != nil {
		return recorder.CutsSpec{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.CutsSpec{}, err
	}
	return mgr.AutoTrim(takeID, opts)
}

func (s *RecorderService) GenerateCamera(ctx context.Context, takeID string, aspectRatio string, mode string) ([]recorder.CameraKeyframe, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	if err := s.requireEnabled(); err != nil {
		return nil, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return nil, err
	}
	return mgr.GenerateCamera(takeID, aspectRatio, mode)
}

func (s *RecorderService) StartExport(ctx context.Context, req recorder.ExportRequest) (recorder.ExportJob, error) {
	if err := s.check(ctx); err != nil {
		return recorder.ExportJob{}, err
	}
	if err := s.requireEnabled(); err != nil {
		return recorder.ExportJob{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.ExportJob{}, err
	}
	if !mgr.Capabilities().Supported {
		return recorder.ExportJob{}, &model.Error{Code: model.ErrUnavailable, Message: "screen recorder export is not supported on this platform"}
	}
	if strings.TrimSpace(req.OutputPath) == "" {
		if s.choose == nil {
			return recorder.ExportJob{}, &model.Error{Code: model.ErrUnavailable, Message: "save dialog is unavailable"}
		}
		defaultName := "recording.mp4"
		if detail, dErr := mgr.GetTake(req.TakeID); dErr == nil {
			if name := sanitizeRecorderFilename(detail.Meta.Title); name != "" {
				defaultName = name + ".mp4"
			}
		}
		picked, err := s.choose(defaultName, export.FormatInfo{
			Extension: ".mp4",
			MediaType: "video/mp4",
		})
		if err != nil {
			return recorder.ExportJob{}, err
		}
		if strings.TrimSpace(picked) == "" {
			return recorder.ExportJob{
				TakeID: req.TakeID,
				Status: recorder.ExportStatusCancelled,
			}, nil
		}
		req.OutputPath = picked
	}
	job, err := mgr.StartExport(ctx, req)
	if err != nil {
		return recorder.ExportJob{}, err
	}
	if job.Status != recorder.ExportStatusCancelled {
		s.rememberExport(req.OutputPath)
		s.rememberExport(job.OutputPath)
	}
	return job, nil
}

func (s *RecorderService) CancelExport(ctx context.Context, jobID string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.CancelExport(jobID)
}

func (s *RecorderService) DeleteTake(ctx context.Context, takeID string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	if err := s.requireEnabled(); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.DeleteTake(takeID)
}

func (s *RecorderService) RevealFile(ctx context.Context, path string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	if err := s.requireEnabled(); err != nil {
		return err
	}
	raw := strings.TrimSpace(path)
	if raw == "" {
		return &model.Error{Code: model.ErrValidation, Message: "path is required"}
	}
	clean := filepath.Clean(raw)
	if !filepath.IsAbs(clean) {
		return &model.Error{Code: model.ErrValidation, Message: "path must be absolute"}
	}
	if runtime.GOOS == "windows" && strings.Contains(clean, "\"") {
		return &model.Error{Code: model.ErrValidation, Message: "path contains invalid characters"}
	}
	s.mu.RLock()
	allowed := s.exported[clean]
	s.mu.RUnlock()
	if !allowed {
		return &model.Error{Code: model.ErrValidation, Message: "path was not exported in this session"}
	}
	info, err := os.Lstat(clean)
	if err != nil || !info.Mode().IsRegular() {
		return &model.Error{Code: model.ErrValidation, Message: "exported file is unavailable"}
	}
	resolved, err := filepath.EvalSymlinks(clean)
	if err != nil || resolved != clean {
		return &model.Error{Code: model.ErrValidation, Message: "exported file path has changed"}
	}
	if s.revealFn != nil {
		return s.revealFn(clean)
	}
	return openExport(clean, true)
}

func isWindowsReservedDeviceName(name string) bool {
	upper := strings.ToUpper(strings.TrimRight(strings.TrimSpace(name), ". "))
	switch upper {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	}
	return false
}

func sanitizeRecorderFilename(title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range title {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == ' ':
			b.WriteRune(r)
		}
	}
	out := strings.TrimSpace(b.String())
	if len(out) > 64 {
		out = strings.TrimSpace(out[:64])
	}
	if out == "" {
		return ""
	}
	if isWindowsReservedDeviceName(out) {
		return "edzet-recording"
	}
	return out
}
