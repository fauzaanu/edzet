//go:build darwin && cgo

package export

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework WebKit -framework CoreGraphics
#include <stdlib.h>
#include "pdf_webkit.h"
*/
import "C"

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"edzet/internal/docmodel"
	"edzet/internal/model"
)

const pdfHelper = "--edzet-webkit-pdf"

func init() {
	paged := len(os.Args) == 4 && os.Args[3] == pagedArg
	if (len(os.Args) != 3 && !paged) || os.Args[1] != pdfHelper || os.Getenv("EDZET_WEBKIT_PDF") != "1" {
		return
	}
	// WebKit and AppKit must start on the process's original main thread.
	runtime.LockOSThread()
	markup, err := io.ReadAll(io.LimitReader(os.Stdin, maxPDFMarkup+1))
	if err == nil && len(markup) <= maxPDFMarkup {
		if paged {
			err = nativePagedRender(markup, os.Args[2])
		} else {
			err = nativeRender(markup, os.Args[2])
		}
	} else if err == nil {
		err = errors.New("PDF input too large")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

const (
	maxPDFMarkup = 48 << 20
	pagedArg     = "paged"
)

func renderPDF(ctx context.Context, markup []byte) ([]byte, error) {
	return runPDFHelper(ctx, markup, false)
}

const richPDFMode = modePagedInjected

func renderPagedPDF(ctx context.Context, markup []byte) ([]byte, error) {
	return runPDFHelper(ctx, markup, true)
}

// renderRichPDF lays out fixed pages with the shared paginator. Content
// JavaScript stays off in WebKit; the helper injects the paginator itself.
func renderRichPDF(ctx context.Context, d Document, headHTML string) ([]byte, []string, error) {
	markup, warnings, err := richHTML(d, headHTML, modePagedInjected)
	if err != nil {
		return nil, nil, err
	}
	data, err := runPDFHelper(ctx, markup, true)
	return data, WarningStrings(warnings), err
}

func runPDFHelper(ctx context.Context, markup []byte, paged bool) ([]byte, error) {
	if len(markup) > maxPDFMarkup {
		return nil, &model.Error{Code: model.ErrValidation, Message: "PDF input too large"}
	}
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "edzet-pdf-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "document.pdf")
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	args := []string{pdfHelper, path}
	if paged {
		args = append(args, pagedArg)
	}
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Env = []string{"EDZET_WEBKIT_PDF=1", "HOME=" + os.Getenv("HOME"), "TMPDIR=" + os.TempDir()}
	cmd.Stdin = bytes.NewReader(markup)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &model.Error{Code: model.ErrUnavailable, Message: "WebKit could not render the PDF"}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) < 100 || !bytes.HasPrefix(data, []byte("%PDF-")) || !bytes.HasSuffix(bytes.TrimSpace(data), []byte("%%EOF")) {
		return nil, &model.Error{Code: model.ErrUnavailable, Message: "WebKit produced an invalid PDF"}
	}
	return data, nil
}

// PrintHTML shows the native print sheet for a prepared, escaped document
// and waits until the user prints or cancels. It never blocks the main
// thread: WebKit loads and the sheet runs on the app's own run loop.
func PrintHTML(markup []byte) (bool, error) {
	if len(markup) > maxPDFMarkup {
		return false, &model.Error{Code: model.ErrValidation, Message: "document too large to print"}
	}
	if !printing.TryLock() {
		return false, &model.Error{Code: model.ErrBusy, Message: "another print operation is active"}
	}
	defer printing.Unlock()
	html := C.CString(string(markup))
	defer C.free(unsafe.Pointer(html))
	err := statusError(int(C.edzetPrintDocument(html)))
	if errors.Is(err, errCancelled) {
		return false, nil
	}
	return err == nil, err
}

var printing sync.Mutex

var errCancelled = errors.New("print cancelled")

// nativeRender writes a PDF. It runs only in the PDF helper process.
func nativeRender(markup []byte, destination string) error {
	html := C.CString(string(markup))
	defer C.free(unsafe.Pointer(html))
	path := C.CString(destination)
	defer C.free(unsafe.Pointer(path))
	return statusError(int(C.edzetRenderPDF(html, path)))
}

func nativePagedRender(markup []byte, destination string) error {
	html := C.CString(string(markup))
	defer C.free(unsafe.Pointer(html))
	script := C.CString(docmodel.PaginateJS())
	defer C.free(unsafe.Pointer(script))
	path := C.CString(destination)
	defer C.free(unsafe.Pointer(path))
	return statusError(int(C.edzetRenderPagedPDF(html, script, path)))
}

func statusError(status int) error {
	switch status {
	case C.EdzetPrintOK:
		return nil
	case C.EdzetPrintCancelled:
		return errCancelled
	case C.EdzetPrintBusy:
		return &model.Error{Code: model.ErrBusy, Message: "another print operation is active"}
	case C.EdzetPrintNoWindow:
		return &model.Error{Code: model.ErrUnavailable, Message: "Bring the Edzet window to the front and close any open sheet, then print again"}
	default:
		return &model.Error{Code: model.ErrUnavailable, Message: fmt.Sprintf("WebKit could not print the document (%d)", status)}
	}
}
