//go:build !darwin

package convert

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const textNamespace = "urn:oasis:names:tc:opendocument:xmlns:text:1.0"

// legacyDocument converts documents that macOS hands to textutil. ODT is read
// natively from its validated archive on every platform. Word 97 and RTF use
// a locally installed LibreOffice when one is available.
func legacyDocument(ctx context.Context, extension string, data []byte) (string, error) {
	switch extension {
	case ".odt":
		return odtMarkdown(data)
	case ".doc", ".rtf":
		return officeDocument(ctx, extension, data)
	default:
		return "", fmt.Errorf("%s import requires macOS", extension)
	}
}

func odtMarkdown(data []byte) (string, error) {
	parts, err := archiveParts(data)
	if err != nil {
		return "", err
	}
	content, err := partBytes(parts["content.xml"])
	if err != nil {
		return "", fmt.Errorf("ODT is missing its document content")
	}
	decoder := xml.NewDecoder(bytes.NewReader(content))
	var out, block strings.Builder
	prefix := ""
	depth := 0 // nesting of p/h blocks; nested notes join their parent
	listDepth := 0
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("invalid ODT content: %w", err)
		}
		switch t := token.(type) {
		case xml.StartElement:
			if t.Name.Space != textNamespace {
				continue
			}
			switch t.Name.Local {
			case "list":
				listDepth++
			case "h":
				if depth == 0 {
					level, _ := strconv.Atoi(attr(t, "outline-level"))
					level = min(max(level, 1), 6)
					prefix = strings.Repeat("#", level) + " "
				}
				depth++
			case "p":
				if depth == 0 && listDepth > 0 {
					prefix = strings.Repeat("  ", listDepth-1) + "- "
				}
				depth++
			case "s":
				count, err := strconv.Atoi(attr(t, "c"))
				if err != nil || count < 1 {
					count = 1
				}
				block.WriteString(strings.Repeat(" ", min(count, 64)))
			case "tab":
				block.WriteByte('\t')
			case "line-break":
				block.WriteString("  \n")
			}
		case xml.EndElement:
			if t.Name.Space != textNamespace {
				continue
			}
			switch t.Name.Local {
			case "list":
				listDepth = max(listDepth-1, 0)
			case "h", "p":
				depth = max(depth-1, 0)
				if depth == 0 {
					if text := strings.TrimSpace(block.String()); text != "" {
						out.WriteString(prefix + text + "\n\n")
					}
					block.Reset()
					prefix = ""
				}
			}
		case xml.CharData:
			if depth > 0 {
				block.Write(t)
			}
		}
		if out.Len() > MaxSourceBytes {
			return "", fmt.Errorf("converted document exceeds 16 MiB")
		}
	}
	body := strings.TrimSpace(out.String())
	if body == "" {
		return "", fmt.Errorf("ODT contains no text")
	}
	return body + "\n", nil
}

func attr(element xml.StartElement, local string) string {
	for _, a := range element.Attr {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

// officeDocument converts through LibreOffice to HTML, then to Markdown, so
// headings and emphasis survive. LibreOffice runs headless with a throwaway
// profile, an argument array and a bounded timeout.
func officeDocument(ctx context.Context, extension string, data []byte) (string, error) {
	office := findOffice()
	if office == "" {
		return "", fmt.Errorf("%s import needs LibreOffice. Install LibreOffice, or save the file as .docx and import it again", extension)
	}
	dir, err := os.MkdirTemp("", "edzet-import-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	source := filepath.Join(dir, "document"+extension)
	if err := os.WriteFile(source, data, 0600); err != nil {
		return "", err
	}
	output := filepath.Join(dir, "out")
	profile := (&url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(filepath.Join(dir, "profile")), "/")}).String()
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, office, "--headless", "--norestore", "--nologo", "--nodefault", "--nolockcheck",
		"-env:UserInstallation="+profile, "--convert-to", "html", "--outdir", output, source)
	cmd.Dir = dir
	cmd.Env = toolEnvironment(dir)
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("LibreOffice timed out converting the document")
		}
		return "", fmt.Errorf("LibreOffice could not convert the document")
	}
	file, err := os.Open(filepath.Join(output, "document.html"))
	if err != nil {
		return "", fmt.Errorf("LibreOffice produced no document")
	}
	defer file.Close()
	var out limitedOutput
	if _, err := io.Copy(&out, file); err != nil {
		return "", err
	}
	return htmlMarkdown(out.buffer.Bytes())
}

func findOffice() string {
	for _, name := range []string{"soffice", "libreoffice"} {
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

type limitedOutput struct{ buffer bytes.Buffer }

func (out *limitedOutput) Write(data []byte) (int, error) {
	if out.buffer.Len()+len(data) > MaxSourceBytes {
		return 0, fmt.Errorf("native conversion output exceeds 16 MiB")
	}
	return out.buffer.Write(data)
}

func legacyAvailable(ext string) bool {
	return ext == ".odt" || (ext != ".webarchive" && findOffice() != "")
}
