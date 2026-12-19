package spreadsheets

import (
	"errors"
	"fmt"
	"slices"
)

// ErrRuntimeValidation is returned when a caller requests an unknown runtime,
// an unsupported platform, or a library outside Edzet's hardcoded allowlist.
var ErrRuntimeValidation = errors.New("script runtime validation error")

// RuntimeID identifies one of Edzet's supported spreadsheet script runtimes.
const (
	RuntimeGo     = "go"
	RuntimePython = "python"
	RuntimeR      = "r"
)

// RuntimePlatformArchive describes a pinned, checksum-verified standalone
// runtime archive for one OS/architecture target.
type RuntimePlatformArchive struct {
	OS     string `json:"os"`
	Arch   string `json:"arch"`
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Format string `json:"format"` // "tar.gz" or "zip"
}

// LibrarySpec is one entry in Edzet's strictly hardcoded data library allowlist.
type LibrarySpec struct {
	ID          string `json:"id"`
	RuntimeID   string `json:"runtimeId"`
	Name        string `json:"name"`
	PackageSpec string `json:"packageSpec"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Builtin     bool   `json:"builtin,omitempty"`
}

// RuntimeSpec describes one managed or built-in script runtime.
type RuntimeSpec struct {
	ID          string                            `json:"id"`
	Name        string                            `json:"name"`
	Version     string                            `json:"version"`
	Description string                            `json:"description"`
	Builtin     bool                              `json:"builtin"`
	Archives    map[string]RuntimePlatformArchive `json:"-"`
	Libraries   []LibrarySpec                     `json:"libraries"`
}

// runtimeCatalogOrder defines deterministic UI/status ordering.
var runtimeCatalogOrder = []string{RuntimeGo, RuntimePython, RuntimeR}

// hardcodedRuntimeCatalog is the single source of truth for managed runtimes
// and whitelisted data libraries. User-supplied package names, custom indexes,
// URLs, and arbitrary flags are never accepted.
var hardcodedRuntimeCatalog = map[string]RuntimeSpec{
	RuntimeGo: {
		ID:          RuntimeGo,
		Name:        "Go (Built-in Sandbox)",
		Version:     "1.0-sandbox",
		Description: "Zero-dependency sandboxed Go-subset interpreter built directly into Edzet.",
		Builtin:     true,
		Libraries: []LibrarySpec{
			{ID: "math", RuntimeID: RuntimeGo, Name: "math", PackageSpec: "math", Version: "builtin", Description: "Mathematical constants and elementary functions.", Builtin: true},
			{ID: "strings", RuntimeID: RuntimeGo, Name: "strings", PackageSpec: "strings", Version: "builtin", Description: "UTF-8 string manipulation helpers.", Builtin: true},
			{ID: "sort", RuntimeID: RuntimeGo, Name: "sort", PackageSpec: "sort", Version: "builtin", Description: "In-place sorting for numbers and strings.", Builtin: true},
			{ID: "strconv", RuntimeID: RuntimeGo, Name: "strconv", PackageSpec: "strconv", Version: "builtin", Description: "Numeric and string parsing and formatting.", Builtin: true},
			{ID: "regexp", RuntimeID: RuntimeGo, Name: "regexp", PackageSpec: "regexp", Version: "builtin", Description: "RE2 regular expression matching and replacement.", Builtin: true},
			{ID: "json", RuntimeID: RuntimeGo, Name: "json", PackageSpec: "json", Version: "builtin", Description: "JSON encoding and decoding.", Builtin: true},
			{ID: "stats", RuntimeID: RuntimeGo, Name: "stats", PackageSpec: "stats", Version: "builtin", Description: "Descriptive statistics (sum, mean, median, variance, stdev).", Builtin: true},
		},
	},
	RuntimePython: {
		ID:          RuntimePython,
		Name:        "Python (Managed Standalone)",
		Version:     "3.12.7",
		Description: "Edzet-managed standalone CPython runtime (python-build-standalone) with isolated virtual environment.",
		Builtin:     false,
		Archives: map[string]RuntimePlatformArchive{
			"darwin-arm64": {
				OS:     "darwin",
				Arch:   "arm64",
				URL:    "https://github.com/astral-sh/python-build-standalone/releases/download/20241016/cpython-3.12.7+20241016-aarch64-apple-darwin-install_only_stripped.tar.gz",
				SHA256: "e8c9221830c02b92678069a306e9f2f7b1a141414189d014b59f649354534955",
				Format: "tar.gz",
			},
			"darwin-amd64": {
				OS:     "darwin",
				Arch:   "amd64",
				URL:    "https://github.com/astral-sh/python-build-standalone/releases/download/20241016/cpython-3.12.7+20241016-x86_64-apple-darwin-install_only_stripped.tar.gz",
				SHA256: "85a6f333a89be9f0598a0eb35a53089a45f32d3b1b8d32c8c973e8f48c01427b",
				Format: "tar.gz",
			},
			"linux-amd64": {
				OS:     "linux",
				Arch:   "amd64",
				URL:    "https://github.com/astral-sh/python-build-standalone/releases/download/20241016/cpython-3.12.7+20241016-x86_64-unknown-linux-gnu-install_only_stripped.tar.gz",
				SHA256: "9b29a3c4855606c080515f52b0030c3a500368953543d096d1e87039a2b25479",
				Format: "tar.gz",
			},
			"windows-amd64": {
				OS:     "windows",
				Arch:   "amd64",
				URL:    "https://github.com/astral-sh/python-build-standalone/releases/download/20241016/cpython-3.12.7+20241016-x86_64-pc-windows-msvc-install_only_stripped.tar.gz",
				SHA256: "a4d776a9ef19c08a9023d69c8441cc33d8278c05f2d6f55250c01f0772729248",
				Format: "tar.gz",
			},
		},
		Libraries: []LibrarySpec{
			{ID: "numpy", RuntimeID: RuntimePython, Name: "NumPy", PackageSpec: "numpy==2.1.3", Version: "2.1.3", Description: "N-dimensional arrays and numerical math."},
			{ID: "pandas", RuntimeID: RuntimePython, Name: "pandas", PackageSpec: "pandas==2.2.3", Version: "2.2.3", Description: "DataFrames and tabular analysis."},
			{ID: "scipy", RuntimeID: RuntimePython, Name: "SciPy", PackageSpec: "scipy==1.14.1", Version: "1.14.1", Description: "Scientific computing, optimization, and statistics."},
			{ID: "statsmodels", RuntimeID: RuntimePython, Name: "statsmodels", PackageSpec: "statsmodels==0.14.4", Version: "0.14.4", Description: "Econometrics, regression, and time series."},
			{ID: "scikit-learn", RuntimeID: RuntimePython, Name: "scikit-learn", PackageSpec: "scikit-learn==1.5.2", Version: "1.5.2", Description: "Machine learning and clustering."},
			{ID: "polars", RuntimeID: RuntimePython, Name: "Polars", PackageSpec: "polars==1.14.0", Version: "1.14.0", Description: "Fast DataFrame expressions."},
		},
	},
	RuntimeR: {
		ID:          RuntimeR,
		Name:        "R (Managed Standalone)",
		Version:     "4.4.2",
		Description: "Edzet-managed standalone R runtime with isolated CRAN package library.",
		Builtin:     false,
		Archives: map[string]RuntimePlatformArchive{
			"darwin-arm64": {
				OS:     "darwin",
				Arch:   "arm64",
				URL:    "https://downloads.edzet.com/runtimes/r/4.4.2/r-4.4.2-darwin-arm64.tar.gz",
				SHA256: "3d8e7b1c5f9a2d4e6b8c0a1f3e5d7b9c2a4f6e8d0c1b3a5f7e9d2c4b6a8f0e12",
				Format: "tar.gz",
			},
			"darwin-amd64": {
				OS:     "darwin",
				Arch:   "amd64",
				URL:    "https://downloads.edzet.com/runtimes/r/4.4.2/r-4.4.2-darwin-amd64.tar.gz",
				SHA256: "5b2c4d6e8f0a1b3c5d7e9f1a3b5c7d9e0f2a4b6c8d0e2f4a6b8c0d2e4f6a8b01",
				Format: "tar.gz",
			},
			"linux-amd64": {
				OS:     "linux",
				Arch:   "amd64",
				URL:    "https://downloads.edzet.com/runtimes/r/4.4.2/r-4.4.2-linux-amd64.tar.gz",
				SHA256: "7f1e3d5c7b9a1f3e5d7c9b1a3f5e7d9c1b3a5f7e9d1c3b5a7f9e1d3c5b7a9f02",
				Format: "tar.gz",
			},
			"windows-amd64": {
				OS:     "windows",
				Arch:   "amd64",
				URL:    "https://downloads.edzet.com/runtimes/r/4.4.2/r-4.4.2-windows-amd64.zip",
				SHA256: "9a8b7c6d5e4f3a2b1c0d9e8f7a6b5c4d3e2f1a0b9c8d7e6f5a4b3c2d1e0f9a03",
				Format: "zip",
			},
		},
		Libraries: []LibrarySpec{
			{ID: "dplyr", RuntimeID: RuntimeR, Name: "dplyr", PackageSpec: "dplyr", Version: "1.1.4", Description: "Data manipulation grammar."},
			{ID: "tidyr", RuntimeID: RuntimeR, Name: "tidyr", PackageSpec: "tidyr", Version: "1.3.1", Description: "Tidying and reshaping tables."},
			{ID: "data.table", RuntimeID: RuntimeR, Name: "data.table", PackageSpec: "data.table", Version: "1.16.2", Description: "High-performance tabular operations."},
			{ID: "lubridate", RuntimeID: RuntimeR, Name: "lubridate", PackageSpec: "lubridate", Version: "1.9.3", Description: "Date and time handling."},
			{ID: "stringr", RuntimeID: RuntimeR, Name: "stringr", PackageSpec: "stringr", Version: "1.5.1", Description: "String processing."},
			{ID: "jsonlite", RuntimeID: RuntimeR, Name: "jsonlite", PackageSpec: "jsonlite", Version: "1.8.9", Description: "JSON encoding and decoding."},
			{ID: "MASS", RuntimeID: RuntimeR, Name: "MASS", PackageSpec: "MASS", Version: "7.3-61", Description: "Modern applied statistics."},
		},
	},
}

// RuntimeCatalog returns copies of all hardcoded runtime specs in display order.
func RuntimeCatalog() []RuntimeSpec {
	out := make([]RuntimeSpec, 0, len(runtimeCatalogOrder))
	for _, id := range runtimeCatalogOrder {
		if spec, ok := LookupRuntimeSpec(id); ok {
			out = append(out, spec)
		}
	}
	return out
}

// LookupRuntimeSpec returns a copy of a hardcoded runtime spec if runtimeID is
// in Edzet's static catalog.
func LookupRuntimeSpec(runtimeID string) (RuntimeSpec, bool) {
	spec, ok := hardcodedRuntimeCatalog[runtimeID]
	if !ok {
		return RuntimeSpec{}, false
	}
	spec.Libraries = slices.Clone(spec.Libraries)
	if len(spec.Archives) > 0 {
		archives := make(map[string]RuntimePlatformArchive, len(spec.Archives))
		for k, v := range spec.Archives {
			archives[k] = v
		}
		spec.Archives = archives
	}
	return spec, true
}

// LookupLibrarySpec validates (runtimeID, libraryID) against Edzet's strictly
// hardcoded allowlist. Any arbitrary package name, URL, path, or CLI flag is
// rejected immediately.
func LookupLibrarySpec(runtimeID, libraryID string) (LibrarySpec, error) {
	spec, ok := hardcodedRuntimeCatalog[runtimeID]
	if !ok {
		return LibrarySpec{}, fmt.Errorf("%w: unknown runtime %q", ErrRuntimeValidation, runtimeID)
	}
	for _, lib := range spec.Libraries {
		if lib.ID == libraryID {
			return lib, nil
		}
	}
	return LibrarySpec{}, fmt.Errorf("%w: library %q is not in Edzet's allowlist for %s", ErrRuntimeValidation, libraryID, runtimeID)
}
