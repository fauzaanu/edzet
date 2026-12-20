package spreadsheets

import (
	"fmt"
	"regexp"
	"strings"
)

// CustomLibraryRecord is the exact registry request the user approved.
// Version is a pin or a label, not a guess at the resolved version.
type CustomLibraryRecord struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	PackageSpec string `json:"packageSpec"`
	Version     string `json:"version"`
	Source      string `json:"source"`
	ApprovedAt  string `json:"approvedAt"`
}

func (r CustomLibraryRecord) librarySpec(runtimeID string) LibrarySpec {
	return LibrarySpec{RuntimeID: runtimeID, ID: r.ID, Name: r.Name, PackageSpec: r.PackageSpec, Version: r.Version}
}

var (
	pythonName       = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]{0,62}[A-Za-z0-9])?$`)
	pythonClause     = regexp.MustCompile(`^(==|!=|>=|<=|>|<|~=)[A-Za-z0-9.*+-]+$`)
	pythonSeparators = regexp.MustCompile(`[._-]+`)
	cranName         = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9.]{1,63}$`)
)

// ValidateCustomLibrarySpec accepts a single distribution, never a pip
// argument list, URL, path, extras, environment marker or R expression.
// Keep the immediate feedback in customLibrary.ts in sync with these rules.
func ValidateCustomLibrarySpec(runtimeID, rawSpec string) (CustomLibraryRecord, error) {
	spec := strings.Trim(rawSpec, " ")
	switch runtimeID {
	case RuntimePython:
		invalid := func() (CustomLibraryRecord, error) {
			return CustomLibraryRecord{}, fmt.Errorf("%w: enter one PyPI package name with optional version constraints", ErrRuntimeValidation)
		}
		if len(spec) == 0 || len(spec) > 128 || strings.Contains(spec, "..") {
			return invalid()
		}
		name, version := spec, "custom"
		if i := strings.IndexAny(spec, "=!<>~"); i >= 0 {
			name = spec[:i]
			for clause := range strings.SplitSeq(spec[i:], ",") {
				if !pythonClause.MatchString(clause) {
					return invalid()
				}
				if pin, ok := strings.CutPrefix(clause, "=="); ok && !strings.Contains(pin, "*") {
					version = pin
				}
			}
		}
		if !pythonName.MatchString(name) {
			return invalid()
		}
		id := pythonSeparators.ReplaceAllString(strings.ToLower(name), "-")
		return CustomLibraryRecord{ID: id, Name: name, PackageSpec: spec, Version: version, Source: "pypi"}, nil
	case RuntimeR:
		if !cranName.MatchString(spec) || strings.HasSuffix(spec, ".") {
			return CustomLibraryRecord{}, fmt.Errorf("%w: enter one CRAN package name", ErrRuntimeValidation)
		}
		return CustomLibraryRecord{ID: spec, Name: spec, PackageSpec: spec, Version: "cran", Source: "cran"}, nil
	default:
		return CustomLibraryRecord{}, fmt.Errorf("%w: Built-in Go sandbox does not accept external libraries", ErrRuntimeValidation)
	}
}
