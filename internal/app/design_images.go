package app

import (
	"cmp"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"edzet/internal/ai"
	"edzet/internal/design"
	"edzet/internal/design/masking"
	"edzet/internal/model"
	"edzet/internal/vault"
	"github.com/google/uuid"
)

type DesignImageRequest struct {
	Planes                 []string        `json:"planes,omitempty" jsonschema:"For decompose: 2-4 names back to front. First is the clean background."`
	Harness                string          `json:"harness,omitempty"`
	Model                  string          `json:"model,omitempty"`
	Prompt                 string          `json:"prompt"`
	ImageOptions           ai.ImageOptions `json:"imageOptions,omitempty"`
	IncludeArtboardContext bool            `json:"includeArtboardContext,omitempty"`
	UseMask                *bool           `json:"useMask,omitempty"`
}

type DesignImageOutput struct {
	Mode           string              `json:"mode"`
	Images         []ai.GeneratedImage `json:"images"`
	Names          []string            `json:"names,omitempty"`
	GroupName      string              `json:"groupName,omitempty"`
	HideSource     bool                `json:"hideSource,omitempty"`
	KeepBackground bool                `json:"keepBackground,omitempty"`
}

type DesignImagePreview struct {
	Planes []string            `json:"planes,omitempty"`
	Images []ai.GeneratedImage `json:"images"`
	Text   string              `json:"text,omitempty"`
}

const splitModel = "google/gemini-nano-banana-3"
const splitSetup = "Splitting into layers requires Google: Nano Banana 3 via OpenRouter. Check Settings → Plugins → OpenRouter."

// Resolve the editor independently of the model running Chat. A provider may
// support generation but have no models that accept the selected source.
func resolveDesignEditor(ctx context.Context, runner *ai.Runner, req *DesignImageRequest) error {
	if req.Model == "Default" {
		req.Model = ""
	}
	split := req.ImageOptions.EditMode == "decompose"
	if split {
		req.Harness, req.Model = "openrouter", splitModel
	} else if req.Harness != "" && req.Model != "" {
		return nil // The runner validates explicit selections.
	}
	harnesses := runner.ListHarnesses()
	rank := func(h ai.Harness) int {
		if h.ID == "openrouter" {
			return 0
		}
		if h.Source == "plugin" {
			return 1
		}
		return 2
	}
	slices.SortStableFunc(harnesses, func(a, b ai.Harness) int { return rank(a) - rank(b) })
	for _, h := range harnesses {
		if !h.Available || !h.Image || (req.Harness != "" && h.ID != req.Harness) {
			continue
		}
		if h.Source != "plugin" && req.Model == "" {
			req.Harness = h.ID // CLI editors support their own default.
			return ctx.Err()
		}
		models := runner.ListModels(ctx, h.ID)
		if err := ctx.Err(); err != nil {
			return err
		}
		if id := designEditModel(h, models, req.Model); id != "" {
			req.Harness, req.Model = h.ID, id
			return nil
		}
	}
	if split {
		return invalid(splitSetup)
	}
	return invalid("Choose an available image editing model or set one up in Settings → Plugins → OpenRouter.")
}

func designEditModel(h ai.Harness, models []ai.Model, requested string) string {
	var preferred []string
	if h.ID == "openrouter" {
		preferred = []string{splitModel, "google/gemini-nano-banana-2.1", "google/gemini-3.1-flash-image",
			"google/gemini-3-pro-image", "google/gemini-2.5-flash-image"}
	}
	best, score := "", len(preferred)+1
	for _, m := range models {
		if m.ID == "" || (h.Source == "plugin" && !m.ImageEdit) || (requested != "" && requested != m.ID) {
			continue
		}
		i := slices.Index(preferred, m.ID)
		if i < 0 {
			i = len(preferred)
		}
		if i < score {
			best, score = m.ID, i
		}
	}
	return best
}

func (w *Workspace) editableImage(ctx context.Context, id, layerID string, version int) (DesignDocument, design.Layer, error) {
	d, err := w.GetDesign(ctx, id)
	if err != nil {
		return d, design.Layer{}, err
	}
	if d.Version != version {
		return d, design.Layer{}, &model.Error{Code: model.ErrConflict, Message: "The design changed. Generate a new preview before applying."}
	}
	byID := map[string]design.Layer{}
	for _, l := range d.Scene.Layers {
		byID[l.ID] = l
	}
	l := byID[layerID]
	if l.Kind != "image" {
		return d, l, invalid("Select an image layer")
	}
	for v := l; v.ID != ""; v = byID[v.ParentID] {
		if v.Locked {
			return d, l, invalid("Unlock the layer and its group before editing")
		}
	}
	return d, l, nil
}

// GenerateDesignImages stages only the selected vault assets. No generated
// bytes enter the scene, activity stream or vault until the user picks a result.
func (w *Workspace) GenerateDesignImages(ctx context.Context, id, layerID string, version int, req DesignImageRequest) (DesignImagePreview, error) {
	var out DesignImagePreview
	runner := w.designImages
	if runner == nil {
		if req.ImageOptions.EditMode == "decompose" {
			return out, invalid(splitSetup)
		}
		return out, invalid("Use the Edzet desktop app for AI image editing")
	}
	d, l, err := w.editableImage(ctx, id, layerID, version)
	if err != nil {
		return out, err
	}
	opts := req.ImageOptions
	opts.EditMode = cmp.Or(opts.EditMode, "edit")
	if strings.TrimSpace(req.Prompt) == "" || len(req.Prompt) > 16<<10 || !opts.Valid() {
		return out, invalid("Provide valid image options and a prompt up to 16 KiB")
	}
	isolate := opts.EditMode == "remove_bg" || opts.EditMode == "extract_layer"
	if isolate {
		opts.Background = "transparent"
	}
	if opts.EditMode == "decompose" {
		out.Planes = req.Planes
		if len(out.Planes) == 0 {
			out.Planes = []string{"Clean Background", "Foreground Subject"}
		}
		if len(out.Planes) < 2 || len(out.Planes) > 4 {
			return out, invalid("Choose 2–4 planes, beginning with the clean background")
		}
		for _, name := range out.Planes {
			if strings.TrimSpace(name) == "" || len(name) > 256 {
				return out, invalid("Provide a short name for each plane")
			}
		}
		opts.Count, opts.Background = 1, ""
	}
	hasMask := l.Mask != nil && (l.Mask.Kind == "subject" || l.Mask.Kind == "alpha") && l.Mask.MaskSrc != ""
	useMask := hasMask
	if req.UseMask != nil {
		useMask = *req.UseMask
	}
	if useMask && !hasMask || opts.EditMode == "inpaint" && !useMask {
		return out, invalid("Inpainting needs a raster layer mask")
	}
	if err = resolveDesignEditor(ctx, runner, &req); err != nil {
		return out, err
	}
	folder, err := w.SidebarFolder(ctx, d.ProjectID)
	if err != nil {
		return out, err
	}
	disk, err := vault.Open(folder.Path)
	if err != nil {
		return out, err
	}
	defer disk.Close()
	run := ai.Request{Scope: ai.Scope{ProjectID: d.ProjectID, DocumentID: d.ID}, Harness: req.Harness, Model: req.Model, Dir: folder.Path, ImageOptions: &opts}
	defer func() { runner.DiscardStaged(run.Attachments) }()
	budget := int64(vault.MaxMediaBytes)
	attach := func(name string, data []byte) error {
		budget -= int64(len(data))
		if budget < 0 {
			return invalid("Layer and reference images exceed 16 MiB")
		}
		file, err := runner.StageAttachmentBytes(name, base64.StdEncoding.EncodeToString(data))
		if err == nil {
			run.Attachments = append(run.Attachments, file)
		}
		return err
	}
	asset := func(role, src string) error {
		f, media, err := disk.OpenMedia(src)
		if err != nil {
			return invalid("Could not open the layer or mask image")
		}
		defer f.Close()
		if !slices.Contains([]string{"image/png", "image/jpeg", "image/webp", "image/gif"}, media.MIME) {
			return invalid("Use a PNG, JPEG, WebP or GIF image for AI editing")
		}
		data, err := io.ReadAll(io.LimitReader(f, budget+1))
		if err != nil {
			return invalid("Could not read the layer or mask image")
		}
		return attach(role+filepath.Ext(src), data)
	}
	if err = asset("Target layer", l.Src); err != nil {
		return out, err
	}
	run.Prompt = "Return only the edited first image (target layer), keeping its framing and alignment. Edit mode: " + opts.EditMode + "."
	if useMask {
		if err = asset("Layer mask", l.Mask.MaskSrc); err != nil {
			return out, err
		}
		region := "white or opaque"
		if l.Mask.Invert {
			region = "black or transparent"
		}
		if opts.EditMode == "decompose" || isolate {
			run.Prompt += " The next image is a layer mask identifying the " + region + " subject region."
		} else {
			run.Prompt += " The next image is the layer mask. Edit only the " + region + " region and preserve everything else."
		}
	}
	if req.IncludeArtboardContext {
		data, err := w.PreviewDesign(ctx, d, false)
		if err != nil {
			return out, err
		}
		if err = attach("Artboard style reference.png", data); err != nil {
			return out, err
		}
		run.Prompt += " The final image is the full artboard for style and lighting reference only. Do not reproduce the layout."
	}
	if opts.AspectRatio != "" {
		run.Prompt += " Output aspect ratio: " + opts.AspectRatio + "."
	}
	if opts.ImageSize != "" {
		run.Prompt += " Resolution: " + opts.ImageSize + "."
	}
	if opts.Background == "transparent" {
		run.Prompt += " Use a transparent background."
		if isolate {
			run.Prompt += " If transparency is unavailable, use a flat contrasting magenta backdrop."
		}
	}
	run.Prompt += "\n\n" + strings.TrimSpace(req.Prompt)
	var before int
	run.SaveImage = func(ctx context.Context, name, data string) (string, error) {
		// Extra variants of one plane cannot substitute for another plane
		// with a different prompt and background setting.
		if len(out.Planes) > 0 && len(out.Images) > before {
			return "preview" + filepath.Ext(name), nil
		}
		mime := map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp"}[filepath.Ext(name)]
		if mime == "" || len(out.Images) >= 4 {
			return "", invalid("Invalid image variant")
		}
		out.Images = append(out.Images, ai.GeneratedImage{MIME: mime, Data: data})
		return "preview" + filepath.Ext(name), nil
	}
	run.ImageNotes = func(text string) {
		if text != "" {
			out.Text = strings.TrimSpace(out.Text + "\n" + text)
		}
	}
	base := run.Prompt
	for {
		before = len(out.Images)
		if len(out.Planes) > 0 {
			run.Prompt = base + "\nSeparate into these registered full-frame planes, back to front: " + strings.Join(out.Planes, ", ") + ". No labels or contact sheets. "
			if before == 0 {
				opts.Background = "opaque"
				run.Prompt += "Return ONLY the opaque clean background with all foreground elements removed and occluded areas filled."
			} else {
				opts.Background = "transparent"
				run.Prompt += "Return ONLY this isolated plane: " + out.Planes[before] + ". Preserve its original size and position. Use transparent pixels everywhere else. Never draw a checkerboard. Only if transparency is unavailable, use flat magenta #ff00ff."
			}
		}
		result, err := runner.RunSync(ctx, run)
		if err != nil {
			return DesignImagePreview{}, err
		}
		if result.Status != "done" || len(out.Images) == before {
			message := ""
			if n := len(result.Events); n > 0 && result.Events[n-1].Kind == "status" {
				message = result.Events[n-1].Text
			}
			return DesignImagePreview{}, invalid("%s", cmp.Or(message, "The model did not return an image."))
		}
		if len(out.Images) >= len(out.Planes) {
			break
		}
	}
	if isolate || len(out.Planes) > 0 {
		for i, img := range out.Images {
			if i >= len(out.Planes) {
				out.Planes = append(out.Planes, fmt.Sprintf("Cutout %d", i+1))
			}
			out.Images[i], err = cutoutImage(ctx, img, !isolate && i == 0)
			if err != nil {
				return DesignImagePreview{}, invalid("%s: %v", out.Planes[i], err)
			}
		}
	}
	return out, nil
}

func cutoutImage(ctx context.Context, img ai.GeneratedImage, background bool) (ai.GeneratedImage, error) {
	if len(img.Data) > base64.StdEncoding.EncodedLen(vault.MaxMediaBytes) {
		return ai.GeneratedImage{}, invalid("Image exceeds 16 MiB")
	}
	data, err := base64.StdEncoding.DecodeString(img.Data)
	if err != nil {
		return ai.GeneratedImage{}, invalid("Invalid cutout data")
	}
	png, err := masking.CutoutPNG(ctx, data, background)
	if err != nil {
		return ai.GeneratedImage{}, err
	}
	if len(png) > vault.MaxMediaBytes {
		return ai.GeneratedImage{}, invalid("Cutout exceeds 16 MiB")
	}
	return ai.GeneratedImage{MIME: "image/png", Data: base64.StdEncoding.EncodeToString(png)}, nil
}

// Save only reviewed images. Any failed import, stale version or scene
// validation error rolls back every asset created by this operation.
func (w *Workspace) ApplyDesignImages(ctx context.Context, id, layerID string, version int, output DesignImageOutput) (DesignDocument, error) {
	d, source, err := w.editableImage(ctx, id, layerID, version)
	if err != nil {
		return DesignDocument{}, err
	}
	cutouts := output.Mode == "cutouts"
	n := len(output.Images)
	if cutouts {
		if n < 2 || n > 4 || len(output.GroupName) > 256 {
			return DesignDocument{}, invalid("Choose 2–4 cutouts and a short group name")
		}
	} else if n != 1 || !slices.Contains([]string{"", "new_layer", "replace"}, output.Mode) {
		return DesignDocument{}, invalid("Choose new_layer, replace or cutouts")
	}
	disk, err := w.designDisk(ctx, d)
	if err != nil {
		return DesignDocument{}, err
	}
	defer disk.Close()
	var planes []design.Layer
	committed := false
	defer func() {
		if !committed {
			for _, l := range planes {
				_ = disk.DeleteMedia(l.Src)
			}
		}
	}()
	for i, img := range output.Images {
		if err = ctx.Err(); err != nil {
			return DesignDocument{}, err
		}
		name := fmt.Sprintf("Cutout %d", i+1)
		if i < len(output.Names) {
			name = cmp.Or(strings.TrimSpace(output.Names[i]), name)
		}
		if len(name) > 256 {
			return DesignDocument{}, invalid("Provide short cutout names")
		}
		if cutouts {
			img, err = cutoutImage(ctx, img, i == 0 && output.KeepBackground)
			if err != nil {
				return DesignDocument{}, invalid("%s: %v", name, err)
			}
		}
		ext := img.Extension()
		if ext == "" {
			return DesignDocument{}, invalid("Invalid image preview")
		}
		path, err := disk.ImportMediaBytes("ai-edit-"+uuid.NewString()[:12]+ext, img.Data)
		if err != nil {
			return DesignDocument{}, err
		}
		planes = append(planes, design.Layer{ID: uuid.NewString(), Name: name, Src: path})
	}
	var ops []design.Op
	if cutouts {
		name := cmp.Or(strings.TrimSpace(output.GroupName), cmp.Or(source.Name, "Image")+" · Cutouts")
		ops = design.CutoutOps(d.Scene, source, uuid.NewString(), name, output.HideSource, planes)
	} else {
		newID := ""
		if output.Mode != "replace" {
			newID = planes[0].ID
		}
		ops, err = design.ImageEditOps(d.Scene, layerID, planes[0].Src, newID)
		if err != nil {
			return DesignDocument{}, err
		}
	}
	d, err = w.ApplyDesignOps(ctx, id, version, ops)
	if err != nil {
		return DesignDocument{}, err
	}
	committed = true
	for _, l := range planes {
		event := change("import_media")
		event.media = l.Src
		event.project(d.ProjectID)
		w.emit(event)
	}
	return d, nil
}
