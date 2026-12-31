package browser

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"

	"edzet/internal/model"
)

// NormalizeScreenshotOptions validates and normalizes ScreenshotOptions and
// returns the canonical options along with the resolved targetKind
// ("viewport", "full_page", "element", or "region").
func NormalizeScreenshotOptions(opts ScreenshotOptions) (ScreenshotOptions, string, error) {
	norm := opts
	norm.Selector = strings.TrimSpace(norm.Selector)
	norm.Ref = strings.TrimSpace(norm.Ref)

	hasSelector := norm.Selector != ""
	hasRef := norm.Ref != ""
	hasClip := norm.Clip != nil

	if norm.FullPage && (hasSelector || hasRef || hasClip) {
		return ScreenshotOptions{}, "", NewError(model.ErrValidation, "fullPage cannot be combined with selector, ref, or clip")
	}

	targetCount := 0
	if hasSelector {
		targetCount++
	}
	if hasRef {
		targetCount++
	}
	if hasClip {
		targetCount++
	}
	if targetCount > 1 {
		return ScreenshotOptions{}, "", NewError(model.ErrValidation, "specify at most one of selector, ref, or clip")
	}

	if hasClip {
		c := *norm.Clip
		if math.IsNaN(c.X) || math.IsInf(c.X, 0) ||
			math.IsNaN(c.Y) || math.IsInf(c.Y, 0) ||
			math.IsNaN(c.Width) || math.IsInf(c.Width, 0) ||
			math.IsNaN(c.Height) || math.IsInf(c.Height, 0) {
			return ScreenshotOptions{}, "", NewError(model.ErrValidation, "clip coordinates must be finite numbers")
		}
		if c.X < 0 || c.Y < 0 {
			return ScreenshotOptions{}, "", NewError(model.ErrValidation, "clip x and y must be non-negative")
		}
		if c.Width <= 0 || c.Height <= 0 {
			return ScreenshotOptions{}, "", NewError(model.ErrValidation, "clip width and height must be positive")
		}
		if c.Width > MaxScreenshotDimension || c.Height > MaxScreenshotDimension {
			return ScreenshotOptions{}, "", NewError(model.ErrValidation, fmt.Sprintf("clip dimensions must not exceed %d px", MaxScreenshotDimension))
		}
		norm.Clip = &c
	}

	if math.IsNaN(norm.Padding) || math.IsInf(norm.Padding, 0) {
		return ScreenshotOptions{}, "", NewError(model.ErrValidation, "padding must be a finite number")
	}
	if norm.Padding < 0 {
		norm.Padding = 0
	} else if norm.Padding > MaxScreenshotPadding {
		norm.Padding = MaxScreenshotPadding
	}

	if (hasSelector || hasRef) && norm.ScrollIntoView == nil {
		v := true
		norm.ScrollIntoView = &v
	}

	format := strings.ToLower(strings.TrimSpace(norm.Format))
	if format == "" {
		format = "png"
	} else if format == "jpg" {
		format = "jpeg"
	}
	if format != "png" && format != "jpeg" {
		return ScreenshotOptions{}, "", NewError(model.ErrValidation, fmt.Sprintf("unsupported screenshot format %q (expected png or jpeg)", opts.Format))
	}
	norm.Format = format

	if norm.Quality == 0 {
		norm.Quality = DefaultScreenshotQuality
	}
	if norm.Quality < 1 || norm.Quality > 100 {
		return ScreenshotOptions{}, "", NewError(model.ErrValidation, "screenshot quality must be between 1 and 100")
	}

	targetKind := "viewport"
	switch {
	case norm.FullPage:
		targetKind = "full_page"
	case hasSelector || hasRef:
		targetKind = "element"
	case hasClip:
		targetKind = "region"
	}
	return norm, targetKind, nil
}

// DecodeScreenshotDimensions validates encoded PNG/JPEG screenshot bytes and
// returns decoded width, height, normalized format, and MIME type.
func DecodeScreenshotDimensions(data []byte, fallbackFormat string) (width, height int, format, mimeType string, err error) {
	if len(data) == 0 {
		return 0, 0, "", "", NewError(model.ErrUnavailable, "screenshot image data is empty")
	}
	if len(data) > MaxScreenshotBytes {
		return 0, 0, "", "", NewError(model.ErrValidation, fmt.Sprintf("screenshot exceeds %d MiB limit", MaxScreenshotBytes/(1<<20)))
	}
	cfg, detected, decErr := image.DecodeConfig(bytes.NewReader(data))
	if decErr != nil {
		return 0, 0, "", "", NewError(model.ErrUnavailable, "failed to decode screenshot image: "+RedactError(decErr))
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, "", "", NewError(model.ErrUnavailable, "screenshot has invalid dimensions")
	}
	if cfg.Width > MaxScreenshotDimension || cfg.Height > MaxScreenshotDimension {
		return 0, 0, "", "", NewError(model.ErrValidation, fmt.Sprintf("screenshot dimensions %dx%d exceed %d px limit", cfg.Width, cfg.Height, MaxScreenshotDimension))
	}
	switch strings.ToLower(detected) {
	case "jpeg", "jpg":
		return cfg.Width, cfg.Height, "jpeg", "image/jpeg", nil
	case "png":
		return cfg.Width, cfg.Height, "png", "image/png", nil
	default:
		if strings.EqualFold(fallbackFormat, "jpeg") || strings.EqualFold(fallbackFormat, "jpg") {
			return cfg.Width, cfg.Height, "jpeg", "image/jpeg", nil
		}
		return cfg.Width, cfg.Height, "png", "image/png", nil
	}
}

// CaptureScreenshot captures a viewport, full-page, DOM element, or region
// screenshot from tabID (or the active tab when tabID is empty).
func (m *Manager) CaptureScreenshot(ctx context.Context, tabID string, opts ScreenshotOptions) (ScreenshotResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := m.requirePluginEnabled(); err != nil {
		return ScreenshotResult{}, err
	}
	targetID := strings.TrimSpace(tabID)
	if targetID == "" {
		targetID = m.ActiveTabID()
	}
	if targetID == "" {
		return ScreenshotResult{}, NewError(model.ErrValidation, "tabId is required (no active browser tab)")
	}

	norm, targetKind, err := NormalizeScreenshotOptions(opts)
	if err != nil {
		return ScreenshotResult{}, err
	}

	if IsExtensionPopupTabID(targetID) {
		popup, err := m.resolveAIExtensionPopup(ctx, targetID)
		if err != nil {
			return ScreenshotResult{}, err
		}
		if norm.Epoch != 0 && norm.Epoch != m.control.CurrentEpoch(targetID) {
			return ScreenshotResult{}, NewError(model.ErrConflict, "snapshot ref epoch is stale; capture a new snapshot")
		}
		be, err := m.ensureBackendInitialized(ctx)
		if err != nil {
			return ScreenshotResult{}, err
		}
		var res ScreenshotResult
		if cdp, endpoint, _ := m.resolveTabCDP(ctx, targetID); cdp != nil && endpoint != "" {
			csp, ok := cdp.(CDPScreenshotProvider)
			if !ok {
				return ScreenshotResult{}, NewError(ErrEngineUnsupported, fmt.Sprintf("%s CDP provider does not support screenshots", EngineDisplayName(EngineChromium)))
			}
			release := m.beginAICDP(targetID)
			defer release()
			res, err = csp.CaptureScreenshot(ctx, endpoint, targetID, norm)
		} else if sb, ok := be.(ScreenshotBackend); ok {
			res, err = sb.CaptureScreenshot(ctx, targetID, norm)
		} else {
			return ScreenshotResult{}, NewError(ErrEngineUnsupported, fmt.Sprintf("%s browser engine does not support screenshots", EngineDisplayName(EngineChromium)))
		}
		if err != nil {
			return ScreenshotResult{}, err
		}
		w, h, fmtName, mimeType, decErr := DecodeScreenshotDimensions(res.Data, norm.Format)
		if decErr != nil {
			return ScreenshotResult{}, decErr
		}
		res.TabID = targetID
		res.URL = RedactURL(firstNonEmpty(res.URL, popup.URL))
		res.Title = firstNonEmpty(res.Title, firstNonEmpty(popup.Title, popup.Name))
		if res.Engine == "" {
			res.Engine = EngineChromium
		}
		res.Format = fmtName
		res.MIMEType = mimeType
		res.Width = w
		res.Height = h
		res.Bytes = len(res.Data)
		res.TargetKind = targetKind
		if res.Selector == "" {
			res.Selector = norm.Selector
		}
		if res.Ref == "" {
			res.Ref = norm.Ref
		}
		if res.Clip == nil && norm.Clip != nil {
			cp := *norm.Clip
			res.Clip = &cp
		}
		if res.CapturedAt == "" {
			res.CapturedAt = time.Now().UTC().Format(time.RFC3339)
		}
		return res, nil
	}

	if err := m.checkTabFile(ctx, targetID); err != nil {
		return ScreenshotResult{}, err
	}
	if norm.Epoch != 0 && norm.Epoch != m.control.CurrentEpoch(targetID) {
		return ScreenshotResult{}, NewError(model.ErrConflict, "snapshot ref epoch is stale; capture a new snapshot")
	}

	if err := m.requireTabExists(targetID); err != nil {
		return ScreenshotResult{}, err
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return ScreenshotResult{}, err
	}
	tab, err := m.GetTab(targetID)
	if err != nil {
		return ScreenshotResult{}, err
	}

	var res ScreenshotResult
	if cdp, endpoint, _ := m.resolveTabCDP(ctx, targetID); cdp != nil && endpoint != "" {
		csp, ok := cdp.(CDPScreenshotProvider)
		if !ok {
			return ScreenshotResult{}, NewError(ErrEngineUnsupported, fmt.Sprintf("%s CDP provider does not support screenshots", EngineDisplayName(EngineChromium)))
		}
		if AgentBinding(ctx) {
			release := m.beginAICDP(targetID)
			defer release()
		} else {
			defer m.maybeDetachTabIfIdle(targetID)
		}
		res, err = csp.CaptureScreenshot(ctx, endpoint, targetID, norm)
	} else if sb, ok := be.(ScreenshotBackend); ok {
		res, err = sb.CaptureScreenshot(ctx, targetID, norm)
	} else {
		return ScreenshotResult{}, NewError(ErrEngineUnsupported, fmt.Sprintf("%s browser engine does not support screenshots", EngineDisplayName(EngineChromium)))
	}
	if err != nil {
		return ScreenshotResult{}, err
	}

	w, h, fmtName, mimeType, decErr := DecodeScreenshotDimensions(res.Data, norm.Format)
	if decErr != nil {
		return ScreenshotResult{}, decErr
	}

	res.TabID = targetID
	res.DocumentID = firstNonEmpty(res.DocumentID, tab.DocumentID)
	res.URL = RedactURL(firstNonEmpty(res.URL, tab.URL))
	res.Title = firstNonEmpty(res.Title, tab.Title)
	if res.Engine == "" {
		res.Engine = tab.Engine
	}
	res.Format = fmtName
	res.MIMEType = mimeType
	res.Width = w
	res.Height = h
	res.Bytes = len(res.Data)
	res.TargetKind = targetKind
	if res.Selector == "" {
		res.Selector = norm.Selector
	}
	if res.Ref == "" {
		res.Ref = norm.Ref
	}
	if res.Clip == nil && norm.Clip != nil {
		cp := *norm.Clip
		res.Clip = &cp
	}
	if res.CapturedAt == "" {
		res.CapturedAt = time.Now().UTC().Format(time.RFC3339)
	}
	return res, nil
}

// AgentCaptureScreenshot enforces AI browser access, validates options/epoch,
// follows the target tab live via SelectAgentTab, and captures a screenshot.
func (m *Manager) AgentCaptureScreenshot(ctx context.Context, tabID string, opts ScreenshotOptions) (ScreenshotResult, error) {
	if err := m.EnsureAIAccess(); err != nil {
		return ScreenshotResult{}, err
	}
	targetID := strings.TrimSpace(tabID)
	if targetID == "" {
		targetID = m.ActiveTabID()
	}
	if targetID == "" {
		return ScreenshotResult{}, NewError(model.ErrValidation, "tabId is required (no active browser tab)")
	}
	norm, _, err := NormalizeScreenshotOptions(opts)
	if err != nil {
		return ScreenshotResult{}, err
	}
	if IsExtensionPopupTabID(targetID) {
		if _, err := m.resolveAIExtensionPopup(ctx, targetID); err != nil {
			return ScreenshotResult{}, err
		}
		if norm.Epoch != 0 && norm.Epoch != m.control.CurrentEpoch(targetID) {
			return ScreenshotResult{}, NewError(model.ErrConflict, "snapshot ref epoch is stale; capture a new snapshot")
		}
		return m.CaptureScreenshot(WithAgentProject(ctx, agentProjectID(ctx)), targetID, norm)
	}
	if norm.Epoch != 0 && norm.Epoch != m.control.CurrentEpoch(targetID) {
		return ScreenshotResult{}, NewError(model.ErrConflict, "snapshot ref epoch is stale; capture a new snapshot")
	}
	if err := m.SelectAgentTab(ctx, targetID); err != nil {
		return ScreenshotResult{}, err
	}
	return m.CaptureScreenshot(WithAgentProject(ctx, agentProjectID(ctx)), targetID, norm)
}

// SaveScreenshotToVault atomically persists shot into assetsDir (using os.Root
// confinement and collision-safe unique sanitized naming) and returns the
// vault-relative path ("assets/<filename>") and filename.
func (m *Manager) SaveScreenshotToVault(ctx context.Context, assetsDir, filenameHint string, shot ScreenshotResult) (vaultPath, filename string, err error) {
	if ctx != nil && ctx.Err() != nil {
		return "", "", ctx.Err()
	}
	if len(shot.Data) == 0 {
		return "", "", NewError(model.ErrValidation, "screenshot data is empty")
	}
	if len(shot.Data) > MaxScreenshotBytes {
		return "", "", NewError(model.ErrValidation, fmt.Sprintf("screenshot exceeds %d MiB limit", MaxScreenshotBytes/(1<<20)))
	}
	resolvedDir := m.resolveDownloadAssetsDir(assetsDir)
	if resolvedDir == "" {
		return "", "", NewError(model.ErrUnavailable, "no vault is open; open a vault to save screenshots into assets/")
	}

	root, _, err := openDownloadAssetsRoot(resolvedDir)
	if err != nil {
		return "", "", err
	}
	defer root.Close()

	mimeType := strings.TrimSpace(shot.MIMEType)
	if mimeType == "" {
		if strings.EqualFold(shot.Format, "jpeg") || strings.EqualFold(shot.Format, "jpg") {
			mimeType = "image/jpeg"
		} else {
			mimeType = "image/png"
		}
	}

	baseHint := strings.TrimSpace(filenameHint)
	if baseHint == "" {
		switch {
		case strings.TrimSpace(shot.ElementLabel) != "":
			baseHint = "clip-" + strings.TrimSpace(shot.ElementLabel)
		case strings.TrimSpace(shot.Title) != "":
			baseHint = "screenshot-" + strings.TrimSpace(shot.Title)
		default:
			baseHint = fmt.Sprintf("browser-screenshot-%d", time.Now().UnixMilli())
		}
	}
	// Ensure the extension matches the actual encoded image MIME type.
	stem, ext := splitFilenameStemExt(SanitizeDownloadFilename(baseHint, mimeType))
	wantExt := extensionForMIME(mimeType)
	if wantExt != "" && ext != wantExt {
		ext = wantExt
	}
	sanitized := SanitizeDownloadFilename(stem+ext, mimeType)

	tempName := ".edzet-screenshot-" + uuid.NewString()
	tmpFile, err := root.OpenFile(tempName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", "", NewError(model.ErrUnavailable, "failed to create screenshot file in vault assets/")
	}
	committed := false
	defer func() {
		if !committed {
			_ = root.Remove(tempName)
		}
	}()

	if _, err := tmpFile.Write(shot.Data); err != nil {
		_ = tmpFile.Close()
		return "", "", NewError(model.ErrUnavailable, "failed writing screenshot file: "+RedactError(err))
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return "", "", NewError(model.ErrUnavailable, "failed syncing screenshot file")
	}
	if err := tmpFile.Close(); err != nil {
		return "", "", NewError(model.ErrUnavailable, "failed closing screenshot file")
	}

	finalName, err := commitTempFileUnique(root, tempName, sanitized)
	if err != nil {
		return "", "", NewError(model.ErrUnavailable, "failed saving screenshot in vault assets/: "+RedactError(err))
	}
	committed = true
	return vaultAssetDirPrefix(resolvedDir) + "/" + finalName, finalName, nil
}
