package fonts

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"edzet/internal/model"

	"golang.org/x/image/font/sfnt"
)

const (
	maxFontBytes = 64 << 20
	maxWalkDepth = 4
)

var (
	cacheMu sync.Mutex
	cached  []model.SystemFont
)

// List returns deduplicated, case-insensitively sorted bundled and system fonts.
// Results are cached in memory unless refresh is true.
func List(ctx context.Context, refresh bool) ([]model.SystemFont, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cacheMu.Lock()
	defer cacheMu.Unlock()

	if !refresh && cached != nil {
		return slices.Clone(cached), nil
	}
	fonts, err := ScanDirs(ctx, platformFontDirs())
	if err != nil {
		return nil, err
	}
	for _, family := range families {
		if !slices.ContainsFunc(fonts, func(f model.SystemFont) bool { return strings.EqualFold(family.Family, f.Family) }) {
			fonts = append(fonts, family)
		}
	}
	slices.SortFunc(fonts, func(a, b model.SystemFont) int {
		return strings.Compare(strings.ToLower(a.Family), strings.ToLower(b.Family))
	})
	cached = fonts
	return slices.Clone(cached), nil
}

// ScanDirs scans the provided directories for .ttf, .otf, and .ttc fonts.
func ScanDirs(ctx context.Context, dirs []string) ([]model.SystemFont, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	byFamily := make(map[string]model.SystemFont)
	var buf sfnt.Buffer

	for _, root := range dirs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if root == "" {
			continue
		}
		info, err := os.Lstat(root)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			continue
		}
		err = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if walkErr != nil {
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return nil
			}
			depth := 0
			if rel != "." {
				depth = strings.Count(rel, string(os.PathSeparator)) + 1
			}
			if d.IsDir() {
				if depth > maxWalkDepth {
					return filepath.SkipDir
				}
				return nil
			}
			if depth > maxWalkDepth {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(d.Name()))
			if ext != ".ttf" && ext != ".otf" && ext != ".ttc" {
				return nil
			}
			fileInfo, infoErr := d.Info()
			if infoErr != nil || fileInfo.Size() <= 0 || fileInfo.Size() > maxFontBytes {
				return nil
			}
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				return nil
			}
			inspectFontBytes(data, ext, &buf, byFamily)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	result := make([]model.SystemFont, 0, len(byFamily))
	for _, f := range byFamily {
		result = append(result, f)
	}
	slices.SortFunc(result, func(a, b model.SystemFont) int {
		if cmp := strings.Compare(strings.ToLower(a.Family), strings.ToLower(b.Family)); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.Family, b.Family)
	})
	return result, nil
}

func inspectFontBytes(data []byte, ext string, buf *sfnt.Buffer, byFamily map[string]model.SystemFont) {
	if ext == ".ttc" {
		col, err := sfnt.ParseCollection(data)
		if err != nil {
			return
		}
		for i := range col.NumFonts() {
			f, err := col.Font(i)
			if err != nil {
				continue
			}
			recordFace(f, buf, byFamily)
		}
		return
	}
	f, err := sfnt.Parse(data)
	if err != nil {
		return
	}
	recordFace(f, buf, byFamily)
}

func recordFace(f *sfnt.Font, buf *sfnt.Buffer, byFamily map[string]model.SystemFont) {
	family, err := f.Name(buf, sfnt.NameIDFamily)
	if err != nil || strings.TrimSpace(family) == "" {
		family, err = f.Name(buf, sfnt.NameIDTypographicFamily)
		if err != nil {
			return
		}
	}
	family = strings.TrimSpace(family)
	if family == "" || strings.HasPrefix(family, ".") {
		return
	}
	thaana := hasGlyph(f, buf, 'ހ') || hasGlyph(f, buf, 'ށ')
	latin := hasGlyph(f, buf, 'A') && hasGlyph(f, buf, 'a')

	existing, ok := byFamily[family]
	if !ok {
		byFamily[family] = model.SystemFont{
			Family: family,
			Thaana: thaana,
			Latin:  latin,
		}
		return
	}
	existing.Thaana = existing.Thaana || thaana
	existing.Latin = existing.Latin || latin
	byFamily[family] = existing
}

func hasGlyph(f *sfnt.Font, buf *sfnt.Buffer, r rune) bool {
	idx, err := f.GlyphIndex(buf, r)
	return err == nil && idx != 0
}

func platformFontDirs() []string {
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "darwin":
		dirs := []string{
			"/System/Library/Fonts",
			"/System/Library/Fonts/Supplemental",
			"/Library/Fonts",
		}
		if home != "" {
			dirs = append(dirs, filepath.Join(home, "Library", "Fonts"))
		}
		return dirs
	case "linux":
		xdg := os.Getenv("XDG_DATA_DIRS")
		if xdg == "" {
			xdg = "/usr/local/share:/usr/share"
		}
		var dirs []string
		for _, base := range strings.Split(xdg, string(os.PathListSeparator)) {
			if base != "" {
				dirs = append(dirs, filepath.Join(base, "fonts"))
			}
		}
		if home != "" {
			dirs = append(dirs,
				filepath.Join(home, ".local", "share", "fonts"),
				filepath.Join(home, ".fonts"),
			)
		}
		return dirs
	case "windows":
		windir := os.Getenv("WINDIR")
		if windir == "" {
			windir = `C:\Windows`
		}
		dirs := []string{filepath.Join(windir, "Fonts")}
		if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
			dirs = append(dirs, filepath.Join(localAppData, "Microsoft", "Windows", "Fonts"))
		}
		return dirs
	default:
		return nil
	}
}
