package browser

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	maxDiagnosticSummaryLen = 240
	maxTabDiagnostics       = 50
)

// DiagnosticKind categorizes corroborated page or engine compatibility failures.
type DiagnosticKind string

const (
	DiagMediaUnsupportedCodec DiagnosticKind = "media_unsupported_codec"
	DiagMediaDecodeError      DiagnosticKind = "media_decode_error"
	DiagEMEUnsupported        DiagnosticKind = "eme_unsupported"
	DiagWebGLUnavailable      DiagnosticKind = "webgl_unavailable"
	DiagRendererTerminated    DiagnosticKind = "renderer_terminated"
	DiagNavigationFailed      DiagnosticKind = "navigation_failed"
)

// DiagnosticEvent records a single sanitized compatibility or media diagnostic
// observed on a browser tab. It never carries cookies, credentials, query
// strings, or page text.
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
	SuggestedEngine   EngineID       `json:"suggestedEngine,omitempty"`
	OccurredAt        string         `json:"occurredAt"`
}

// CompatibilitySuggestion describes an actionable inline banner suggestion to
// switch a tab to a more compatible browser engine.
type CompatibilitySuggestion struct {
	Host            string         `json:"host"`
	IssueKind       DiagnosticKind `json:"issueKind"`
	Reason          string         `json:"reason"`
	CurrentEngine   EngineID       `json:"currentEngine"`
	SuggestedEngine EngineID       `json:"suggestedEngine"`
	OccurredAt      string         `json:"occurredAt"`
}

// DirtyFormState reports whether a tab appears to have unsaved user form edits
// or an active beforeunload handler without exposing any field values.
type DirtyFormState struct {
	Dirty           bool `json:"dirty"`
	FieldCount      int  `json:"fieldCount"`
	HasBeforeUnload bool `json:"hasBeforeUnload"`
}

// SwitchOptions configures a per-tab browser engine switch.
type SwitchOptions struct {
	FromAgent bool   `json:"fromAgent,omitempty"`
	RunID     string `json:"runId,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Force     bool   `json:"force,omitempty"`
	Remember  bool   `json:"remember,omitempty"`
}

// SwitchResult summarizes the outcome and resulting engine capabilities of a
// tab engine switch request.
type SwitchResult struct {
	Tab                 TabState           `json:"tab"`
	PreviousEngine      EngineID           `json:"previousEngine"`
	Engine              EngineID           `json:"engine"`
	Switched            bool               `json:"switched"`
	NeedsConfirmation   bool               `json:"needsConfirmation,omitempty"`
	DirtyForm           *DirtyFormState    `json:"dirtyForm,omitempty"`
	Capabilities        EngineCapabilities `json:"capabilities"`
	UnavailableFeatures []string           `json:"unavailableFeatures,omitempty"`
	Limitations         []string           `json:"limitations,omitempty"`
	Note                string             `json:"note,omitempty"`
}

// EngineSwitchApprovalRequest is emitted to the desktop UI when an AI agent
// requests an engine switch under the Ask-first policy.
type EngineSwitchApprovalRequest struct {
	RequestID     string   `json:"requestId"`
	TabID         string   `json:"tabId"`
	Host          string   `json:"host,omitempty"`
	CurrentEngine EngineID `json:"currentEngine"`
	TargetEngine  EngineID `json:"targetEngine"`
	Reason        string   `json:"reason,omitempty"`
	RunID         string   `json:"runId,omitempty"`
	CreatedAt     string   `json:"createdAt"`
}

// EngineSwitchApprovalDecision captures the user's response to an Ask-first
// engine switch approval request.
type EngineSwitchApprovalDecision struct {
	Approved bool `json:"approved"`
	Remember bool `json:"remember,omitempty"`
}

// TabDiagnostics is the sanitized diagnostic snapshot returned by
// Manager.GetTabDiagnostics and edzet_browser_diagnostics.
type TabDiagnostics struct {
	TabID               string            `json:"tabId"`
	Engine              EngineID          `json:"engine"`
	URL                 string            `json:"url"`
	Issues              []DiagnosticEvent `json:"issues"`
	SuggestedEngine     EngineID          `json:"suggestedEngine,omitempty"`
	SuggestionDismissed bool              `json:"suggestionDismissed,omitempty"`
	RememberedEngine    EngineID          `json:"rememberedEngine,omitempty"`
	HasDirtyForm        bool              `json:"hasDirtyForm"`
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
// codec commonly absent from open-source CEF builds (H.264, HEVC, AAC, AC-3).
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
	// Replace any embedded HTTP(S) URLs with scheme://host only (stripping
	// userinfo, signed paths, and query tokens).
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
	if out.SuggestedEngine != "" {
		out.SuggestedEngine = NormalizeEngineID(string(out.SuggestedEngine))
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
		// Check stack files for ffmpeg_demuxer / decoder hints combined with could_not_parse.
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

// SuggestedEngineForDiagnostic recommends an alternate engine from
// availableEngines when currentEngine cannot handle the diagnosed failure.
func SuggestedEngineForDiagnostic(currentEngine EngineID, ev DiagnosticEvent, availableEngines []EngineID) EngineID {
	cur := NormalizeEngineID(string(currentEngine))
	hasAvailable := func(candidate EngineID) bool {
		if candidate == "" || candidate == cur {
			return false
		}
		return slices.Contains(availableEngines, candidate)
	}

	switch ev.Kind {
	case DiagMediaUnsupportedCodec, DiagMediaDecodeError, DiagEMEUnsupported:
		if cur == EngineChromium && hasAvailable(EngineWebKit) {
			return EngineWebKit
		}
		if cur == EngineWebKit && hasAvailable(EngineChromium) {
			return EngineChromium
		}
	case DiagWebGLUnavailable:
		if cur == EngineChromium && hasAvailable(EngineWebKit) {
			return EngineWebKit
		}
		if cur == EngineWebKit && hasAvailable(EngineChromium) {
			return EngineChromium
		}
	case DiagRendererTerminated:
		if cur == EngineWebKit && hasAvailable(EngineChromium) {
			return EngineChromium
		}
		if cur == EngineChromium && hasAvailable(EngineWebKit) {
			return EngineWebKit
		}
	}
	return ""
}

// BuildCompatibilitySuggestion creates a user-facing CompatibilitySuggestion
// for the inline banner when a better alternate engine is available.
func BuildCompatibilitySuggestion(host string, currentEngine EngineID, ev DiagnosticEvent, availableEngines []EngineID) *CompatibilitySuggestion {
	suggested := ev.SuggestedEngine
	if suggested == "" || suggested == currentEngine || !slices.Contains(availableEngines, suggested) {
		suggested = SuggestedEngineForDiagnostic(currentEngine, ev, availableEngines)
	}
	if suggested == "" || suggested == currentEngine {
		return nil
	}
	reason := suggestionReason(currentEngine, suggested, ev)
	occurred := ev.OccurredAt
	if occurred == "" {
		occurred = time.Now().UTC().Format(time.RFC3339)
	}
	return &CompatibilitySuggestion{
		Host:            host,
		IssueKind:       ev.Kind,
		Reason:          SanitizeDiagnosticSummary(reason),
		CurrentEngine:   currentEngine,
		SuggestedEngine: suggested,
		OccurredAt:      occurred,
	}
}

func suggestionReason(currentEngine, suggested EngineID, ev DiagnosticEvent) string {
	targetName := EngineDisplayName(suggested)
	switch ev.Kind {
	case DiagMediaUnsupportedCodec:
		if currentEngine == EngineChromium && suggested == EngineWebKit {
			return "This page tried to play H.264/AAC or HEVC media, which Edzet's Chromium runtime does not include on macOS. Switch this tab to WebKit to play it."
		}
		return fmt.Sprintf("This page uses media codecs unsupported by %s. Switch this tab to %s to play it.", EngineDisplayName(currentEngine), targetName)
	case DiagMediaDecodeError:
		return fmt.Sprintf("Media playback failed to decode in %s. Switching this tab to %s may fix playback.", EngineDisplayName(currentEngine), targetName)
	case DiagEMEUnsupported:
		return fmt.Sprintf("Protected media playback (DRM/EME) is unavailable in %s. Switch this tab to %s to try system playback.", EngineDisplayName(currentEngine), targetName)
	case DiagWebGLUnavailable:
		return fmt.Sprintf("WebGL could not initialize in %s. Switch this tab to %s to try again.", EngineDisplayName(currentEngine), targetName)
	case DiagRendererTerminated:
		return fmt.Sprintf("The %s renderer stopped unexpectedly. Switch this tab to %s or reload.", EngineDisplayName(currentEngine), targetName)
	default:
		if ev.Summary != "" {
			return ev.Summary
		}
		return fmt.Sprintf("Compatibility issue detected in %s. Switch this tab to %s to try again.", EngineDisplayName(currentEngine), targetName)
	}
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
		return "Page compatibility issue detected."
	}
}

// DismissKey returns the session-scoped dismissal key for a compatibility banner.
func DismissKey(host string, kind DiagnosticKind, suggested EngineID) string {
	return fmt.Sprintf("%s|%s|%s", strings.ToLower(strings.TrimSpace(host)), kind, NormalizeEngineID(string(suggested)))
}
