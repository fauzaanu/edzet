package mcp

import (
	"context"
	"strings"

	"edzet/internal/design"
	"edzet/internal/design/icons"
	"edzet/internal/model"
	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const layerGuide = ` Layers use kind text|rect|ellipse|line|image|icon|group, width,height and optional id,parentId,x,y,rotation,opacity (0–1),visible,locked,blendMode (normal|multiply|screen|overlay|soft-light). Text: content,fontFamily,fontSize,fontWeight,lineHeight,letterSpacing,color,align (start|end|left|center|right),direction (auto|rtl|ltr),autoFit,highlightBg,highlightPadding,outlineColor,outlineWidth. Image: src "assets/file.png",fit (cover|contain|fill),zoom,focalX,focalY,cropX,cropY,cropW,cropH (normalized). Icon: iconName e.g. sun. Shapes: fill,stroke,strokeWidth,cornerRadius. fillGradient or artboard.backgroundGradient: {type:linear|radial,angle:90,stops:[{offset:0,color:"#fff"},{offset:1,color:"#123"}]}. effects: {brightness:1,contrast:1,saturation:1,exposure:0,blur:0,hue:0,vibrance:0,temperature:0,tint:0,highlights:0,shadows:0,grayscale:0,sepia:0,invert:0,vignette:0,duotone:{enabled:true,shadow:"#123",highlight:"#fed",intensity:1},colorGrade:{shadows:"#035",midtones:"#fab",highlights:"#ffe",intensity:0.3},shadow:{x:1,y:4,blur:8,color:"#00000066"}}. Non-text mask: {kind:clip-shape|gradient|text-clip|subject|alpha,invert:false,feather:0} with shape rounded|pill|arch|star|circle|hexagon, gradient direction down|up|left|right|radial, text + font fields, or maskSrc "assets/matte.png". See edzet_design_catalog for examples.`

var designOps = []any{"add_layer", "update_layer", "delete_layers", "reorder_layers", "group_layers", "ungroup_layer", "align_layers", "distribute_layers", "update_artboard", "apply_smart_scrim"}
var layerKinds = []any{"text", "rect", "ellipse", "line", "image", "icon", "group"}

// Keep the open-file vocabulary extensible while advertising the discriminators
// to both direct calls and clients that discover tools by name.
func describeDesignInput(schema *jsonschema.Schema, edit bool) {
	var layer *jsonschema.Schema
	if edit {
		op := schema.Properties["operations"].Items.Properties
		op["op"].Enum = designOps
		layer = op["layer"]
	} else {
		layer = schema.Properties["layers"].Items
	}
	// Derive the complete nested field shapes from the file format. Editors
	// can omit defaults and retain extension keys from future file versions.
	fields, err := jsonschema.For[design.Layer](nil)
	if err != nil {
		panic(err)
	}
	layer.Required = []string{"kind", "width", "height"}
	layer.Properties = fields.Properties
	layer.Properties["kind"].Enum = layerKinds
	layer.Properties["mask"].Properties["kind"].Enum = []any{"none", "clip-shape", "gradient", "text-clip", "subject", "alpha"}
	layer.Properties["blendMode"].Enum = []any{"normal", "multiply", "screen", "overlay", "soft-light", ""}
	layer.Properties["fit"].Enum = []any{"cover", "contain", "fill", ""}
	layer.Properties["direction"].Enum = []any{"auto", "rtl", "ltr", ""}
	layer.Properties["align"].Enum = []any{"start", "end", "left", "right", "center", ""}
	layer.Properties["fillGradient"].Properties["type"].Enum = []any{"linear", "radial"}
	layer.Properties["shadow"].Required = nil
	layer.Properties["effects"].Properties["shadow"].Required = nil
	if edit {
		effects, err := jsonschema.For[*design.Effects](nil)
		if err != nil {
			panic(err)
		}
		effects.Properties["shadow"].Required = nil
		allowDesignExtras(effects)
		schema.Properties["operations"].Items.Properties["patch"].Properties = map[string]*jsonschema.Schema{"effects": effects}
	} else {
		artboard, err := jsonschema.For[design.Artboard](nil)
		if err != nil {
			panic(err)
		}
		artboard.Properties["backgroundGradient"].Properties["type"].Enum = []any{"linear", "radial"}
		schema.Properties["artboard"].Properties = artboard.Properties
		allowDesignExtras(schema.Properties["artboard"])
	}
	allowDesignExtras(layer)
}

func allowDesignExtras(s *jsonschema.Schema) {
	if s == nil {
		return
	}
	if len(s.Properties) > 0 {
		s.AdditionalProperties = nil

	}
	for _, nested := range s.Properties {
		allowDesignExtras(nested)
	}
	allowDesignExtras(s.Items)
}

type catalogInput struct {
	IconQuery string `json:"iconQuery,omitempty"`
	IconLimit int    `json:"iconLimit,omitempty" jsonschema:"1 to 60, default 60"`
}
type designCatalog struct {
	Presets   map[string]design.Preset `json:"presets"`
	SafeZones map[string][]design.Zone `json:"safeZones"`
	Icons     []string                 `json:"icons"`
	IconCount int                      `json:"iconCount"`
	Schema    map[string]any           `json:"schema"`
}

func catalogDesign(_ context.Context, _ *sdk.CallToolRequest, in catalogInput) (designCatalog, error) {
	if in.IconLimit == 0 {
		in.IconLimit = 60
	}
	if in.IconLimit < 1 || in.IconLimit > 60 {
		return designCatalog{}, &model.Error{Code: model.ErrValidation, Message: "Use an iconLimit from 1 to 60"}
	}
	all := icons.Names()
	names := []string{}
	query := strings.ToLower(strings.TrimSpace(in.IconQuery))
	for _, name := range all {
		if strings.Contains(name, query) && len(names) < in.IconLimit {
			names = append(names, name)
		}
	}
	gradient := design.Gradient{Type: "linear", Angle: 90, Stops: []design.Stop{{Offset: 0, Color: "#123"}, {Offset: 1, Color: "#fed"}}}
	shadow := design.Shadow{Color: "#00000066", X: 2, Y: 5, Blur: 10}
	schema := map[string]any{
		"layerKinds":   layerKinds,
		"layer":        map[string]any{"kind": "image", "src": "assets/coast.png", "id": "hero", "x": 0, "y": 0, "width": 800, "height": 500, "opacity": 1, "blendMode": "normal"},
		"text":         map[string]any{"content": "Island", "fontFamily": "Source Serif 4", "fontSize": 72, "fontWeight": 700, "align": "start", "direction": "auto", "highlightBg": "#fed", "outlineColor": "#123", "outlineWidth": 1},
		"image":        map[string]any{"src": "assets/coast.png", "fit": "cover", "focalX": .5, "focalY": .5, "cropX": 0, "cropY": 0, "cropW": 1, "cropH": 1},
		"icon":         map[string]any{"iconName": "sun", "color": "#123"},
		"shape":        map[string]any{"fill": "#fed", "stroke": "#123", "strokeWidth": 2, "cornerRadius": 24},
		"fillGradient": gradient, "backgroundGradient": gradient, "gradientTypes": []string{"linear", "radial"},
		"mask":   []design.Mask{{Kind: "clip-shape", Shape: "arch", Feather: 8, Invert: true}, {Kind: "text-clip", Text: "Island", FontFamily: "Source Serif 4", FontSize: 96, FontWeight: 700, Align: "center", Direction: "auto", LineHeight: 1.2, LetterSpacing: 1}, {Kind: "gradient", Direction: "radial"}, {Kind: "subject", MaskSrc: "assets/mask-example.png"}, {Kind: "alpha", MaskSrc: "assets/matte.png"}},
		"shadow": shadow, "effects": map[string]any{"brightness": 1, "contrast": 1, "saturation": 1, "exposure": 0, "blur": 0, "hue": 0, "vibrance": 0, "temperature": 0, "tint": 0, "highlights": 0, "shadows": 0, "grayscale": 0, "sepia": 0, "invert": 0, "vignette": 0,
			"duotone":    design.DuotoneEffect{Enabled: new(true), Shadow: "#123", Highlight: "#fed", Intensity: new(1.0)},
			"colorGrade": design.ColorGradeEffect{Shadows: "#035", Midtones: "#fab", Highlights: "#ffe", Intensity: new(0.3)}, "shadow": shadow},
		"operations":  []string{"add_layer(layer)", "update_layer(id,patch)", "delete_layers(ids)", "reorder_layers(ids in complete paint order)", "group_layers(id,ids)", "ungroup_layer(id)", "align_layers(ids,align: left|center|right|top|middle|bottom)", "distribute_layers(ids,axis: x|y)", "update_artboard(patch)", "apply_smart_scrim(id of text)"},
		"editExample": map[string]any{"op": "update_layer", "id": "hero", "patch": map[string]any{"mask": design.Mask{Kind: "clip-shape", Shape: "circle"}}},
	}
	return designCatalog{design.Presets, design.SafeZones, names, len(all), schema}, nil
}
