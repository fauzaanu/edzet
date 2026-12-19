//go:build !darwin || !cgo

package masking

import (
	"errors"
	"testing"
)

func TestSegmentationIsUnsupportedWithoutVision(t *testing.T) {
	_, err := NewService(nil).Segment(t.Context(), SegmentRequest{Image: rasterBytes(t), Target: TargetSubject})
	if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("got %v", err)
	}
}
