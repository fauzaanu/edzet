package export

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"

	"edzet/internal/presentations"
	"edzet/internal/vault"

	"github.com/dop251/goja"
)

//go:generate go run remote_slides_gen.go

// Run the desktop's pure slide renderer in a fresh runtime per request. Only
// trusted code is compiled. Deck data enters through JSON, never as source.
var slideProgram = sync.OnceValues(func() (*goja.Program, error) {
	return goja.Compile("slides.js", remoteSlideRenderer+`
	(function(input, mediaURL, emit) {
		const deck = JSON.parse(input);
		emit(slides.slideCSS + "</style></head><body><main class='ez-doc'>");
		for (const slide of deck.slides) {
			emit(slides.renderSlide(deck, slide, {media: "static", mediaURL}));
		}
	})`, true)
})

func RemoteSlides(ctx context.Context, deck presentations.Deck, disk *vault.Disk) ([]byte, error) {
	markup, err := remoteSlideHTML(ctx, deck, disk)
	if err != nil {
		return nil, err
	}
	return renderPagedPDF(ctx, markup)
}

func remoteSlideHTML(ctx context.Context, deck presentations.Deck, disk *vault.Disk) ([]byte, error) {
	if len(deck.Slides) == 0 || len(deck.Slides) > presentations.MaxSlides {
		return nil, errors.New("invalid slide count")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	program, err := slideProgram()
	if err != nil {
		return nil, err
	}
	input, err := json.Marshal(deck)
	if err != nil {
		return nil, err
	}
	vm := goja.New()
	stop := context.AfterFunc(ctx, func() { vm.Interrupt(ctx.Err()) })
	defer stop()
	fn, err := vm.RunProgram(program)
	if err != nil {
		return nil, err
	}
	render, ok := goja.AssertFunction(fn)
	if !ok {
		return nil, errors.New("slide renderer unavailable")
	}

	// Chromium prints the fixed-size slides directly. On macOS the injected
	// paginator reads the same dimensions and captures each slide separately.
	width, height := presentations.Dimensions(deck.Settings.Size)
	var buf bytes.Buffer
	fmt.Fprintf(&buf, `<!doctype html><html><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'; base-uri 'none'">
<template id="ez-pages" data-config='{"width":%[1]g,"height":%[2]g,"margin":"0"}'></template>
<style>@page {size:%[1]gpx %[2]gpx;margin:0}
html,body {margin:0;print-color-adjust:exact;-webkit-print-color-adjust:exact}
.ez-slide {break-inside:avoid;break-before:page}
.ez-slide:first-child {break-before:auto}
`, width, height)
	remaining := maxPDFMedia
	mediaURL := func(name string) string {
		if disk == nil || !strings.HasPrefix(name, "assets/") {
			return ""
		}
		file, kind, err := disk.OpenMedia(name)
		if err != nil {
			return ""
		}
		defer file.Close()
		if kind.Kind != "image" {
			return ""
		}
		info, err := file.Stat()
		if err != nil || info.Size() > vault.MaxMediaBytes || info.Size() > int64(remaining) {
			panic(vm.NewTypeError("slide media too large"))
		}
		data := make([]byte, info.Size())
		if _, err := io.ReadFull(file, data); err != nil {
			return ""
		}
		// SVG is always an inert image data URL, never inline markup.
		if kind.MIME != "image/svg+xml" && http.DetectContentType(data) != kind.MIME {
			return ""
		}
		remaining -= len(data)
		return "data:" + kind.MIME + ";base64," + base64.StdEncoding.EncodeToString(data)
	}
	emit := func(html string) {
		if buf.Len()+len(html) > MaxMarkup {
			panic(vm.NewTypeError("slide preview too large"))
		}
		buf.WriteString(html)
	}
	if _, err := render(goja.Undefined(), vm.ToValue(string(input)), vm.ToValue(mediaURL), vm.ToValue(emit)); err != nil {
		return nil, err
	}
	buf.WriteString("</main></body></html>")
	return buf.Bytes(), nil
}
