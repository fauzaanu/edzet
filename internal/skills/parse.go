package skills

import (
	"bytes"
	"fmt"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"edzet/internal/model"
	"gopkg.in/yaml.v3"
)

const (
	MaxFileBytes       = 256 << 10
	maxDescriptionSize = 1024
	DefaultFilename    = "SKILL.md"
)

var validNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// ValidName reports whether name is a safe Agent Skill directory slug.
func ValidName(name string) bool {
	if !validNamePattern.MatchString(name) {
		return false
	}
	return !strings.Contains(name, "..")
}

// isSkillDocName reports whether filename is a recognized canonical skill
// entrypoint (SKILL.md or skills.md, matched case-insensitively).
func isSkillDocName(filename string) bool {
	lower := strings.ToLower(filename)
	return lower == "skill.md" || lower == "skills.md"
}

// skillDocPriority ranks exact canonical names ahead of case variants.
func skillDocPriority(filename string) int {
	switch filename {
	case "SKILL.md":
		return 0
	case "skills.md":
		return 1
	default:
		if strings.ToLower(filename) == "skill.md" {
			return 2
		}
		return 3
	}
}

// validCompanionPath reports whether rel is a clean relative file path inside
// references/ or assets/ with no traversal or hidden path segments.
func validCompanionPath(rel string) bool {
	if rel == "" || strings.HasPrefix(rel, "/") || strings.ContainsAny(rel, "\\:\x00\r\n") {
		return false
	}
	cleaned := path.Clean(rel)
	if cleaned != rel || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return false
	}
	parts := strings.Split(cleaned, "/")
	if len(parts) < 2 {
		return false
	}
	if parts[0] != "references" && parts[0] != "assets" {
		return false
	}
	for _, seg := range parts {
		if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, ".") {
			return false
		}
	}
	return true
}

func validateTextContent(raw, what string) error {
	if len(raw) > MaxFileBytes {
		return invalid("%s exceeds 256 KiB", what)
	}
	if !utf8.ValidString(raw) || strings.ContainsRune(raw, 0) {
		return invalid("%s must be valid UTF-8 text", what)
	}
	return nil
}

type parsedSkill struct {
	Name          string
	Description   string
	License       string
	Compatibility string
	Metadata      map[string]string
	DefaultFor    []string
	AllowedTools  []string
	Body          string
	Raw           string
}

type frontmatter struct {
	Name          string               `yaml:"name"`
	Description   string               `yaml:"description"`
	License       string               `yaml:"license,omitempty"`
	Compatibility string               `yaml:"compatibility,omitempty"`
	Metadata      map[string]yaml.Node `yaml:"metadata,omitempty"`
	AllowedTools  yaml.Node            `yaml:"allowed-tools,omitempty"`
}

// parseSkillDocument parses a SKILL.md / skills.md document with YAML
// frontmatter and Markdown body.
func parseSkillDocument(raw string) (parsedSkill, error) {
	if err := validateTextContent(raw, "skill document"); err != nil {
		return parsedSkill{}, err
	}
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	if !strings.HasPrefix(normalized, "---\n") {
		return parsedSkill{}, invalid("skill file must start with YAML frontmatter (---)")
	}
	rest := normalized[4:]
	idx := strings.Index(rest, "\n---\n")
	var fmText, body string
	if idx >= 0 {
		fmText = rest[:idx]
		body = strings.TrimLeft(rest[idx+5:], "\n")
	} else if strings.HasSuffix(rest, "\n---") {
		fmText = strings.TrimSuffix(rest, "\n---")
		body = ""
	} else {
		return parsedSkill{}, invalid("skill YAML frontmatter is missing a closing ---")
	}

	var fm frontmatter
	if err := yaml.Unmarshal([]byte(fmText), &fm); err != nil {
		return parsedSkill{}, invalid("invalid skill YAML frontmatter: %v", err)
	}
	fm.Name = strings.TrimSpace(fm.Name)
	fm.Description = strings.TrimSpace(fm.Description)
	if !ValidName(fm.Name) {
		return parsedSkill{}, invalid("skill name must be lowercase letters, digits, hyphens or underscores (1-64 chars)")
	}
	if fm.Description == "" || utf8.RuneCountInString(fm.Description) > maxDescriptionSize {
		return parsedSkill{}, invalid("skill description is required and must be at most %d characters", maxDescriptionSize)
	}
	allowedTools, err := parseAllowedTools(fm.AllowedTools)
	if err != nil {
		return parsedSkill{}, err
	}
	// Public registries also use lists and mappings (e.g. related skills).
	// Keep those in Raw, exposing only scalar metadata to the skill index.
	var metadata map[string]string
	if fm.Metadata != nil {
		metadata = make(map[string]string, len(fm.Metadata))
		for key, value := range fm.Metadata {
			if value.Kind == yaml.ScalarNode {
				metadata[key] = value.Value
			}
		}
	}
	return parsedSkill{
		Name:          fm.Name,
		Description:   fm.Description,
		License:       strings.TrimSpace(fm.License),
		Compatibility: strings.TrimSpace(fm.Compatibility),
		Metadata:      metadata,
		DefaultFor:    parseDefaultFor(metadata),
		AllowedTools:  allowedTools,
		Body:          body,
		Raw:           normalized,
	}, nil
}

func parseDefaultFor(metadata map[string]string) []string {
	if len(metadata) == 0 {
		return nil
	}
	raw := strings.TrimSpace(metadata["edzet-default-for"])
	if raw == "" {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		kind := strings.ToLower(strings.TrimSpace(part))
		if kind == "" || seen[kind] {
			continue
		}
		seen[kind] = true
		out = append(out, kind)
	}
	return out
}

func parseAllowedTools(node yaml.Node) ([]string, error) {
	if node.Kind == 0 {
		return nil, nil
	}
	switch node.Kind {
	case yaml.ScalarNode:
		fields := strings.Fields(node.Value)
		if len(fields) == 0 {
			return nil, nil
		}
		return fields, nil
	case yaml.SequenceNode:
		var list []string
		if err := node.Decode(&list); err != nil {
			return nil, invalid("allowed-tools must be a string or list of strings")
		}
		out := make([]string, 0, len(list))
		for _, item := range list {
			if trimmed := strings.TrimSpace(item); trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out, nil
	default:
		return nil, invalid("allowed-tools must be a string or list of strings")
	}
}

type renderFrontmatter struct {
	Name          string            `yaml:"name"`
	Description   string            `yaml:"description"`
	License       string            `yaml:"license,omitempty"`
	Compatibility string            `yaml:"compatibility,omitempty"`
	Metadata      map[string]string `yaml:"metadata,omitempty"`
	AllowedTools  []string          `yaml:"allowed-tools,omitempty"`
}

func renderSkillDocument(name, description, license, compatibility string, metadata map[string]string, allowedTools []string, body string) (string, error) {
	name = strings.TrimSpace(name)
	description = strings.TrimSpace(description)
	if !ValidName(name) {
		return "", invalid("skill name must be lowercase letters, digits, hyphens or underscores (1-64 chars)")
	}
	if description == "" || utf8.RuneCountInString(description) > maxDescriptionSize {
		return "", invalid("skill description is required and must be at most %d characters", maxDescriptionSize)
	}
	rfm := renderFrontmatter{
		Name:          name,
		Description:   description,
		License:       strings.TrimSpace(license),
		Compatibility: strings.TrimSpace(compatibility),
		Metadata:      metadata,
		AllowedTools:  allowedTools,
	}
	var buf bytes.Buffer
	buf.WriteString("---\n")
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(rfm); err != nil {
		return "", err
	}
	_ = enc.Close()
	buf.WriteString("---\n")
	trimmedBody := strings.TrimLeft(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	if trimmedBody != "" {
		buf.WriteByte('\n')
		buf.WriteString(trimmedBody)
		if !strings.HasSuffix(trimmedBody, "\n") {
			buf.WriteByte('\n')
		}
	}
	out := buf.String()
	if err := validateTextContent(out, "skill document"); err != nil {
		return "", err
	}
	return out, nil
}

func invalid(format string, args ...any) error {
	return &model.Error{Code: model.ErrValidation, Message: fmt.Sprintf(format, args...)}
}

func failure(code model.ErrorCode, message string) error {
	return &model.Error{Code: code, Message: message}
}
