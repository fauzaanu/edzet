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
	"time"

	"edzet/internal/model"

	"golang.org/x/image/font/sfnt"
)

const (
	maxFontBytes = 64 << 20
	maxWalkDepth = 4
)

type dirStamp struct {
	path    string
	exists  bool
	modTime time.Time
}

var (
	cacheMu      sync.Mutex
	cached       []model.SystemFont
	cachedStamps []dirStamp
)

// List returns deduplicated, case-insensitively sorted bundled and system fonts.
// Results are cached in memory unless refresh is true or a watched font
// directory changed on disk.
func List(ctx context.Context, refresh bool) ([]model.SystemFont, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cacheMu.Lock()
	defer cacheMu.Unlock()

	if !refresh && cached != nil && dirStampsUnchanged(cachedStamps) {
		return slices.Clone(cached), nil
	}
	dirs := platformFontDirs()
	fonts, stamps, err := scanDirsWithStamps(ctx, dirs)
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
	cachedStamps = stamps
	return slices.Clone(cached), nil
}

func dirStampsUnchanged(stamps []dirStamp) bool {
	if len(stamps) == 0 {
		return false
	}
	for _, stamp := range stamps {
		info, err := os.Lstat(stamp.path)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			if stamp.exists {
				return false
			}
			continue
		}
		if !stamp.exists || !info.ModTime().Equal(stamp.modTime) {
			return false
		}
	}
	return true
}

// ScanDirs scans the provided directories for .ttf, .otf, and .ttc fonts using
// streaming ReaderAt parsing (reading only SFNT table headers, name, and cmap
// tables instead of loading multi-MB glyph outlines into memory) across a
// bounded worker pool. Overlapping or duplicate directories are walked once.
func ScanDirs(ctx context.Context, dirs []string) ([]model.SystemFont, error) {
	fonts, _, err := scanDirsWithStamps(ctx, dirs)
	return fonts, err
}

func scanDirsWithStamps(ctx context.Context, dirs []string) ([]model.SystemFont, []dirStamp, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}

	type fontJob struct {
		path string
		ext  string
	}
	var jobs []fontJob
	stamps := make([]dirStamp, 0, len(dirs)*2)
	recordedStamp := make(map[string]struct{}, len(dirs)*2)
	addStamp := func(path string, exists bool, modTime time.Time) {
		if _, ok := recordedStamp[path]; ok {
			return
		}
		recordedStamp[path] = struct{}{}
		stamps = append(stamps, dirStamp{path: path, exists: exists, modTime: modTime})
	}
	visitedDirs := make([]os.FileInfo, 0, len(dirs)*4)
	seenDir := func(info os.FileInfo) bool {
		for _, prev := range visitedDirs {
			if os.SameFile(prev, info) {
				return true
			}
		}
		visitedDirs = append(visitedDirs, info)
		return false
	}

	for _, root := range dirs {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if root == "" {
			continue
		}
		info, err := os.Lstat(root)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			addStamp(root, false, time.Time{})
			continue
		}
		addStamp(root, true, info.ModTime())
		if seenDir(info) {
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
				if rel != "." {
					if subInfo, err := d.Info(); err == nil {
						addStamp(path, true, subInfo.ModTime())
						if seenDir(subInfo) {
							return filepath.SkipDir
						}
					}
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
			jobs = append(jobs, fontJob{path: path, ext: ext})
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	}

	byFamily := make(map[string]model.SystemFont, len(jobs))
	if len(jobs) > 0 {
		workers := min(len(jobs), min(runtime.NumCPU(), 4))
		if workers < 1 {
			workers = 1
		}
		if workers == 1 {
			var buf sfnt.Buffer
			for _, job := range jobs {
				if err := ctx.Err(); err != nil {
					return nil, nil, err
				}
				inspectFontFile(job.path, job.ext, &buf, byFamily)
			}
		} else {
			partials := make([]map[string]model.SystemFont, workers)
			ch := make(chan fontJob, len(jobs))
			for _, job := range jobs {
				ch <- job
			}
			close(ch)
			var wg sync.WaitGroup
			for w := range workers {
				partials[w] = make(map[string]model.SystemFont, len(jobs)/workers+4)
				wg.Add(1)
				go func(local map[string]model.SystemFont) {
					defer wg.Done()
					var buf sfnt.Buffer
					for job := range ch {
						if ctx.Err() != nil {
							return
						}
						inspectFontFile(job.path, job.ext, &buf, local)
					}
				}(partials[w])
			}
			wg.Wait()
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			for _, local := range partials {
				for family, item := range local {
					if existing, ok := byFamily[family]; ok {
						existing.Thaana = existing.Thaana || item.Thaana
						existing.Latin = existing.Latin || item.Latin
						byFamily[family] = existing
					} else {
						byFamily[family] = item
					}
				}
			}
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
	return result, stamps, nil
}

func inspectFontFile(path, ext string, buf *sfnt.Buffer, byFamily map[string]model.SystemFont) {
	file, err := os.Open(path)
	if err != nil {
		return
	}
	defer file.Close()
	if ext == ".ttc" {
		col, err := sfnt.ParseCollectionReaderAt(file)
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
	f, err := sfnt.ParseReaderAt(file)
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
