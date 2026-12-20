package skills

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"
)

// Until preview, Path is an opaque directory locator. The colon cannot occur
// in a safeRegistryPath. Only the resolved GitHub path goes into provenance.
const directoryPrefix = "skills-sh:"

type directoryHit struct {
	Source   string `json:"source"`
	SkillID  string `json:"skillId"`
	Name     string `json:"name"`
	Installs int    `json:"installs"`
}

type directorySearch struct {
	query string
	hits  []directoryHit
}

func (m *Marketplace) directoryHits(ctx context.Context, query string, refresh bool) ([]directoryHit, string, error) {
	data, err := m.fetch(ctx, m.directory+"/api/search?q="+url.QueryEscape(query)+"&limit=40", 1<<20)
	var response struct {
		Skills []directoryHit `json:"skills"`
	}
	if err == nil && (json.Unmarshal(data, &response) != nil || response.Skills == nil) {
		err = invalid("skills.sh returned an incomplete search response")
	}

	// Keep a few recent searches for offline fallback without writing the
	// user's queries to disk. A live search always gets first chance.
	m.mu.Lock()
	defer m.mu.Unlock()
	index := slices.IndexFunc(m.searches, func(s directorySearch) bool { return s.query == query })
	if err != nil {
		if index >= 0 {
			return m.searches[index].hits, fmt.Sprintf("%s. Showing the last results for this search.", err), nil
		}
		return nil, "", err
	}
	if refresh {
		m.directoryRefresh = time.Now()
	}
	if index >= 0 {
		m.searches = slices.Delete(m.searches, index, index+1)
	} else if len(m.searches) >= 16 {
		m.searches = m.searches[1:]
	}
	hits := response.Skills[:min(len(response.Skills), 40)]
	m.searches = append(m.searches, directorySearch{query, hits})
	return hits, "", nil
}

func (m *Marketplace) searchDirectory(ctx context.Context, query string, refresh bool, local map[string]Skill) (Catalog, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		query = "web research"
	}
	if len(query) > 512 {
		return Catalog{}, invalid("shorten the skills.sh search")
	}
	hits, notice, err := m.directoryHits(ctx, query, refresh)
	if err != nil {
		return Catalog{}, err
	}
	cat := Catalog{Skills: []RemoteSkill{}, FromCache: notice != "", CacheNotice: notice}
	seen := map[string]bool{}
	for _, hit := range hits {
		reg, err := parseRegistry(hit.Source, "")
		if err != nil || reg.Repo != hit.Source {
			continue
		}
		id := hit.SkillID
		if id == "" {
			id = hit.Name
		}
		if !directoryFolder(id) {
			continue
		}
		key := strings.ToLower(hit.Source + "/" + id)
		if seen[key] {
			continue
		}
		seen[key] = true
		locator := directoryPrefix + id
		if !strings.EqualFold(id, hit.Name) && directoryFolder(hit.Name) {
			locator += ":" + hit.Name
		}
		name := strings.TrimSpace(hit.Name)
		if name == "" || len(name) > 160 || strings.ContainsAny(name, "\r\n") {
			name = id
		}
		card := RemoteSkill{Kind: "directory", Name: name, Repo: reg.Repo, Ref: reg.Ref, Path: locator, Installs: max(0, hit.Installs)}
		// A directory display name can differ from the installed slug.
		for _, key := range []string{id, name} {
			skill := local[strings.ToLower(key)]
			meta := skill.Metadata
			if skill.Source != SourceUser || meta["edzet-source-repo"] != reg.Repo || meta["edzet-source-ref"] != reg.Ref {
				continue
			}
			doc := meta["edzet-source-path"]
			folder := path.Base(path.Dir(doc))
			if isSkillDocName(path.Base(doc)) && (folder == "." || strings.EqualFold(folder, id) || strings.EqualFold(folder, name)) {
				card.Installed, card.InstalledSource = true, skill.Source
				break
			}
		}
		cat.Skills = append(cat.Skills, card)
	}
	return cat, nil
}

func directoryFolder(s string) bool {
	return len(s) <= 160 && safeRegistryPath(s) && !strings.Contains(s, "/")
}

func (m *Marketplace) resolveDirectory(ctx context.Context, reg Registry, locator string) (catalogEntry, error) {
	id, name, alt := strings.Cut(strings.TrimPrefix(locator, directoryPrefix), ":")
	if !directoryFolder(id) || (alt && !directoryFolder(name)) {
		return catalogEntry{}, invalid("invalid skills.sh skill")
	}
	// Never cache a single result as the full repository catalog.
	reg.ID = locator + "/" + reg.Repo
	cached, ok := m.cached(reg.ID)
	m.mu.Lock()
	refresh := m.directoryRefresh
	m.mu.Unlock()
	if ok && len(cached.Entries) == 1 && cached.Fetched.After(refresh) && time.Since(cached.Fetched) < catalogTTL {
		return cached.Entries[0], nil
	}
	tree, err := m.tree(ctx, reg)
	if err != nil {
		if ok && len(cached.Entries) == 1 {
			return cached.Entries[0], nil
		}
		return catalogEntry{}, err
	}
	// Search the whole tree, including repositories larger than the browse
	// limit. Fetch only the selected document, never every skill in the repo.
	var doc gitFile
	best := 0
	ambiguous := false
	for _, f := range tree {
		if f.Type != "blob" || f.Mode != "100644" || !safeRegistryPath(f.Path) || !isSkillDocName(path.Base(f.Path)) {
			continue
		}
		folder := path.Base(path.Dir(f.Path))
		score := 0
		switch {
		case strings.EqualFold(folder, id):
			score = 3
		case alt && strings.EqualFold(folder, name):
			score = 2
		case path.Dir(f.Path) == ".":
			score = 1
		default:
			continue
		}
		if score > best {
			best, doc, ambiguous = score, f, false
		} else if score == best {
			ambiguous = true
		}
	}
	if best == 0 || ambiguous {
		return catalogEntry{}, invalid("could not uniquely locate this skill on GitHub. Browse the repository to choose a path")
	}
	files, err := companions(tree, doc.Path)
	if err != nil {
		return catalogEntry{}, err
	}
	raw, err := m.blob(ctx, reg, doc, MaxFileBytes)
	if err != nil {
		return catalogEntry{}, err
	}
	p, err := parseSkillDocument(raw)
	if err != nil {
		return catalogEntry{}, err
	}
	if best == 1 && !strings.EqualFold(p.Name, id) && !strings.EqualFold(p.Name, name) {
		return catalogEntry{}, invalid("repository root skill does not match the directory result")
	}
	entry := newCatalogEntry(doc.Path, raw, files)
	_ = m.remember(cachedCatalog{Registry: reg, Fetched: time.Now(), Entries: []catalogEntry{entry}})
	return entry, nil
}
