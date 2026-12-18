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
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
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

const (
	pdfHelper      = "--edzet-webkit-pdf"
	maxPDFMarkup   = 48 << 20
	pagedArg       = "paged"
	workerArg      = "worker"
	workerIdleTTL  = 5 * time.Minute
	workerMaxJobs  = 50
	workerPoolMax  = 2
)

type pdfWorkerRequest struct {
	Mode      string `json:"mode"`
	Dest      string `json:"dest,omitempty"`
	Dir       string `json:"dir,omitempty"`
	MarkupLen int    `json:"markupLen"`
}

type pdfWorkerEvent struct {
	Type      string  `json:"type"`
	PageCount int     `json:"pageCount,omitempty"`
	Index     int     `json:"index,omitempty"`
	Width     float64 `json:"width,omitempty"`
	Height    float64 `json:"height,omitempty"`
	Status    int     `json:"status,omitempty"`
}

func init() {
	if len(os.Args) < 3 || os.Args[1] != pdfHelper || os.Getenv("EDZET_WEBKIT_PDF") != "1" {
		return
	}
	if len(os.Args) == 3 && os.Args[2] == workerArg {
		runPDFWorkerLoop()
		os.Exit(0)
	}
	paged := len(os.Args) == 4 && os.Args[3] == pagedArg
	if len(os.Args) != 3 && !paged {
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

func runPDFWorkerLoop() {
	runtime.LockOSThread()
	reader := bufio.NewReaderSize(os.Stdin, 64<<10)
	var lenBuf [4]byte
	for {
		if _, err := io.ReadFull(reader, lenBuf[:]); err != nil {
			return
		}
		hdrLen := binary.BigEndian.Uint32(lenBuf[:])
		if hdrLen == 0 || hdrLen > 64<<10 {
			return
		}
		hdrBytes := make([]byte, hdrLen)
		if _, err := io.ReadFull(reader, hdrBytes); err != nil {
			return
		}
		var req pdfWorkerRequest
		if err := json.Unmarshal(hdrBytes, &req); err != nil || req.MarkupLen < 0 || req.MarkupLen > maxPDFMarkup {
			return
		}
		markup := make([]byte, req.MarkupLen)
		if _, err := io.ReadFull(reader, markup); err != nil {
			return
		}
		var status int
		switch req.Mode {
		case "plain":
			status = nativeRenderStatus(markup, req.Dest)
		case "paged":
			status = nativePagedRenderStatus(markup, req.Dest)
		case "progressive":
			status = nativeProgressiveRenderStatus(markup, req.Dir, 1)
		default:
			status = C.EdzetPrintLoadFailed
		}
		if _, err := fmt.Fprintf(os.Stdout, "{\"type\":\"done\",\"status\":%d}\n", status); err != nil {
			return
		}
	}
}

type pdfWorker struct {
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	stdout   *bufio.Reader
	jobs     int
	idleStop *time.Timer
	mu       sync.Mutex
	closed   bool
}

func (w *pdfWorker) close() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	if w.idleStop != nil {
		w.idleStop.Stop()
		w.idleStop = nil
	}
	w.mu.Unlock()
	_ = w.stdin.Close()
	go func() {
		done := make(chan struct{})
		go func() {
			_ = w.cmd.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			if w.cmd.Process != nil {
				_ = w.cmd.Process.Kill()
			}
			<-done
		}
	}()
}

func (w *pdfWorker) kill() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	if w.idleStop != nil {
		w.idleStop.Stop()
		w.idleStop = nil
	}
	w.mu.Unlock()
	_ = w.stdin.Close()
	if w.cmd.Process != nil {
		_ = w.cmd.Process.Kill()
	}
	go func() { _ = w.cmd.Wait() }()
}

func spawnPDFWorker() (*pdfWorker, error) {
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(executable, pdfHelper, workerArg)
	cmd.Env = []string{"EDZET_WEBKIT_PDF=1", "HOME=" + os.Getenv("HOME"), "TMPDIR=" + os.TempDir()}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdoutPipe.Close()
		return nil, err
	}
	return &pdfWorker{
		cmd:    cmd,
		stdin:  stdin,
		stdout: bufio.NewReaderSize(stdoutPipe, 16<<10),
	}, nil
}

type pdfWorkerPool struct {
	mu   sync.Mutex
	idle []*pdfWorker
}

var darwinPDFPool pdfWorkerPool

func (p *pdfWorkerPool) acquire() (*pdfWorker, bool, error) {
	p.mu.Lock()
	for len(p.idle) > 0 {
		n := len(p.idle) - 1
		w := p.idle[n]
		p.idle = p.idle[:n]
		w.mu.Lock()
		if w.idleStop != nil {
			w.idleStop.Stop()
			w.idleStop = nil
		}
		closed := w.closed
		w.mu.Unlock()
		if !closed {
			p.mu.Unlock()
			return w, true, nil
		}
	}
	p.mu.Unlock()
	w, err := spawnPDFWorker()
	return w, false, err
}

func (p *pdfWorkerPool) release(w *pdfWorker) {
	if w == nil {
		return
	}
	w.mu.Lock()
	if w.closed || w.jobs >= workerMaxJobs {
		w.mu.Unlock()
		w.close()
		return
	}
	w.mu.Unlock()

	p.mu.Lock()
	if len(p.idle) >= workerPoolMax {
		p.mu.Unlock()
		w.close()
		return
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		p.mu.Unlock()
		return
	}
	w.idleStop = time.AfterFunc(workerIdleTTL, func() {
		p.evict(w)
	})
	w.mu.Unlock()
	p.idle = append(p.idle, w)
	p.mu.Unlock()
}

func (p *pdfWorkerPool) evict(target *pdfWorker) {
	p.mu.Lock()
	for i, w := range p.idle {
		if w == target {
			p.idle = append(p.idle[:i], p.idle[i+1:]...)
			p.mu.Unlock()
			target.close()
			return
		}
	}
	p.mu.Unlock()
}

func (w *pdfWorker) send(req pdfWorkerRequest, markup []byte) error {
	req.MarkupLen = len(markup)
	hdr, err := json.Marshal(req)
	if err != nil {
		return err
	}
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(hdr)))
	if _, err := w.stdin.Write(lenBuf[:]); err != nil {
		return err
	}
	if _, err := w.stdin.Write(hdr); err != nil {
		return err
	}
	if _, err := w.stdin.Write(markup); err != nil {
		return err
	}
	return nil
}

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
	dir, err := os.MkdirTemp("", "edzet-pdf-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "document.pdf")
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()

	mode := "plain"
	if paged {
		mode = "paged"
	}
	for attempt := range 2 {
		w, reused, err := darwinPDFPool.acquire()
		if err != nil {
			return nil, err
		}
		stopKill := context.AfterFunc(ctx, w.kill)
		err = w.send(pdfWorkerRequest{Mode: mode, Dest: path}, markup)
		var ev pdfWorkerEvent
		if err == nil {
			line, readErr := w.stdout.ReadBytes('\n')
			if readErr != nil {
				err = readErr
			} else if unmarshalErr := json.Unmarshal(line, &ev); unmarshalErr != nil {
				err = unmarshalErr
			}
		}
		stopKill()
		if err != nil {
			w.kill()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if reused && attempt == 0 {
				continue
			}
			return nil, &model.Error{Code: model.ErrUnavailable, Message: "WebKit could not render the PDF"}
		}
		w.jobs++
		if ev.Type != "done" || ev.Status != C.EdzetPrintOK {
			w.close()
			return nil, &model.Error{Code: model.ErrUnavailable, Message: "WebKit could not render the PDF"}
		}
		darwinPDFPool.release(w)
		break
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

// renderProgressivePDF paginates markup once in a warm WebKit worker, emits
// page metadata immediately via onMeta, then delivers each page's single-page
// PDF via onPage as soon as it finishes. Cancelling ctx aborts remaining pages.
func renderProgressivePDF(ctx context.Context, markup []byte, onMeta func(int, []PageDim), onPage func(ProgressivePage)) error {
	if len(markup) > maxPDFMarkup {
		return &model.Error{Code: model.ErrValidation, Message: "PDF input too large"}
	}
	dir, err := os.MkdirTemp("", "edzet-pdf-prog-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()

	for attempt := range 2 {
		w, reused, err := darwinPDFPool.acquire()
		if err != nil {
			return err
		}
		stopKill := context.AfterFunc(ctx, w.kill)
		err = w.send(pdfWorkerRequest{Mode: "progressive", Dir: dir}, markup)
		gotAny := false
		var doneStatus int
		done := false
		for err == nil && !done {
			line, readErr := w.stdout.ReadBytes('\n')
			if readErr != nil {
				err = readErr
				break
			}
			var ev pdfWorkerEvent
			if unmarshalErr := json.Unmarshal(line, &ev); unmarshalErr != nil {
				err = unmarshalErr
				break
			}
			gotAny = true
			switch ev.Type {
			case "meta":
				if ev.PageCount < 1 || ev.PageCount > 2000 {
					err = errors.New("invalid page count")
					break
				}
				if onMeta != nil {
					dims := make([]PageDim, ev.PageCount)
					for i := range dims {
						dims[i] = PageDim{Width: ev.Width, Height: ev.Height}
					}
					onMeta(ev.PageCount, dims)
				}
			case "page":
				pagePath := filepath.Join(dir, fmt.Sprintf("page-%d.pdf", ev.Index))
				pdfBytes, readFileErr := os.ReadFile(pagePath)
				_ = os.Remove(pagePath)
				if readFileErr != nil || len(pdfBytes) < 100 || !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
					err = errors.New("invalid progressive page PDF")
					break
				}
				if onPage != nil {
					onPage(ProgressivePage{
						Index:  ev.Index,
						Width:  ev.Width,
						Height: ev.Height,
						PDF:    pdfBytes,
					})
				}
			case "done":
				doneStatus = ev.Status
				done = true
			}
		}
		stopKill()
		if err != nil {
			w.kill()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if reused && !gotAny && attempt == 0 {
				continue
			}
			return &model.Error{Code: model.ErrUnavailable, Message: "WebKit could not render the PDF"}
		}
		w.jobs++
		if doneStatus != C.EdzetPrintOK {
			w.close()
			return &model.Error{Code: model.ErrUnavailable, Message: "WebKit could not render the PDF"}
		}
		darwinPDFPool.release(w)
		return nil
	}
	return &model.Error{Code: model.ErrUnavailable, Message: "WebKit could not render the PDF"}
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
	return statusError(nativeRenderStatus(markup, destination))
}

func nativeRenderStatus(markup []byte, destination string) int {
	html := C.CString(string(markup))
	defer C.free(unsafe.Pointer(html))
	path := C.CString(destination)
	defer C.free(unsafe.Pointer(path))
	return int(C.edzetRenderPDF(html, path))
}

func nativePagedRender(markup []byte, destination string) error {
	return statusError(nativePagedRenderStatus(markup, destination))
}

func nativePagedRenderStatus(markup []byte, destination string) int {
	html := C.CString(string(markup))
	defer C.free(unsafe.Pointer(html))
	script := C.CString(docmodel.PaginateJS())
	defer C.free(unsafe.Pointer(script))
	path := C.CString(destination)
	defer C.free(unsafe.Pointer(path))
	return int(C.edzetRenderPagedPDF(html, script, path))
}

func nativeProgressiveRenderStatus(markup []byte, dirPath string, outFD int) int {
	html := C.CString(string(markup))
	defer C.free(unsafe.Pointer(html))
	script := C.CString(docmodel.PaginateJS())
	defer C.free(unsafe.Pointer(script))
	dir := C.CString(dirPath)
	defer C.free(unsafe.Pointer(dir))
	return int(C.edzetRenderProgressivePDF(html, script, dir, C.int(outFD)))
}

// PDFEngineAvailable reports whether a PDF rendering engine is available on
// this host. macOS cgo builds always use native WebKit.
func PDFEngineAvailable() (bool, error) {
	return true, nil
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
