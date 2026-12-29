package browser

import (
	"fmt"
	"runtime"
	"slices"
	"strings"

	"edzet/internal/model"
)

// EngineID identifies a native browser rendering engine supported by Edzet.
type EngineID string

const (
	EngineChromium EngineID = "chromium"
	EngineWebKit   EngineID = "webkit"
	EngineWebView2 EngineID = "webview2"
)

// AgentSwitchPolicy controls how AI agents and compatibility banners may switch
// a tab's browser engine on multi-engine platforms.
type AgentSwitchPolicy string

const (
	AgentSwitchAutomatic AgentSwitchPolicy = "automatic"
	AgentSwitchAsk       AgentSwitchPolicy = "ask"
	AgentSwitchManual    AgentSwitchPolicy = "manual"
)

// EngineCapabilities reports structured feature support for a browser engine.
type EngineCapabilities struct {
	Snapshots         string `json:"snapshots"`         // "full" | "dom_js" | "none"
	Actions           string `json:"actions"`           // "full" | "dom_js" | "none"
	FrameAccess       string `json:"frameAccess"`       // "all_frames" | "same_origin" | "main_only"
	Annotations       string `json:"annotations"`       // "full" | "none"
	Filtering         string `json:"filtering"`         // "network_and_cosmetic" | "content_rules_and_cosmetic" | "cosmetic_only" | "none"
	BlockedCount      bool   `json:"blockedCount"`      // true when exact per-tab blocked request counts are reported
	Downloads         string `json:"downloads"`         // "full" | "none"
	Screenshots       string `json:"screenshots"`       // "full" | "viewport" | "none"
	FindInPage        string `json:"findInPage"`        // "full" | "basic" | "none"
	DevTools          string `json:"devtools"`          // "full" | "diagnostics_only" | "none"
	MediaCodecs       string `json:"mediaCodecs"`       // "open_codecs" | "system_codecs"
	ViewportEmulation string `json:"viewportEmulation"` // "full" | "bounds_and_ua" | "none"
}

// EngineInfo describes a platform-supported engine, its runtime readiness, and
// its capabilities and limitations.
type EngineInfo struct {
	ID                  EngineID           `json:"id"`
	DisplayName         string             `json:"displayName"`
	Installed           bool               `json:"installed"`
	Ready               bool               `json:"ready"`
	SystemManaged       bool               `json:"systemManaged"`
	IsDefault           bool               `json:"isDefault"`
	Version             string             `json:"version,omitempty"`
	State               EngineState        `json:"state"`
	Capabilities        EngineCapabilities `json:"capabilities"`
	Limitations         []string           `json:"limitations,omitempty"`
	UnavailableFeatures []string           `json:"unavailableFeatures,omitempty"`
}

// EnginesStatus is the aggregate engine registry and policy snapshot returned
// to desktop UI and MCP tools.
type EnginesStatus struct {
	Platform          string              `json:"platform"`
	DefaultEngine     EngineID            `json:"defaultEngine"`
	AgentSwitchPolicy AgentSwitchPolicy   `json:"agentSwitchPolicy"`
	Engines           []EngineInfo        `json:"engines"`
	SitePreferences   map[string]EngineID `json:"sitePreferences"`
}

// SupportedEnginesForPlatform returns the ordered list of browser engines
// supported on goos/goarch.
func SupportedEnginesForPlatform(goos, goarch string) []EngineID {
	switch goos + "/" + goarch {
	case "darwin/arm64", "darwin/amd64":
		return []EngineID{EngineChromium, EngineWebKit}
	case "windows/amd64", "windows/arm64":
		return []EngineID{EngineWebView2, EngineChromium}
	case "linux/amd64", "linux/arm64":
		return []EngineID{EngineChromium}
	default:
		return []EngineID{}
	}
}

// DefaultEngineForPlatform returns the initial default browser engine for goos/goarch.
func DefaultEngineForPlatform(goos, goarch string) EngineID {
	engines := SupportedEnginesForPlatform(goos, goarch)
	if len(engines) == 0 {
		return ""
	}
	return engines[0]
}

// CurrentSupportedEngines returns the supported browser engines for the current host.
func CurrentSupportedEngines() []EngineID {
	return SupportedEnginesForPlatform(runtime.GOOS, runtime.GOARCH)
}

// CurrentDefaultEngine returns the default browser engine for the current host.
func CurrentDefaultEngine() EngineID {
	return DefaultEngineForPlatform(runtime.GOOS, runtime.GOARCH)
}

// NormalizeEngineID trims and lowercases a raw engine identifier string.
func NormalizeEngineID(raw string) EngineID {
	return EngineID(strings.ToLower(strings.TrimSpace(raw)))
}

// IsValidEngineFor reports whether id is a supported engine on goos/goarch.
func IsValidEngineFor(id EngineID, goos, goarch string) bool {
	norm := NormalizeEngineID(string(id))
	if norm == "" {
		return false
	}
	return slices.Contains(SupportedEnginesForPlatform(goos, goarch), norm)
}

// IsValidEngineForPlatform reports whether id is supported on the current host.
func IsValidEngineForPlatform(id EngineID) bool {
	return IsValidEngineFor(id, runtime.GOOS, runtime.GOARCH)
}

// IsSystemManagedEngine reports whether the engine is provided by the OS rather
// than downloaded on demand by Edzet's Installer.
func IsSystemManagedEngine(id EngineID) bool {
	switch NormalizeEngineID(string(id)) {
	case EngineWebKit, EngineWebView2:
		return true
	default:
		return false
	}
}

// ValidateAgentSwitchPolicy validates and normalizes an AgentSwitchPolicy.
// Empty defaults to AgentSwitchAutomatic so the dismissible compatibility
// banner is available out of the box (never silently switching user tabs).
func ValidateAgentSwitchPolicy(policy AgentSwitchPolicy) (AgentSwitchPolicy, error) {
	norm := AgentSwitchPolicy(strings.ToLower(strings.TrimSpace(string(policy))))
	if norm == "" {
		return AgentSwitchAutomatic, nil
	}
	switch norm {
	case AgentSwitchAutomatic, AgentSwitchAsk, AgentSwitchManual:
		return norm, nil
	default:
		return "", NewError(model.ErrValidation, fmt.Sprintf("unsupported agent engine switch policy %q", policy))
	}
}

// EngineDisplayName returns the user-facing display label for id.
func EngineDisplayName(id EngineID) string {
	switch NormalizeEngineID(string(id)) {
	case EngineChromium:
		return "Chromium"
	case EngineWebKit:
		return "WebKit"
	case EngineWebView2:
		return "WebView2"
	default:
		return string(id)
	}
}

// CapabilitiesForEngine returns the structured capability matrix for id.
func CapabilitiesForEngine(id EngineID) EngineCapabilities {
	switch NormalizeEngineID(string(id)) {
	case EngineChromium:
		return EngineCapabilities{
			Snapshots:         "full",
			Actions:           "full",
			FrameAccess:       "all_frames",
			Annotations:       "full",
			Filtering:         "network_and_cosmetic",
			BlockedCount:      true,
			Downloads:         "full",
			Screenshots:       "full",
			FindInPage:        "full",
			DevTools:          "full",
			MediaCodecs:       "open_codecs",
			ViewportEmulation: "full",
		}
	case EngineWebKit:
		return EngineCapabilities{
			Snapshots:         "dom_js",
			Actions:           "dom_js",
			FrameAccess:       "same_origin",
			Annotations:       "full",
			Filtering:         "content_rules_and_cosmetic",
			BlockedCount:      false,
			Downloads:         "full",
			Screenshots:       "viewport",
			FindInPage:        "basic",
			DevTools:          "diagnostics_only",
			MediaCodecs:       "system_codecs",
			ViewportEmulation: "bounds_and_ua",
		}
	case EngineWebView2:
		return EngineCapabilities{
			Snapshots:         "full",
			Actions:           "full",
			FrameAccess:       "all_frames",
			Annotations:       "full",
			Filtering:         "network_and_cosmetic",
			BlockedCount:      true,
			Downloads:         "full",
			Screenshots:       "full",
			FindInPage:        "full",
			DevTools:          "full",
			MediaCodecs:       "system_codecs",
			ViewportEmulation: "full",
		}
	default:
		return EngineCapabilities{
			Snapshots:         "none",
			Actions:           "none",
			FrameAccess:       "main_only",
			Annotations:       "none",
			Filtering:         "none",
			BlockedCount:      false,
			Downloads:         "none",
			Screenshots:       "none",
			FindInPage:        "none",
			DevTools:          "none",
			MediaCodecs:       "open_codecs",
			ViewportEmulation: "none",
		}
	}
}

// LimitationsForEngine returns human- and agent-readable caveats for id.
func LimitationsForEngine(id EngineID) []string {
	switch NormalizeEngineID(string(id)) {
	case EngineChromium:
		return []string{
			"Uses open-source media codecs only (VP8/VP9/AV1/Opus); H.264, AAC, and HEVC video streams are unsupported on macOS.",
			"Uses its own separate cookie and site storage store.",
		}
	case EngineWebKit:
		return []string{
			"Cross-origin iframes are isolated and cannot be inspected or automated.",
			"Snapshots and actions use DOM/JS automation rather than full CDP accessibility and trusted input dispatch.",
			"Chrome DevTools Protocol (CDP) is unavailable; diagnostics are limited to sanitized page events.",
			"Per-tab ad-block request counters are unavailable (content rules execute natively in WebKit).",
			"Uses an isolated WebKit cookie and site storage store separate from Chromium and Edzet UI.",
		}
	case EngineWebView2:
		return []string{
			"Managed by the system Microsoft Edge WebView2 Runtime.",
		}
	default:
		return nil
	}
}

// UnavailableFeaturesForEngine returns machine-readable feature identifiers
// that are unavailable or degraded on id.
func UnavailableFeaturesForEngine(id EngineID) []string {
	switch NormalizeEngineID(string(id)) {
	case EngineChromium:
		return []string{
			"proprietary_media_codecs",
		}
	case EngineWebKit:
		return []string{
			"cdp_devtools",
			"cross_origin_frames",
			"adblock_blocked_count",
			"full_viewport_dpr_emulation",
		}
	case EngineWebView2:
		return nil
	default:
		return []string{"all"}
	}
}
