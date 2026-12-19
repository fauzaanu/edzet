package masking

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"

	"edzet/internal/model"
)

// Target selects what native segmentation keeps.
type Target string

const (
	TargetSubject Target = "subject"
	TargetPerson  Target = "person"
	TargetObject  Target = "object"
)

const (
	// A mask covering less than this fraction of the image found nothing.
	minCoverage = 0.001
	// A mask covering more than this fraction removes nothing.
	maxCoverage = 0.999
)

// ErrUnsupported reports that native segmentation is unavailable on this platform.
var ErrUnsupported error = &model.Error{Code: model.ErrUnavailable, Message: "Native object masking needs macOS 14 and person masking needs macOS 12. Use subject isolation by color on other systems."}

// NPoint is a position normalized to 0..1 from the image's top-left corner.
type NPoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// NBox is a rectangle normalized to 0..1 from the image's top-left corner.
type NBox struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// Instance is a detected foreground object. ID is Vision's 1-based instance
// number and the rectangle is normalized to 0..1 from the top-left corner.
type Instance struct {
	ID int     `json:"id"`
	X  float64 `json:"x"`
	Y  float64 `json:"y"`
	W  float64 `json:"w"`
	H  float64 `json:"h"`
}

// SegmentRequest describes one segmentation. For TargetObject at least one of
// Instances, Point, or Box selects the objects to keep; several selectors keep
// the union of their matches. Detect lists the objects without a mask.
type SegmentRequest struct {
	Image     []byte  `json:"-"`
	Target    Target  `json:"target"`
	Instances []int   `json:"instances,omitempty"`
	Point     *NPoint `json:"point,omitempty"`
	Box       *NBox   `json:"box,omitempty"`
	Detect    bool    `json:"detect,omitempty"`
}

// SegmentResult holds an opaque 8-bit grayscale PNG mask, white where the
// image is kept, at the decoded size of the source image (EXIF orientation
// applied, longest side capped at 4096 px).
type SegmentResult struct {
	Mask      []byte     `json:"-"`
	Width     int        `json:"width"`
	Height    int        `json:"height"`
	Coverage  float64    `json:"coverage"`
	Warning   string     `json:"warning,omitempty"`
	Instances []Instance `json:"instances,omitempty"`
}

// Segmenter is the native engine behind Service. It reports an empty mask as
// zero coverage, not as an error; Service turns that into a validation error.
type Segmenter interface {
	Segment(ctx context.Context, req SegmentRequest) (SegmentResult, error)
}

// Service validates segmentation requests and runs them on a Segmenter.
type Service struct {
	segmenter Segmenter
}

// NewService uses segmenter, or Apple Vision where it is available when nil.
func NewService(segmenter Segmenter) *Service {
	if segmenter == nil {
		segmenter = nativeSegmenter()
	}
	return &Service{segmenter: segmenter}
}

func invalid(message string) error {
	return &model.Error{Code: model.ErrValidation, Message: message}
}

// ErrUnsupportedFormat reports an image the engine cannot decode, such as SVG.
var ErrUnsupportedFormat error = invalid("unsupported image format")

// Segment runs the request. A mask that selects (almost) nothing is rejected
// with a validation error, and one that selects (almost) everything succeeds
// with a Warning.
func (s *Service) Segment(ctx context.Context, req SegmentRequest) (SegmentResult, error) {
	if err := ctx.Err(); err != nil {
		return SegmentResult{}, err
	}
	if err := validateRequest(req); err != nil {
		return SegmentResult{}, err
	}
	result, err := s.segmenter.Segment(ctx, req)
	if err != nil {
		return SegmentResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return SegmentResult{}, err
	}
	if req.Detect {
		result.Mask = nil
		return result, nil
	}
	if len(result.Mask) == 0 || result.Coverage < minCoverage {
		return SegmentResult{}, invalid(emptyMessage(req.Target))
	}
	if result.Width <= 0 || result.Height <= 0 {
		return SegmentResult{}, fmt.Errorf("segmentation returned no image size")
	}
	if result.Coverage > maxCoverage {
		result.Warning = fullCoverageWarning(req.Target)
	}
	return result, nil
}

// Detect lists the foreground objects that TargetObject can select.
func (s *Service) Detect(ctx context.Context, image []byte) ([]Instance, error) {
	result, err := s.Segment(ctx, SegmentRequest{Image: image, Target: TargetObject, Detect: true})
	if err != nil {
		return nil, err
	}
	instances := slices.Clone(result.Instances)
	if instances == nil {
		instances = []Instance{}
	}
	return instances, nil
}

func emptyMessage(target Target) string {
	switch target {
	case TargetPerson:
		return "no person found"
	case TargetObject:
		return "no matching object found"
	default:
		return "no subject found"
	}
}

func fullCoverageWarning(target Target) string {
	switch target {
	case TargetPerson:
		return "The person fills almost the whole image, so the mask hides almost nothing."
	case TargetObject:
		return "The selected objects fill almost the whole image, so the mask hides almost nothing."
	default:
		return "The subject fills almost the whole image, so the mask hides almost nothing."
	}
}

func unit(value float64) bool { return finite(value) && value >= 0 && value <= 1 }

func validateRequest(req SegmentRequest) error {
	if len(req.Image) == 0 {
		return invalid("image data is required")
	}
	if looksLikeSVG(req.Image) {
		return ErrUnsupportedFormat
	}
	switch req.Target {
	case TargetSubject, TargetPerson, TargetObject:
	default:
		if !req.Detect {
			return invalid("target must be subject, person, or object")
		}
	}
	selects := len(req.Instances) > 0 || req.Point != nil || req.Box != nil
	if selects && req.Target != TargetObject {
		return invalid("instances, point, and box apply only to the object target")
	}
	if req.Target == TargetObject && !req.Detect && !selects {
		return invalid("the object target needs instances, a point, or a box")
	}
	for _, id := range req.Instances {
		if id < 1 || id > 255 {
			return invalid("instance IDs must be Vision instance numbers from 1 to 255")
		}
	}
	if p := req.Point; p != nil && (!unit(p.X) || !unit(p.Y)) {
		return invalid("point x and y must be between 0 and 1")
	}
	if b := req.Box; b != nil && (!unit(b.X) || !unit(b.Y) || !finite(b.Width) || !finite(b.Height) ||
		b.Width <= 0 || b.Height <= 0 || b.X+b.Width > 1+1e-9 || b.Y+b.Height > 1+1e-9) {
		return invalid("box must have a positive size and stay within 0 to 1")
	}
	return nil
}

// looksLikeSVG spots vector images, which the raster decoder cannot read.
func looksLikeSVG(data []byte) bool {
	head := data[:min(len(data), 2048)]
	head = bytes.TrimPrefix(head, []byte("\xef\xbb\xbf"))
	head = bytes.TrimLeft(head, " \t\r\n")
	if len(head) == 0 || head[0] != '<' {
		return false
	}
	lower := strings.ToLower(string(head))
	return strings.HasPrefix(lower, "<svg") || (strings.HasPrefix(lower, "<?xml") || strings.HasPrefix(lower, "<!doctype svg")) && strings.Contains(lower, "<svg")
}
