//go:build !darwin || !cgo

package masking

import "context"

type unsupportedSegmenter struct{}

func nativeSegmenter() Segmenter { return unsupportedSegmenter{} }

func (unsupportedSegmenter) Segment(context.Context, SegmentRequest) (SegmentResult, error) {
	return SegmentResult{}, ErrUnsupported
}
