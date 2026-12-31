package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"edzet/internal/model"
)

const (
	maxDiagnosticSummaryLen = 240
	maxTabDiagnostics       = 50
	dirtyFormProbeTimeout   = 500 * time.Millisecond
)

// DiagnosticKind categorizes corroborated page or media playback failures.
type DiagnosticKind string

const (
	DiagMediaUnsupportedCodec DiagnosticKind = "media_unsupported_codec"
	DiagMediaDecodeError      DiagnosticKind = "media_decode_error"
	DiagEMEUnsupported        DiagnosticKind = "eme_unsupported"
	DiagWebGLUnavailable      DiagnosticKind = "webgl_unavailable"
	DiagRendererTerminated    DiagnosticKind = "renderer_terminated"
	DiagNavigationFailed      DiagnosticKind = "navigation_failed"
)

// DiagnosticEvent records a single sanitized page or media diagnostic observed
// on a browser tab. It never carries cookies, credentials, query strings, or
// page text.
type DiagnosticEvent struct {
	ID                string         `json:"id"`
	Kind              DiagnosticKind `json:"kind"`
	Severity          string         `json:"severity"` // "warning" | "error"
	Summary           string         `json:"summary"`  // Redacted, <= 240 chars
	Codec             string         `json:"codec,omitempty"`
	MimeType          string         `json:"mimeType,omitempty"`
	MediaOrigin       string         `json:"mediaOrigin,omitempty"` // scheme://host only
	MediaErrorCode    int            `json:"mediaErrorCode,omitempty"`
	PipelineErrorType string         `json:"pipelineErrorType,omitempty"`
	UnsupportedCodecs []string       `json:"unsupportedCodecs,omitempty"`
	FailedMediaCount  int            `json:"failedMediaCount,omitempty"`
	PlayingMediaCount int            `json:"playingMediaCount,omitempty"`
	OccurredAt        string         `json:"occurredAt"`
}

// DirtyFormState reports whether a tab appears to have unsaved user form edits
// or an active beforeunload handler without exposing any field values.
type DirtyFormState struct {
	Dirty           bool `json:"dirty"`
	FieldCount      int  `json:"fieldCount"`
	HasBeforeUnload bool `json:"hasBeforeUnload"`
}

// TabDiagnostics is the sanitized diagnostic snapshot returned by
// Manager.GetTabDiagnostics and edzet_browser_diagnostics.
type TabDiagnostics struct {
	TabID        string            `json:"tabId"`
	Engine       EngineID          `json:"engine"`
	URL          string            `json:"url"`
	Issues       []DiagnosticEvent `json:"issues"`
	HasDirtyForm bool              `json:"hasDirtyForm"`
}

var (
	diagURLInTextRe      = regexp.MustCompile(`https?://[^\s"'<>()]+`)
	diagProprietaryRe    = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(avc1|avc3|h264|hvc1|hev1|hevc|mp4a|aac|ec-3|ac-3)(?:[^a-z0-9]|$)`)
	diagSafeCodecCharsRe = regexp.MustCompile(`[^A-Za-z0-9._/+;=",\-: ]+`)
)

// IsKnownDiagnosticKind reports whether kind is a supported DiagnosticKind.
func IsKnownDiagnosticKind(kind DiagnosticKind) bool {
	switch kind {
	case DiagMediaUnsupportedCodec,
		DiagMediaDecodeError,
		DiagEMEUnsupported,
		DiagWebGLUnavailable,
		DiagRendererTerminated,
		DiagNavigationFailed:
		return true
	default:
		return false
	}
}

// IsProprietaryCodecString reports whether raw mentions a proprietary media
// codec (H.264, HEVC, AAC, AC-3).
func IsProprietaryCodecString(raw string) bool {
	return diagProprietaryRe.MatchString(raw)
}

// SanitizeMediaOrigin reduces a raw media URL to scheme://host only, stripping
// credentials, path, query string, and fragment. Non-HTTP(S) URLs return "".
func SanitizeMediaOrigin(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return ""
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return ""
	}
	host := strings.ToLower(strings.TrimSpace(u.Host))
	if host == "" {
		return ""
	}
	return scheme + "://" + host
}

// SanitizeDiagnosticSummary strips URL credentials, paths/query strings,
// bearer tokens, cookies, and control characters, and caps the result at 240 bytes.
func SanitizeDiagnosticSummary(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	cleaned := diagURLInTextRe.ReplaceAllStringFunc(trimmed, func(match string) string {
		if origin := SanitizeMediaOrigin(match); origin != "" {
			return origin
		}
		return "[redacted-url]"
	})
	cleaned = RedactSecrets(cleaned)
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	return boundedText(cleaned, maxDiagnosticSummaryLen)
}

// SanitizeCodecToken strips unsafe characters and secrets from codec/MIME tokens.
func SanitizeCodecToken(raw string) string {
	trimmed := strings.TrimSpace(RedactSecrets(raw))
	if trimmed == "" {
		return ""
	}
	cleaned := diagSafeCodecCharsRe.ReplaceAllString(trimmed, "")
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	return boundedText(cleaned, 80)
}

// SanitizeDiagnosticEvent normalizes and redacts every field of ev so no
// credentials, query strings, cookies, or unbounded strings ever leave browser.
func SanitizeDiagnosticEvent(ev DiagnosticEvent) DiagnosticEvent {
	out := ev
	if strings.TrimSpace(out.ID) == "" {
		out.ID = "diag-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:10]
	} else {
		out.ID = boundedText(strings.TrimSpace(out.ID), 48)
	}
	out.Kind = DiagnosticKind(strings.ToLower(strings.TrimSpace(string(out.Kind))))
	switch strings.ToLower(strings.TrimSpace(out.Severity)) {
	case "warning", "error":
		out.Severity = strings.ToLower(strings.TrimSpace(out.Severity))
	default:
		out.Severity = "error"
	}
	out.Summary = SanitizeDiagnosticSummary(out.Summary)
	out.Codec = SanitizeCodecToken(out.Codec)
	out.MimeType = SanitizeCodecToken(out.MimeType)
	out.MediaOrigin = SanitizeMediaOrigin(out.MediaOrigin)
	out.PipelineErrorType = SanitizeCodecToken(out.PipelineErrorType)
	if len(out.UnsupportedCodecs) > 0 {
		dedup := make([]string, 0, min(len(out.UnsupportedCodecs), 8))
		for _, tok := range out.UnsupportedCodecs {
			clean := SanitizeCodecToken(tok)
			if clean == "" || slices.Contains(dedup, clean) {
				continue
			}
			dedup = append(dedup, clean)
			if len(dedup) >= 8 {
				break
			}
		}
		out.UnsupportedCodecs = dedup
	}
	if strings.TrimSpace(out.OccurredAt) == "" {
		out.OccurredAt = time.Now().UTC().Format(time.RFC3339)
	}
	return out
}

// ParseDiagnosticPayload parses and sanitizes a JSON payload posted by
// diagnostics.js. Unknown kinds (such as raw feature probes) are rejected.
func ParseDiagnosticPayload(raw string) (DiagnosticEvent, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 8192 {
		return DiagnosticEvent{}, false
	}
	var ev DiagnosticEvent
	if err := json.Unmarshal([]byte(trimmed), &ev); err != nil {
		return DiagnosticEvent{}, false
	}
	ev = SanitizeDiagnosticEvent(ev)
	if !IsKnownDiagnosticKind(ev.Kind) {
		return DiagnosticEvent{}, false
	}
	if ev.Summary == "" {
		ev.Summary = defaultSummaryForDiagnostic(ev.Kind)
	}
	return ev, true
}

// DiagnosticFromCDPMediaErrors converts a Chromium CDP Media.playerErrorsRaised
// error entry into a corroborated DiagnosticEvent when it represents an
// unsupported codec or decoder failure (codes 14/16 or demuxer unsupported).
func DiagnosticFromCDPMediaErrors(errorType string, code int, stackFiles []string, causeSummary string) (DiagnosticEvent, bool) {
	trimmedType := strings.TrimSpace(errorType)
	lowerType := strings.ToLower(trimmedType)
	lowerCause := strings.ToLower(causeSummary)

	isDemuxerUnsupported := code == 14 ||
		strings.Contains(lowerType, "demuxer_error_no_supported_streams") ||
		strings.Contains(lowerCause, "ffmpegdemuxer: no supported streams") ||
		strings.Contains(lowerCause, "no supported streams")
	isDecoderUnsupported := code == 16 ||
		strings.Contains(lowerType, "decoder_error_not_supported") ||
		(strings.Contains(lowerCause, "unsupported") && (strings.Contains(lowerCause, "decoder") || strings.Contains(lowerCause, "codec")))

	if !isDemuxerUnsupported && !isDecoderUnsupported {
		hasDemuxerStack := false
		for _, f := range stackFiles {
			lf := strings.ToLower(f)
			if strings.Contains(lf, "ffmpeg_demuxer") || strings.Contains(lf, "mp4_stream_parser") {
				hasDemuxerStack = true
				break
			}
		}
		if !(hasDemuxerStack && strings.Contains(lowerType, "demuxer_error_could_not_parse")) {
			return DiagnosticEvent{}, false
		}
		isDemuxerUnsupported = true
	}

	kind := DiagMediaUnsupportedCodec
	summary := "Media stream could not be demuxed because its codec is not supported by this browser engine."
	if !isDemuxerUnsupported && isDecoderUnsupported {
		kind = DiagMediaDecodeError
		summary = "Media decoder reported an unsupported codec or stream format."
	}
	if trimmedCause := SanitizeDiagnosticSummary(causeSummary); trimmedCause != "" {
		summary = trimmedCause
	}

	ev := DiagnosticEvent{
		Kind:              kind,
		Severity:          "error",
		Summary:           summary,
		MediaErrorCode:    4,
		PipelineErrorType: trimmedType,
		FailedMediaCount:  1,
	}
	if kind == DiagMediaDecodeError {
		ev.MediaErrorCode = 3
	}
	return SanitizeDiagnosticEvent(ev), true
}

func defaultSummaryForDiagnostic(kind DiagnosticKind) string {
	switch kind {
	case DiagMediaUnsupportedCodec:
		return "Media playback failed because the codec is unsupported."
	case DiagMediaDecodeError:
		return "Media playback failed with a decode error."
	case DiagEMEUnsupported:
		return "Encrypted media playback (DRM/EME) is unsupported."
	case DiagWebGLUnavailable:
		return "WebGL context creation failed."
	case DiagRendererTerminated:
		return "Browser renderer process terminated unexpectedly."
	case DiagNavigationFailed:
		return "Page navigation failed."
	default:
		return "Page diagnostic event detected."
	}
}

type tabRuntime struct {
	instanceToken   string
	diagnostics     []DiagnosticEvent
	pinModeActive   bool
	clipModeActive  bool
	hasAnnotations  bool
	overlayAttached bool
	aiCDPActive     bool
	aiCDPInFlight   int
	aiIdleTimer     *time.Timer
	aiIdleGen       uint64
}

func newTabRuntime(instanceToken string) *tabRuntime {
	return &tabRuntime{
		instanceToken: instanceToken,
	}
}

func (r *tabRuntime) stopAIIdleTimer() {
	if r == nil {
		return
	}
	if r.aiIdleTimer != nil {
		r.aiIdleTimer.Stop()
		r.aiIdleTimer = nil
	}
	r.aiIdleGen++
}

func (r *tabRuntime) recordDiagnostic(ev DiagnosticEvent) {
	if len(r.diagnostics) >= maxTabDiagnostics {
		copy(r.diagnostics, r.diagnostics[1:])
		r.diagnostics[len(r.diagnostics)-1] = ev
		return
	}
	r.diagnostics = append(r.diagnostics, ev)
}

func metaMatches(meta *tabRuntime, instanceToken string) bool {
	if meta == nil {
		return false
	}
	if instanceToken != "" && meta.instanceToken != "" && instanceToken != meta.instanceToken {
		return false
	}
	return true
}

// GetTabDiagnostics returns the sanitized diagnostic history and dirty-form
// status for tabID (or the active tab when tabID is empty). During normal human
// browsing it never eagerly attaches a CDP debugger; CDP diagnostics and
// dirty-form probes run only when CDP is already attached or when invoked via
// AgentGetTabDiagnostics.
func (m *Manager) GetTabDiagnostics(ctx context.Context, tabID string) (TabDiagnostics, error) {
	return m.getTabDiagnostics(ctx, tabID, false)
}

// AgentGetTabDiagnostics attaches CDP on demand (when not on a sensitive auth
// origin), enables diagnostics for the active AI session, probes dirty-form
// state, and arms the AI CDP idle detach timer.
func (m *Manager) AgentGetTabDiagnostics(ctx context.Context, tabID string) (TabDiagnostics, error) {
	if err := m.SelectAgentTab(ctx, tabID); err != nil {
		return TabDiagnostics{}, err
	}
	targetID := strings.TrimSpace(tabID)
	if targetID == "" {
		targetID = m.ActiveTabID()
	}
	if targetID == "" {
		return TabDiagnostics{}, NewError(model.ErrNotFound, "no active browser tab")
	}
	tab, err := m.GetTab(targetID)
	if err != nil {
		return TabDiagnostics{}, err
	}
	if !IsSensitiveAuthURL(tab.URL) {
		release := m.beginAICDP(targetID)
		defer release()
		if _, err := m.ensureBackendInitialized(ctx); err == nil {
			if cdp, endpoint, _ := m.resolveTabCDP(ctx, targetID); cdp != nil && endpoint != "" {
				if cdpDiag, ok := cdp.(CDPDiagnosticsProvider); ok {
					_ = cdpDiag.EnsureDiagnostics(ctx, endpoint, targetID)
				}
			}
		}
		return m.getTabDiagnostics(ctx, targetID, true)
	}
	return m.getTabDiagnostics(ctx, targetID, false)
}

func (m *Manager) getTabDiagnostics(ctx context.Context, tabID string, allowCDPAttach bool) (TabDiagnostics, error) {
	if err := m.requirePluginEnabled(); err != nil {
		return TabDiagnostics{}, err
	}
	targetID := strings.TrimSpace(tabID)
	if targetID == "" {
		targetID = m.ActiveTabID()
	}
	if targetID == "" {
		return TabDiagnostics{}, NewError(model.ErrNotFound, "no active browser tab")
	}

	m.mu.RLock()
	tab, ok := m.tabs[targetID]
	if !ok {
		m.mu.RUnlock()
		return TabDiagnostics{}, NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", targetID))
	}
	meta := m.tabMeta[targetID]
	tabEngine := tab.Engine
	tabURL := tab.URL
	var issues []DiagnosticEvent
	if meta != nil {
		issues = make([]DiagnosticEvent, len(meta.diagnostics))
		copy(issues, meta.diagnostics)
	} else {
		issues = []DiagnosticEvent{}
	}
	m.mu.RUnlock()

	dirty, _ := m.probeDirtyForm(ctx, targetID, allowCDPAttach && !IsSensitiveAuthURL(tabURL))

	return TabDiagnostics{
		TabID:        targetID,
		Engine:       tabEngine,
		URL:          RedactURL(tabURL),
		Issues:       issues,
		HasDirtyForm: dirty.Dirty,
	}, nil
}

func (m *Manager) probeDirtyForm(ctx context.Context, tabID string, allowCDPAttach bool) (DirtyFormState, error) {
	m.mu.RLock()
	be := m.backend
	ready := m.backendReady
	m.mu.RUnlock()
	if be == nil || !ready {
		return DirtyFormState{}, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx, cancel := context.WithTimeout(ctx, dirtyFormProbeTimeout)
	defer cancel()

	if dfp, ok := be.(DirtyFormProbeBackend); ok {
		st, err := dfp.CheckDirtyForm(probeCtx, tabID)
		if err == nil {
			return st, nil
		}
	}
	if !allowCDPAttach && !m.isTabCDPAttached(tabID) {
		return DirtyFormState{}, nil
	}
	if cdp, endpoint, _ := m.resolveTabCDP(probeCtx, tabID); cdp != nil && endpoint != "" {
		if cdpDirty, ok := cdp.(CDPDirtyFormProvider); ok {
			st, err := cdpDirty.CheckDirtyForm(probeCtx, endpoint, tabID)
			if err == nil {
				return st, nil
			}
		}
	}
	return DirtyFormState{}, nil
}

func (m *Manager) handleDiagnosticEvent(tabID, instanceToken string, ev DiagnosticEvent) {
	if strings.TrimSpace(tabID) == "" {
		return
	}
	sanitized := SanitizeDiagnosticEvent(ev)
	if !IsKnownDiagnosticKind(sanitized.Kind) {
		return
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	meta := m.tabMeta[tabID]
	if _, ok := m.tabs[tabID]; !ok || !metaMatches(meta, instanceToken) {
		m.mu.Unlock()
		return
	}
	meta.recordDiagnostic(sanitized)
	onDiag := m.onDiagnostic
	m.mu.Unlock()

	if onDiag != nil {
		onDiag(tabID, sanitized)
	}
}
