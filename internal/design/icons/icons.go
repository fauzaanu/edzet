// Package icons provides an offline subset of Lucide in a 24-unit view box.
package icons

import (
	_ "embed"
	"encoding/json"
	"maps"
	"slices"
)

//go:embed icons.json
var catalog []byte
var paths map[string]string

func init() {
	if err := json.Unmarshal(catalog, &paths); err != nil {
		panic(err)
	}
}
func Lookup(name string) string { return paths[name] }
func JSON() string              { return string(catalog) }

func Names() []string { return slices.Sorted(maps.Keys(paths)) }
