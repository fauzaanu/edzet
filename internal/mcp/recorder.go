package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/recorder"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const recorderExportWaitTimeout = 180 * time.Second

var recorderToolNames = []string{
	"edzet_recorder_status",
	"edzet_recorder_start",
	"edzet_recorder_stop",
	"edzet_recorder_list_takes",
	"edzet_recorder_get_markers",
	"edzet_recorder_analyze",
	"edzet_recorder_set_cuts",
	"edzet_recorder_export",
	"edzet_recorder_export_status",
	"edzet_recorder_extract_frame",
}

type recorderStatusInput struct{}

type recorderStatusResult struct {
	State        recorder.RecorderState `json:"state"`
	Capabilities recorder.Capabilities  `json:"capabilities"`
}

type recorderStartInput struct {
	Title             string `json:"title,omitempty" jsonschema:"Optional title for the recorded take"`
	FPS               int    `json:"fps,omitempty" jsonschema:"Frames per second (30 or 60; default 60)"`
	DesktopAudio      bool   `json:"desktopAudio,omitempty" jsonschema:"Capture Edzet/desktop audio"`
	DesktopAudioScope string `json:"desktopAudioScope,omitempty" jsonschema:"Audio scope: edzet (default) or all"`
	Microphone        bool   `json:"microphone,omitempty" jsonschema:"Capture microphone as a separate track"`
	HideFloatingHUD   bool   `json:"hideFloatingHud,omitempty" jsonschema:"Hide the floating in-window recording HUD pill during capture"`
}

type recorderStopInput struct{}

type recorderListTakesInput struct{}

type recorderListTakesResult struct {
	Takes []recorder.TakeSummary `json:"takes"`
}

type recorderGetMarkersInput struct {
	TakeID string `json:"takeId" jsonschema:"Take ID returned by edzet_recorder_list_takes or edzet_recorder_stop"`
}

type recorderGetMarkersResult struct {
	TakeID  string            `json:"takeId"`
	Markers []recorder.Marker `json:"markers"`
}

type recorderAnalyzeInput struct {
	TakeID      string `json:"takeId" jsonschema:"Take ID to analyze for visual static spans and activity categories"`
	StaticMinMs int64  `json:"staticMinMs,omitempty" jsonschema:"Minimum visually static duration in milliseconds (default 1200)"`
}

type recorderAnalyzeResult struct {
	TakeID              string                           `json:"takeId"`
	StaticSpans         []recorder.StaticSpan            `json:"staticSpans"`
	TotalStaticMs       int64                            `json:"totalStaticMs"`
	Categories          []recorder.DetectedCategory      `json:"categories"`
	RecommendedDefaults map[string]recorder.AutoTrimRule `json:"recommendedDefaults"`
	Cached              bool                             `json:"cached"`
	FFmpegAvailable     bool                             `json:"ffmpegAvailable"`
}

// recorderCanvasInput supports both canonical recorder.CanvasSpec JSON keys
// (paddingPct, cornerRadiusPx, excludeRecordingHud, outro) and Recorder v2
// shorthand aliases (padding, cornerRadius, excludeHud, endCard), merging only
// fields explicitly provided by the caller.
type recorderCanvasInput struct {
	AspectRatio         *string                  `json:"aspectRatio,omitempty" jsonschema:"Canvas aspect ratio: 16:9, 9:16, 1:1, 4:3, or source"`
	VerticalFraming     *string                  `json:"verticalFraming,omitempty" jsonschema:"Vertical framing mode: auto-follow, fit, pane-director, or split-stack"`
	Background          *recorder.BackgroundSpec `json:"background,omitempty" jsonschema:"Canvas backdrop gradient or solid color"`
	PaddingPct          *float64                 `json:"paddingPct,omitempty" jsonschema:"Outer canvas padding fraction (0..0.25); 0 for frameless"`
	Padding             *float64                 `json:"padding,omitempty" jsonschema:"Alias for paddingPct (0..0.25); 0 for frameless"`
	CornerRadiusPx      *float64                 `json:"cornerRadiusPx,omitempty" jsonschema:"Window corner radius in pixels (0..64); 0 for square frameless"`
	CornerRadius        *float64                 `json:"cornerRadius,omitempty" jsonschema:"Alias for cornerRadiusPx (0..64); 0 for square frameless"`
	Shadow              *string                  `json:"shadow,omitempty" jsonschema:"Drop shadow preset: none, subtle, or elevated"`
	SplitTopPane        *string                  `json:"splitTopPane,omitempty" jsonschema:"Top pane for split-stack mode"`
	SplitBottomPane     *string                  `json:"splitBottomPane,omitempty" jsonschema:"Bottom pane for split-stack mode"`
	SplitRatio          *float64                 `json:"splitRatio,omitempty" jsonschema:"Top/bottom split ratio (0.30..0.75)"`
	DirectorHoldMs      *int64                   `json:"directorHoldMs,omitempty" jsonschema:"Pane Director minimum hold duration in ms"`
	SmartHtmlFocus      *bool                    `json:"smartHtmlFocus,omitempty" jsonschema:"Enable smart HTML element focus zoom"`
	ExcludeRecordingHud *bool                    `json:"excludeRecordingHud,omitempty" jsonschema:"Exclude recording HUD bar from cropped framing"`
	ExcludeHud          *bool                    `json:"excludeHud,omitempty" jsonschema:"Alias for excludeRecordingHud"`
	Outro               *recorder.EndCardSpec    `json:"outro,omitempty" jsonschema:"Optional animated end card configuration"`
	EndCard             *recorder.EndCardSpec    `json:"endCard,omitempty" jsonschema:"Alias for outro end card configuration"`
}

func applyCanvasInput(base recorder.CanvasSpec, in *recorderCanvasInput) recorder.CanvasSpec {
	if in == nil {
		return base
	}
	out := base
	if in.AspectRatio != nil && strings.TrimSpace(*in.AspectRatio) != "" {
		out.AspectRatio = strings.TrimSpace(*in.AspectRatio)
	}
	if in.VerticalFraming != nil && strings.TrimSpace(*in.VerticalFraming) != "" {
		out.VerticalFraming = strings.TrimSpace(*in.VerticalFraming)
	}
	if in.Background != nil {
		out.Background = *in.Background
	}
	if in.PaddingPct != nil {
		out.PaddingPct = *in.PaddingPct
	} else if in.Padding != nil {
		out.PaddingPct = *in.Padding
	}
	if in.CornerRadiusPx != nil {
		out.CornerRadiusPx = *in.CornerRadiusPx
	} else if in.CornerRadius != nil {
		out.CornerRadiusPx = *in.CornerRadius
	}
	if in.Shadow != nil && strings.TrimSpace(*in.Shadow) != "" {
		out.Shadow = strings.TrimSpace(*in.Shadow)
	}
	if in.SplitTopPane != nil {
		out.SplitTopPane = strings.TrimSpace(*in.SplitTopPane)
	}
	if in.SplitBottomPane != nil {
		out.SplitBottomPane = strings.TrimSpace(*in.SplitBottomPane)
	}
	if in.SplitRatio != nil {
		out.SplitRatio = *in.SplitRatio
	}
	if in.DirectorHoldMs != nil {
		out.DirectorHoldMs = *in.DirectorHoldMs
	}
	if in.SmartHtmlFocus != nil {
		v := *in.SmartHtmlFocus
		out.SmartHtmlFocus = &v
	}
	if in.ExcludeRecordingHud != nil {
		v := *in.ExcludeRecordingHud
		out.ExcludeRecordingHud = &v
	} else if in.ExcludeHud != nil {
		v := *in.ExcludeHud
		out.ExcludeRecordingHud = &v
	}
	if in.EndCard != nil {
		c := *in.EndCard
		out.Outro = &c
	} else if in.Outro != nil {
		c := *in.Outro
		out.Outro = &c
	}
	return out
}

type recorderSetCutsInput struct {
	TakeID           string                    `json:"takeId" jsonschema:"Take ID to update"`
	Segments         []recorder.CutSegment     `json:"segments,omitempty" jsonschema:"Optional replacement cut/speed segments"`
	Canvas           *recorderCanvasInput      `json:"canvas,omitempty" jsonschema:"Optional canvas styling, aspectRatio (including source), frameless padding/cornerRadius/shadow, excludeHud, and endCard"`
	AutoTrimPreset   string                    `json:"autoTrimPreset,omitempty" jsonschema:"Optional auto-trim preset (punchy, balanced, tutorial, tight, gentle, raw) to run before saving"`
	AutoTrimOptions  *recorder.AutoTrimOptions `json:"autoTrimOptions,omitempty" jsonschema:"Optional granular Recorder v2 auto-trim options (categories, useVisualStatic, staticMinMs, typing, aiThinking, idle, unfocused)"`
	RegenerateCamera bool                      `json:"regenerateCamera,omitempty" jsonschema:"Regenerate auto-follow/director camera keyframes from markers"`
}

type recorderExportInput struct {
	TakeID        string                `json:"takeId" jsonschema:"Take ID to export"`
	OutputPath    string                `json:"outputPath,omitempty" jsonschema:"Optional destination path inside the recorder exports or active vault exports directory"`
	AspectRatio   string                `json:"aspectRatio,omitempty" jsonschema:"Optional aspect ratio override (16:9, 9:16, 1:1, 4:3, source)"`
	Format        string                `json:"format,omitempty" jsonschema:"Export container format: mp4 (default), webm, gif, or webp"`
	ExportProfile string                `json:"exportProfile,omitempty" jsonschema:"Recorder v2 export profile: studio, balanced, web, compact, tiny, or custom"`
	Quality       string                `json:"quality,omitempty" jsonschema:"Export quality preset: tiny, balanced, standard, high, custom, or target_size"`
	Codec         string                `json:"codec,omitempty" jsonschema:"Video codec: h264, hevc, vp9, gif, or webp"`
	FPS           int                   `json:"fps,omitempty" jsonschema:"Output frames per second (e.g. 30 or 60)"`
	Resolution    string                `json:"resolution,omitempty" jsonschema:"Output resolution cap: 720p, 1080p, source, or original"`
	CRF           int                   `json:"crf,omitempty" jsonschema:"Constant Rate Factor (14..36) when using custom profile/quality"`
	TargetSizeMB  float64               `json:"targetSizeMb,omitempty" jsonschema:"Target file size in megabytes when quality is target_size"`
	Encoder       string                `json:"encoder,omitempty" jsonschema:"Encoder preference: auto, ffmpeg, or videotoolbox"`
	EndCard       *recorder.EndCardSpec `json:"endCard,omitempty" jsonschema:"Optional per-export end card specification"`
	IncludeAudio  *bool                 `json:"includeAudio,omitempty" jsonschema:"Include recorded audio tracks (default true); set false for silent video"`
	Wait          bool                  `json:"wait,omitempty" jsonschema:"When true, wait cleanly up to 180s (or request deadline) for export completion and return the final ExportJob"`
}

type recorderExportStatusInput struct {
	JobID string `json:"jobId" jsonschema:"Export job ID returned by edzet_recorder_export"`
}

type recorderExtractFrameInput struct {
	TakeID     string `json:"takeId,omitempty" jsonschema:"Take ID whose raw.mov to extract a frame from (optional when sourcePath is provided)"`
	SourcePath string `json:"sourcePath,omitempty" jsonschema:"Optional exported video path strictly inside recorder exports or active vault exports"`
	AtMs       any    `json:"atMs,omitempty" jsonschema:"Timestamp in milliseconds (integer) or \"end\" for last-0.25s clean frame (default \"end\")"`
	OutputPath string `json:"outputPath,omitempty" jsonschema:"Optional destination .png path inside the recorder exports or active vault exports directory"`
}

func validateAutoTrimPreset(preset string) error {
	switch strings.ToLower(strings.TrimSpace(preset)) {
	case "", "punchy", "balanced", "tutorial", "tight", "gentle", "raw":
		return nil
	default:
		return &model.Error{
			Code:    model.ErrValidation,
			Message: fmt.Sprintf("unsupported autoTrimPreset %q (expected punchy, balanced, tutorial, tight, gentle, or raw)", preset),
		}
	}
}

func buildRecorderExportRequest(takeID, outPath string, in recorderExportInput) (recorder.ExportRequest, error) {
	format := strings.ToLower(strings.TrimSpace(in.Format))
	if format == "" {
		format = recorder.ExportFormatMP4
	}
	quality := strings.ToLower(strings.TrimSpace(in.Quality))
	resolution := strings.ToLower(strings.TrimSpace(in.Resolution))
	fps := in.FPS
	crf := in.CRF

	profile := strings.ToLower(strings.TrimSpace(in.ExportProfile))
	switch profile {
	case "":
		// No exportProfile override.
	case "studio":
		if quality == "" {
			quality = "high"
		}
	case "balanced":
		if quality == "" {
			quality = "balanced"
		}
	case "web":
		if quality == "" {
			quality = "balanced"
		}
		if resolution == "" {
			resolution = "1080p"
		}
		if fps == 0 {
			fps = 30
		}
	case "compact":
		if quality == "" {
			quality = "custom"
		}
		if crf == 0 && quality == "custom" {
			crf = 26
		}
		if fps == 0 {
			fps = 30
		}
	case "tiny":
		if quality == "" {
			quality = "tiny"
		}
		if fps == 0 {
			fps = 30
		}
	case "custom":
		if quality == "" {
			quality = "custom"
		}
	default:
		return recorder.ExportRequest{}, &model.Error{
			Code:    model.ErrValidation,
			Message: fmt.Sprintf("unsupported exportProfile %q (expected studio, balanced, web, compact, tiny, or custom)", in.ExportProfile),
		}
	}

	return recorder.ExportRequest{
		TakeID:       takeID,
		OutputPath:   outPath,
		AspectRatio:  strings.TrimSpace(in.AspectRatio),
		Format:       format,
		Codec:        strings.TrimSpace(in.Codec),
		Quality:      quality,
		CRF:          crf,
		TargetSizeMB: in.TargetSizeMB,
		Resolution:   resolution,
		Encoder:      strings.TrimSpace(in.Encoder),
		FPS:          fps,
		EndCard:      in.EndCard,
		IncludeAudio: in.IncludeAudio,
	}, nil
}

func registerRecorderTools(cat *toolCatalog, rec *recorder.Manager) {
	if rec == nil {
		return
	}

	tool(cat, "recorder", "recorder_status",
		"Report Edzet's internal screen recorder live state and platform capabilities.",
		func(_ context.Context, _ *sdk.CallToolRequest, _ recorderStatusInput) (recorderStatusResult, error) {
			return recorderStatusResult{
				State:        rec.State(),
				Capabilities: rec.Capabilities(),
			}, nil
		})

	tool(cat, "recorder", "recorder_start",
		"Start recording the Edzet window into a new take.",
		func(ctx context.Context, _ *sdk.CallToolRequest, in recorderStartInput) (recorder.TakeSummary, error) {
			return rec.StartRecording(ctx, recorder.StartOptions{
				Title:             in.Title,
				FPS:               in.FPS,
				DesktopAudio:      in.DesktopAudio,
				DesktopAudioScope: in.DesktopAudioScope,
				Microphone:        in.Microphone,
				HideFloatingHUD:   in.HideFloatingHUD,
			})
		})

	tool(cat, "recorder", "recorder_stop",
		"Stop the active screen recording and return the finalized take detail.",
		func(_ context.Context, _ *sdk.CallToolRequest, _ recorderStopInput) (recorder.TakeDetail, error) {
			return rec.StopRecording()
		})

	tool(cat, "recorder", "recorder_list_takes",
		"List recorded takes stored in the recorder plugin's data directory, newest first.",
		func(_ context.Context, _ *sdk.CallToolRequest, _ recorderListTakesInput) (recorderListTakesResult, error) {
			takes, err := rec.ListTakes()
			if err != nil {
				return recorderListTakesResult{}, err
			}
			if takes == nil {
				takes = []recorder.TakeSummary{}
			}
			return recorderListTakesResult{Takes: takes}, nil
		})

	tool(cat, "recorder", "recorder_get_markers",
		"Return the event markers timeline (markers.jsonl) for a recorded take.",
		func(_ context.Context, _ *sdk.CallToolRequest, in recorderGetMarkersInput) (recorderGetMarkersResult, error) {
			if strings.TrimSpace(in.TakeID) == "" {
				return recorderGetMarkersResult{}, &model.Error{Code: model.ErrValidation, Message: "takeId is required"}
			}
			detail, err := rec.GetTake(in.TakeID)
			if err != nil {
				return recorderGetMarkersResult{}, err
			}
			markers := detail.Markers
			if markers == nil {
				markers = []recorder.Marker{}
			}
			return recorderGetMarkersResult{
				TakeID:  in.TakeID,
				Markers: markers,
			}, nil
		})

	tool(cat, "recorder", "recorder_analyze",
		"Analyze a recorded take for visually static spans, detected activity categories, and recommended Auto-Trim defaults.",
		func(ctx context.Context, _ *sdk.CallToolRequest, in recorderAnalyzeInput) (recorderAnalyzeResult, error) {
			takeID := strings.TrimSpace(in.TakeID)
			if takeID == "" {
				return recorderAnalyzeResult{}, &model.Error{Code: model.ErrValidation, Message: "takeId is required"}
			}
			analysis, err := rec.AnalyzeTakeActivityWithMinMs(ctx, takeID, in.StaticMinMs)
			if err != nil && analysis.TakeID == "" {
				return recorderAnalyzeResult{}, err
			}
			if err != nil && ctx.Err() != nil {
				return recorderAnalyzeResult{}, err
			}
			spans := analysis.StaticSpans
			if spans == nil {
				spans = []recorder.StaticSpan{}
			}
			cats := analysis.Categories
			if cats == nil {
				cats = []recorder.DetectedCategory{}
			}
			defaults := make(map[string]recorder.AutoTrimRule, len(cats))
			for _, c := range cats {
				defaults[c.ID] = recorder.AutoTrimRule{
					Action: c.DefaultAction,
					Speed:  c.DefaultSpeed,
				}
			}
			return recorderAnalyzeResult{
				TakeID:              analysis.TakeID,
				StaticSpans:         spans,
				TotalStaticMs:       analysis.TotalStaticMs,
				Categories:          cats,
				RecommendedDefaults: defaults,
				Cached:              analysis.Cached,
				FFmpegAvailable:     analysis.FFmpegAvailable,
			}, nil
		})

	tool(cat, "recorder", "recorder_set_cuts",
		"Update non-destructive cuts, canvas styling (including frameless source-aspect), Recorder v2 auto-trim options, or camera keyframes for a recorded take.",
		func(ctx context.Context, _ *sdk.CallToolRequest, in recorderSetCutsInput) (recorder.CutsSpec, error) {
			takeID := strings.TrimSpace(in.TakeID)
			if takeID == "" {
				return recorder.CutsSpec{}, &model.Error{Code: model.ErrValidation, Message: "takeId is required"}
			}
			if err := validateAutoTrimPreset(in.AutoTrimPreset); err != nil {
				return recorder.CutsSpec{}, err
			}
			if in.AutoTrimOptions != nil {
				if err := validateAutoTrimPreset(in.AutoTrimOptions.Preset); err != nil {
					return recorder.CutsSpec{}, err
				}
			}

			var cuts recorder.CutsSpec
			var err error
			ranAutoTrim := in.AutoTrimOptions != nil || strings.TrimSpace(in.AutoTrimPreset) != ""
			if ranAutoTrim {
				var opts recorder.AutoTrimOptions
				if in.AutoTrimOptions != nil {
					opts = *in.AutoTrimOptions
				}
				if p := strings.ToLower(strings.TrimSpace(in.AutoTrimPreset)); p != "" {
					opts.Preset = p
				} else if opts.Preset != "" {
					opts.Preset = strings.ToLower(strings.TrimSpace(opts.Preset))
				}
				if in.RegenerateCamera {
					opts.RegenerateCamera = true
				}
				cuts, err = rec.AutoTrimContext(ctx, takeID, opts)
				if err != nil {
					return recorder.CutsSpec{}, err
				}
			} else {
				detail, dErr := rec.GetTake(takeID)
				if dErr != nil {
					return recorder.CutsSpec{}, dErr
				}
				cuts = detail.Cuts
			}
			if len(in.Segments) > 0 {
				cuts.Segments = in.Segments
			}
			if in.Canvas != nil {
				cuts.Canvas = applyCanvasInput(cuts.Canvas, in.Canvas)
			}
			saved, err := rec.SaveCuts(takeID, cuts)
			if err != nil {
				return recorder.CutsSpec{}, err
			}
			if in.RegenerateCamera && (!ranAutoTrim || in.Canvas != nil) {
				keyframes, kErr := rec.GenerateCamera(takeID, saved.Canvas.AspectRatio, saved.Canvas.VerticalFraming)
				if kErr != nil {
					return recorder.CutsSpec{}, kErr
				}
				saved.Camera = keyframes
			}
			return saved, nil
		})

	tool(cat, "recorder", "recorder_export",
		"Export a recorded take with full Recorder v2 profile, codec, resolution, end card, audio, and optional synchronous wait support.",
		func(ctx context.Context, _ *sdk.CallToolRequest, in recorderExportInput) (recorder.ExportJob, error) {
			takeID := strings.TrimSpace(in.TakeID)
			if takeID == "" {
				return recorder.ExportJob{}, &model.Error{Code: model.ErrValidation, Message: "takeId is required"}
			}
			format := strings.ToLower(strings.TrimSpace(in.Format))
			if format == "" {
				format = recorder.ExportFormatMP4
			}
			ext, err := recorderExportExtensionForFormat(format)
			if err != nil {
				return recorder.ExportJob{}, err
			}
			outPath, err := resolveRecorderOutputPath(cat, takeID, in.OutputPath, ext)
			if err != nil {
				return recorder.ExportJob{}, err
			}
			req, err := buildRecorderExportRequest(takeID, outPath, in)
			if err != nil {
				return recorder.ExportJob{}, err
			}
			job, err := rec.StartExport(ctx, req)
			if err != nil {
				return recorder.ExportJob{}, err
			}
			if !in.Wait {
				return job, nil
			}
			waitCtx, cancel := context.WithTimeout(ctx, recorderExportWaitTimeout)
			defer cancel()
			return rec.WaitExport(waitCtx, job.JobID)
		})

	tool(cat, "recorder", "recorder_export_status",
		"Return the live or completed ExportJob status (queued, running, done, failed, cancelled) for a jobId.",
		func(_ context.Context, _ *sdk.CallToolRequest, in recorderExportStatusInput) (recorder.ExportJob, error) {
			jobID := strings.TrimSpace(in.JobID)
			if jobID == "" {
				return recorder.ExportJob{}, &model.Error{Code: model.ErrValidation, Message: "jobId is required"}
			}
			job, ok := rec.GetExportJob(jobID)
			if !ok {
				return recorder.ExportJob{}, &model.Error{Code: model.ErrNotFound, Message: fmt.Sprintf("export job %q not found", jobID)}
			}
			return job, nil
		})

	tool(cat, "recorder", "recorder_extract_frame",
		"Extract a crisp lossless PNG frame from a take's raw.mov or a confined exported video at atMs (integer ms or \"end\" for last-0.25s clean frame).",
		func(ctx context.Context, _ *sdk.CallToolRequest, in recorderExtractFrameInput) (recorder.FrameExtractResult, error) {
			srcPath, baseName, err := resolveRecorderExtractSource(cat, rec, in.TakeID, in.SourcePath)
			if err != nil {
				return recorder.FrameExtractResult{}, err
			}
			atMs, fromEnd, err := parseExtractAtMs(in.AtMs)
			if err != nil {
				return recorder.FrameExtractResult{}, err
			}
			outPath, err := resolveRecorderOutputPath(cat, baseName+"_frame", in.OutputPath, ".png")
			if err != nil {
				return recorder.FrameExtractResult{}, err
			}
			return recorder.ExtractFramePNG(ctx, srcPath, outPath, atMs, fromEnd)
		})

	cat.gate(plugins.Recorder, recorderToolNames...)
}

func recorderExportExtensionForFormat(format string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", recorder.ExportFormatMP4:
		return ".mp4", nil
	case recorder.ExportFormatWebM:
		return ".webm", nil
	case recorder.ExportFormatGIF:
		return ".gif", nil
	case recorder.ExportFormatWebP:
		return ".webp", nil
	default:
		return "", &model.Error{Code: model.ErrValidation, Message: fmt.Sprintf("unsupported export format %q", format)}
	}
}

func parseExtractAtMs(raw any) (atMs int64, fromEnd bool, err error) {
	if raw == nil {
		return 0, true, nil
	}
	switch v := raw.(type) {
	case string:
		s := strings.TrimSpace(v)
		if s == "" || strings.EqualFold(s, "end") {
			return 0, true, nil
		}
		n, parseErr := strconv.ParseInt(s, 10, 64)
		if parseErr != nil || n < 0 {
			return 0, false, &model.Error{Code: model.ErrValidation, Message: "atMs must be a non-negative integer or \"end\""}
		}
		return n, false, nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return 0, false, &model.Error{Code: model.ErrValidation, Message: "atMs must be a non-negative integer or \"end\""}
		}
		return int64(math.Round(v)), false, nil
	case int:
		if v < 0 {
			return 0, false, &model.Error{Code: model.ErrValidation, Message: "atMs must be a non-negative integer or \"end\""}
		}
		return int64(v), false, nil
	case int64:
		if v < 0 {
			return 0, false, &model.Error{Code: model.ErrValidation, Message: "atMs must be a non-negative integer or \"end\""}
		}
		return v, false, nil
	case json.Number:
		n, parseErr := v.Int64()
		if parseErr == nil && n >= 0 {
			return n, false, nil
		}
		f, fErr := v.Float64()
		if fErr != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
			return 0, false, &model.Error{Code: model.ErrValidation, Message: "atMs must be a non-negative integer or \"end\""}
		}
		return int64(math.Round(f)), false, nil
	default:
		return 0, false, &model.Error{Code: model.ErrValidation, Message: "atMs must be a non-negative integer or \"end\""}
	}
}

func recorderAllowedExportRoots(cat *toolCatalog) (allowedRoots []string, defaultExportsDir string) {
	if cat != nil && cat.plugins != nil && cat.plugins.Dir() != "" {
		defaultExportsDir = filepath.Join(cat.plugins.Dir(), "plugins-data", "recorder", "exports")
		allowedRoots = append(allowedRoots, defaultExportsDir)
	}
	if cat != nil && cat.workspace != nil {
		if vaultRoot := strings.TrimSpace(cat.workspace.OpenVaultPath()); vaultRoot != "" {
			allowedRoots = append(allowedRoots, filepath.Join(vaultRoot, "exports"))
		}
	}
	return allowedRoots, defaultExportsDir
}

func resolveRecorderExtractSource(cat *toolCatalog, rec *recorder.Manager, takeIDRaw, sourcePathRaw string) (srcPath, baseName string, err error) {
	sourcePath := strings.TrimSpace(sourcePathRaw)
	if sourcePath != "" {
		if strings.HasPrefix(sourcePath, "~") || strings.ContainsAny(sourcePath, "\x00") {
			return "", "", &model.Error{Code: model.ErrValidation, Message: "sourcePath must be a confined video path inside the recorder or vault exports directory"}
		}
		for _, seg := range strings.FieldsFunc(sourcePath, func(r rune) bool { return r == '/' || r == '\\' }) {
			if seg == ".." {
				return "", "", &model.Error{Code: model.ErrValidation, Message: "sourcePath must not contain '..' path traversal"}
			}
		}
		ext := strings.ToLower(filepath.Ext(sourcePath))
		switch ext {
		case ".mp4", ".mov", ".webm":
		default:
			return "", "", &model.Error{Code: model.ErrValidation, Message: "sourcePath must be a .mp4, .mov, or .webm video"}
		}

		allowedRoots, defaultExportsDir := recorderAllowedExportRoots(cat)
		if len(allowedRoots) == 0 {
			return "", "", &model.Error{Code: model.ErrUnavailable, Message: "recorder export directory is unavailable"}
		}
		var candidate string
		if filepath.IsAbs(sourcePath) {
			candidate = filepath.Clean(sourcePath)
		} else {
			base := defaultExportsDir
			if base == "" {
				base = allowedRoots[0]
			}
			candidate = filepath.Join(base, filepath.Clean(sourcePath))
		}
		info, lErr := os.Lstat(candidate)
		if lErr != nil || !info.Mode().IsRegular() {
			return "", "", &model.Error{Code: model.ErrNotFound, Message: "sourcePath video file does not exist"}
		}
		resolvedSrc, err := filepath.EvalSymlinks(candidate)
		if err != nil {
			return "", "", &model.Error{Code: model.ErrValidation, Message: "sourcePath could not be resolved"}
		}
		for _, root := range allowedRoots {
			resolvedRoot, rErr := filepath.EvalSymlinks(root)
			if rErr != nil {
				continue
			}
			rel, relErr := filepath.Rel(resolvedRoot, resolvedSrc)
			if relErr == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				stem := strings.TrimSuffix(filepath.Base(resolvedSrc), filepath.Ext(resolvedSrc))
				if stem == "" {
					stem = "video"
				}
				return resolvedSrc, stem, nil
			}
		}
		return "", "", &model.Error{Code: model.ErrValidation, Message: "sourcePath must be strictly inside the recorder exports or active vault exports directory"}
	}

	takeID := strings.TrimSpace(takeIDRaw)
	if takeID == "" {
		return "", "", &model.Error{Code: model.ErrValidation, Message: "takeId or sourcePath is required"}
	}
	rawMov, err := rec.RawMovPath(takeID)
	if err != nil {
		return "", "", &model.Error{Code: model.ErrValidation, Message: err.Error()}
	}
	info, lErr := os.Lstat(rawMov)
	if lErr != nil || !info.Mode().IsRegular() {
		return "", "", &model.Error{Code: model.ErrNotFound, Message: fmt.Sprintf("raw recording for take %q is unavailable", takeID)}
	}
	return rawMov, takeID, nil
}

func resolveRecorderExportPath(cat *toolCatalog, takeID, rawOutput string) (string, error) {
	return resolveRecorderOutputPath(cat, takeID, rawOutput, ".mp4")
}

func resolveRecorderOutputPath(cat *toolCatalog, nameStem, rawOutput, requiredExt string) (string, error) {
	allowedRoots, defaultExportsDir := recorderAllowedExportRoots(cat)
	if len(allowedRoots) == 0 {
		return "", &model.Error{Code: model.ErrUnavailable, Message: "recorder export directory is unavailable"}
	}

	raw := strings.TrimSpace(rawOutput)
	if raw == "" {
		if defaultExportsDir == "" {
			defaultExportsDir = allowedRoots[0]
		}
		if err := os.MkdirAll(defaultExportsDir, 0o700); err != nil {
			return "", &model.Error{Code: model.ErrUnavailable, Message: "could not create recorder exports directory"}
		}
		resolvedDir, err := filepath.EvalSymlinks(defaultExportsDir)
		if err != nil {
			return "", &model.Error{Code: model.ErrUnavailable, Message: "could not resolve recorder exports directory"}
		}
		safeStem := strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
				return r
			}
			return '_'
		}, nameStem)
		if safeStem == "" {
			safeStem = "take"
		}
		return filepath.Join(resolvedDir, fmt.Sprintf("%s_%d%s", safeStem, time.Now().UTC().UnixNano(), requiredExt)), nil
	}

	// Reject path traversal segments, ~ expansion attempts, or mismatched extensions.
	if strings.HasPrefix(raw, "~") || strings.ContainsAny(raw, "\x00") {
		return "", &model.Error{Code: model.ErrValidation, Message: fmt.Sprintf("outputPath must be a confined %s path inside the recorder or vault exports directory", requiredExt)}
	}
	for _, seg := range strings.FieldsFunc(raw, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == ".." {
			return "", &model.Error{Code: model.ErrValidation, Message: "outputPath must not contain '..' path traversal"}
		}
	}
	if !strings.EqualFold(filepath.Ext(raw), requiredExt) {
		return "", &model.Error{Code: model.ErrValidation, Message: fmt.Sprintf("outputPath must have a %s extension", requiredExt)}
	}

	var candidate string
	if filepath.IsAbs(raw) {
		candidate = filepath.Clean(raw)
	} else {
		base := defaultExportsDir
		if base == "" {
			base = allowedRoots[0]
		}
		candidate = filepath.Join(base, filepath.Clean(raw))
	}

	// Ensure candidate does not already exist (never overwrite existing files or symlinks).
	if _, err := os.Lstat(candidate); err == nil {
		return "", &model.Error{Code: model.ErrValidation, Message: "outputPath already exists and will not be overwritten"}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", &model.Error{Code: model.ErrValidation, Message: "outputPath could not be inspected"}
	}

	// Resolve allowed roots and the nearest existing ancestor of candidate to reject symlinks.
	resolvedTarget, err := resolvePathWithoutSymlinks(candidate)
	if err != nil {
		return "", &model.Error{Code: model.ErrValidation, Message: "outputPath contains an invalid or symlinked directory"}
	}
	for _, root := range allowedRoots {
		if err := os.MkdirAll(root, 0o700); err != nil {
			continue
		}
		resolvedRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(resolvedRoot, resolvedTarget)
		if err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			if err := os.MkdirAll(filepath.Dir(resolvedTarget), 0o700); err != nil {
				return "", &model.Error{Code: model.ErrUnavailable, Message: "could not create export directory"}
			}
			// Re-check after creating parent directory that no file or symlink exists at target.
			if _, err := os.Lstat(resolvedTarget); err == nil {
				return "", &model.Error{Code: model.ErrValidation, Message: "outputPath already exists and will not be overwritten"}
			}
			return resolvedTarget, nil
		}
	}
	return "", &model.Error{Code: model.ErrValidation, Message: "outputPath must be strictly inside the recorder exports or active vault exports directory"}
}

// resolvePathWithoutSymlinks resolves the deepest existing ancestor of target
// via filepath.EvalSymlinks and re-appends any not-yet-created suffix segments.
func resolvePathWithoutSymlinks(target string) (string, error) {
	clean := filepath.Clean(target)
	var suffix []string
	cur := clean
	for {
		info, err := os.Lstat(cur)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return "", errors.New("symlink not allowed")
			}
			resolved, err := filepath.EvalSymlinks(cur)
			if err != nil {
				return "", err
			}
			for i := len(suffix) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, suffix[i])
			}
			return resolved, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", err
		}
		suffix = append(suffix, filepath.Base(cur))
		cur = parent
	}
}
