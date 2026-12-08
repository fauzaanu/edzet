package updater

import (
	"bufio"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// checksumFiles are the companion assets that may list SHA-256 sums.
var checksumFiles = []string{"SHA256SUMS.txt", "checksums.txt"}

// assetNames lists the release files for a platform, best first. They match
// build/ci/jobs.sh and build/*/package.sh. A disk image is recognised so the
// release shows up, but only archives are installed in place.
func assetNames(goos, goarch string) []string {
	if goarch != "amd64" && goarch != "arm64" {
		return nil
	}
	switch goos {
	case "darwin":
		return []string{"Edzet-macos-" + goarch + ".zip", "Edzet-macos-" + goarch + ".dmg"}
	case "linux":
		return []string{"Edzet-linux-" + goarch + ".tar.gz"}
	case "windows":
		return []string{"Edzet-windows-" + goarch + ".zip"}
	}
	return nil
}

func findAsset(assets []releaseAsset, names ...string) (releaseAsset, bool) {
	for _, name := range names {
		for _, asset := range assets {
			if asset.Name == name && (asset.State == "" || asset.State == "uploaded") {
				return asset, true
			}
		}
	}
	return releaseAsset{}, false
}

func sha256Hex(text string) (string, bool) {
	data, err := hex.DecodeString(text)
	if err != nil || len(data) != 32 {
		return "", false
	}
	return strings.ToLower(text), true
}

// parseChecksums reads the sha256sum format and returns the sum for name.
func parseChecksums(r io.Reader, name string) (string, error) {
	scanner := bufio.NewScanner(r)
	found := ""
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 2 || strings.TrimPrefix(strings.TrimPrefix(fields[1], "*"), "./") != name {
			continue
		}
		sum, ok := sha256Hex(fields[0])
		if !ok || (found != "" && found != sum) {
			return "", fmt.Errorf("the release checksum list is invalid for %s", name)
		}
		found = sum
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return found, nil
}

// expectedSum collects the SHA-256 the release publishes for an asset, from
// GitHub's asset digest and from a checksum file. Every source present must
// agree, and at least one must exist.
func (s *source) expectedSum(ctx context.Context, assets []releaseAsset, asset releaseAsset) (string, error) {
	want := ""
	if asset.Digest != "" {
		text, ok := strings.CutPrefix(asset.Digest, "sha256:")
		sum, valid := sha256Hex(text)
		if !ok || !valid {
			return "", errors.New("the release asset has an unusable digest")
		}
		want = sum
	}
	if list, ok := findAsset(assets, checksumFiles...); ok {
		if err := s.assetURL(list.URL); err != nil {
			return "", err
		}
		res, err := s.get(ctx, list.URL, "application/octet-stream")
		if err != nil {
			return "", fmt.Errorf("could not download %s: %w", list.Name, err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return "", fmt.Errorf("could not download %s (%d)", list.Name, res.StatusCode)
		}
		sum, err := parseChecksums(io.LimitReader(res.Body, maxChecksumFile), asset.Name)
		if err != nil {
			return "", err
		}
		switch {
		case sum == "":
		case want == "":
			want = sum
		case want != sum:
			return "", errors.New("the release publishes two different checksums for " + asset.Name)
		}
	}
	if want == "" {
		return "", errors.New("the release publishes no checksum for " + asset.Name + ", so it will not be installed")
	}
	return want, nil
}
