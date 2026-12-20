package skills

import (
	"context"
	"crypto/sha1" // Git blob object IDs in the Trees API.
	"crypto/sha256"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"edzet/internal/model"
)

const (
	essentialsID   = "edzet-work-essentials"
	directoryID    = "skills-sh"
	registryFile   = "skills-registries.json"
	cacheFile      = "skills-registry-cache.json"
	maxCacheBytes  = 64 << 20
	maxTreeBytes   = 8 << 20
	maxRemoteFiles = 100
	catalogTTL     = 30 * time.Minute
)

type Registry struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Label   string `json:"label"`
	Repo    string `json:"repo"`
	Ref     string `json:"ref"`
	Subpath string `json:"subpath,omitempty"`
	Curated bool   `json:"curated"`
}

type RemoteSkill struct {
	Kind            string `json:"kind"`
	Title           string `json:"title,omitempty"`
	Category        string `json:"category,omitempty"`
	Installs        int    `json:"installs,omitempty"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	Repo            string `json:"repo"`
	Ref             string `json:"ref"`
	Path            string `json:"path"`
	License         string `json:"license"`
	CompanionFiles  int    `json:"companionFiles"`
	Installed       bool   `json:"installed"`
	InstalledSource Source `json:"installedSource,omitempty"`
	UpdateAvailable bool   `json:"updateAvailable"`
}
type Catalog struct {
	Skills      []RemoteSkill `json:"skills"`
	FromCache   bool          `json:"fromCache"`
	CacheNotice string        `json:"cacheNotice,omitempty"`
}
type RemotePreview struct {
	Card    RemoteSkill `json:"card"`
	Detail  SkillDetail `json:"detail"`
	RepoURL string      `json:"repoUrl"`
}

// Production endpoints are constants, never registry input. Tests inject
// an HTTPS server and its client. No network calls hold the mutex.
type Marketplace struct {
	manager             *Manager
	client              *http.Client
	api, raw, directory string
	searches            []directorySearch
	directoryRefresh    time.Time
	mu                  sync.Mutex
}

func NewMarketplace(m *Manager) *Marketplace {
	return &Marketplace{manager: m, client: &http.Client{Timeout: 15 * time.Second}, api: "https://api.github.com", raw: "https://raw.githubusercontent.com", directory: "https://skills.sh"}
}

var curated = []Registry{
	{ID: essentialsID, Repo: essentialsID, Kind: "curated", Label: "Work Essentials · Curated for Edzet", Curated: true},
	{ID: directoryID, Kind: "directory", Label: "Public Directory · skills.sh Search", Curated: true},
	githubRegistry("anthropics/knowledge-work-plugins", "Knowledge Work Skills"),
	githubRegistry("claude-office-skills/skills", "Office & Business Skills"),
	githubRegistry("Imbad0202/academic-research-skills", "Academic Research Skills"),
	githubRegistry("Master-cai/Research-Paper-Writing-Skills", "Research Writing Skills"),
	githubRegistry("K-Dense-AI/scientific-agent-skills", "Scientific & Quantitative Skills"),
}

func githubRegistry(repo, label string) Registry {
	return Registry{ID: repo, Repo: repo, Label: label, Ref: "HEAD", Curated: true, Kind: "github"}
}

// Embedded independently of the enabled skills. Only an explicit install
// publishes one of these documents to the user's global skills directory.
//
//go:embed essentials/*.md
var essentials embed.FS

func workEssentials() (cachedCatalog, error) {
	cat := cachedCatalog{Registry: curated[0]}
	for _, name := range []string{
		"language-fundamentals", "web-research-methodology", "executive-briefs",
		"meeting-notes-actions", "spreadsheet-modeling", "data-storytelling",
		"presentation-storytelling", "editorial-copyediting", "academic-literature-review", "project-proposals",
	} {
		data, err := essentials.ReadFile("essentials/" + name + ".md")
		if err != nil {
			return cachedCatalog{}, err
		}
		cat.Entries = append(cat.Entries, newCatalogEntry(name+"/"+DefaultFilename, string(data), nil))
	}
	return cat, nil
}

var repoPattern = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,37}[a-zA-Z0-9])?/[a-zA-Z0-9_.-]{1,100}$`)
var refPattern = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.+/-]{0,199}$`)

func safeRegistryPath(p string) bool {
	return fs.ValidPath(p) && p != "." && len(p) <= 1024 && !strings.ContainsAny(p, "\\:\x00\r\n")
}

func parseRegistry(spec, label string) (Registry, error) {
	bad := invalid("enter owner/repo, owner/repo@ref or a public HTTPS GitHub tree URL")
	spec = strings.TrimSpace(spec)
	repo, ref, hasRef := strings.Cut(spec, "@")
	sub := ""
	if strings.HasPrefix(spec, "https://") {
		u, err := url.Parse(spec)
		if err != nil || u.Host != "github.com" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || u.RawPath != "" {
			return Registry{}, bad
		}
		parts := strings.Split(strings.TrimSuffix(strings.TrimPrefix(u.Path, "/"), "/"), "/")
		if len(parts) != 2 && (len(parts) < 4 || parts[2] != "tree") {
			return Registry{}, bad
		}
		repo = parts[0] + "/" + parts[1]
		if len(parts) >= 4 {
			ref = parts[3]
			hasRef = true
			sub = strings.Join(parts[4:], "/")
		}
	}
	if !hasRef {
		ref = "HEAD"
	}
	validRepo := repoPattern.MatchString(repo) && path.Base(repo) != "." && path.Base(repo) != ".."
	validRef := refPattern.MatchString(ref) && fs.ValidPath(ref) && !strings.Contains(ref, "..") && !strings.HasSuffix(ref, ".")
	if !validRepo || !validRef || (sub != "" && !safeRegistryPath(sub)) {
		return Registry{}, bad
	}
	id := repo
	if sub != "" {
		id = "https://github.com/" + repo + "/tree/" + ref + "/" + (&url.URL{Path: sub}).EscapedPath()
	} else if ref != "HEAD" {
		id += "@" + ref
	}
	label = strings.TrimSpace(label)
	if label == "" {
		label = repo
	}
	if len(label) > 160 || strings.ContainsAny(label, "\r\n") {
		return Registry{}, bad
	}
	return Registry{ID: id, Kind: "github", Repo: repo, Ref: ref, Subpath: sub, Label: label}, nil
}

func (m *Marketplace) readJSON(name string, out any) error {
	root, err := os.OpenRoot(m.manager.dataDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxCacheBytes {
		return invalid("invalid skill registry file")
	}
	f, err := root.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewDecoder(io.LimitReader(f, maxCacheBytes)).Decode(out)
}

func (m *Marketplace) writeJSON(name string, data []byte) error {
	if err := os.MkdirAll(m.manager.dataDir, 0700); err != nil {
		return err
	}
	root, err := os.OpenRoot(m.manager.dataDir)
	if err != nil {
		return err
	}
	defer root.Close()
	return atomicFile(root, name, data)
}

func (m *Marketplace) registries() ([]Registry, error) {
	var custom []Registry
	if err := m.readJSON(registryFile, &custom); err != nil {
		return nil, err
	}
	// Registries saved by earlier versions have no kind. A previously
	// custom repository may also now be among the built-in sources.
	all := slices.Clone(curated)
	for _, reg := range custom {
		if !slices.ContainsFunc(all, func(item Registry) bool { return item.ID == reg.ID }) {
			reg.Kind = "github"
			all = append(all, reg)
		}
	}
	return all, nil
}

func (m *Marketplace) ListSkillRegistries() ([]Registry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.registries()
}

func (m *Marketplace) AddSkillRegistry(spec, label string) (Registry, error) {
	item, err := parseRegistry(spec, label)
	if err != nil {
		return Registry{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	all, err := m.registries()
	if err != nil {
		return Registry{}, err
	}
	for _, v := range all {
		if v.ID == item.ID {
			return v, nil
		}
	}
	data, err := json.Marshal(append(all[len(curated):], item))
	if err != nil {
		return Registry{}, err
	}
	return item, m.writeJSON(registryFile, data)
}

func (m *Marketplace) RemoveSkillRegistry(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	all, err := m.registries()
	if err != nil {
		return err
	}
	custom := all[len(curated):]
	for i, v := range custom {
		if v.ID == id {
			data, err := json.Marshal(slices.Delete(custom, i, i+1))
			if err != nil {
				return err
			}
			return m.writeJSON(registryFile, data)
		}
	}
	return invalid("only custom registries can be removed")
}

type gitFile struct {
	Path string `json:"path"`
	Type string `json:"type"`
	Mode string `json:"mode"`
	Size int64  `json:"size"`
	SHA  string `json:"sha"`
}
type catalogEntry struct {
	Path    string
	Raw     string
	Files   []gitFile
	Version string
}

func newCatalogEntry(doc, raw string, files []gitFile) catalogEntry {
	hash := sha256.New()
	io.WriteString(hash, raw)
	_ = json.NewEncoder(hash).Encode(files)
	return catalogEntry{Path: doc, Raw: raw, Files: files, Version: fmt.Sprintf("%x", hash.Sum(nil))}
}

type cachedCatalog struct {
	Registry Registry
	Fetched  time.Time
	Entries  []catalogEntry
}

func (m *Marketplace) cache() []cachedCatalog {
	var all []cachedCatalog
	if m.readJSON(cacheFile, &all) != nil {
		return nil
	}
	return all
}

func (m *Marketplace) cached(id string) (cachedCatalog, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, cat := range m.cache() {
		if cat.Registry.ID == id {
			return cat, true
		}
	}
	return cachedCatalog{}, false
}

func (m *Marketplace) remember(cat cachedCatalog) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	all := []cachedCatalog{cat}
	for _, old := range m.cache() {
		if old.Registry.ID != cat.Registry.ID {
			all = append(all, old)
		}
	}
	for len(all) > 0 {
		data, err := json.Marshal(all)
		if err != nil {
			return err
		}
		if len(data) <= maxCacheBytes {
			return m.writeJSON(cacheFile, data)
		}
		all = all[:len(all)-1]
	}
	return invalid("catalog too large to cache")
}

var errOversize = errors.New("download exceeds size limit")

func (m *Marketplace) fetch(ctx context.Context, endpoint string, cap int64) ([]byte, error) {
	service := "GitHub"
	if strings.HasPrefix(endpoint, m.directory+"/api/search?") {
		service = "skills.sh"
	} else if !strings.HasPrefix(endpoint, m.api+"/") && !strings.HasPrefix(endpoint, m.raw+"/") {
		return nil, invalid("unexpected skill source")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil || req.URL.Scheme != "https" || req.URL.User != nil {
		return nil, invalid("expected a public HTTPS endpoint")
	}
	// Anonymous requests only. In particular, never follow a repository redirect
	// or send cookies, local CLI credentials or an application access token.
	client := *m.client
	client.Jar = nil
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req.Header.Set("User-Agent", "Edzet-Skills")
	resp, err := client.Do(req)
	if err != nil {
		return nil, failure(model.ErrUnavailable, service+" is unreachable or timed out")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == 403 || resp.StatusCode == 429 {
			return nil, failure(model.ErrUnavailable, service+" access is rate limited")
		}
		return nil, invalid("%s returned HTTP %d", service, resp.StatusCode)
	}
	if resp.ContentLength > cap {
		return nil, errOversize
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, cap+1))
	if err != nil {
		return nil, failure(model.ErrUnavailable, service+" download interrupted")
	}
	if int64(len(data)) > cap {
		return nil, errOversize
	}
	return data, nil
}

func (m *Marketplace) blob(ctx context.Context, reg Registry, file gitFile, limit int64) (string, error) {
	if !safeRegistryPath(file.Path) || file.Type != "blob" || file.Mode != "100644" {
		return "", invalid("unsafe GitHub file")
	}
	if file.Size > limit {
		return "", errOversize
	}
	endpoint := m.raw + "/" + reg.Repo + "/" + reg.Ref + "/" + (&url.URL{Path: file.Path}).EscapedPath()
	data, err := m.fetch(ctx, endpoint, limit)
	if err != nil {
		return "", err
	}
	if file.SHA != "" {
		hash := sha1.New()
		fmt.Fprintf(hash, "blob %d\x00", len(data))
		hash.Write(data)
		if fmt.Sprintf("%x", hash.Sum(nil)) != file.SHA {
			return "", invalid("repository changed during download. Refresh and review the skill again")
		}
	}
	return string(data), nil
}

func (m *Marketplace) tree(ctx context.Context, reg Registry) ([]gitFile, error) {
	data, err := m.fetch(ctx, m.api+"/repos/"+reg.Repo+"/git/trees/"+url.PathEscape(reg.Ref)+"?recursive=1", maxTreeBytes)
	if err != nil {
		return nil, err
	}
	var tree struct {
		Tree      []gitFile
		Truncated bool
	}
	if err = json.Unmarshal(data, &tree); err != nil || tree.Tree == nil || tree.Truncated {
		return nil, invalid("GitHub returned an incomplete repository tree")
	}
	return tree.Tree, nil
}

// Only plain data files from the two skill subdirectories are eligible.
// Symlinks, executable bits, submodules and scripts outside them are ignored.
func companions(tree []gitFile, doc string) ([]gitFile, error) {
	prefix := strings.TrimSuffix(doc, path.Base(doc))
	var files []gitFile
	var total int64
	for _, f := range tree {
		rel, ok := strings.CutPrefix(f.Path, prefix)
		if !ok || !strings.HasPrefix(rel, "references/") && !strings.HasPrefix(rel, "assets/") || f.Type != "blob" {
			continue
		}
		if !validCompanionPath(rel) || !safeRegistryPath(f.Path) || f.Mode != "100644" {
			return nil, invalid("unsafe companion in GitHub tree")
		}
		total += f.Size
		if f.Size < 0 || f.Size > maxAssetBytes || total > maxBundleBytes || len(files) >= maxRemoteFiles {
			return nil, errOversize
		}
		f.Path = rel
		files = append(files, f)
	}
	return files, nil
}

func (m *Marketplace) discover(ctx context.Context, reg Registry) (cachedCatalog, error) {
	tree, err := m.tree(ctx, reg)
	if err != nil {
		return cachedCatalog{}, err
	}
	var docs []gitFile
	for _, f := range tree {
		if reg.Subpath != "" && !strings.HasPrefix(f.Path, reg.Subpath+"/") {
			continue
		}
		if f.Type == "blob" && f.Mode == "100644" && isSkillDocName(path.Base(f.Path)) && safeRegistryPath(f.Path) && f.Size <= MaxFileBytes {
			docs = append(docs, f)
			if len(docs) >= maxListed {
				break
			}
		}
	}
	// Bound both request fan-out and aggregate size. Preserve tree order even
	// when a smaller document completes first.
	entries := make([]catalogEntry, len(docs))
	errs := make([]error, len(docs))
	jobs := make(chan int, len(docs))
	for i := range docs {
		jobs <- i
	}
	close(jobs)
	var workers sync.WaitGroup
	for range min(6, len(docs)) {
		workers.Go(func() {
			for i := range jobs {
				if ctx.Err() != nil {
					errs[i] = ctx.Err()
					return
				}
				f := docs[i]
				files, err := companions(tree, f.Path)
				if err != nil {
					continue
				}
				raw, err := m.blob(ctx, reg, f, MaxFileBytes)
				if err != nil {
					if !errors.Is(err, errOversize) {
						errs[i] = err
					}
					continue
				}
				if _, err = parseSkillDocument(raw); err != nil {
					continue
				}
				entries[i] = newCatalogEntry(f.Path, raw, files)
			}
		})
	}
	workers.Wait()
	for _, err := range errs {
		if err != nil {
			return cachedCatalog{}, err
		}
	}
	entries = slices.DeleteFunc(entries, func(e catalogEntry) bool { return e.Raw == "" })
	return cachedCatalog{Registry: reg, Fetched: time.Now(), Entries: entries}, nil
}

func (m *Marketplace) catalog(ctx context.Context, reg Registry, refresh bool) (cachedCatalog, bool, string, error) {
	cached, ok := m.cached(reg.ID)
	if !refresh && ok && time.Since(cached.Fetched) < catalogTTL {
		return cached, true, "", nil
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cat, err := m.discover(ctx, reg)
	if err != nil {
		if ok {
			return cached, true, fmt.Sprintf("%s. Showing the offline catalog from %s.", err, cached.Fetched.Local().Format("2 Jan 2006 15:04")), nil
		}
		return cachedCatalog{}, false, "", err
	}
	notice := ""
	if err := m.remember(cat); err != nil {
		notice = "Could not save this catalog for offline use."
	}
	return cat, false, notice, nil
}

func remoteCard(reg Registry, e catalogEntry, p parsedSkill, local Skill) RemoteSkill {
	meta := local.Metadata
	installed := local.Source == SourceUser && meta["edzet-source-repo"] == reg.Repo && meta["edzet-source-ref"] == reg.Ref && meta["edzet-source-path"] == e.Path
	card := RemoteSkill{
		Kind: reg.Kind, Name: p.Name, Description: p.Description, License: p.License,
		Repo: reg.Repo, Ref: reg.Ref, Path: e.Path, CompanionFiles: len(e.Files),
		Installed: installed, InstalledSource: local.Source,
		UpdateAvailable: installed && meta["edzet-source-version"] != e.Version,
	}
	if reg.Kind == "curated" {
		card.Category, card.Title = p.Metadata["category"], p.Metadata["title"]
	}
	return card
}

func (m *Marketplace) BrowseSkillRegistry(ctx context.Context, spec, query string, refresh bool) (Catalog, error) {
	list, err := m.manager.List()
	if err != nil {
		return Catalog{}, err
	}
	local := map[string]Skill{}
	for _, v := range list {
		local[v.Name] = v
	}
	var cat cachedCatalog
	var cached bool
	var notice string
	switch spec {
	case essentialsID:
		cat, err = workEssentials()
	case directoryID:
		return m.searchDirectory(ctx, query, refresh, local)
	default:
		reg, parseErr := parseRegistry(spec, "")
		if parseErr != nil {
			return Catalog{}, parseErr
		}
		cat, cached, notice, err = m.catalog(ctx, reg, refresh)
		cat.Registry.Kind = "github"
	}
	if err != nil {
		return Catalog{}, err
	}
	result := Catalog{FromCache: cached, CacheNotice: notice, Skills: []RemoteSkill{}}
	needle := strings.ToLower(strings.TrimSpace(query))
	for _, entry := range cat.Entries {
		p, err := parseSkillDocument(entry.Raw)
		if err != nil {
			continue
		}
		card := remoteCard(cat.Registry, entry, p, local[p.Name])
		if !strings.Contains(strings.ToLower(p.Name+" "+p.Description+" "+entry.Path+" "+card.Title+" "+card.Category), needle) {
			continue
		}
		result.Skills = append(result.Skills, card)
	}
	return result, nil
}

func (m *Marketplace) lookup(ctx context.Context, repo, ref, doc string) (Registry, catalogEntry, error) {
	if repo == essentialsID && ref == "" {
		cat, err := workEssentials()
		if err != nil {
			return Registry{}, catalogEntry{}, err
		}
		for _, e := range cat.Entries {
			if e.Path == doc {
				return cat.Registry, e, nil
			}
		}
		return Registry{}, catalogEntry{}, invalid("unknown Work Essentials skill")
	}
	reg, err := parseRegistry(repo+"@"+ref, "")
	if err == nil && reg.Repo == repo && ref == "HEAD" && strings.HasPrefix(doc, directoryPrefix) {
		reg.Kind = "directory"
		entry, err := m.resolveDirectory(ctx, reg, doc)
		return reg, entry, err
	}
	if err != nil || reg.Repo != repo || reg.Ref != ref || !safeRegistryPath(doc) || !isSkillDocName(path.Base(doc)) {
		return Registry{}, catalogEntry{}, invalid("invalid GitHub skill location")
	}
	// A tree URL may have limited discovery to a subtree. Find that snapshot
	// as well, without fetching the rest of the repository for preview.
	m.mu.Lock()
	all := m.cache()
	m.mu.Unlock()
	for _, cat := range all {
		if cat.Registry.Repo != repo || cat.Registry.Ref != ref {
			continue
		}
		for _, e := range cat.Entries {
			if e.Path == doc {
				return reg, e, nil
			}
		}
	}
	cat, _, _, err := m.catalog(ctx, reg, false)
	if err != nil {
		return reg, catalogEntry{}, err
	}
	for _, e := range cat.Entries {
		if e.Path == doc {
			return reg, e, nil
		}
	}
	return reg, catalogEntry{}, invalid("no valid, safely installable skill at that path")
}

func (m *Marketplace) PreviewRemoteSkill(ctx context.Context, repo, ref, doc string) (RemotePreview, error) {
	reg, entry, err := m.lookup(ctx, repo, ref, doc)
	if err != nil {
		return RemotePreview{}, err
	}
	p, err := parseSkillDocument(entry.Raw)
	if err != nil {
		return RemotePreview{}, err
	}
	local, err := m.manager.Get(p.Name)
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		return RemotePreview{}, err
	}
	detail := SkillDetail{
		Skill: Skill{
			Name: p.Name, Description: p.Description, License: p.License, Compatibility: p.Compatibility,
			Metadata: p.Metadata, DefaultFor: p.DefaultFor, AllowedTools: p.AllowedTools,
			CompanionFiles: len(entry.Files), HasReferences: len(entry.Files) > 0,
		},
		Raw: p.Raw, Body: p.Body, Files: []SkillFile{},
	}
	for _, f := range entry.Files {
		detail.Files = append(detail.Files, SkillFile{Path: f.Path, Size: f.Size})
	}
	preview := RemotePreview{Card: remoteCard(reg, entry, p, local.Skill), Detail: detail}
	if reg.Kind != "curated" {
		preview.RepoURL = "https://github.com/" + reg.Repo
	}
	return preview, nil
}

// ReadRemoteSkillFile exposes only small text companions listed by the
// reviewed tree. Binary assets remain installable without rendering them.
func (m *Marketplace) ReadRemoteSkillFile(ctx context.Context, repo, ref, doc, rel string) (string, error) {
	reg, entry, err := m.lookup(ctx, repo, ref, doc)
	if err != nil {
		return "", err
	}
	for _, file := range entry.Files {
		if file.Path != rel || !validCompanionPath(rel) {
			continue
		}
		file.Path = path.Join(path.Dir(entry.Path), rel)
		data, err := m.blob(ctx, reg, file, MaxFileBytes)
		if err != nil {
			return "", err
		}
		if err := validateTextContent(data, "companion preview"); err != nil {
			return "", err
		}
		return data, nil
	}
	return "", invalid("unknown companion file")
}

func (m *Marketplace) InstallRemoteSkill(ctx context.Context, repo, ref, doc string, overwrite bool) (SkillDetail, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	reg, entry, err := m.lookup(ctx, repo, ref, doc)
	if err != nil {
		return SkillDetail{}, err
	}
	if len(entry.Files) > maxRemoteFiles {
		return SkillDetail{}, errOversize
	}
	doc = entry.Path
	raw := entry.Raw
	if reg.Kind != "curated" {
		current, err := m.blob(ctx, reg, gitFile{Path: doc, Mode: "100644", Type: "blob"}, MaxFileBytes)
		if err != nil {
			return SkillDetail{}, err
		}
		if current != raw {
			return SkillDetail{}, invalid("skill changed since discovery. Refresh and review it again")
		}
	}
	p, err := parseSkillDocument(raw)
	if err != nil {
		return SkillDetail{}, err
	}
	raw, err = editHeader(p.Raw, "", map[string]string{"edzet-source-repo": repo, "edzet-source-ref": ref, "edzet-source-path": doc, "edzet-source-version": entry.Version})
	if err != nil {
		return SkillDetail{}, err
	}
	files := map[string]string{}
	remaining := int64(maxBundleBytes)
	for _, f := range entry.Files {
		rel := f.Path
		if !validCompanionPath(rel) {
			return SkillDetail{}, invalid("unsafe companion path")
		}
		f.Path = strings.TrimSuffix(doc, path.Base(doc)) + rel
		data, err := m.blob(ctx, reg, f, min(remaining, maxAssetBytes))
		if err != nil {
			return SkillDetail{}, err
		}
		remaining -= int64(len(data))
		files[rel] = data
	}
	if err = ctx.Err(); err != nil {
		return SkillDetail{}, err
	}
	return m.manager.publish(p.Name, raw, files, overwrite, "install")
}
