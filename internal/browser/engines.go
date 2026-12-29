package browser

import "strings"

// EngineID identifies the browser rendering engine used by Edzet.
type EngineID string

const (
	EngineChromium EngineID = "chromium"

	// DefaultChromiumVersion is the baseline Chromium version advertised in
	// fallback HTTP download User-Agents and CDP client hints.
	DefaultChromiumVersion = "156.0.8078.149"
)

// EngineCapabilities reports structured feature support for the browser engine.
type EngineCapabilities struct {
	Snapshots         string `json:"snapshots"`
	Actions           string `json:"actions"`
	FrameAccess       string `json:"frameAccess"`
	Annotations       string `json:"annotations"`
	Filtering         string `json:"filtering"`
	BlockedCount      bool   `json:"blockedCount"`
	Downloads         string `json:"downloads"`
	Screenshots       string `json:"screenshots"`
	FindInPage        string `json:"findInPage"`
	DevTools          string `json:"devtools"`
	MediaCodecs       string `json:"mediaCodecs"`
	ViewportEmulation string `json:"viewportEmulation"`
}

// SupportedEnginesForPlatform returns the built-in browser engine supported on
// every platform (Electron's embedded Chromium).
func SupportedEnginesForPlatform(_, _ string) []EngineID {
	return []EngineID{EngineChromium}
}

// DefaultEngineForPlatform returns the default browser engine (Chromium).
func DefaultEngineForPlatform(_, _ string) EngineID {
	return EngineChromium
}

// CurrentSupportedEngines returns the supported browser engines for the current host.
func CurrentSupportedEngines() []EngineID {
	return []EngineID{EngineChromium}
}

// CurrentDefaultEngine returns the default browser engine for the current host.
func CurrentDefaultEngine() EngineID {
	return EngineChromium
}

// NormalizeEngineID trims and lowercases a raw engine identifier string.
func NormalizeEngineID(raw string) EngineID {
	return EngineID(strings.ToLower(strings.TrimSpace(raw)))
}

// IsValidEngineFor reports whether id is supported on the given platform.
func IsValidEngineFor(id EngineID, _, _ string) bool {
	return NormalizeEngineID(string(id)) == EngineChromium
}

// IsValidEngineForPlatform reports whether id is supported on the current host.
func IsValidEngineForPlatform(id EngineID) bool {
	return NormalizeEngineID(string(id)) == EngineChromium
}

// IsSystemManagedEngine reports whether the engine is bundled/managed by the
// host runtime (always true for Electron's embedded Chromium).
func IsSystemManagedEngine(id EngineID) bool {
	return NormalizeEngineID(string(id)) == EngineChromium
}

// EngineDisplayName returns the user-facing display label for id.
func EngineDisplayName(id EngineID) string {
	if NormalizeEngineID(string(id)) == EngineChromium {
		return "Chromium"
	}
	return string(id)
}

// CapabilitiesForEngine returns the structured capability matrix for id.
func CapabilitiesForEngine(id EngineID) EngineCapabilities {
	if NormalizeEngineID(string(id)) == EngineChromium {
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
	}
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
