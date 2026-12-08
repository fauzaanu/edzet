package plugins

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"edzet/internal/model"
)

const cloneTimeout = 2 * time.Minute

var (
	ownerPattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,37}[A-Za-z0-9])?$`)
	repoPattern  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	refPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,199}$`)
)

func githubURL(owner, repo string) string {
	return "https://github.com/" + owner + "/" + repo + ".git"
}

// ParseRepo accepts owner/repo, https://github.com/owner/repo and
// https://github.com/owner/repo.git and returns the owner and repository name.
func ParseRepo(input string) (owner, repo string, err error) {
	bad := invalid("enter a GitHub repository as owner/repo or https://github.com/owner/repo")
	value := strings.TrimSpace(input)
	if strings.Contains(value, "://") {
		parsed, parseErr := url.Parse(value)
		if parseErr != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" ||
			(parsed.Host != "github.com" && parsed.Host != "www.github.com") {
			return "", "", bad
		}
		value = strings.TrimPrefix(parsed.Path, "/")
	} else {
		value = strings.TrimPrefix(value, "github.com/")
	}
	value = strings.TrimSuffix(strings.TrimSuffix(value, "/"), ".git")
	parts := strings.Split(value, "/")
	if len(parts) != 2 || !ownerPattern.MatchString(parts[0]) || !repoPattern.MatchString(parts[1]) ||
		parts[1] == "." || parts[1] == ".." {
		return "", "", bad
	}
	return parts[0], parts[1], nil
}

func validRef(ref string) bool {
	return ref == "" || (refPattern.MatchString(ref) && !strings.Contains(ref, "..") &&
		!strings.Contains(ref, "//") && !strings.HasSuffix(ref, "/") && !strings.HasSuffix(ref, ".lock"))
}

// staged is a fresh clone waiting in a private directory under the managed
// plugins folder.
type staged struct {
	dir      string
	repo     string
	manifest Manifest
	commit   string
}

// InstallFromGitHub clones a repository into the managed plugins folder and
// registers it. ref is an optional branch or tag.
func (m *Manager) InstallFromGitHub(ctx context.Context, repo, ref string) (Plugin, error) {
	owner, name, err := ParseRepo(repo)
	if err != nil {
		return Plugin{}, err
	}
	ref = strings.TrimSpace(ref)
	clone, err := m.clone(ctx, owner, name, ref)
	if err != nil {
		return Plugin{}, err
	}
	defer m.discard(clone)

	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.load(); err != nil {
		return Plugin{}, err
	}
	if err := m.idTaken(clone.manifest.ID); err != nil {
		return Plugin{}, err
	}
	if err := m.promote(clone); err != nil {
		return Plugin{}, err
	}
	now := m.timestamp()
	plugin := Plugin{Source: SourceGitHub, Repo: owner + "/" + name, Ref: ref, Commit: clone.commit,
		Path: filepath.Join(m.pluginsDir(), clone.manifest.ID), Enabled: false, PendingReview: true, InstalledAt: now, UpdatedAt: now, Revision: 1}
	plugin.apply(clone.manifest)
	if err := m.insert(plugin); err != nil {
		_ = m.removeManaged(plugin)
		return Plugin{}, err
	}
	m.notify("install", plugin.ID)
	plugin.Skills = m.shippedSkills(plugin)
	return plugin, nil
}

// refetch clones the plugin's repository again and swaps it into place. The
// installed copy stays untouched unless the new one has a valid manifest.
// The caller holds no lock while the network fetch runs.
func (m *Manager) refetch(ctx context.Context, plugin Plugin) (*staged, error) {
	owner, name, err := ParseRepo(plugin.Repo)
	if err != nil {
		return nil, err
	}
	targetRef := plugin.Ref
	if plugin.PinnedRef != "" {
		targetRef = plugin.PinnedRef
	}
	clone, err := m.clone(ctx, owner, name, targetRef)
	if err != nil {
		return nil, err
	}
	if clone.manifest.ID != plugin.ID {
		m.discard(clone)
		return nil, invalid("the repository now declares a different plugin id: %s", clone.manifest.ID)
	}
	return clone, nil
}

// CommitSummary describes one git commit in an update preview.
type CommitSummary struct {
	Hash    string `json:"hash"`
	Subject string `json:"subject"`
	Author  string `json:"author,omitempty"`
	Date    string `json:"date,omitempty"`
}

// UpdatePreview describes available updates for a GitHub plugin without
// modifying the installed copy.
type UpdatePreview struct {
	PluginID      string          `json:"pluginId"`
	CurrentRef    string          `json:"currentRef"`
	CurrentCommit string          `json:"currentCommit"`
	TargetRef     string          `json:"targetRef"`
	TargetCommit  string          `json:"targetCommit"`
	Commits       []CommitSummary `json:"commits"`
	ChangedFiles  []string        `json:"changedFiles"`
	HasUpdates    bool            `json:"hasUpdates"`
}

// PreviewUpdate stages the target ref of a GitHub plugin in a temporary
// directory and compares commits and changed files against the installed copy
// without mutating the installed plugin.
func (m *Manager) PreviewUpdate(ctx context.Context, id string) (UpdatePreview, error) {
	current, err := m.Get(id)
	if err != nil {
		return UpdatePreview{}, err
	}
	if current.Source != SourceGitHub {
		return UpdatePreview{}, invalid("update preview is only available for GitHub plugins")
	}
	targetRef := current.Ref
	if current.PinnedRef != "" {
		targetRef = current.PinnedRef
	}
	clone, err := m.refetch(ctx, current)
	if err != nil {
		return UpdatePreview{}, err
	}
	defer m.discard(clone)

	preview := UpdatePreview{
		PluginID:      current.ID,
		CurrentRef:    current.Ref,
		CurrentCommit: current.Commit,
		TargetRef:     targetRef,
		TargetCommit:  clone.commit,
		Commits:       []CommitSummary{},
		ChangedFiles:  []string{},
		HasUpdates:    clone.commit != "" && clone.commit != current.Commit,
	}
	if !preview.HasUpdates {
		return preview, nil
	}

	git, err := findGit()
	if err != nil {
		return preview, nil
	}
	// Compare file trees between installed plugin path and staged clone.
	// git diff --no-index exits 1 when the trees differ and prints the paths.
	if out, differ, err := runGitDiff(ctx, git, "diff", "--no-index", "--name-only", "--no-renames", "-z", "--", current.Path, clone.repo); err == nil && differ {
		preview.ChangedFiles = changedFiles(out, current.Path, clone.repo)
	}
	// Read the target commit summary from the shallow clone.
	if out, err := runGit(ctx, git, "-C", clone.repo, "log", "-n", "10", "--format=%H\t%s\t%an\t%aI"); err == nil && out != "" {
		for _, line := range strings.Split(out, "\n") {
			parts := strings.SplitN(line, "\t", 4)
			if len(parts) < 2 {
				continue
			}
			if parts[0] == current.Commit {
				break
			}
			cs := CommitSummary{Hash: parts[0], Subject: parts[1]}
			if len(parts) > 2 {
				cs.Author = parts[2]
			}
			if len(parts) > 3 {
				cs.Date = parts[3]
			}
			preview.Commits = append(preview.Commits, cs)
		}
	}
	return preview, nil
}

func (m *Manager) clone(ctx context.Context, owner, name, ref string) (*staged, error) {
	if !validRef(ref) {
		return nil, invalid("enter a valid branch or tag name")
	}
	git, err := findGit()
	if err != nil {
		return nil, failure(model.ErrUnavailable, "git is not installed, so GitHub plugins cannot be fetched")
	}
	if err := os.MkdirAll(m.pluginsDir(), 0700); err != nil {
		return nil, failure(model.ErrUnavailable, "Edzet plugins folder is unavailable")
	}
	root, err := m.openManaged()
	if err != nil {
		return nil, failure(model.ErrUnavailable, "Edzet plugins folder is unavailable")
	}
	root.Close()
	dir, err := os.MkdirTemp(m.pluginsDir(), ".staging-")
	if err != nil {
		return nil, failure(model.ErrUnavailable, "Edzet plugins folder is unavailable")
	}
	clone := &staged{dir: dir, repo: filepath.Join(dir, "repo")}

	// Arguments are passed as an array, never through a shell. "--" ends the
	// options so neither the URL nor the destination can be read as a flag.
	args := []string{"-c", "core.hooksPath=/dev/null", "clone", "--depth", "1", "--single-branch", "--no-recurse-submodules"}
	if ref != "" {
		args = append(args, "--branch", ref)
	}
	args = append(args, "--", m.remoteURL(owner, name), clone.repo)
	ctx, cancel := context.WithTimeout(ctx, cloneTimeout)
	defer cancel()
	if detail, err := runGit(ctx, git, args...); err != nil {
		m.discard(clone)
		if ctx.Err() != nil {
			return nil, failure(model.ErrUnavailable, "fetching the plugin timed out or was cancelled")
		}
		return nil, failure(model.ErrUnavailable, "could not fetch the repository: "+detail)
	}
	if output, err := runGit(ctx, git, "-C", clone.repo, "rev-parse", "HEAD"); err == nil {
		clone.commit = output
	}
	if clone.manifest, err = ReadManifest(clone.repo); err != nil {
		m.discard(clone)
		return nil, err
	}
	return clone, nil
}

// findGit also checks the usual install locations because a desktop app
// starts with a shorter PATH than a terminal.
func findGit() (string, error) {
	if git, err := exec.LookPath("git"); err == nil {
		return git, nil
	}
	for _, dir := range []string{"/usr/bin", "/opt/homebrew/bin", "/usr/local/bin"} {
		if git, err := exec.LookPath(filepath.Join(dir, "git")); err == nil {
			return git, nil
		}
	}
	return "", exec.ErrNotFound
}

// runGit returns trimmed stdout on success and a short stderr summary on failure.
func runGit(ctx context.Context, git string, args ...string) (string, error) {
	command := exec.CommandContext(ctx, git, args...)
	command.Env = gitEnvironment()
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		lines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
		detail := strings.TrimSpace(lines[len(lines)-1])
		if len(detail) > 300 {
			detail = detail[:300]
		}
		if detail == "" {
			detail = "git exited with an error"
		}
		return detail, err
	}
	return strings.TrimSpace(stdout.String()), nil
}

// runGitDiff runs a git diff whose exit status 1 means "differences found".
// It returns stdout untrimmed, because -z output is NUL separated.
func runGitDiff(ctx context.Context, git string, args ...string) (out string, differ bool, err error) {
	command := exec.CommandContext(ctx, git, args...)
	command.Env = gitEnvironment()
	var stdout bytes.Buffer
	command.Stdout = &stdout
	err = command.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return stdout.String(), true, nil
	}
	return stdout.String(), false, err
}

// changedFiles turns the NUL-separated paths of a diff between two plugin
// folders into sorted paths relative to the plugin, without duplicates.
func changedFiles(out string, roots ...string) []string {
	files := []string{}
	for _, line := range strings.Split(out, "\x00") {
		// A file on one side only is compared with /dev/null.
		if line == "" || line == "/dev/null" || line == "dev/null" {
			continue
		}
		rel := ""
		for _, root := range roots {
			for _, base := range []string{root, strings.TrimPrefix(root, "/")} {
				if cut, ok := strings.CutPrefix(line, base+"/"); ok && rel == "" {
					rel = cut
				}
			}
		}
		if rel == "" {
			rel = filepath.Base(line)
		}
		rel = filepath.ToSlash(rel)
		if rel == ".git" || strings.HasPrefix(rel, ".git/") || slices.Contains(files, rel) {
			continue
		}
		files = append(files, rel)
	}
	slices.Sort(files)
	return files
}

// gitEnvironment keeps git non-interactive and passes only what it needs to
// find its helpers, the user's own git configuration and a proxy.
func gitEnvironment() []string {
	environment := []string{"GIT_TERMINAL_PROMPT=0", "LC_ALL=C"}
	for _, key := range []string{"PATH", "HOME", "TMPDIR", "USER", "HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY",
		"https_proxy", "http_proxy", "no_proxy", "SSL_CERT_FILE"} {
		if value, ok := os.LookupEnv(key); ok {
			environment = append(environment, key+"="+value)
		}
	}
	return environment
}

// promote moves a staged clone to <data>/plugins/<id>. An existing copy is
// parked inside the staging directory and restored if the move fails.
func (m *Manager) promote(clone *staged) error {
	staging := filepath.Base(clone.dir)
	return m.promoteManagedDir(clone.manifest.ID, staging, filepath.Join(staging, "repo"))
}

// discard deletes a staging directory, which Edzet created under its own
// plugins folder.
func (m *Manager) discard(clone *staged) {
	if clone == nil || filepath.Dir(clone.dir) != m.pluginsDir() || !strings.HasPrefix(filepath.Base(clone.dir), ".staging-") {
		return
	}
	root, err := m.openManaged()
	if err != nil {
		return
	}
	defer root.Close()
	_ = root.RemoveAll(filepath.Base(clone.dir))
}
