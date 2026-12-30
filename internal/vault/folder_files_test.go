package vault_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"edzet/internal/vault"
)

func TestListAllAssetsAndDeleteAsset(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	browserDir := filepath.Join(root, vault.BrowserAssetsDir)
	mediaDir := filepath.Join(root, vault.MediaDir)
	check(t, os.MkdirAll(browserDir, 0o755))
	check(t, os.MkdirAll(mediaDir, 0o755))

	// Populate .edzet-assets/ with diverse file extensions + hidden/temp/symlink/dir that must be skipped.
	pdfPath := filepath.Join(browserDir, "Q4-Report.pdf")
	zipPath := filepath.Join(browserDir, "bundle.zip")
	csvPath := filepath.Join(browserDir, "metrics.csv")
	pngPath := filepath.Join(browserDir, "banner.png")
	check(t, os.WriteFile(pdfPath, []byte("%PDF-1.7 report"), 0o600))
	check(t, os.WriteFile(zipPath, []byte("PK\x03\x04"), 0o600))
	check(t, os.WriteFile(csvPath, []byte("a,b\n1,2\n"), 0o600))
	check(t, os.WriteFile(pngPath, []byte("png"), 0o600))
	check(t, os.WriteFile(filepath.Join(browserDir, ".edzet-download-abc"), []byte("tmp"), 0o600))
	check(t, os.WriteFile(filepath.Join(browserDir, ".DS_Store"), []byte("ds"), 0o600))
	check(t, os.MkdirAll(filepath.Join(browserDir, "subdir"), 0o755))
	extSecret := filepath.Join(outside, "secret.pdf")
	check(t, os.WriteFile(extSecret, []byte("secret"), 0o600))
	check(t, os.Symlink(extSecret, filepath.Join(browserDir, "symlink.pdf")))

	// Populate legacy assets/ too.
	legacyImg := filepath.Join(mediaDir, "photo.jpg")
	legacyAudio := filepath.Join(mediaDir, "clip.mp3")
	check(t, os.WriteFile(legacyImg, []byte("jpeg"), 0o600))
	check(t, os.WriteFile(legacyAudio, []byte("mp3"), 0o600))
	check(t, os.WriteFile(filepath.Join(mediaDir, ".edzet-media-tmp"), []byte("tmp"), 0o600))

	// Also put an .edzet file inside .edzet-assets/ to prove Scan & CountDocuments skip it!
	check(t, os.WriteFile(filepath.Join(browserDir, "not-a-doc.edzet"), []byte("# Not indexed\n"), 0o600))

	// Set deterministic modification times so descending sort is testable.
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	times := map[string]time.Time{
		pdfPath:     base.Add(6 * time.Minute),
		pngPath:     base.Add(5 * time.Minute),
		legacyImg:   base.Add(4 * time.Minute),
		csvPath:     base.Add(3 * time.Minute),
		zipPath:     base.Add(2 * time.Minute),
		legacyAudio: base.Add(1 * time.Minute),
		filepath.Join(browserDir, "not-a-doc.edzet"): base,
	}
	for p, tm := range times {
		check(t, os.Chtimes(p, tm, tm))
	}

	disk := require[*vault.Disk](t)(vault.Open(root))
	defer disk.Close()

	// Verify .edzet-assets/ is NOT indexed as Edzet documents.
	scanned := require[[]vault.Entry](t)(disk.Scan())
	if len(scanned) != 0 {
		t.Fatalf("Scan indexed files inside .edzet-assets/: %+v", scanned)
	}
	docCount := require[int](t)(disk.CountDocuments())
	if docCount != 0 {
		t.Fatalf("CountDocuments = %d, want 0", docCount)
	}

	assets := require[[]vault.VaultAsset](t)(disk.ListAllAssets())
	if len(assets) != 7 {
		t.Fatalf("ListAllAssets len = %d, want 7: %+v", len(assets), assets)
	}
	if assets[0].Path != ".edzet-assets/Q4-Report.pdf" || assets[0].Source != "edzet-assets" || assets[0].Kind != "pdf" || assets[0].Ext != ".pdf" || assets[0].MediaURL != "" {
		t.Fatalf("unexpected assets[0]: %+v", assets[0])
	}
	if assets[1].Path != ".edzet-assets/banner.png" || assets[1].Kind != "image" || assets[1].MediaURL != vault.MediaPrefix+".edzet-assets/banner.png" {
		t.Fatalf("unexpected assets[1]: %+v", assets[1])
	}
	if assets[2].Path != "assets/photo.jpg" || assets[2].Source != "assets" || assets[2].Kind != "image" || assets[2].MediaURL != vault.MediaPrefix+"assets/photo.jpg" {
		t.Fatalf("unexpected assets[2]: %+v", assets[2])
	}
	if assets[3].Kind != "data" || assets[4].Kind != "archive" || assets[5].Kind != "audio" || assets[6].Kind != "file" {
		t.Fatalf("unexpected kinds: %+v", assets[3:])
	}

	// DeleteAsset deletes non-media files (PDF, ZIP) in .edzet-assets/ and rejects traversal/symlinks/outside paths.
	for _, bad := range []string{
		"../secret.pdf",
		".edzet-assets/symlink.pdf",
		".edzet-assets/.DS_Store",
		".edzet-assets/subdir",
		"assets/../Q4-Report.pdf",
		"Q4-Report.pdf",
		"notes/file.pdf",
	} {
		if err := disk.DeleteAsset(bad); err == nil {
			t.Errorf("DeleteAsset accepted unsafe path %q", bad)
		}
	}
	check(t, disk.DeleteAsset(".edzet-assets/Q4-Report.pdf"))
	if _, err := os.Stat(pdfPath); !os.IsNotExist(err) {
		t.Fatalf("Q4-Report.pdf still exists after DeleteAsset: %v", err)
	}
	if _, err := os.Stat(extSecret); err != nil {
		t.Fatal("outside symlink target was touched")
	}
}

func TestListAllFolderFilesAndConfinedFilePath(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()

	// Visible files in root and 1-level subfolder.
	check(t, os.WriteFile(filepath.Join(root, "Note.edzet"), []byte("# Note\n"), 0o600))
	check(t, os.WriteFile(filepath.Join(root, "README.md"), []byte("# Readme\n"), 0o600))
	check(t, os.WriteFile(filepath.Join(root, "budget.pdf"), []byte("%PDF-1.7"), 0o600))
	check(t, os.WriteFile(filepath.Join(root, "script.py"), []byte("print('hi')\n"), 0o600))
	check(t, os.MkdirAll(filepath.Join(root, "docs"), 0o755))
	check(t, os.WriteFile(filepath.Join(root, "docs", "archive.zip"), []byte("PK"), 0o600))
	check(t, os.WriteFile(filepath.Join(root, "docs", "Guide.edzet"), []byte("# Guide\n"), 0o600))
	// Deeply nested (2-level) should be skipped.
	check(t, os.MkdirAll(filepath.Join(root, "docs", "deep"), 0o755))
	check(t, os.WriteFile(filepath.Join(root, "docs", "deep", "hidden.txt"), []byte("x"), 0o600))

	// Internal / hidden directories and dotfiles that MUST be skipped.
	for _, dir := range []string{".git", ".edzet", vault.BrowserAssetsDir, vault.MediaDir, "node_modules"} {
		check(t, os.MkdirAll(filepath.Join(root, dir), 0o755))
		check(t, os.WriteFile(filepath.Join(root, dir, "internal.txt"), []byte("skip"), 0o600))
	}
	check(t, os.WriteFile(filepath.Join(root, ".DS_Store"), []byte("ds"), 0o600))
	check(t, os.WriteFile(filepath.Join(root, ".edzet-write-123"), []byte("tmp"), 0o600))
	extFile := filepath.Join(outside, "escape.txt")
	check(t, os.WriteFile(extFile, []byte("outside"), 0o600))
	check(t, os.Symlink(extFile, filepath.Join(root, "link.txt")))

	disk := require[*vault.Disk](t)(vault.Open(root))
	defer disk.Close()

	entries := require[[]vault.FolderEntry](t)(disk.ListAllFolderFiles())
	byPath := map[string]vault.FolderEntry{}
	for _, e := range entries {
		byPath[e.Path] = e
	}
	if len(entries) != 6 {
		t.Fatalf("ListAllFolderFiles len = %d, want 6: %+v", len(entries), entries)
	}
	if !byPath["Note.edzet"].Openable || !byPath["README.md"].Openable || !byPath["docs/Guide.edzet"].Openable {
		t.Fatalf("expected openable flags for .edzet/.md: %+v", byPath)
	}
	if byPath["budget.pdf"].Openable || byPath["budget.pdf"].Kind != "pdf" || byPath["budget.pdf"].Ext != ".pdf" {
		t.Fatalf("unexpected budget.pdf entry: %+v", byPath["budget.pdf"])
	}
	if byPath["script.py"].Openable || byPath["docs/archive.zip"].Openable || byPath["docs/archive.zip"].Dir != "docs" {
		t.Fatalf("unexpected external entries: %+v", byPath)
	}

	// ConfinedFilePath allows regular vault files (including .edzet-assets/) and blocks traversal/symlinks/dirs.
	fullPDF := require[string](t)(disk.ConfinedFilePath("budget.pdf"))
	if fullPDF != filepath.Join(disk.Path, "budget.pdf") {
		t.Fatalf("ConfinedFilePath(budget.pdf) = %q", fullPDF)
	}
	fullAsset := require[string](t)(disk.ConfinedFilePath(vault.BrowserAssetsDir + "/internal.txt"))
	if fullAsset != filepath.Join(disk.Path, vault.BrowserAssetsDir, "internal.txt") {
		t.Fatalf("ConfinedFilePath(.edzet-assets/internal.txt) = %q", fullAsset)
	}
	for _, bad := range []string{
		"",
		"..",
		"../escape.txt",
		"docs/../../escape.txt",
		"/etc/passwd",
		"link.txt",
		"docs",
		"missing.pdf",
		`docs\archive.zip`,
	} {
		if got, err := disk.ConfinedFilePath(bad); err == nil {
			t.Errorf("ConfinedFilePath(%q) succeeded with %q", bad, got)
		}
	}
}
