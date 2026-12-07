package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"fusedocs/internal/vault"

	_ "golang.org/x/image/webp"
)

type acpContent struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	Data     string `json:"data"`
	MIMEType string `json:"mimeType"`
}

const acpImageAgent = "fusedocs-imagine"

func prepareACPImageWorkspace(parent string) (string, error) {
	workspace, err := os.MkdirTemp(parent, ".imagine-")
	if err != nil {
		return "", err
	}
	dir := filepath.Join(workspace, ".agents", "agents")
	const definition = `---
name: ` + acpImageAgent + `
description: Generate a raster image for Fusedocs.
tools: [generate_image]
mainAgent: true
subagent: false
commandExecutionPolicy: off
---
Call generate_image once with the user's image description. Return the generated image or its saved path.
`
	if err = os.MkdirAll(dir, 0700); err == nil {
		err = os.WriteFile(filepath.Join(dir, acpImageAgent+".md"), []byte(definition), 0600)
	}
	if err != nil {
		_ = os.RemoveAll(workspace)
		return "", err
	}
	return workspace, nil
}

func (t acpToolCall) canGenerateImage() bool {
	if t.ID == "" || !t.mcpKind() || t.Meta != (acpToolIdentity{}) {
		return false
	}
	if t.Name == "" {
		if !strings.EqualFold(t.Title, "generate_image") && !strings.EqualFold(t.Title, "Generate Image") {
			return false
		}
	} else if t.Name != "generate_image" {
		return false
	}
	// The image tool supports editing input images. This action only generates
	// new images and never grants access to a model-selected input or output path.
	if len(t.RawInput) == 0 {
		return true
	}
	var input struct {
		AspectRatio string
		Prompt      string
		ImageName   string
		ImagePaths  []string
	}
	decoder := json.NewDecoder(bytes.NewReader(t.RawInput))
	decoder.DisallowUnknownFields()
	return decoder.Decode(&input) == nil && len(input.ImagePaths) == 0 &&
		!strings.ContainsAny(input.ImageName, "/\\:\x00") && input.ImageName != "." && input.ImageName != ".."
}

const acpImageTextLimit = 32 << 10

type acpImageOutput struct {
	encoded string
	ext     string
	reply   strings.Builder
	paths   []string
}

func (o *acpImageOutput) addMessage(content acpContent) {
	if content.Type == "text" && o.reply.Len() < acpImageTextLimit {
		o.reply.WriteString(bounded(content.Text, acpImageTextLimit-o.reply.Len()))
	}
	o.addImage(content)
}

func (o *acpImageOutput) addImage(content acpContent) {
	if o.encoded != "" || content.Type != "image" ||
		len(content.Data) > base64.StdEncoding.EncodedLen(vault.MaxMediaBytes) {
		return
	}
	ext := imageExtensions[content.MIMEType]
	if ext == "" {
		return
	}
	data, err := base64.StdEncoding.Strict().DecodeString(content.Data)
	if err == nil && validACPRaster(data, ext) {
		o.encoded, o.ext = content.Data, ext
	}
}

func (o *acpImageOutput) addToolResult(tool acpToolCall, raw json.RawMessage) {
	if tool.Status != "" && tool.Status != "completed" {
		return
	}
	var blocks []struct {
		acpContent
		Content acpContent `json:"content"`
		Path    string     `json:"path"`
	}
	if json.Unmarshal(raw, &blocks) == nil {
		for _, block := range blocks {
			o.addImage(block.acpContent)
			o.addImage(block.Content)
			o.addPaths(imagePathsInText(block.Text))
			o.addPaths(imagePathsInText(block.Content.Text))
			o.addPaths([]string{block.Path})
		}
	} else {
		var block acpContent
		if json.Unmarshal(raw, &block) == nil {
			o.addImage(block)
			o.addPaths(imagePathsInText(block.Text))
		}
	}
	for _, location := range tool.Locations {
		o.addPaths([]string{location.Path})
	}
}

func (o *acpImageOutput) addPaths(paths []string) {
	for _, path := range paths {
		if len(o.paths) == 32 {
			return
		}
		if path != "" && len(path) <= 4096 && !slices.Contains(o.paths, path) {
			o.paths = append(o.paths, path)
		}
	}
}

var imageExtensions = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp"}
var imagePathInLink = regexp.MustCompile("(?i)(?:\\]\\(<|\\]\\(|`)([^\\n<>`)]+\\.(?:png|jpe?g|webp))(?:>\\)|\\)|`)")
var imagePathInLine = regexp.MustCompile(`(?im)(?:^|[\s"'(<])((?:file://|/|\./)[^\n"'<>\x60]*?\.(?:png|jpe?g|webp))(?:$|[\s"'\x60).>])`)

func imagePathsInText(text string) []string {
	var paths []string
	for _, pattern := range []*regexp.Regexp{imagePathInLink, imagePathInLine} {
		for _, match := range pattern.FindAllStringSubmatch(text, 32) {
			paths = append(paths, match[1])
		}
	}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if len(paths) < 32 && rasterFormat(filepath.Ext(line)) != "" {
			paths = append(paths, line)
		}
	}
	return paths
}

func rasterFormat(ext string) string {
	switch strings.ToLower(ext) {
	case ".png":
		return "png"
	case ".jpg", ".jpeg":
		return "jpeg"
	case ".webp":
		return "webp"
	}
	return ""
}

func validACPRaster(data []byte, ext string) bool {
	if len(data) > vault.MaxMediaBytes {
		return false
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || format != rasterFormat(ext) || config.Width <= 0 || config.Height <= 0 ||
		config.Width > 16384 || config.Height > 16384 || int64(config.Width)*int64(config.Height) > 32<<20 {
		return false
	}
	_, format, err = image.Decode(bytes.NewReader(data))
	return err == nil && format == rasterFormat(ext)
}

func readACPImage(path string, profile acpProfile, session string) ([]byte, string) {
	if strings.HasPrefix(path, "file://") {
		u, err := url.Parse(path)
		if err != nil || u.Host != "" || u.RawQuery != "" || u.Fragment != "" {
			return nil, ""
		}
		path = u.Path
		if runtime.GOOS == "windows" {
			if len(path) >= 3 && path[0] == '/' && ((path[1] >= 'A' && path[1] <= 'Z') || (path[1] >= 'a' && path[1] <= 'z')) && path[2] == ':' {
				path = path[1:]
			}
			path = filepath.FromSlash(path)
		}
	}
	ext := strings.ToLower(filepath.Ext(path))
	if rasterFormat(ext) == "" {
		return nil, ""
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(profile.workspace, path)
	}
	// Paths from the agent are untrusted. The session can return artifacts in
	// its isolated cwd or its own brain directory inside the Fusedocs profile.
	for _, dir := range []string{profile.workspace, filepath.Join(profile.data, "brain", session)} {
		relative, err := filepath.Rel(dir, path)
		if err != nil || !filepath.IsLocal(relative) {
			continue
		}
		real, err := filepath.EvalSymlinks(dir)
		if err != nil || real != dir {
			continue
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			continue
		}
		file, err := root.OpenFile(relative, os.O_RDONLY|noFollowFlags, 0)
		_ = root.Close()
		if err != nil {
			continue
		}
		defer file.Close()
		info, err := file.Stat()
		if err == nil && info.Mode().IsRegular() && info.Size() > 0 && info.Size() <= vault.MaxMediaBytes {
			data, err := io.ReadAll(io.LimitReader(file, vault.MaxMediaBytes+1))
			if err == nil && validACPRaster(data, ext) {
				return data, ext
			}
		}
	}
	return nil, ""
}

func (o *acpImageOutput) save(ctx context.Context, profile acpProfile, session string, req Request, emit func(Event)) string {
	if o.encoded != "" {
		return saveGeneratedImage(ctx, req, o.encoded, o.ext, "", emit)
	}
	o.addPaths(imagePathsInText(o.reply.String()))
	for _, path := range o.paths {
		if ctx.Err() != nil {
			return "Image generation timed out."
		}
		if data, ext := readACPImage(path, profile, session); data != nil {
			return saveGeneratedImage(ctx, req, base64.StdEncoding.EncodeToString(data), ext, "", emit)
		}
	}
	if strings.Contains(strings.ToLower(o.reply.String()), "image generation quota exceeded") {
		return "Antigravity's image generation quota is exhausted."
	}
	return "Antigravity returned no supported image within 16 MiB."
}
