//go:build darwin && cgo

package export

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework WebKit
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
	"time"
	"unsafe"

	"fusedocs/internal/model"
)

const pdfHelper = "--fusedocs-webkit-pdf"

func init() {
	if len(os.Args) != 3 || os.Args[1] != pdfHelper || os.Getenv("FUSEDOCS_WEBKIT_PDF") != "1" {
		return
	}
	// WebKit and AppKit must start on the process's original main thread.
	runtime.LockOSThread()
	markup, err := io.ReadAll(io.LimitReader(os.Stdin, maxPDFMarkup+1))
	if err == nil && len(markup) <= maxPDFMarkup {
		err = nativeRender(markup, os.Args[2])
	} else if err == nil {
		err = errors.New("PDF input too large")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

const maxPDFMarkup = 16 << 20

func renderPDF(ctx context.Context, markup []byte) ([]byte, error) {
	if len(markup) > maxPDFMarkup {
		return nil, &model.Error{Code: model.ErrValidation, Message: "PDF input too large"}
	}
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "fusedocs-pdf-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "document.pdf")
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, pdfHelper, path)
	cmd.Env = []string{"FUSEDOCS_WEBKIT_PDF=1", "HOME=" + os.Getenv("HOME"), "TMPDIR=" + os.TempDir()}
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

// PrintHTML shows the native print panel for a prepared, escaped document.
func PrintHTML(markup []byte) (bool, error) {
	err := nativeRender(markup, "")
	if errors.Is(err, errCancelled) {
		return false, nil
	}
	return err == nil, err
}

var errCancelled = errors.New("print cancelled")

func nativeRender(markup []byte, destination string) error {
	html := C.CString(string(markup))
	defer C.free(unsafe.Pointer(html))
	var path *C.char
	if destination != "" {
		path = C.CString(destination)
		defer C.free(unsafe.Pointer(path))
	}
	switch status := C.fusedocsRenderDocument(html, path); status {
	case 0:
		return nil
	case 1:
		return errCancelled
	case 2:
		return &model.Error{Code: model.ErrBusy, Message: "another print operation is active"}
	default:
		return &model.Error{Code: model.ErrUnavailable, Message: fmt.Sprintf("WebKit print operation failed (%d)", status)}
	}
}
