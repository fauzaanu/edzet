package vault_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/vault"
)

func TestDiskStageWritePublishAbortAndRename(t *testing.T) {
	root := t.TempDir()
	disk := require[*vault.Disk](t)(vault.Open(root))
	defer disk.Close()

	// 1. StageWrite(create=true) does not publish until Publish().
	staged, err := disk.StageWrite("hello.edzet", []byte("first version"), true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "hello.edzet")); !os.IsNotExist(err) {
		t.Fatalf("file appeared before Publish: err=%v", err)
	}
	if err := staged.Publish(); err != nil {
		t.Fatal(err)
	}
	if err := staged.Abort(); err != nil {
		t.Fatalf("Abort after Publish should be no-op: %v", err)
	}
	got := string(require[[]byte](t)(disk.Read("hello.edzet")))
	if got != "first version" {
		t.Fatalf("published content = %q", got)
	}

	// 2. StageWrite(create=true) + Abort leaves no file and no leftover temp files.
	aborted, err := disk.StageWrite("never.edzet", []byte("aborted"), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := aborted.Abort(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "never.edzet")); !os.IsNotExist(err) {
		t.Fatalf("aborted file exists: err=%v", err)
	}

	// 3. StageWrite(create=false) leaves original intact until Publish().
	overwrite, err := disk.StageWrite("hello.edzet", []byte("second version"), false)
	if err != nil {
		t.Fatal(err)
	}
	if cur := string(require[[]byte](t)(disk.Read("hello.edzet"))); cur != "first version" {
		t.Fatalf("original modified before Publish: %q", cur)
	}
	if err := overwrite.Publish(); err != nil {
		t.Fatal(err)
	}
	if cur := string(require[[]byte](t)(disk.Read("hello.edzet"))); cur != "second version" {
		t.Fatalf("overwritten content = %q", cur)
	}

	// 4. StageWriteForRename supports rename + atomic replace (including case-only rename).
	forRename, err := disk.StageWriteForRename("Hello.edzet", "hello.edzet", []byte("renamed version"))
	if err != nil {
		t.Fatal(err)
	}
	if err := disk.Rename("hello.edzet", "Hello.edzet"); err != nil {
		_ = forRename.Abort()
		t.Fatal(err)
	}
	if err := forRename.Publish(); err != nil {
		t.Fatal(err)
	}
	if cur := string(require[[]byte](t)(disk.Read("Hello.edzet"))); cur != "renamed version" {
		t.Fatalf("renamed content = %q", cur)
	}

	// 5. No leftover .edzet-write-* temp files anywhere in root.
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".edzet-write-") {
			t.Fatalf("leftover staged temp file: %s", entry.Name())
		}
	}

	// 6. Traversal paths are rejected by StageWrite and StageWriteForRename.
	if _, err := disk.StageWrite("../escape.edzet", []byte("bad"), true); err == nil {
		t.Fatal("StageWrite accepted traversal path")
	}
	if _, err := disk.StageWriteForRename("../escape.edzet", "Hello.edzet", []byte("bad")); err == nil {
		t.Fatal("StageWriteForRename accepted traversal path")
	}
}
