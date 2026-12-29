package mcp

import (
	"context"
	"strings"

	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/recorder"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

var recorderToolNames = []string{
	"edzet_recorder_status",
	"edzet_recorder_start",
	"edzet_recorder_stop",
	"edzet_recorder_list_takes",
	"edzet_recorder_get_markers",
	"edzet_recorder_set_cuts",
	"edzet_recorder_export",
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

type recorderSetCutsInput struct {
	TakeID           string                `json:"takeId" jsonschema:"Take ID to update"`
	Segments         []recorder.CutSegment `json:"segments,omitempty" jsonschema:"Optional replacement cut/speed segments"`
	Canvas           *recorder.CanvasSpec  `json:"canvas,omitempty" jsonschema:"Optional canvas styling and aspect ratio"`
	AutoTrimPreset   string                `json:"autoTrimPreset,omitempty" jsonschema:"Optional auto-trim preset (balanced, tight, gentle) to run before saving"`
	RegenerateCamera bool                  `json:"regenerateCamera,omitempty" jsonschema:"Regenerate auto-follow camera keyframes from markers"`
}

type recorderExportInput struct {
	TakeID      string `json:"takeId" jsonschema:"Take ID to export"`
	OutputPath  string `json:"outputPath" jsonschema:"Destination MP4 file path"`
	AspectRatio string `json:"aspectRatio,omitempty" jsonschema:"Optional aspect ratio override (16:9, 9:16, 1:1, 4:3)"`
	Quality     string `json:"quality,omitempty" jsonschema:"Export quality: standard or high (default high)"`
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

	tool(cat, "recorder", "recorder_set_cuts",
		"Update non-destructive cuts, canvas styling, auto-trim, or camera keyframes for a recorded take.",
		func(_ context.Context, _ *sdk.CallToolRequest, in recorderSetCutsInput) (recorder.CutsSpec, error) {
			if strings.TrimSpace(in.TakeID) == "" {
				return recorder.CutsSpec{}, &model.Error{Code: model.ErrValidation, Message: "takeId is required"}
			}
			var cuts recorder.CutsSpec
			var err error
			if strings.TrimSpace(in.AutoTrimPreset) != "" {
				cuts, err = rec.AutoTrim(in.TakeID, recorder.AutoTrimOptions{
					Preset:           strings.TrimSpace(in.AutoTrimPreset),
					RegenerateCamera: in.RegenerateCamera,
				})
				if err != nil {
					return recorder.CutsSpec{}, err
				}
			} else {
				detail, dErr := rec.GetTake(in.TakeID)
				if dErr != nil {
					return recorder.CutsSpec{}, dErr
				}
				cuts = detail.Cuts
			}
			if len(in.Segments) > 0 {
				cuts.Segments = in.Segments
			}
			if in.Canvas != nil {
				cuts.Canvas = *in.Canvas
			}
			saved, err := rec.SaveCuts(in.TakeID, cuts)
			if err != nil {
				return recorder.CutsSpec{}, err
			}
			if in.RegenerateCamera && strings.TrimSpace(in.AutoTrimPreset) == "" {
				keyframes, kErr := rec.GenerateCamera(in.TakeID, saved.Canvas.AspectRatio, saved.Canvas.VerticalFraming)
				if kErr != nil {
					return recorder.CutsSpec{}, kErr
				}
				saved.Camera = keyframes
			}
			return saved, nil
		})

	tool(cat, "recorder", "recorder_export",
		"Start an asynchronous native MP4 export for a recorded take.",
		func(ctx context.Context, _ *sdk.CallToolRequest, in recorderExportInput) (recorder.ExportJob, error) {
			if strings.TrimSpace(in.TakeID) == "" {
				return recorder.ExportJob{}, &model.Error{Code: model.ErrValidation, Message: "takeId is required"}
			}
			if strings.TrimSpace(in.OutputPath) == "" {
				return recorder.ExportJob{}, &model.Error{Code: model.ErrValidation, Message: "outputPath is required"}
			}
			return rec.StartExport(ctx, recorder.ExportRequest{
				TakeID:      in.TakeID,
				OutputPath:  in.OutputPath,
				AspectRatio: in.AspectRatio,
				Quality:     in.Quality,
			})
		})

	cat.gate(plugins.Recorder, recorderToolNames...)
}
