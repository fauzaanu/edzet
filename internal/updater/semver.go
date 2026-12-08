package updater

import (
	"cmp"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// semver is a strict MAJOR.MINOR.PATCH version with an optional prerelease.
// Build metadata is accepted and ignored.
type semver struct {
	core [3]uint64
	pre  []string
}

var semverPattern = regexp.MustCompile(`^v?(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)

func parseSemver(text string) (semver, error) {
	var v semver
	match := semverPattern.FindStringSubmatch(text)
	if match == nil {
		return v, fmt.Errorf("%q is not a semantic version", text)
	}
	for i := range v.core {
		number, err := strconv.ParseUint(match[i+1], 10, 64)
		if err != nil {
			return v, fmt.Errorf("%q is not a semantic version", text)
		}
		v.core[i] = number
	}
	if match[4] != "" {
		v.pre = strings.Split(match[4], ".")
		for _, id := range v.pre {
			if numeric(id) && len(id) > 1 && id[0] == '0' {
				return v, fmt.Errorf("%q is not a semantic version", text)
			}
		}
	}
	return v, nil
}

func numeric(id string) bool {
	return id != "" && strings.Trim(id, "0123456789") == ""
}

// compare orders versions by SemVer precedence: a prerelease sorts before its
// release, numeric identifiers before text ones.
func (v semver) compare(other semver) int {
	for i := range v.core {
		if c := cmp.Compare(v.core[i], other.core[i]); c != 0 {
			return c
		}
	}
	switch {
	case len(v.pre) == 0 && len(other.pre) == 0:
		return 0
	case len(v.pre) == 0:
		return 1
	case len(other.pre) == 0:
		return -1
	}
	for i := 0; i < min(len(v.pre), len(other.pre)); i++ {
		a, b := v.pre[i], other.pre[i]
		var c int
		switch {
		case numeric(a) && numeric(b):
			// No leading zeros, so a longer number is a larger one.
			c = cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
		case numeric(a):
			c = -1
		case numeric(b):
			c = 1
		default:
			c = strings.Compare(a, b)
		}
		if c != 0 {
			return c
		}
	}
	return cmp.Compare(len(v.pre), len(other.pre))
}

// Compare orders two version strings such as "v1.2.0" and "1.2.0-rc.1".
func Compare(a, b string) (int, error) {
	left, err := parseSemver(a)
	if err != nil {
		return 0, err
	}
	right, err := parseSemver(b)
	if err != nil {
		return 0, err
	}
	return left.compare(right), nil
}
