package app

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"slices"

	"edzet/internal/design"
	"edzet/internal/design/masking"
	"edzet/internal/model"
	"edzet/internal/vault"
	"github.com/google/uuid"
)

type MaskRequest struct {
	Target    masking.Target  `json:"target" jsonschema:"subject, person, object or clear"`
	Mode      string          `json:"mode,omitempty" jsonschema:"auto or tolerance (subject only)"`
	Tolerance *float64        `json:"tolerance,omitempty" jsonschema:"Border color tolerance from 0 to 1, default 0.12"`
	Instances []int           `json:"instances,omitempty" jsonschema:"Object IDs from edzet_detect_mask_targets"`
	Point     *masking.NPoint `json:"point,omitempty" jsonschema:"Normalized object point measured from the top left"`
	Box       *masking.NBox   `json:"box,omitempty" jsonschema:"Normalized object bounds measured from the top left"`
	Invert    *bool           `json:"invert,omitempty"`
	Feather   *float64        `json:"feather,omitempty" jsonschema:"Non-destructive feather in layer pixels"`
}

type MaskTargets struct {
	Instances []masking.Instance `json:"instances"`
	Width     int                `json:"width"`
	Height    int                `json:"height"`
}

type MaskResult struct {
	Design    DesignDocument     `json:"design"`
	MaskSrc   string             `json:"maskSrc"`
	Coverage  float64            `json:"coverage"`
	Warning   string             `json:"warning,omitempty"`
	Instances []masking.Instance `json:"instances,omitempty"`
}

func (w *Workspace) maskSource(ctx context.Context, id, layerID string, version *int, refine bool) (design.Layer, *vault.Disk, []byte, error) {
	d, err := w.GetDesign(ctx, id)
	if err != nil {
		return design.Layer{}, nil, nil, err
	}
	if version != nil && *version != d.Version {
		return design.Layer{}, nil, nil, &model.Error{Code: model.ErrConflict, Message: "Read the latest design before masking."}
	}
	i := slices.IndexFunc(d.Scene.Layers, func(l design.Layer) bool { return l.ID == layerID })
	if i < 0 || d.Scene.Layers[i].Kind != "image" {
		return design.Layer{}, nil, nil, invalid("Select an image layer")
	}
	l := d.Scene.Layers[i]
	src := l.Src
	if refine {
		if l.Mask == nil || l.Mask.Kind != "subject" {
			return l, nil, nil, invalid("Isolate a subject before refining its mask")
		}
		src = l.Mask.MaskSrc
	}
	folder, err := w.SidebarFolder(ctx, d.ProjectID)
	if err != nil {
		return l, nil, nil, err
	}
	disk, err := vault.Open(folder.Path)
	if err != nil {
		return l, nil, nil, err
	}
	f, media, err := disk.OpenMedia(src)
	if err != nil {
		disk.Close()
		return l, nil, nil, invalid("Cannot open the layer image")
	}
	defer f.Close()
	if media.MIME == "image/svg+xml" {
		disk.Close()
		return l, nil, nil, masking.ErrUnsupportedFormat
	}
	data, err := io.ReadAll(io.LimitReader(f, 64<<20+1))
	if err != nil || len(data) > 64<<20 {
		disk.Close()
		return l, nil, nil, invalid("Cannot read the layer image (64 MiB limit)")
	}
	return l, disk, data, nil
}

func (w *Workspace) DetectMaskTargets(ctx context.Context, id, layerID string) (MaskTargets, error) {
	_, disk, data, err := w.maskSource(ctx, id, layerID, nil, false)
	if err != nil {
		return MaskTargets{}, err
	}
	defer disk.Close()
	result, err := masking.NewService(nil).Segment(ctx, masking.SegmentRequest{Image: data, Target: masking.TargetObject, Detect: true})
	if err != nil {
		return MaskTargets{}, err
	}
	if result.Instances == nil {
		result.Instances = []masking.Instance{}
	}
	return MaskTargets{result.Instances, result.Width, result.Height}, nil
}

// Never overwrite an existing matte. An inverse operation can still restore it.
// The version check in ApplyDesignOps also covers edits made during segmentation.
func (w *Workspace) saveMask(ctx context.Context, id string, version int, l design.Layer, disk *vault.Disk, matte []byte, m design.Mask) (DesignDocument, string, error) {
	if err := ctx.Err(); err != nil {
		return DesignDocument{}, "", err
	}
	path, err := disk.ImportMediaBytes("mask-"+uuid.NewString()[:12]+".png", base64.StdEncoding.EncodeToString(matte))
	if err != nil {
		return DesignDocument{}, "", invalid("Could not save the mask in assets/ (16 MiB limit)")
	}
	m.MaskSrc = path
	d, err := w.ApplyDesignOps(ctx, id, version, []design.Op{{Op: "update_layer", ID: l.ID, Patch: map[string]any{"mask": m}}})
	if err != nil {
		_ = disk.DeleteMedia(path)
		return DesignDocument{}, "", err
	}
	event := change("import_media")
	event.media = path
	event.project(d.ProjectID)
	w.emit(event)
	return d, path, nil
}

func (w *Workspace) MaskLayer(ctx context.Context, id string, version int, layerID string, req MaskRequest) (MaskResult, error) {
	if req.Target == "clear" {
		d, err := w.ApplyDesignOps(ctx, id, version, []design.Op{{Op: "update_layer", ID: layerID, Patch: map[string]any{"mask": nil}}})
		return MaskResult{Design: d}, err
	}
	l, disk, data, err := w.maskSource(ctx, id, layerID, &version, false)
	if err != nil {
		return MaskResult{}, err
	}
	defer disk.Close()
	if req.Target == "" {
		req.Target = masking.TargetSubject
	}
	if req.Mode != "" && req.Mode != "auto" && req.Mode != "tolerance" {
		return MaskResult{}, invalid("Use auto or tolerance mode")
	}
	tolerance := .12
	if req.Tolerance != nil {
		tolerance = *req.Tolerance
	}
	useTolerance := req.Mode == "tolerance" || req.Tolerance != nil
	if useTolerance && (req.Target != masking.TargetSubject || len(req.Instances) > 0 || req.Point != nil || req.Box != nil) {
		return MaskResult{}, invalid("Tolerance applies only to subject isolation")
	}
	var result masking.SegmentResult
	if !useTolerance {
		result, err = masking.NewService(nil).Segment(ctx, masking.SegmentRequest{Image: data, Target: req.Target, Instances: req.Instances, Point: req.Point, Box: req.Box})
	}
	if useTolerance || req.Target == masking.TargetSubject && errors.Is(err, masking.ErrUnsupported) {
		result, err = masking.IsolateSubject(ctx, data, tolerance, 0)
	}
	if err != nil {
		return MaskResult{}, err
	}
	m := design.Mask{Kind: "subject"}
	if l.Mask != nil {
		m.Invert = l.Mask.Invert
		m.Feather = l.Mask.Feather
	}
	if req.Invert != nil {
		m.Invert = *req.Invert
	}
	if req.Feather != nil {
		m.Feather = *req.Feather
	}
	d, path, err := w.saveMask(ctx, id, version, l, disk, result.Mask, m)
	return MaskResult{Design: d, MaskSrc: path, Coverage: result.Coverage, Warning: result.Warning, Instances: result.Instances}, err
}

func (w *Workspace) refineMask(ctx context.Context, id string, version int, layerID string, apply func([]byte) ([]byte, error)) (DesignDocument, error) {
	l, disk, data, err := w.maskSource(ctx, id, layerID, &version, true)
	if err != nil {
		return DesignDocument{}, err
	}
	defer disk.Close()
	matte, err := apply(data)
	if err != nil {
		return DesignDocument{}, invalid("%s", err)
	}
	d, _, err := w.saveMask(ctx, id, version, l, disk, matte, *l.Mask)
	return d, err
}

func (w *Workspace) RefineMaskEdge(ctx context.Context, id string, version int, layerID string, expand, feather int, contrast float64) (DesignDocument, error) {
	return w.refineMask(ctx, id, version, layerID, func(data []byte) ([]byte, error) { return masking.RefineMaskEdge(ctx, data, expand, feather, contrast) })
}

func (w *Workspace) RefineMaskBrush(ctx context.Context, id string, version int, layerID string, strokes []masking.BrushStroke) (DesignDocument, error) {
	return w.refineMask(ctx, id, version, layerID, func(data []byte) ([]byte, error) { return masking.RefineMaskWithBrush(ctx, data, strokes) })
}
