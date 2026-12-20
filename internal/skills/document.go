package skills

import (
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

type DocumentInput struct {
	DocumentID  string   `json:"documentId,omitempty"`
	Title       string   `json:"title"`
	Content     string   `json:"content"`
	Name        string   `json:"name,omitempty"`
	Description string   `json:"description,omitempty"`
	DefaultFor  []string `json:"defaultFor,omitempty"`
	License     string   `json:"license,omitempty"`
	Overwrite   bool     `json:"overwrite,omitempty"`
}

var newNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
var slugSeparator = regexp.MustCompile(`[^a-z0-9]+`)

// DocumentSkillDraft is shared with the review sheet so preview and save use
// exactly the same frontmatter boundaries, slug and Unicode summary.
func DocumentSkillDraft(in DocumentInput) CreateInput {
	name := in.Name
	if name == "" {
		name = strings.Trim(slugSeparator.ReplaceAllString(strings.ToLower(in.Title), "-"), "-")
		name = strings.TrimRight(name[:min(len(name), 64)], "-")
		if name == "" {
			name = "document-skill"
		}
	}
	body := strings.TrimPrefix(strings.ReplaceAll(in.Content, "\r\n", "\n"), "\ufeff")
	summary := strings.TrimSpace(in.Description)
	if rest, ok := strings.CutPrefix(body, "---\n"); ok {
		if header, markdown, found := strings.Cut(rest+"\n", "\n---\n"); found {
			var fields map[string]any
			if yaml.Unmarshal([]byte(header), &fields) == nil && fields != nil {
				body = strings.TrimLeft(strings.TrimSuffix(markdown, "\n"), "\n")
				if summary == "" {
					summary, _ = fields["description"].(string)
				}
			}
		}
	}
	if strings.TrimSpace(summary) == "" {
		for line := range strings.SplitSeq(body, "\n") {
			line = strings.TrimSpace(strings.Trim(line, " \t#*>_`-"))
			if line != "" {
				summary = line
				break
			}
		}
		if summary == "" {
			summary = in.Title
		}
		if strings.TrimSpace(summary) == "" {
			summary = name
		}
	}
	summary = strings.Join(strings.Fields(summary), " ")
	if in.Description == "" {
		runes := []rune(summary)
		if len(runes) > 200 {
			summary = string(runes[:199]) + "…"
		}
	}
	return CreateInput{Name: name, Body: body, Description: summary, DefaultFor: in.DefaultFor, License: in.License}
}

func (m *Manager) SaveDocumentAsSkill(in DocumentInput) (SkillDetail, error) {
	draft := DocumentSkillDraft(in)
	if !newNamePattern.MatchString(draft.Name) {
		return SkillDetail{}, invalid("use 1–64 lowercase letters, digits or hyphens, starting with a letter or digit")
	}
	raw, name, err := prepareSkillContent(draft)
	if err != nil {
		return SkillDetail{}, err
	}
	return m.publish(name, raw, nil, in.Overwrite, "document")
}
