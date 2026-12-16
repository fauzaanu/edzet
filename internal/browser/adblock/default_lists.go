package adblock

import _ "embed"

// defaultFilterList contains Edzet's curated built-in ad, tracker, and cosmetic
// filter rules.
//
//go:embed lists/default.txt
var defaultFilterList string
