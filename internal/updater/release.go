package updater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// The only repository Edzet ever updates from. Neither is configurable.
const (
	Owner = "fauzaanu"
	Repo  = "edzet"

	// Repository names it for people.
	Repository = Owner + "/" + Repo
	// ReleasesPage is where a person downloads a release by hand.
	ReleasesPage = "https://github.com/" + Repository + "/releases"

	defaultAPIBase = "https://api.github.com"
	downloadBase   = "https://github.com"

	maxReleaseJSON  = 4 << 20
	maxChecksumFile = 1 << 20
	maxNotes        = 20_000
)

// officialHosts are the only hosts a request or redirect may reach.
var officialHosts = []string{
	"api.github.com",
	"github.com",
	"objects.githubusercontent.com",
	"release-assets.githubusercontent.com",
	"codeload.github.com",
}

type releaseAsset struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	URL    string `json:"browser_download_url"`
	Digest string `json:"digest"`
	State  string `json:"state"`
}

type release struct {
	TagName     string         `json:"tag_name"`
	Name        string         `json:"name"`
	Body        string         `json:"body"`
	HTMLURL     string         `json:"html_url"`
	PublishedAt string         `json:"published_at"`
	Draft       bool           `json:"draft"`
	Prerelease  bool           `json:"prerelease"`
	Assets      []releaseAsset `json:"assets"`
}

var errNoRelease = errors.New("no published release is visible at " + Repository)

// source reads GitHub. testBase is empty outside tests; when set it replaces
// both the API and the download origin and is the one extra origin allowed.
type source struct {
	client    *http.Client
	testBase  *url.URL
	userAgent string
}

func newSource(transport http.RoundTripper, testBase, version string) (*source, error) {
	s := &source{userAgent: "Edzet-Updater/" + version}
	if testBase != "" {
		base, err := url.Parse(strings.TrimSuffix(testBase, "/"))
		if err != nil {
			return nil, err
		}
		s.testBase = base
	}
	s.client = &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			return s.allowed(req.URL)
		},
	}
	return s, nil
}

// allowed accepts only HTTPS URLs on an official GitHub release host.
func (s *source) allowed(u *url.URL) error {
	if s.testBase != nil && u.Scheme == s.testBase.Scheme && u.Host == s.testBase.Host && u.User == nil {
		return nil
	}
	if u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") ||
		!slices.Contains(officialHosts, strings.ToLower(u.Hostname())) {
		return fmt.Errorf("refused a URL outside GitHub's release hosts: %s://%s", u.Scheme, u.Host)
	}
	return nil
}

// assetURL accepts only a download that belongs to the official repository.
func (s *source) assetURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("invalid release download URL")
	}
	if err := s.allowed(u); err != nil {
		return err
	}
	base := downloadBase
	if s.testBase != nil {
		base = s.testBase.String()
	}
	if !strings.HasPrefix(raw, base+"/"+Repository+"/releases/download/") ||
		strings.Contains(u.EscapedPath(), "..") || strings.Contains(strings.ToLower(u.EscapedPath()), "%2e") {
		return fmt.Errorf("refused a download that is not from %s releases", Repository)
	}
	return nil
}

func (s *source) get(ctx context.Context, raw, accept string) (*http.Response, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errors.New("invalid release URL")
	}
	if err := s.allowed(u); err != nil {
		return nil, err
	}
	// No credentials are sent: releases are read anonymously.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", s.userAgent)
	return s.client.Do(req)
}

func (s *source) api(ctx context.Context, path string, out any) error {
	base := defaultAPIBase
	if s.testBase != nil {
		base = s.testBase.String()
	}
	res, err := s.get(ctx, base+"/repos/"+Repository+path, "application/vnd.github+json")
	if err != nil {
		return fmt.Errorf("could not reach GitHub: %w", err)
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound:
		return errNoRelease
	case res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusTooManyRequests:
		return errors.New("GitHub is limiting requests; try again later")
	case res.StatusCode != http.StatusOK:
		return fmt.Errorf("GitHub answered %d", res.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxReleaseJSON)).Decode(out); err != nil {
		return errors.New("GitHub returned an unreadable release")
	}
	return nil
}

// latest returns the newest published release. With prereleases it looks at
// the release list, otherwise at GitHub's latest stable release.
func (s *source) latest(ctx context.Context, prereleases bool) (release, error) {
	if !prereleases {
		var found release
		if err := s.api(ctx, "/releases/latest", &found); err != nil {
			return release{}, err
		}
		if _, err := parseSemver(found.TagName); err != nil {
			return release{}, fmt.Errorf("the latest release tag %w", err)
		}
		return found, nil
	}
	var list []release
	if err := s.api(ctx, "/releases?per_page=30", &list); err != nil {
		return release{}, err
	}
	var best release
	var bestVersion semver
	for _, item := range list {
		parsed, err := parseSemver(item.TagName)
		if err != nil || item.Draft {
			continue
		}
		if best.TagName == "" || parsed.compare(bestVersion) > 0 {
			best, bestVersion = item, parsed
		}
	}
	if best.TagName == "" {
		return release{}, errNoRelease
	}
	return best, nil
}
