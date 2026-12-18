package spreadsheets

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"

	"edzet/internal/spreadsheets/geomaps"
)

// DefaultMapPreset is Edzet's built-in synthetic mixed Thaana/English island
// archipelago preset licensed under the repository license.
const DefaultMapPreset = "edzet-islands-v1"

// MapPresetInfo describes an embedded offline synthetic map fixture.
type MapPresetInfo struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Description    string `json:"description"`
	Source         string `json:"source"`
	License        string `json:"license"`
	DatasetVersion string `json:"datasetVersion"`
	Attribution    string `json:"attribution"`
	AssetHash      string `json:"assetHash"`
	FeatureCount   int    `json:"featureCount"`
}

type mapPreset struct {
	info MapPresetInfo
	data []byte
}

// Original synthetic fixtures under the Edzet repository license (AGPL-3.0-only).
// Coordinates are illustrative synthetic test geometry and do not represent
// surveyed political or maritime boundaries.
var builtinMapPresets = func() []mapPreset {
	rawPresets := []struct {
		info MapPresetInfo
		body string
	}{
		{
			info: MapPresetInfo{
				ID:             "edzet-islands-v1",
				Name:           "Synthetic Islands Archipelago",
				Description:    "Original synthetic mixed Thaana/English island archipelago with inner lagoon holes, sub-pixel tiny islands, duplicate display names with distinct leading-zero IDs, and antimeridian features.",
				Source:         "Edzet synthetic island archipelago fixture (not surveyed boundaries)",
				License:        "AGPL-3.0-only (Edzet repository license)",
				DatasetVersion: "1",
				Attribution:    "Edzet synthetic island archipelago fixture v1 · AGPL-3.0-only (not surveyed boundaries)",
				FeatureCount:   8,
			},
			body: `{"type":"FeatureCollection","features":[
{"type":"Feature","id":"001","properties":{"name":"ރަށް A"},"geometry":{"type":"MultiPolygon","coordinates":[[[[72,3],[73,3],[74,3],[74,5],[72,5],[72,3]],[[72.5,3.5],[72.5,4],[73,4],[73,3.5],[72.5,3.5]]],[[[73.1,5.1],[73.101,5.1],[73.101,5.101],[73.1,5.101],[73.1,5.1]]]]}},
{"type":"Feature","id":"002","properties":{"name":"ރަށް A"},"geometry":{"type":"Polygon","coordinates":[[[179,-2],[-179,-2],[-179,2],[179,2],[179,-2]]]}},
{"type":"Feature","id":"003","properties":{"name":"Harbour މާލެ"},"geometry":{"type":"Polygon","coordinates":[[[73.45,4.15],[73.55,4.15],[73.55,4.25],[73.45,4.25],[73.45,4.15]]]}},
{"type":"Feature","id":"004","properties":{"name":"އައްޑޫ South"},"geometry":{"type":"MultiPolygon","coordinates":[[[[73.05,-0.72],[73.22,-0.72],[73.22,-0.58],[73.05,-0.58],[73.05,-0.72]]],[[[73.25,-0.65],[73.2508,-0.65],[73.2508,-0.6492],[73.25,-0.6492],[73.25,-0.65]]]]}},
{"type":"Feature","id":"005","properties":{"name":"North Atoll"},"geometry":{"type":"Polygon","coordinates":[[[72.8,6.6],[73.1,6.6],[73.1,6.95],[72.8,6.95],[72.8,6.6]]]}},
{"type":"Feature","id":"006","properties":{"name":"Tiny Reef ކުޑަ"},"geometry":{"type":"Polygon","coordinates":[[[73.3,2.0],[73.301,2.0],[73.301,2.001],[73.3,2.001],[73.3,2.0]]]}},
{"type":"Feature","id":"007","properties":{"name":"East Outpost"},"geometry":{"type":"Polygon","coordinates":[[[176.5,1.0],[178.0,1.0],[178.0,2.5],[176.5,2.5],[176.5,1.0]]]}},
{"type":"Feature","id":"008","properties":{"name":"West Outpost"},"geometry":{"type":"Polygon","coordinates":[[[-178.0,1.0],[-176.5,1.0],[-176.5,2.5],[-178.0,2.5],[-178.0,1.0]]]}}
]}`,
		},
		{
			info: MapPresetInfo{
				ID:             "edzet-regions-v1",
				Name:           "Synthetic World Regions",
				Description:    "Original synthetic macro-region world fixture covering wide longitudes, high latitudes, and an antimeridian corridor for offline choropleth, marker, and trans-Pacific arc maps.",
				Source:         "Edzet synthetic world regions fixture (not surveyed boundaries)",
				License:        "AGPL-3.0-only (Edzet repository license)",
				DatasetVersion: "1",
				Attribution:    "Edzet synthetic world regions fixture v1 · AGPL-3.0-only (not surveyed boundaries)",
				FeatureCount:   8,
			},
			body: `{"type":"FeatureCollection","features":[
{"type":"Feature","id":"americas-north","properties":{"name":"North Americas"},"geometry":{"type":"Polygon","coordinates":[[[-135,15],[-55,15],[-55,62],[-135,62],[-135,15]]]}},
{"type":"Feature","id":"americas-south","properties":{"name":"South Americas"},"geometry":{"type":"Polygon","coordinates":[[[-82,-52],[-35,-52],[-35,12],[-82,12],[-82,-52]]]}},
{"type":"Feature","id":"europe-africa","properties":{"name":"Europe & Africa"},"geometry":{"type":"Polygon","coordinates":[[[-18,-35],[45,-35],[45,65],[-18,65],[-18,-35]]]}},
{"type":"Feature","id":"asia-central","properties":{"name":"Central & South Asia"},"geometry":{"type":"Polygon","coordinates":[[[50,5],[105,5],[105,58],[50,58],[50,5]]]}},
{"type":"Feature","id":"pacific-west","properties":{"name":"West Pacific"},"geometry":{"type":"Polygon","coordinates":[[[108,10],[152,10],[152,50],[108,50],[108,10]]]}},
{"type":"Feature","id":"oceania","properties":{"name":"Oceania"},"geometry":{"type":"Polygon","coordinates":[[[114,-44],[174,-44],[174,-8],[114,-8],[114,-44]]]}},
{"type":"Feature","id":"pacific-dateline","properties":{"name":"Dateline Corridor"},"geometry":{"type":"Polygon","coordinates":[[[172,12],[-152,12],[-152,32],[172,32],[172,12]]]}},
{"type":"Feature","id":"high-north","properties":{"name":"High North"},"geometry":{"type":"Polygon","coordinates":[[[-60,66],[90,66],[90,78],[-60,78],[-60,66]]]}}
]}`,
		},
	}
	out := make([]mapPreset, 0, len(rawPresets))
	for _, raw := range rawPresets {
		data := []byte(raw.body)
		sum := sha256.Sum256(data)
		info := raw.info
		info.AssetHash = hex.EncodeToString(sum[:])
		out = append(out, mapPreset{info: info, data: data})
	}
	return out
}()

// MapPresets returns metadata (including SHA-256 hashes and attribution) for
// all built-in offline synthetic map presets.
func MapPresets() []MapPresetInfo {
	out := make([]MapPresetInfo, len(builtinMapPresets))
	for i, p := range builtinMapPresets {
		out[i] = p.info
	}
	return out
}

func lookupMapPreset(id string) (mapPreset, bool) {
	idx := slices.IndexFunc(builtinMapPresets, func(p mapPreset) bool { return p.info.ID == id })
	if idx < 0 {
		return mapPreset{}, false
	}
	return builtinMapPresets[idx], true
}

func (p mapPreset) attribution() geomaps.Attribution {
	return geomaps.Attribution{
		Source:  p.info.Source,
		License: p.info.License,
		Version: p.info.DatasetVersion,
	}
}
