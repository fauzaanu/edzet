//go:build !darwin || !cgo

package webkit

import (
	"context"

	"edzet/internal/browser"
	"edzet/internal/browser/annotations"
)

// Backend is a stub on platforms without macOS CGo / WebKit support.
type Backend struct{}

var (
	_ browser.Backend               = (*Backend)(nil)
	_ browser.OverlayBackend        = (*Backend)(nil)
	_ browser.ScreenshotBackend     = (*Backend)(nil)
	_ browser.CookieBackend         = (*Backend)(nil)
	_ browser.ContentRulesBackend   = (*Backend)(nil)
	_ browser.DirtyFormProbeBackend = (*Backend)(nil)
	_ browser.DiagnosticsBackend    = (*Backend)(nil)
)

// NewBackend returns a stub WebKit backend that reports ErrEngineUnavailable on
// non-macOS or non-CGo builds.
func NewBackend(_ ...BackendOptions) *Backend {
	return &Backend{}
}

func errWebKitUnavailable() error {
	return browser.NewError(browser.ErrEngineUnavailable, "WebKit browser engine is only available on macOS")
}

func (b *Backend) Init(context.Context, browser.BackendConfig) error { return errWebKitUnavailable() }
func (b *Backend) Shutdown(context.Context) error                    { return nil }
func (b *Backend) OpenTab(context.Context, browser.OpenTabRequest) (browser.TabState, error) {
	return browser.TabState{}, errWebKitUnavailable()
}
func (b *Backend) CloseTab(context.Context, string) error                       { return errWebKitUnavailable() }
func (b *Backend) Navigate(context.Context, string, string) error               { return errWebKitUnavailable() }
func (b *Backend) Reload(context.Context, string, bool) error                   { return errWebKitUnavailable() }
func (b *Backend) Stop(context.Context, string) error                           { return errWebKitUnavailable() }
func (b *Backend) GoBack(context.Context, string) error                         { return errWebKitUnavailable() }
func (b *Backend) GoForward(context.Context, string) error                      { return errWebKitUnavailable() }
func (b *Backend) SetZoom(context.Context, string, float64) error               { return errWebKitUnavailable() }
func (b *Backend) SetMuted(context.Context, string, bool) error                 { return errWebKitUnavailable() }
func (b *Backend) SetAppearance(context.Context, string, browser.Appearance) error {
	return errWebKitUnavailable()
}
func (b *Backend) SetViewport(context.Context, string, browser.ViewportSetting) error {
	return errWebKitUnavailable()
}
func (b *Backend) SetBounds(context.Context, string, browser.ViewportRect) error {
	return errWebKitUnavailable()
}
func (b *Backend) SetVisible(context.Context, string, bool) error { return errWebKitUnavailable() }
func (b *Backend) FindInPage(context.Context, string, string, bool, bool) (browser.FindResult, error) {
	return browser.FindResult{}, errWebKitUnavailable()
}
func (b *Backend) DevToolsEndpoint(context.Context, string) (string, error) {
	return "", errWebKitUnavailable()
}
func (b *Backend) Snapshot(context.Context, string, browser.SnapshotOptions) (browser.SnapshotResult, error) {
	return browser.SnapshotResult{}, errWebKitUnavailable()
}
func (b *Backend) Act(context.Context, string, browser.ActionRequest) (browser.ActionResult, error) {
	return browser.ActionResult{}, errWebKitUnavailable()
}
func (b *Backend) WaitFor(context.Context, string, browser.WaitRequest) error {
	return errWebKitUnavailable()
}
func (b *Backend) Evaluate(context.Context, string, browser.EvalRequest) (browser.EvalResult, error) {
	return browser.EvalResult{}, errWebKitUnavailable()
}
func (b *Backend) HandleDialog(context.Context, string, bool, string) error {
	return errWebKitUnavailable()
}
func (b *Backend) ClearBrowsingData(context.Context) error { return nil }

func (b *Backend) SetAnnotationHandler(func(tabID, instanceToken string, ev annotations.OverlayEvent)) {
}
func (b *Backend) EnsureOverlay(context.Context, string) error { return errWebKitUnavailable() }
func (b *Backend) SyncAnnotations(context.Context, string, []annotations.OverlayAnnotation, bool, string) error {
	return errWebKitUnavailable()
}
func (b *Backend) StartPinMode(context.Context, string, string) error { return errWebKitUnavailable() }
func (b *Backend) CancelPinMode(context.Context, string) error        { return errWebKitUnavailable() }
func (b *Backend) AddNoteAtPoint(context.Context, string, float64, float64) error {
	return errWebKitUnavailable()
}
func (b *Backend) FocusAnnotation(context.Context, string, string) error {
	return errWebKitUnavailable()
}
func (b *Backend) SetPinsVisible(context.Context, string, bool) error { return errWebKitUnavailable() }
func (b *Backend) SyncCosmeticCSS(context.Context, string, string) error {
	return errWebKitUnavailable()
}
func (b *Backend) CaptureViewportPreview(context.Context, string) (string, error) {
	return "", errWebKitUnavailable()
}
func (b *Backend) CaptureScreenshot(context.Context, string, browser.ScreenshotOptions) (browser.ScreenshotResult, error) {
	return browser.ScreenshotResult{}, errWebKitUnavailable()
}
func (b *Backend) InvalidateRefs(string, uint64) {}

func (b *Backend) GetCookies(context.Context, string, string) ([]browser.Cookie, error) {
	return nil, errWebKitUnavailable()
}
func (b *Backend) SyncAdBlockRules(context.Context, bool, string) error { return nil }
func (b *Backend) CheckDirtyForm(context.Context, string) (browser.DirtyFormState, error) {
	return browser.DirtyFormState{}, errWebKitUnavailable()
}
func (b *Backend) SetDiagnosticHandler(func(tabID, instanceToken string, ev browser.DiagnosticEvent)) {
}
