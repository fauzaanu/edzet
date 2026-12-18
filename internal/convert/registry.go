package convert

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"edzet/internal/vault"
)

// Result is the output of a Converter. If File.Body is empty and Body is
// non-empty, Registry.Convert populates File.Body from Body.
type Result struct {
	File vault.File
	Body string
}

// Converter translates one or more file extensions into a vault document.
type Converter interface {
	Name() string
	Extensions() []string
	Convert(ctx context.Context, filename string, data []byte, saveAsset AssetSaver) (Result, error)
}

type funcConverter struct {
	name string
	exts []string
	fn   func(ctx context.Context, filename string, data []byte, saveAsset AssetSaver) (Result, error)
}

func (f funcConverter) Name() string         { return f.name }
func (f funcConverter) Extensions() []string { return append([]string(nil), f.exts...) }
func (f funcConverter) Convert(ctx context.Context, filename string, data []byte, saveAsset AssetSaver) (Result, error) {
	return f.fn(ctx, filename, data, saveAsset)
}

// Registry is a thread-safe collection of document importers keyed by file extension.
type Registry struct {
	mu         sync.RWMutex
	order      []string
	converters map[string]Converter
	byExt      map[string]Converter
	exts       []string
}

// NewRegistry returns an empty importer registry.
func NewRegistry() *Registry {
	return &Registry{
		converters: make(map[string]Converter),
		byExt:      make(map[string]Converter),
	}
}

func normalizeExt(ext string) string {
	ext = strings.ToLower(strings.TrimSpace(ext))
	if ext == "" {
		return ""
	}
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	return ext
}

// Register adds or replaces a converter in the registry.
func (r *Registry) Register(c Converter) {
	if c == nil || strings.TrimSpace(c.Name()) == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	name := c.Name()
	if _, exists := r.converters[name]; !exists {
		r.order = append(r.order, name)
	}
	r.converters[name] = c
	r.rebuildLocked()
}

// Unregister removes the named converter from the registry.
func (r *Registry) Unregister(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.converters[name]; !exists {
		return
	}
	delete(r.converters, name)
	filtered := r.order[:0]
	for _, n := range r.order {
		if n != name {
			filtered = append(filtered, n)
		}
	}
	r.order = filtered
	r.rebuildLocked()
}

func (r *Registry) rebuildLocked() {
	r.byExt = make(map[string]Converter)
	seen := make(map[string]bool)
	r.exts = r.exts[:0]
	for _, name := range r.order {
		c := r.converters[name]
		for _, raw := range c.Extensions() {
			ext := normalizeExt(raw)
			if ext == "" {
				continue
			}
			r.byExt[ext] = c
			if !seen[ext] {
				seen[ext] = true
				r.exts = append(r.exts, ext)
			}
		}
	}
}

// Supported returns a copy of all registered file extensions.
func (r *Registry) Supported() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]string(nil), r.exts...)
}

// Supports reports whether filename has a registered extension.
func (r *Registry) Supports(filename string) bool {
	ext := strings.ToLower(filepath.Ext(filename))
	if ext == "" {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.byExt[ext]
	return ok
}

// FileFilter returns a semicolon-separated glob pattern for file dialogs.
func (r *Registry) FileFilter() string {
	exts := r.Supported()
	if len(exts) == 0 {
		return ""
	}
	return "*" + strings.Join(exts, ";*")
}

// Convert validates filename and data, dispatches to the matching registered
// converter, and normalizes the resulting vault.File.
func (r *Registry) Convert(ctx context.Context, filename string, data []byte, saveAsset AssetSaver) (vault.File, error) {
	if err := ctx.Err(); err != nil {
		return vault.File{}, err
	}
	ext := strings.ToLower(filepath.Ext(filename))
	r.mu.RLock()
	conv := r.byExt[ext]
	r.mu.RUnlock()

	if conv == nil || !utf8.ValidString(filename) || len(filename) > 255 || strings.ContainsAny(filename, "/\\:") || strings.ContainsFunc(filename, unicode.IsControl) {
		return vault.File{}, fmt.Errorf("unsupported document filename")
	}
	if limit := SourceLimit(filename); len(data) > limit {
		return vault.File{}, fmt.Errorf("document exceeds %d MiB", limit>>20)
	}

	res, err := conv.Convert(ctx, filename, data, saveAsset)
	if err != nil {
		return vault.File{}, err
	}
	file := res.File
	if file.Body == "" && res.Body != "" {
		file.Body = res.Body
	}
	if len(file.Body) > MaxSourceBytes || !utf8.ValidString(file.Body) {
		return vault.File{}, fmt.Errorf("converted document exceeds the size limit or is not UTF-8")
	}
	if err := ctx.Err(); err != nil {
		return vault.File{}, err
	}
	if err := setMetadata(&file, filename); err != nil {
		return vault.File{}, err
	}
	return file, nil
}

// DefaultRegistry holds the built-in document converters and can be extended at runtime.
var DefaultRegistry = newDefaultRegistry()

func newDefaultRegistry() *Registry {
	reg := NewRegistry()
	reg.Register(funcConverter{
		name: "pdf",
		exts: []string{".pdf"},
		fn: func(ctx context.Context, _ string, data []byte, _ AssetSaver) (Result, error) {
			body, err := pdf(ctx, data)
			if err == nil && strings.TrimSpace(body) == "" {
				return Result{}, fmt.Errorf("PDF contains no selectable text. Run OCR first, then import again")
			}
			return Result{Body: body}, err
		},
	})
	reg.Register(funcConverter{
		name: "docx",
		exts: []string{".docx"},
		fn: func(_ context.Context, _ string, data []byte, saveAsset AssetSaver) (Result, error) {
			body, err := docx(data, saveAsset)
			return Result{Body: body}, err
		},
	})
	reg.Register(funcConverter{
		name: "platform-doc",
		exts: []string{".doc", ".rtf", ".odt", ".webarchive"},
		fn: func(ctx context.Context, filename string, data []byte, _ AssetSaver) (Result, error) {
			body, err := legacyDocument(ctx, filepath.Ext(strings.ToLower(filename)), data)
			return Result{Body: body}, err
		},
	})
	reg.Register(funcConverter{
		name: "html",
		exts: []string{".html", ".htm"},
		fn: func(_ context.Context, _ string, data []byte, _ AssetSaver) (Result, error) {
			body, err := htmlMarkdown(data)
			return Result{Body: body}, err
		},
	})
	reg.Register(funcConverter{
		name: "markdown",
		exts: append([]string{".md", ".markdown", ".txt"}, vault.Extensions()...),
		fn: func(_ context.Context, filename string, data []byte, _ AssetSaver) (Result, error) {
			file, err := textFile(filename, data)
			return Result{File: file}, err
		},
	})
	return reg
}
