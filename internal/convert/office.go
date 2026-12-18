package convert

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// OfficeAvailable checks the optional desktop conversion dependency.
func OfficeAvailable() bool { return findOffice() != "" }

// OfficeXML converts an OpenDocument or Office 97–2003 source to the
// corresponding OOXML format. The caller still validates the resulting archive.
func OfficeXML(ctx context.Context, extension string, data []byte, limit int) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, fmt.Errorf("file exceeds %d MiB", limit>>20)
	}
	var target, mime string
	switch extension {
	case ".odt", ".doc", ".rtf":
		target = "docx"
		mime = "text"
	case ".odp", ".ppt":
		target = "pptx"
		mime = "presentation"
	case ".ods", ".xls":
		target = "xlsx"
		mime = "spreadsheet"
	default:
		return nil, fmt.Errorf("unsupported Office source")
	}
	var parts map[string]*zip.File
	if extension == ".ods" || extension == ".odp" || extension == ".odt" {
		var err error
		parts, err = archiveParts(data)
		if err != nil {
			return nil, err
		}
		m := parts["mimetype"]
		if m == nil || m.UncompressedSize64 > 128 || parts["content.xml"] == nil {
			return nil, fmt.Errorf("missing OpenDocument content or media type")
		}
		kind, err := partBytes(m)
		if err != nil || string(kind) != "application/vnd.oasis.opendocument."+mime {
			return nil, fmt.Errorf("invalid OpenDocument %s", mime)
		}
	} else if extension == ".rtf" {
		if !bytes.HasPrefix(bytes.TrimSpace(data), []byte(`{\rtf`)) {
			return nil, fmt.Errorf("invalid RTF file")
		}
	} else if len(data) < 512 || !bytes.HasPrefix(data, []byte{0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1}) {
		return nil, fmt.Errorf("expected an Office 97–2003 binary file")
	}
	return runOffice(ctx, extension, data, parts, target, limit)
}

func runOffice(ctx context.Context, extension string, data []byte, parts map[string]*zip.File, target string, limit int) ([]byte, error) {
	office := findOffice()
	if office == "" {
		return nil, fmt.Errorf("%s import requires LibreOffice. Install LibreOffice or export the file first", extension)
	}
	dir, err := os.MkdirTemp("", "edzet-import-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	source := filepath.Join(dir, "document"+extension)
	if err := writeSource(source, data, parts); err != nil {
		return nil, err
	}
	output := filepath.Join(dir, "out")
	profileDir := filepath.Join(dir, "profile")
	user := filepath.Join(profileDir, "user")
	if err := os.MkdirAll(user, 0700); err != nil {
		return nil, err
	}
	// Disable macros and untrusted links. LibreOffice also treats native
	// charts as embedded objects, so blanket object suppression loses them.
	const settings = `<oor:items xmlns:oor="http://openoffice.org/2001/registry"><item oor:path="/org.openoffice.Office.Common/Security/Scripting">
 <prop oor:name="DisableMacrosExecution" oor:op="fuse"><value>true</value></prop>
 <prop oor:name="BlockUntrustedRefererLinks" oor:op="fuse"><value>true</value></prop>
 <prop oor:name="SecureURL" oor:op="fuse"><value/></prop></item></oor:items>`
	if err := os.WriteFile(filepath.Join(user, "registrymodifications.xcu"), []byte(settings), 0600); err != nil {
		return nil, err
	}
	profile := (&url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(profileDir), "/")}).String()
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, office, "--headless", "--norestore", "--nologo", "--nodefault", "-env:UserInstallation="+profile, "--convert-to", target, "--outdir", output, source)
	cmd.Dir = dir
	cmd.Env = toolEnvironment(dir)
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("LibreOffice conversion: %w", ctx.Err())
		}
		return nil, fmt.Errorf("LibreOffice could not convert the %s file", extension)
	}
	path := filepath.Join(output, "document."+target)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return nil, fmt.Errorf("LibreOffice produced no %s file. Check the format and remove password protection", target)
	}
	if info.Size() > int64(limit) {
		return nil, fmt.Errorf("LibreOffice output exceeds %d MiB", limit>>20)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	result, err := io.ReadAll(io.LimitReader(file, int64(limit)+1))
	if err != nil || int64(len(result)) != info.Size() {
		return nil, fmt.Errorf("could not read LibreOffice output")
	}
	return result, nil
}

var officeLookupCache struct {
	mu      sync.Mutex
	key     string
	path    string
	expires time.Time
}

func findOffice() string {
	cacheKey := os.Getenv("PATH")
	now := time.Now()
	officeLookupCache.mu.Lock()
	if officeLookupCache.key == cacheKey && now.Before(officeLookupCache.expires) {
		p := officeLookupCache.path
		officeLookupCache.mu.Unlock()
		return p
	}
	officeLookupCache.mu.Unlock()

	found := lookupOffice()
	officeLookupCache.mu.Lock()
	officeLookupCache.key = cacheKey
	officeLookupCache.path = found
	officeLookupCache.expires = now.Add(30 * time.Second)
	officeLookupCache.mu.Unlock()
	return found
}

func lookupOffice() string {
	names := []string{"soffice", "libreoffice"}
	if runtime.GOOS == "darwin" {
		names = append(names, "/Applications/LibreOffice.app/Contents/MacOS/soffice")
		if home, err := os.UserHomeDir(); err == nil {
			names = append(names, filepath.Join(home, "Applications/LibreOffice.app/Contents/MacOS/soffice"))
		}
	}
	for _, name := range names {
		if path, err := exec.LookPath(name); err == nil && filepath.IsAbs(path) {
			return path
		}
	}
	if runtime.GOOS == "windows" {
		for _, base := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")} {
			path := filepath.Join(base, "LibreOffice", "program", "soffice.exe")
			if filepath.IsAbs(base) && regularFile(path) {
				return path
			}
		}
	}
	return ""
}

func regularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// toolEnvironment gives converter tools only what they need to find system
// libraries and fonts, with home and temporary paths inside dir.
func toolEnvironment(dir string) []string {
	env := []string{"HOME=" + dir, "TMPDIR=" + dir, "TEMP=" + dir, "TMP=" + dir}
	if runtime.GOOS == "windows" {
		env = append(env, "USERPROFILE="+dir, "APPDATA="+dir, "LOCALAPPDATA="+dir)
	}
	for _, name := range []string{"PATH", "LANG", "LC_ALL", "LC_CTYPE", "FONTCONFIG_PATH", "SystemRoot", "SYSTEMROOT", "windir", "ProgramFiles", "ProgramFiles(x86)", "ProgramData"} {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return env
}

// writeSource writes the document the converter will read to an owner-only file.
func writeSource(source string, data []byte, parts map[string]*zip.File) error {
	file, err := os.OpenFile(source, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if parts == nil {
		_, err = file.Write(data)
	} else {
		// Rebuild from verified entries so the converter reads the same names and
		// bytes we validated, including when local ZIP headers disagree.
		buffered := bufio.NewWriterSize(file, 64<<10)
		if err = writeVerifiedODF(buffered, parts); err == nil {
			err = buffered.Flush()
		}
	}
	return errors.Join(err, file.Close())
}

// writeVerifiedODF streams the verified entries to dst as a new archive.
// Entries are stored, not deflated: the converter reads the file once and it is
// then deleted, so compressing it again would only cost time.
func writeVerifiedODF(dst io.Writer, parts map[string]*zip.File) error {
	writer := zip.NewWriter(dst)
	copyPart := func(entry *zip.File) error {
		reader, err := entry.Open()
		if err != nil {
			return err
		}
		defer reader.Close()
		// LibreOffice expects sizes in the local header for stored ODF entries.
		// The reader verifies the declared length and CRC as we copy.
		target, err := writer.CreateRaw(&zip.FileHeader{Name: entry.Name, Method: zip.Store, ReaderVersion: 20, CreatorVersion: 20, CRC32: entry.CRC32, CompressedSize64: entry.UncompressedSize64, UncompressedSize64: entry.UncompressedSize64})
		if err != nil {
			return err
		}
		size, err := io.Copy(target, io.LimitReader(reader, int64(entry.UncompressedSize64)+1))
		if err != nil || uint64(size) != entry.UncompressedSize64 {
			return fmt.Errorf("invalid expanded OpenDocument archive entry")
		}
		return nil
	}
	if mimetype := parts["mimetype"]; mimetype != nil && mimetype.Mode().IsRegular() {
		if err := copyPart(mimetype); err != nil {
			return err
		}
	}
	for _, name := range slices.Sorted(maps.Keys(parts)) {
		entry := parts[name]
		if name == "mimetype" || entry.Mode().IsDir() {
			continue
		}
		if err := copyPart(entry); err != nil {
			return err
		}
	}
	return writer.Close()
}

type limitedOutput struct{ buffer bytes.Buffer }

func (out *limitedOutput) Write(data []byte) (int, error) {
	if out.buffer.Len()+len(data) > MaxSourceBytes {
		return 0, fmt.Errorf("native conversion output exceeds 16 MiB")
	}
	return out.buffer.Write(data)
}
