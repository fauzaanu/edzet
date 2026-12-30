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

// Run the desktop's pure slide renderer in pooled runtimes. Only trusted code
// is compiled and initialized once per pooled VM. Deck data enters through
// JSON, never as source.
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

type pooledSlideVM struct {
	vm     *goja.Runtime
	render goja.Callable
}

var slideVMPool sync.Pool

func acquireSlideVM(program *goja.Program) (*pooledSlideVM, error) {
	if cached := slideVMPool.Get(); cached != nil {
		pvm := cached.(*pooledSlideVM)
		pvm.vm.ClearInterrupt()
		return pvm, nil
	}
	vm := goja.New()
	fn, err := vm.RunProgram(program)
	if err != nil {
		return nil, err
	}
	render, ok := goja.AssertFunction(fn)
	if !ok {
		return nil, errors.New("slide renderer unavailable")
	}
	return &pooledSlideVM{vm: vm, render: render}, nil
}

func RemoteSlides(ctx context.Context, deck presentations.Deck, disk *vault.Disk) ([]byte, error) {
	markup, err := remoteSlideHTML(ctx, deck, disk)
	if err != nil {
		return nil, err
	}
	return renderPagedPDF(ctx, markup)
}

// RemoteSlideSingle renders one slide from deck as a single-page PDF and
// returns its PDF point dimensions.
func RemoteSlideSingle(ctx context.Context, deck presentations.Deck, index int, disk *vault.Disk) ([]byte, PageDim, error) {
	if index < 0 || index >= len(deck.Slides) || len(deck.Slides) > presentations.MaxSlides {
		return nil, PageDim{}, errors.New("invalid slide index")
	}
	single := deck
	single.Slides = []presentations.Slide{deck.Slides[index]}
	markup, err := remoteSlideHTML(ctx, single, disk)
	if err != nil {
		return nil, PageDim{}, err
	}
	pdf, err := renderPagedPDF(ctx, markup)
	if err != nil {
		return nil, PageDim{}, err
	}
	w, h := presentations.Dimensions(deck.Settings.Size)
	return pdf, PageDim{Width: w * 0.75, Height: h * 0.75}, nil
}

// RemoteSlideDimensions returns the slide count and PDF point dimensions for deck.
func RemoteSlideDimensions(deck presentations.Deck) (int, PageDim) {
	w, h := presentations.Dimensions(deck.Settings.Size)
	return len(deck.Slides), PageDim{Width: w * 0.75, Height: h * 0.75}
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
	pvm, err := acquireSlideVM(program)
	if err != nil {
		return nil, err
	}
	vm := pvm.vm
	reusable := false
	interruptDone := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(interruptDone)
		vm.Interrupt(ctx.Err())
	})
	defer func() {
		// Only return the VM to the pool if the call succeeded without error
		// and context.AfterFunc was unregistered before it could fire. If an
		// interrupt ran or an error/panic occurred, wait for the interrupt
		// callback to finish and discard the VM so no state or race leaks.
		if !stop() {
			<-interruptDone
			return
		}
		if reusable {
			vm.ClearInterrupt()
			slideVMPool.Put(pvm)
		}
	}()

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
	mediaCache := make(map[string]string)
	mediaURL := func(name string) string {
		if disk == nil || !strings.HasPrefix(name, "assets/") {
			return ""
		}
		if cached, ok := mediaCache[name]; ok {
			return cached
		}
		file, kind, err := disk.OpenMedia(name)
		if err != nil {
			mediaCache[name] = ""
			return ""
		}
		defer file.Close()
		if kind.Kind != "image" {
			mediaCache[name] = ""
			return ""
		}
		info, err := file.Stat()
		if err != nil || info.Size() > vault.MaxMediaBytes || info.Size() > int64(remaining) {
			panic(vm.NewTypeError("slide media too large"))
		}
		data := make([]byte, info.Size())
		if _, err := io.ReadFull(file, data); err != nil {
			mediaCache[name] = ""
			return ""
		}
		// SVG is always an inert image data URL, never inline markup.
		if kind.MIME != "image/svg+xml" && http.DetectContentType(data) != kind.MIME {
			mediaCache[name] = ""
			return ""
		}
		mime := kind.MIME
		if mime != "image/svg+xml" {
			data, mime = downscaleRemoteImage(data, mime, remoteImageMaxEdge)
		}
		if len(data) > remaining {
			panic(vm.NewTypeError("slide media too large"))
		}
		remaining -= len(data)
		prefix := "data:" + mime + ";base64,"
		var uri strings.Builder
		uri.Grow(len(prefix) + base64.StdEncoding.EncodedLen(len(data)))
		uri.WriteString(prefix)
		enc := base64.NewEncoder(base64.StdEncoding, &uri)
		_, _ = enc.Write(data)
		_ = enc.Close()
		out := uri.String()
		mediaCache[name] = out
		return out
	}
	emit := func(html string) {
		if buf.Len()+len(html) > MaxMarkup {
			panic(vm.NewTypeError("slide preview too large"))
		}
		buf.WriteString(html)
	}
	if _, err := pvm.render(goja.Undefined(), vm.ToValue(string(input)), vm.ToValue(mediaURL), vm.ToValue(emit)); err != nil {
		return nil, err
	}
	reusable = true
	buf.WriteString("</main></body></html>")
	return buf.Bytes(), nil
}
