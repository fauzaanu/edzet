//go:build !darwin

package convert

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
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

func officeDocument(ctx context.Context, extension string, data []byte) (string, error) {
	html, err := runOffice(ctx, extension, data, nil, "html", MaxSourceBytes)
	if err != nil {
		return "", err
	}
	return htmlMarkdown(html)
}

func legacyAvailable(ext string) bool {
	return ext == ".odt" || (ext != ".webarchive" && findOffice() != "")
}
