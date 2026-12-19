//go:build darwin && cgo

package masking

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework Vision -framework CoreImage -framework CoreVideo -framework ImageIO -framework CoreGraphics
#include <stdlib.h>
#include "vision_darwin.h"
*/
import "C"

import (
	"context"
	"errors"
	"sync"
	"unsafe"
)

// visionSegmenter runs Apple's Vision framework in-process. Requests are
// serialized so concurrent masks cannot exhaust memory or the GPU.
type visionSegmenter struct{ mu sync.Mutex }

var vision = &visionSegmenter{}

func nativeSegmenter() Segmenter { return vision }

func (v *visionSegmenter) Segment(ctx context.Context, req SegmentRequest) (SegmentResult, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return SegmentResult{}, err
	}
	if len(req.Image) == 0 {
		return SegmentResult{}, ErrUnsupportedFormat
	}
	target := C.int(C.EdzetTargetSubject)
	switch req.Target {
	case TargetPerson:
		target = C.EdzetTargetPerson
	case TargetObject:
		target = C.EdzetTargetObject
	}
	ids := make([]C.int, len(req.Instances))
	for i, id := range req.Instances {
		ids[i] = C.int(id)
	}
	var idPointer *C.int
	if len(ids) > 0 {
		idPointer = &ids[0]
	}
	var hasPoint, hasBox C.int
	var px, py, bx, by, bw, bh C.double
	if req.Point != nil {
		hasPoint, px, py = 1, C.double(req.Point.X), C.double(req.Point.Y)
	}
	if req.Box != nil {
		hasBox, bx, by, bw, bh = 1, C.double(req.Box.X), C.double(req.Box.Y), C.double(req.Box.Width), C.double(req.Box.Height)
	}
	detect := C.int(0)
	if req.Detect {
		detect = 1
	}

	var out C.EdzetSegmentResult
	C.EdzetSegment((*C.uchar)(unsafe.Pointer(&req.Image[0])), C.size_t(len(req.Image)), target, detect,
		idPointer, C.int(len(ids)), hasPoint, px, py, hasBox, bx, by, bw, bh, &out)
	defer C.EdzetFreeResult(&out)

	switch out.status {
	case C.EdzetStatusOK:
	case C.EdzetStatusUnavailable:
		return SegmentResult{}, ErrUnsupported
	case C.EdzetStatusUnsupportedFormat:
		return SegmentResult{}, ErrUnsupportedFormat
	default:
		message := "Vision could not segment the image"
		if out.message != nil {
			message = C.GoString(out.message)
		}
		return SegmentResult{}, errors.New(message)
	}
	result := SegmentResult{Width: int(out.width), Height: int(out.height), Coverage: float64(out.coverage)}
	if out.png != nil && out.pngLength > 0 {
		result.Mask = C.GoBytes(unsafe.Pointer(out.png), C.int(out.pngLength))
	}
	if out.instanceCount > 0 {
		for _, item := range unsafe.Slice(out.instances, int(out.instanceCount)) {
			result.Instances = append(result.Instances, Instance{
				ID: int(item.id), X: float64(item.x), Y: float64(item.y), W: float64(item.w), H: float64(item.h),
			})
		}
	}
	return result, nil
}
