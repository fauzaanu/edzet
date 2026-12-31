package recorder

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"time"
)

const (
	defaultStaticDetectMinMs int64   = 1200
	defaultStaticDetectNoise float64 = 0.0006
	defaultStaticDetectFPS   int     = 4
	defaultStaticDetectWidth int     = 640
	staticDetectCacheVersion int     = 2
	staticDetectTimeout              = 25 * time.Second
)

type staticSpansCache struct {
	Version       int          `json:"version,omitempty"`
	RawSize       int64        `json:"rawSize"`
	RawModTimeNs  int64        `json:"rawModTimeNs"`
	MinDurationMs int64        `json:"minDurationMs"`
	Noise         float64      `json:"noise"`
	Spans         []StaticSpan `json:"spans"`
}

var (
	reFreezeStart = regexp.MustCompile(`lavfi\.freezedetect\.freeze_start:\s*([0-9]+(?:\.[0-9]+)?)`)
	reFreezeEnd   = regexp.MustCompile(`lavfi\.freezedetect\.freeze_end:\s*([0-9]+(?:\.[0-9]+)?)`)
)

// ParseFreezeDetectOutput parses ffmpeg freezedetect stderr lines into sorted,
// merged StaticSpan intervals in milliseconds.
func ParseFreezeDetectOutput(stderr string, durationMs int64, minDurationMs int64) []StaticSpan {
	if minDurationMs < 0 {
		minDurationMs = 0
	}
	spans := make([]StaticSpan, 0)
	var openStart int64 = -1

	lines := bytes.Split([]byte(stderr), []byte{'\n'})
	for _, rawLine := range lines {
		line := string(rawLine)
		if m := reFreezeStart.FindStringSubmatch(line); len(m) == 2 {
			if sec, err := strconv.ParseFloat(m[1], 64); err == nil && !math.IsNaN(sec) && !math.IsInf(sec, 0) {
				openStart = int64(math.Round(sec * 1000.0))
			}
			continue
		}
		if m := reFreezeEnd.FindStringSubmatch(line); len(m) == 2 {
			if sec, err := strconv.ParseFloat(m[1], 64); err == nil && !math.IsNaN(sec) && !math.IsInf(sec, 0) {
				endMs := int64(math.Round(sec * 1000.0))
				if openStart >= 0 && endMs > openStart {
					spans = append(spans, StaticSpan{StartMs: openStart, EndMs: endMs})
				}
				openStart = -1
			}
		}
	}
	// If the video ended while still frozen, close at durationMs.
	if openStart >= 0 && durationMs > openStart {
		spans = append(spans, StaticSpan{StartMs: openStart, EndMs: durationMs})
	}

	return normalizeStaticSpans(spans, durationMs, minDurationMs)
}

func normalizeStaticSpans(spans []StaticSpan, durationMs int64, minDurationMs int64) []StaticSpan {
	if len(spans) == 0 {
		return []StaticSpan{}
	}
	cleaned := make([]StaticSpan, 0, len(spans))
	for _, sp := range spans {
		s := sp.StartMs
		e := sp.EndMs
		if s < 0 {
			s = 0
		}
		if durationMs > 0 {
			if s > durationMs {
				continue
			}
			if e > durationMs {
				e = durationMs
			}
		}
		if e > s {
			cleaned = append(cleaned, StaticSpan{StartMs: s, EndMs: e})
		}
	}
	if len(cleaned) == 0 {
		return []StaticSpan{}
	}
	sort.Slice(cleaned, func(i, j int) bool {
		if cleaned[i].StartMs != cleaned[j].StartMs {
			return cleaned[i].StartMs < cleaned[j].StartMs
		}
		return cleaned[i].EndMs < cleaned[j].EndMs
	})
	merged := make([]StaticSpan, 0, len(cleaned))
	for _, sp := range cleaned {
		if len(merged) == 0 {
			merged = append(merged, sp)
			continue
		}
		last := &merged[len(merged)-1]
		if sp.StartMs <= last.EndMs+100 {
			if sp.EndMs > last.EndMs {
				last.EndMs = sp.EndMs
			}
		} else {
			merged = append(merged, sp)
		}
	}
	out := make([]StaticSpan, 0, len(merged))
	for _, sp := range merged {
		if sp.EndMs-sp.StartMs >= minDurationMs {
			out = append(out, sp)
		}
	}
	return out
}

// DetectStaticSpansFromFile runs a calibrated ffmpeg freezedetect pass
// (4 fps, 640px wide, noise=0.0006) to locate genuinely static/frozen intervals
// in rawPath without washing out localized desktop UI typing or cell updates.
func DetectStaticSpansFromFile(ctx context.Context, rawPath string, durationMs int64, minDurationMs int64) ([]StaticSpan, error) {
	ff := ProbeFFmpeg()
	if !ff.Available {
		return nil, ErrFFmpegUnavailable
	}
	if minDurationMs <= 0 {
		minDurationMs = defaultStaticDetectMinMs
	}
	detectSec := clampFloat(float64(minDurationMs)/1000.0, 0.5, 1.2)
	filter := fmt.Sprintf("fps=%d,scale=%d:-2,freezedetect=n=%.4f:d=%.2f",
		defaultStaticDetectFPS, defaultStaticDetectWidth, defaultStaticDetectNoise, detectSec)

	runCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		runCtx, cancel = context.WithTimeout(ctx, staticDetectTimeout)
		defer cancel()
	}

	cmd := exec.CommandContext(runCtx, ff.Path,
		"-hide_banner",
		"-nostats",
		"-i", rawPath,
		"-vf", filter,
		"-an",
		"-f", "null",
		os.DevNull,
	)
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf
	if err := cmd.Run(); err != nil {
		if runCtx.Err() != nil {
			return nil, runCtx.Err()
		}
		return nil, fmt.Errorf("ffmpeg freezedetect failed: %w", err)
	}
	return ParseFreezeDetectOutput(stderrBuf.String(), durationMs, minDurationMs), nil
}

// DetectStaticSpans analyzes a take's raw.mov for visually static intervals,
// caching results in static_spans.json keyed by raw.mov size and mod time.
func DetectStaticSpans(ctx context.Context, store *Store, takeID string, durationMs int64, minDurationMs int64) (TakeActivityAnalysis, error) {
	ff := ProbeFFmpeg()
	analysis := TakeActivityAnalysis{
		TakeID:          takeID,
		StaticSpans:     []StaticSpan{},
		FFmpegAvailable: ff.Available,
	}
	if minDurationMs <= 0 {
		minDurationMs = defaultStaticDetectMinMs
	}
	rawPath, err := store.RawMovPath(takeID)
	if err != nil {
		return analysis, err
	}
	info, err := os.Stat(rawPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return analysis, nil
		}
		return analysis, err
	}
	rawSize := info.Size()
	rawModNs := info.ModTime().UnixNano()
	if rawSize == 0 {
		return analysis, nil
	}

	// Check cache first.
	if rawCache, cErr := store.LoadStaticSpansCache(takeID); cErr == nil {
		var cached staticSpansCache
		if json.Unmarshal(rawCache, &cached) == nil &&
			cached.Version == staticDetectCacheVersion &&
			math.Abs(cached.Noise-defaultStaticDetectNoise) < 1e-9 &&
			cached.RawSize == rawSize &&
			cached.RawModTimeNs == rawModNs &&
			cached.MinDurationMs > 0 &&
			cached.MinDurationMs <= minDurationMs {
			filtered := normalizeStaticSpans(cached.Spans, durationMs, minDurationMs)
			analysis.StaticSpans = filtered
			analysis.TotalStaticMs = sumStaticSpansMs(filtered)
			analysis.Cached = true
			return analysis, nil
		}
	}

	if !ff.Available {
		return analysis, nil
	}

	detectMinMs := minInt64(minDurationMs, defaultStaticDetectMinMs)
	if detectMinMs < 500 {
		detectMinMs = 500
	}
	spans, err := DetectStaticSpansFromFile(ctx, rawPath, durationMs, detectMinMs)
	if err != nil {
		return analysis, err
	}

	_ = store.SaveStaticSpansCache(takeID, staticSpansCache{
		Version:       staticDetectCacheVersion,
		RawSize:       rawSize,
		RawModTimeNs:  rawModNs,
		MinDurationMs: detectMinMs,
		Noise:         defaultStaticDetectNoise,
		Spans:         spans,
	})

	filtered := normalizeStaticSpans(spans, durationMs, minDurationMs)
	analysis.StaticSpans = filtered
	analysis.TotalStaticMs = sumStaticSpansMs(filtered)
	analysis.Cached = false
	return analysis, nil
}

// LoadCachedStaticSpans returns already-cached visual static spans for takeID
// without invoking ffmpeg. Returns nil when no matching cache is present.
func LoadCachedStaticSpans(store *Store, takeID string, durationMs int64, minDurationMs int64) []StaticSpan {
	if store == nil {
		return nil
	}
	if minDurationMs <= 0 {
		minDurationMs = defaultStaticDetectMinMs
	}
	rawPath, err := store.RawMovPath(takeID)
	if err != nil {
		return nil
	}
	info, err := os.Stat(rawPath)
	if err != nil || info.Size() == 0 {
		return nil
	}
	rawCache, cErr := store.LoadStaticSpansCache(takeID)
	if cErr != nil {
		return nil
	}
	var cached staticSpansCache
	if json.Unmarshal(rawCache, &cached) != nil ||
		cached.Version != staticDetectCacheVersion ||
		math.Abs(cached.Noise-defaultStaticDetectNoise) >= 1e-9 ||
		cached.RawSize != info.Size() ||
		cached.RawModTimeNs != info.ModTime().UnixNano() ||
		cached.MinDurationMs <= 0 ||
		cached.MinDurationMs > minDurationMs {
		return nil
	}
	return normalizeStaticSpans(cached.Spans, durationMs, minDurationMs)
}

func sumStaticSpansMs(spans []StaticSpan) int64 {
	var total int64
	for _, sp := range spans {
		if sp.EndMs > sp.StartMs {
			total += sp.EndMs - sp.StartMs
		}
	}
	return total
}
