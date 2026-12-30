package mcp

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"edzet/internal/model"
	"edzet/internal/skills"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	discoverSkillsToolName           = "edzet_discover_skills"
	previewDiscoverableSkillToolName = "edzet_preview_discoverable_skill"
	installDiscoverableSkillToolName = "edzet_install_discoverable_skill"

	workEssentialsRegistryID = "edzet-work-essentials"
	skillsShRegistryID       = "skills-sh"

	skillDiscoveryDisabledMessage = "Agent skill discovery is disabled in Settings → Agents & Chat."
)

var skillDiscoveryTools = []string{
	discoverSkillsToolName,
	previewDiscoverableSkillToolName,
	installDiscoverableSkillToolName,
}

type skillMarketplace interface {
	ListSkillRegistries() ([]skills.Registry, error)
	BrowseSkillRegistry(ctx context.Context, spec, query string, refresh bool) (skills.Catalog, error)
	PreviewRemoteSkill(ctx context.Context, repo, ref, doc string) (skills.RemotePreview, error)
	InstallRemoteSkill(ctx context.Context, repo, ref, doc string, overwrite bool) (skills.SkillDetail, error)
}

func (cat *toolCatalog) skillDiscoveryDisabled() bool {
	return cat != nil && cat.workspace != nil && !cat.workspace.AgentSettings(context.Background()).AllowSkillDiscovery
}

type discoverSkillsInput struct {
	Query    string `json:"query,omitempty" jsonschema:"Topic, domain, or keyword query (e.g. 'executive brief', 'financial modeling', 'academic review'). Omit to browse offline Work Essentials."`
	Source   string `json:"source,omitempty" jsonschema:"Optional source filter: 'all' (default), 'essentials' (offline Work Essentials), 'skills.sh' (public directory), 'curated' (curated GitHub skill repositories), or a public GitHub owner/repo."`
	Category string `json:"category,omitempty" jsonschema:"Optional category filter (e.g. 'Research', 'Writing', 'Data', 'Presenting')."`
	Limit    int    `json:"limit,omitempty" jsonschema:"Maximum number of results to return, default 20, max 50."`
}

type discoverableSkillItem struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description"`
	Category    string `json:"category,omitempty"`
	Source      string `json:"source"`
	Repo        string `json:"repo"`
	Ref         string `json:"ref"`
	Path        string `json:"path"`
	Installs    int    `json:"installs,omitempty"`
	Installed   bool   `json:"installed"`
	Summary     string `json:"summary"`
}

type discoverSkillsResult struct {
	Items   []discoverableSkillItem `json:"items"`
	Total   int                     `json:"total"`
	Offline bool                    `json:"offline,omitempty"`
	Notice  string                  `json:"notice,omitempty"`
}

type discoverableSkillRefInput struct {
	ID   string `json:"id,omitempty" jsonschema:"Skill id returned by edzet_discover_skills (or a Work Essentials slug such as 'executive-briefs')."`
	Repo string `json:"repo,omitempty" jsonschema:"Repository from edzet_discover_skills (e.g. 'edzet-work-essentials' or 'owner/repo')."`
	Ref  string `json:"ref,omitempty" jsonschema:"Git ref (e.g. 'HEAD'; omit for Work Essentials)."`
	Path string `json:"path,omitempty" jsonschema:"Skill path or skills.sh locator from edzet_discover_skills (e.g. 'executive-briefs/SKILL.md' or 'skills-sh:id')."`
}

type installDiscoverableSkillInput struct {
	ID        string `json:"id,omitempty" jsonschema:"Skill id returned by edzet_discover_skills (or a Work Essentials slug such as 'executive-briefs')."`
	Repo      string `json:"repo,omitempty" jsonschema:"Repository from edzet_discover_skills (e.g. 'edzet-work-essentials' or 'owner/repo')."`
	Ref       string `json:"ref,omitempty" jsonschema:"Git ref (e.g. 'HEAD'; omit for Work Essentials)."`
	Path      string `json:"path,omitempty" jsonschema:"Skill path or skills.sh locator from edzet_discover_skills."`
	Overwrite bool   `json:"overwrite,omitempty" jsonschema:"Replace an existing user skill with the same slug name."`
}

func registerSkillDiscoveryTools(cat *toolCatalog, sk *skills.Manager) {
	if sk == nil {
		return
	}
	market := cat.marketplace
	if market == nil {
		market = skills.NewMarketplace(sk)
		cat.marketplace = market
	}
	tool(cat, "skills", "discover_skills",
		"Search discoverable Agent Skills across offline Work Essentials, curated knowledge-work repositories, and the public skills.sh directory. Use this when no installed skill fits a specialized task, then preview and install the best match.",
		func(ctx context.Context, _ *sdk.CallToolRequest, in discoverSkillsInput) (discoverSkillsResult, error) {
			if cat.skillDiscoveryDisabled() {
				return discoverSkillsResult{}, &model.Error{Code: model.ErrValidation, Message: skillDiscoveryDisabledMessage}
			}
			return discoverSkills(ctx, market, in)
		})
	tool(cat, "skills", "preview_discoverable_skill",
		"Inspect a discoverable skill's full SKILL.md instructions and companion files before installing it. Accepts id from edzet_discover_skills, a Work Essentials slug, or repo/ref/path.",
		func(ctx context.Context, _ *sdk.CallToolRequest, in discoverableSkillRefInput) (skills.RemotePreview, error) {
			if cat.skillDiscoveryDisabled() {
				return skills.RemotePreview{}, &model.Error{Code: model.ErrValidation, Message: skillDiscoveryDisabledMessage}
			}
			repo, ref, doc, err := resolveDiscoverableSkillRef(in.ID, in.Repo, in.Ref, in.Path)
			if err != nil {
				return skills.RemotePreview{}, err
			}
			return market.PreviewRemoteSkill(ctx, repo, ref, doc)
		})
	tool(cat, "skills", "install_discoverable_skill",
		"Install a discovered skill from Work Essentials, curated repositories, or skills.sh into Edzet's user skills folder and return its full instructions so you can follow it immediately.",
		func(ctx context.Context, _ *sdk.CallToolRequest, in installDiscoverableSkillInput) (skills.SkillDetail, error) {
			if cat.skillDiscoveryDisabled() {
				return skills.SkillDetail{}, &model.Error{Code: model.ErrValidation, Message: skillDiscoveryDisabledMessage}
			}
			repo, ref, doc, err := resolveDiscoverableSkillRef(in.ID, in.Repo, in.Ref, in.Path)
			if err != nil {
				return skills.SkillDetail{}, err
			}
			return market.InstallRemoteSkill(ctx, repo, ref, doc, in.Overwrite)
		})
}

func resolveDiscoverableSkillRef(id, repo, ref, doc string) (string, string, string, error) {
	id = strings.TrimSpace(id)
	repo = strings.TrimSpace(repo)
	ref = strings.TrimSpace(ref)
	doc = strings.TrimSpace(doc)

	if repo == "" && id != "" {
		// Support ids generated by discoverSkillItem:
		// 1. "edzet-work-essentials:<path>" or plain slug "executive-briefs"
		// 2. "owner/repo@ref:<path>" or "owner/repo:<path>" (including "skills-sh:<id>")
		if rest, ok := strings.CutPrefix(id, workEssentialsRegistryID+":"); ok {
			repo = workEssentialsRegistryID
			if doc == "" {
				doc = rest
			}
		} else if !strings.Contains(id, "/") && !strings.Contains(id, ":") {
			repo = workEssentialsRegistryID
			if doc == "" {
				doc = id + "/" + skills.DefaultFilename
			}
		} else if head, tail, ok := strings.Cut(id, ":"); ok && strings.Contains(head, "/") {
			if r, rRef, hasRef := strings.Cut(head, "@"); hasRef {
				repo = r
				if ref == "" {
					ref = rRef
				}
			} else {
				repo = head
			}
			if doc == "" {
				doc = tail
			}
		}
	}

	if repo == "" {
		return "", "", "", &model.Error{Code: model.ErrValidation, Message: "provide id (or repo and path) from edzet_discover_skills"}
	}
	if repo == workEssentialsRegistryID || strings.EqualFold(repo, "essentials") {
		repo = workEssentialsRegistryID
		ref = ""
		if doc == "" && id != "" {
			doc = id
		}
		if doc != "" && !strings.Contains(doc, "/") {
			doc = doc + "/" + skills.DefaultFilename
		}
		if doc == "" {
			return "", "", "", &model.Error{Code: model.ErrValidation, Message: "provide a Work Essentials skill id or path"}
		}
		return repo, "", doc, nil
	}
	if ref == "" {
		ref = "HEAD"
	}
	if doc == "" {
		return "", "", "", &model.Error{Code: model.ErrValidation, Message: "path is required for repository skills"}
	}
	return repo, ref, doc, nil
}

func discoverSkillID(card skills.RemoteSkill) string {
	if card.Repo == workEssentialsRegistryID {
		return card.Name
	}
	if card.Ref != "" && card.Ref != "HEAD" {
		return card.Repo + "@" + card.Ref + ":" + card.Path
	}
	return card.Repo + ":" + card.Path
}

func discoverSkillSource(card skills.RemoteSkill) string {
	switch card.Kind {
	case "curated":
		return "essentials"
	case "directory":
		return "skills.sh"
	case "github":
		return "curated"
	default:
		if card.Repo == workEssentialsRegistryID {
			return "essentials"
		}
		return cmp.Or(card.Kind, "github")
	}
}

func toDiscoverableItem(card skills.RemoteSkill) discoverableSkillItem {
	src := discoverSkillSource(card)
	title := cmp.Or(strings.TrimSpace(card.Title), card.Name)
	desc := strings.TrimSpace(card.Description)
	summary := title
	if desc != "" {
		summary += " — " + oneLineSummary(desc)
	}
	if card.Category != "" {
		summary += " [" + card.Category + "]"
	}
	summary += " (" + src
	if card.Installs > 0 {
		summary += fmt.Sprintf(", %d installs", card.Installs)
	}
	summary += ")"
	return discoverableSkillItem{
		ID:          discoverSkillID(card),
		Name:        card.Name,
		Title:       card.Title,
		Description: desc,
		Category:    card.Category,
		Source:      src,
		Repo:        card.Repo,
		Ref:         card.Ref,
		Path:        card.Path,
		Installs:    card.Installs,
		Installed:   card.Installed,
		Summary:     summary,
	}
}

func discoverSkills(ctx context.Context, market skillMarketplace, in discoverSkillsInput) (discoverSkillsResult, error) {
	if in.Limit < 0 || in.Limit > 50 {
		return discoverSkillsResult{}, &model.Error{Code: model.ErrValidation, Message: "limit must be 1 to 50"}
	}
	limit := in.Limit
	if limit == 0 {
		limit = 20
	}
	query := strings.TrimSpace(in.Query)
	category := strings.ToLower(strings.TrimSpace(in.Category))
	source := strings.ToLower(strings.TrimSpace(in.Source))

	type fetchOutcome struct {
		cards   []skills.RemoteSkill
		offline bool
		notice  string
		err     error
	}

	browse := func(spec, q string, timeout time.Duration) fetchOutcome {
		subCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		cat, err := market.BrowseSkillRegistry(subCtx, spec, q, false)
		if err != nil {
			return fetchOutcome{offline: true, err: err}
		}
		return fetchOutcome{
			cards:   cat.Skills,
			offline: cat.FromCache && cat.CacheNotice != "",
			notice:  cat.CacheNotice,
		}
	}

	var allCards []skills.RemoteSkill
	var offline bool
	var notices []string

	appendOutcome := func(out fetchOutcome) {
		if out.offline {
			offline = true
		}
		if out.notice != "" && !slices.Contains(notices, out.notice) {
			notices = append(notices, out.notice)
		}
		allCards = append(allCards, out.cards...)
	}

	switch source {
	case "essentials", workEssentialsRegistryID:
		out := browse(workEssentialsRegistryID, query, 5*time.Second)
		if out.err != nil {
			return discoverSkillsResult{}, out.err
		}
		appendOutcome(out)
	case "skills.sh", skillsShRegistryID, "directory":
		out := browse(skillsShRegistryID, query, 10*time.Second)
		if out.err != nil {
			// Fall back cleanly with offline notice rather than failing hard.
			offline = true
			notices = append(notices, "skills.sh is currently unreachable ("+out.err.Error()+").")
		} else {
			appendOutcome(out)
		}
	case "curated":
		regs, err := market.ListSkillRegistries()
		if err != nil {
			return discoverSkillsResult{}, err
		}
		var gh []skills.Registry
		for _, r := range regs {
			if r.Kind == "github" {
				gh = append(gh, r)
			}
		}
		outcomes := make([]fetchOutcome, len(gh))
		var wg sync.WaitGroup
		for i, reg := range gh {
			wg.Add(1)
			go func(idx int, spec string) {
				defer wg.Done()
				outcomes[idx] = browse(spec, query, 8*time.Second)
			}(i, reg.ID)
		}
		wg.Wait()
		for _, out := range outcomes {
			appendOutcome(out)
		}
		if offline && len(allCards) == 0 {
			notices = append(notices, "Curated GitHub skill repositories are currently unreachable.")
		}
	case "", "all":
		// Always start with instant offline Work Essentials.
		ess := browse(workEssentialsRegistryID, query, 5*time.Second)
		if ess.err == nil {
			appendOutcome(ess)
		}
		// When the agent supplies a query, fan out to skills.sh and curated
		// repositories with bounded timeouts so offline sessions still return
		// Work Essentials promptly with an offline notice.
		if query != "" {
			regs, _ := market.ListSkillRegistries()
			specs := []string{skillsShRegistryID}
			for _, r := range regs {
				if r.Kind == "github" {
					specs = append(specs, r.ID)
				}
			}
			outcomes := make([]fetchOutcome, len(specs))
			var wg sync.WaitGroup
			for i, spec := range specs {
				wg.Add(1)
				go func(idx int, s string) {
					defer wg.Done()
					outcomes[idx] = browse(s, query, 8*time.Second)
				}(i, spec)
			}
			wg.Wait()
			for _, out := range outcomes {
				appendOutcome(out)
			}
			if offline && len(notices) == 0 {
				notices = append(notices, "Online skill directories are unreachable; showing offline Work Essentials and cached skills.")
			}
		}
	default:
		// Treat any other source value as an explicit GitHub owner/repo or URL.
		out := browse(in.Source, query, 10*time.Second)
		if out.err != nil {
			return discoverSkillsResult{}, out.err
		}
		appendOutcome(out)
	}

	seen := map[string]bool{}
	items := make([]discoverableSkillItem, 0, min(len(allCards), limit))
	total := 0
	for _, card := range allCards {
		if category != "" && !strings.Contains(strings.ToLower(card.Category+" "+card.Description+" "+card.Name), category) {
			continue
		}
		key := strings.ToLower(card.Repo + "|" + card.Ref + "|" + card.Path)
		if seen[key] {
			continue
		}
		seen[key] = true
		total++
		if len(items) < limit {
			items = append(items, toDiscoverableItem(card))
		}
	}

	notice := strings.Join(notices, " ")
	return discoverSkillsResult{
		Items:   items,
		Total:   total,
		Offline: offline,
		Notice:  notice,
	}, nil
}
