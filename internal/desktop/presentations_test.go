package desktop

import (
	"context"
	"errors"
	"strings"
	"testing"

	"edzet/internal/export"
	"edzet/internal/model"
)

func TestPresentationMarkupBounds(t *testing.T) {
	service := NewPresentationService(NewTestCoreGate(), nil, nil, nil)
	for name, markup := range map[string]string{
		"empty":     "",
		"too large": strings.Repeat("a", export.MaxMarkup+1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := service.PrintSlides(t.Context(), markup); !isValidation(err) {
				t.Fatalf("PrintSlides(%s) error = %v, want validation", name, err)
			}
			if _, err := service.SaveSlidesPDF(context.Background(), "Deck", markup); !isValidation(err) {
				t.Fatalf("SaveSlidesPDF(%s) error = %v, want validation", name, err)
			}
		})
	}
	if err := checkMarkup("<!doctype html><p>ok</p>"); err != nil {
		t.Fatalf("checkMarkup(valid) = %v", err)
	}
}

func isValidation(err error) bool {
	var failure *model.Error
	return errors.As(err, &failure) && failure.Code == model.ErrValidation
}
