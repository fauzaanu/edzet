package browser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/google/uuid"

	"edzet/internal/model"
)

const (
	maxDownloadRedirects   = 10
	maxDownloadFilenameLen = 180
	cookieFetchTimeout     = 2 * time.Second
)

// AgentDownloadAsset enforces plugin enabled + global AI browser access, then
// streams the target http(s) URL into the open vault's assets/ folder.
func (m *Manager) AgentDownloadAsset(ctx context.Context, req DownloadRequest) (DownloadResult, error) {
	if err := m.EnsureAIAccess(); err != nil {
		return DownloadResult{}, err
	}
	return m.DownloadAsset(ctx, req)
}

// DownloadAsset streams an http:// or https:// resource straight to disk inside
// the vault's assets/ directory using os.Root confinement, URLPolicy enforcement
// on both the initial URL and every redirect hop, optional live browser tab
// cookies/Referer, filename sanitization, and collision-safe unique naming.
// There is NO byte size cap and response bodies are never buffered in RAM.
func (m *Manager) DownloadAsset(ctx context.Context, req DownloadRequest) (DownloadResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := m.requirePluginEnabled(); err != nil {
		return DownloadResult{}, err
	}

	initialURL, err := m.policy.ValidateDownloadURL(req.URL)
	if err != nil {
		return DownloadResult{}, err
	}

	assetsDir := m.resolveDownloadAssetsDir(req.AssetsDir)
	if assetsDir == "" {
		return DownloadResult{}, NewError(model.ErrUnavailable, "no vault is open; open a vault to download files into assets/")
	}

	root, _, err := openDownloadAssetsRoot(assetsDir)
	if err != nil {
		return DownloadResult{}, err
	}
	defer root.Close()

	tabID := strings.TrimSpace(req.TabID)
	if tabID == "" {
		tabID = m.ActiveTabID()
	}
	var tabURL string
	if tabID != "" {
		if tab, err := m.GetTab(tabID); err == nil {
			tabURL = tab.URL
		} else {
			tabID = ""
		}
	}

	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   30 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		// Intentionally NO Timeout so large multi-GB downloads stream smoothly
		// until completion or caller ctx cancellation.
		CheckRedirect: func(nextReq *http.Request, via []*http.Request) error {
			if len(via) >= maxDownloadRedirects {
				return NewError(model.ErrUnavailable, "download exceeded maximum redirect hops")
			}
			hopURL := nextReq.URL.String()
			if _, err := m.policy.ValidateDownloadURL(hopURL); err != nil {
				return err
			}
			// Never leak previous origin's cookies across redirects.
			nextReq.Header.Del("Cookie")
			if tabID != "" {
				if cookieHeader := m.cookieHeaderForURL(nextReq.Context(), tabID, hopURL); cookieHeader != "" {
					nextReq.Header.Set("Cookie", cookieHeader)
				}
			}
			// Enforce no-referrer-when-downgrade across redirect hops.
			if prev := via[len(via)-1]; prev != nil {
				if ref := safeRefererHeader(nextReq.Header.Get("Referer"), nextReq.URL); ref != "" {
					nextReq.Header.Set("Referer", ref)
				} else {
					nextReq.Header.Del("Referer")
				}
			}
			return nil
		},
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, initialURL, nil)
	if err != nil {
		return DownloadResult{}, NewError(model.ErrValidation, "invalid download URL")
	}
	httpReq.Header.Set("User-Agent", defaultDownloadUserAgent())
	httpReq.Header.Set("Accept", "*/*")
	if ref := safeRefererHeader(tabURL, httpReq.URL); ref != "" {
		httpReq.Header.Set("Referer", ref)
	}
	if tabID != "" {
		if cookieHeader := m.cookieHeaderForURL(ctx, tabID, initialURL); cookieHeader != "" {
			httpReq.Header.Set("Cookie", cookieHeader)
		}
	}

	resp, err := client.Do(httpReq)
	if err != nil {
		var domainErr *model.Error
		if errors.As(err, &domainErr) {
			return DownloadResult{}, domainErr
		}
		return DownloadResult{}, NewError(model.ErrUnavailable, "download failed: "+RedactError(err))
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return DownloadResult{}, NewError(model.ErrUnavailable, fmt.Sprintf("download returned HTTP %d", resp.StatusCode))
	}

	finalURL := initialURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
		// Defense-in-depth check on the final resolved URL.
		if _, err := m.policy.ValidateDownloadURL(finalURL); err != nil {
			return DownloadResult{}, err
		}
	}

	tempName := ".edzet-download-" + uuid.NewString()
	tmpFile, err := root.OpenFile(tempName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return DownloadResult{}, NewError(model.ErrUnavailable, "failed to create download file in vault assets/")
	}
	committed := false
	defer func() {
		if !committed {
			_ = root.Remove(tempName)
		}
	}()

	// Sniff only the first 512 bytes for MIME detection, then stream the rest
	// straight to disk with io.Copy (constant O(1) memory, zero size cap).
	// Read directly from resp.Body rather than io.ReadFull so a truncated
	// Content-Length (io.ErrUnexpectedEOF) is never mistaken for a short EOF.
	var head [512]byte
	var headLen int
	var reachedEOF bool
	for headLen < len(head) {
		n, rErr := resp.Body.Read(head[headLen:])
		if n > 0 {
			headLen += n
		}
		if errors.Is(rErr, io.EOF) {
			reachedEOF = true
			break
		}
		if rErr != nil {
			_ = tmpFile.Close()
			return DownloadResult{}, NewError(model.ErrUnavailable, "failed reading download stream: "+RedactError(rErr))
		}
	}

	var totalBytes int64
	if headLen > 0 {
		n, wErr := tmpFile.Write(head[:headLen])
		if wErr != nil {
			_ = tmpFile.Close()
			return DownloadResult{}, NewError(model.ErrUnavailable, "failed writing download file: "+RedactError(wErr))
		}
		totalBytes += int64(n)
	}

	if !reachedEOF {
		copied, copyErr := io.Copy(tmpFile, resp.Body)
		totalBytes += copied
		if copyErr != nil {
			_ = tmpFile.Close()
			return DownloadResult{}, NewError(model.ErrUnavailable, "failed streaming download to disk: "+RedactError(copyErr))
		}
	}
	if resp.ContentLength >= 0 && totalBytes != resp.ContentLength {
		_ = tmpFile.Close()
		return DownloadResult{}, NewError(model.ErrUnavailable, "download stream ended prematurely")
	}

	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return DownloadResult{}, NewError(model.ErrUnavailable, "failed syncing downloaded file")
	}
	if err := tmpFile.Close(); err != nil {
		return DownloadResult{}, NewError(model.ErrUnavailable, "failed closing downloaded file")
	}

	rawName := resolveRawDownloadFilename(req.Filename, resp.Header.Get("Content-Disposition"), finalURL, initialURL)
	mimeType := resolveDownloadMIME(resp.Header.Get("Content-Type"), head[:headLen], rawName)
	sanitized := SanitizeDownloadFilename(rawName, mimeType)

	finalName, err := commitTempFileUnique(root, tempName, sanitized)
	if err != nil {
		return DownloadResult{}, NewError(model.ErrUnavailable, "failed saving downloaded file in vault assets/: "+RedactError(err))
	}
	committed = true

	vaultPath := vaultAssetDirPrefix(assetsDir) + "/" + finalName
	result := DownloadResult{
		VaultPath: vaultPath,
		Filename:  finalName,
		MimeType:  mimeType,
		SizeBytes: totalBytes,
		URL:       RedactURL(initialURL),
		FinalURL:  RedactURL(finalURL),
		Markdown:  formatDownloadMarkdown(finalName, vaultPath, mimeType),
	}

	m.emitChanged(ChangedEvent{
		Operation: "download_completed",
		TabID:     tabID,
		Filename:  finalName,
		VaultPath: vaultPath,
		SizeBytes: totalBytes,
	})
	return result, nil
}

// handleBeforeDownload is wired to BackendConfig.OnBeforeDownload for native
// CEF downloads (clicked download links, Content-Disposition: attachment).
func (m *Manager) handleBeforeDownload(_ string, downloadURL, suggestedName string) (string, bool) {
	if err := m.requirePluginEnabled(); err != nil {
		return "", false
	}
	if _, err := m.policy.ValidateDownloadURL(downloadURL); err != nil {
		return "", false
	}
	assetsDir := m.resolveDownloadAssetsDir("")
	if assetsDir == "" {
		return "", false
	}
	destPath, err := m.reserveDownloadDestination(assetsDir, suggestedName, downloadURL, "")
	if err != nil {
		return "", false
	}
	return destPath, true
}

// handleDownloadUpdated is wired to BackendConfig.OnDownloadUpdated for native
// CEF downloads. On completion, it releases the path reservation, emits
// browser:changed, and triggers the optional OnDownloadCompleted callback so
// workspace Files/Media views refresh automatically.
func (m *Manager) handleDownloadUpdated(tabID, fullPath, state string, receivedBytes int64) {
	normalizedState := strings.ToLower(strings.TrimSpace(state))
	cleanedPath := strings.TrimSpace(fullPath)
	if cleanedPath != "" && (normalizedState == "complete" || normalizedState == "canceled" || normalizedState == "interrupted") {
		m.releaseReservedDownload(cleanedPath)
	}
	if normalizedState != "complete" || cleanedPath == "" {
		return
	}

	filename := filepath.Base(cleanedPath)
	if filename == "" || filename == "." || filename == string(filepath.Separator) {
		return
	}
	sizeBytes := receivedBytes
	if sizeBytes <= 0 {
		if info, err := os.Stat(cleanedPath); err == nil {
			sizeBytes = info.Size()
		}
	}
	vaultPath := vaultAssetDirPrefix(filepath.Dir(cleanedPath)) + "/" + filename
	m.emitChanged(ChangedEvent{
		Operation: "download_completed",
		TabID:     tabID,
		Filename:  filename,
		VaultPath: vaultPath,
		SizeBytes: sizeBytes,
	})
	if m.onDownloadCompleted != nil {
		m.onDownloadCompleted(vaultPath, filename, sizeBytes)
	}
}

func (m *Manager) resolveDownloadAssetsDir(explicit string) string {
	if trimmed := strings.TrimSpace(explicit); trimmed != "" {
		return trimmed
	}
	if m.downloadDirProvider != nil {
		return strings.TrimSpace(m.downloadDirProvider())
	}
	return ""
}

func (m *Manager) reserveDownloadDestination(assetsDir, suggestedName, downloadURL, mimeType string) (string, error) {
	root, canonicalAssetsDir, err := openDownloadAssetsRoot(assetsDir)
	if err != nil {
		return "", err
	}
	defer root.Close()

	rawName := strings.TrimSpace(suggestedName)
	if rawName == "" {
		rawName = filenameFromURL(downloadURL)
	}
	sanitized := SanitizeDownloadFilename(rawName, mimeType)
	stem, ext := splitFilenameStemExt(sanitized)

	m.downloadMu.Lock()
	defer m.downloadMu.Unlock()
	if m.reservedDownloads == nil {
		m.reservedDownloads = make(map[string]struct{})
	}
	for i := 1; ; i++ {
		candidate := sanitized
		if i > 1 {
			candidate = fmt.Sprintf("%s-%d%s", stem, i, ext)
		}
		fullPath := filepath.Join(canonicalAssetsDir, candidate)
		if _, reserved := m.reservedDownloads[fullPath]; reserved {
			continue
		}
		if _, err := root.Lstat(candidate); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		m.reservedDownloads[fullPath] = struct{}{}
		return fullPath, nil
	}
}

func (m *Manager) releaseReservedDownload(fullPath string) {
	m.downloadMu.Lock()
	delete(m.reservedDownloads, fullPath)
	m.downloadMu.Unlock()
}

func (m *Manager) cookieHeaderForURL(ctx context.Context, tabID, targetURL string) string {
	if tabID == "" {
		return ""
	}
	m.mu.RLock()
	_, exists := m.tabs[tabID]
	be := m.backend
	ready := m.backendReady
	m.mu.RUnlock()
	if !exists || be == nil || !ready {
		return ""
	}
	cookieCtx, cancel := context.WithTimeout(ctx, cookieFetchTimeout)
	defer cancel()

	var (
		cookies []Cookie
		err     error
	)
	if cdp, endpoint, _ := m.resolveTabCDP(cookieCtx, tabID); cdp != nil && endpoint != "" {
		if AgentBinding(ctx) {
			release := m.beginAICDP(tabID)
			defer release()
		} else {
			defer m.maybeDetachTabIfIdle(tabID)
		}
		cookies, err = cdp.GetCookies(cookieCtx, endpoint, tabID, targetURL)
	} else if cb, ok := be.(CookieBackend); ok {
		cookies, err = cb.GetCookies(cookieCtx, tabID, targetURL)
	} else {
		return ""
	}
	if err != nil || len(cookies) == 0 {
		return ""
	}
	var parts []string
	for _, c := range cookies {
		name := strings.TrimSpace(c.Name)
		if name == "" || strings.ContainsAny(name, "\r\n;= ") || strings.ContainsAny(c.Value, "\r\n") {
			continue
		}
		parts = append(parts, name+"="+c.Value)
	}
	return strings.Join(parts, "; ")
}

// openDownloadAssetsRoot validates that assetsDir is a real directory (not a
// symlink), creates it if missing, and returns an os.Root confined to it.
func openDownloadAssetsRoot(assetsDir string) (*os.Root, string, error) {
	cleaned := filepath.Clean(strings.TrimSpace(assetsDir))
	if cleaned == "" || cleaned == "." {
		return nil, "", NewError(model.ErrValidation, "assets directory path is required")
	}

	if info, err := os.Lstat(cleaned); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return nil, "", NewError(model.ErrValidation, "vault assets path must be a real directory, not a symlink")
		}
	} else if errors.Is(err, os.ErrNotExist) {
		if mkErr := os.MkdirAll(cleaned, 0o755); mkErr != nil {
			return nil, "", NewError(model.ErrUnavailable, "failed to create vault assets/ directory")
		}
		info2, stErr := os.Lstat(cleaned)
		if stErr != nil || info2.Mode()&os.ModeSymlink != 0 || !info2.IsDir() {
			return nil, "", NewError(model.ErrValidation, "vault assets path must be a real directory, not a symlink")
		}
	} else {
		return nil, "", NewError(model.ErrUnavailable, "cannot access vault assets/ directory")
	}

	canonical, err := filepath.EvalSymlinks(cleaned)
	if err != nil {
		return nil, "", NewError(model.ErrUnavailable, "failed to resolve vault assets/ directory")
	}
	root, err := os.OpenRoot(canonical)
	if err != nil {
		return nil, "", NewError(model.ErrUnavailable, "failed to open confined vault assets/ root")
	}
	return root, canonical, nil
}

// commitTempFileUnique atomically publishes tempName inside root under a
// collision-free filename (file.ext, file-2.ext, file-3.ext, ...).
func commitTempFileUnique(root *os.Root, tempName, sanitized string) (string, error) {
	stem, ext := splitFilenameStemExt(sanitized)
	for i := 1; ; i++ {
		candidate := sanitized
		if i > 1 {
			candidate = fmt.Sprintf("%s-%d%s", stem, i, ext)
		}
		err := root.Link(tempName, candidate)
		if err == nil {
			_ = root.Remove(tempName)
			return candidate, nil
		}
		if errors.Is(err, os.ErrExist) {
			continue
		}
		// Fallback for filesystems that do not support hard links.
		if errors.Is(err, syscall.ENOSYS) || errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EOPNOTSUPP) {
			if _, stErr := root.Lstat(candidate); stErr == nil {
				continue
			}
			if rErr := root.Rename(tempName, candidate); rErr != nil {
				return "", rErr
			}
			return candidate, nil
		}
		return "", err
	}
}

// SanitizeDownloadFilename cleans a raw filename candidate so it can never
// traverse directories, start with dots, contain separators or control
// characters, or exceed safe filename length limits, while preserving or
// inferring a safe file extension from mimeType.
func SanitizeDownloadFilename(rawName, mimeType string) string {
	// Strip control characters and NUL bytes first.
	var stripped strings.Builder
	for _, r := range rawName {
		if r < 0x20 || r == 0x7f {
			continue
		}
		stripped.WriteRune(r)
	}
	s := strings.ReplaceAll(stripped.String(), "\\", "/")

	// Pick the final non-traversal path segment.
	segments := strings.Split(s, "/")
	base := ""
	for i := len(segments) - 1; i >= 0; i-- {
		seg := strings.TrimSpace(segments[i])
		if seg == "" || seg == "." || seg == ".." {
			continue
		}
		base = seg
		break
	}

	// Replace characters unsafe on macOS/Windows/Linux filesystems.
	var clean strings.Builder
	for _, r := range base {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
			clean.WriteByte('-')
		default:
			if unicode.IsControl(r) {
				continue
			}
			clean.WriteRune(r)
		}
	}
	name := strings.TrimSpace(clean.String())
	// Strip leading dots (prevent hidden files or "..foo" tricks) and trailing dots/spaces.
	name = strings.TrimLeft(name, ". ")
	name = strings.TrimRight(name, ". ")
	// Collapse repeated whitespace.
	name = strings.Join(strings.Fields(name), " ")

	stem, ext := splitFilenameStemExt(name)
	stem = strings.TrimRight(strings.TrimLeft(stem, ". "), ". ")
	ext = sanitizeExtension(ext)

	if ext == "" && mimeType != "" {
		ext = extensionForMIME(mimeType)
	}
	if stem == "" {
		stem = "download"
	}
	if isWindowsReservedName(stem) {
		stem = "download-" + stem
	}

	maxStem := maxDownloadFilenameLen - len(ext)
	if maxStem < 16 {
		maxStem = 16
	}
	if len(stem) > maxStem {
		stem = truncateUTF8(stem, maxStem)
		stem = strings.TrimRight(stem, ". -_")
		if stem == "" {
			stem = "download"
		}
	}
	return stem + ext
}

func splitFilenameStemExt(name string) (string, string) {
	if name == "" {
		return "", ""
	}
	ext := path.Ext(name)
	if ext == "" || ext == "." || ext == name {
		return name, ""
	}
	// Reject suspiciously long or non-extension suffixes (e.g., sentences with periods).
	if len(ext) > 12 || strings.ContainsAny(ext, " /\\") {
		return name, ""
	}
	return strings.TrimSuffix(name, ext), ext
}

func sanitizeExtension(ext string) string {
	if ext == "" || !strings.HasPrefix(ext, ".") {
		return ""
	}
	lower := strings.ToLower(ext)
	if len(lower) < 2 || len(lower) > 12 {
		return ""
	}
	for _, r := range lower[1:] {
		isAlphaNum := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if !isAlphaNum && r != '_' && r != '-' {
			return ""
		}
	}
	return lower
}

func isWindowsReservedName(stem string) bool {
	upper := strings.ToUpper(strings.TrimSpace(stem))
	switch upper {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	default:
		return false
	}
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	out := s[:maxBytes]
	for len(out) > 0 && (out[len(out)-1]&0xc0) == 0x80 {
		out = out[:len(out)-1]
	}
	return out
}

func resolveRawDownloadFilename(explicit, contentDisposition, finalURL, initialURL string) string {
	if trimmed := strings.TrimSpace(explicit); trimmed != "" {
		return trimmed
	}
	if cdName := filenameFromContentDisposition(contentDisposition); cdName != "" {
		return cdName
	}
	if uName := filenameFromURL(finalURL); uName != "" {
		return uName
	}
	if uName := filenameFromURL(initialURL); uName != "" {
		return uName
	}
	return "download"
}

func filenameFromContentDisposition(header string) string {
	if strings.TrimSpace(header) == "" {
		return ""
	}
	_, params, err := mime.ParseMediaType(header)
	if err != nil {
		return ""
	}
	// mime.ParseMediaType automatically decodes RFC 5987 filename* into params["filename"].
	return strings.TrimSpace(params["filename"])
}

func filenameFromURL(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Path == "" {
		return ""
	}
	base := path.Base(u.Path)
	if base == "" || base == "/" || base == "." || base == ".." {
		return ""
	}
	if unescaped, err := url.PathUnescape(base); err == nil && strings.TrimSpace(unescaped) != "" {
		return unescaped
	}
	return base
}

func resolveDownloadMIME(contentTypeHeader string, head []byte, filenameHint string) string {
	var headerMIME string
	if strings.TrimSpace(contentTypeHeader) != "" {
		if mediaType, _, err := mime.ParseMediaType(contentTypeHeader); err == nil {
			headerMIME = strings.ToLower(strings.TrimSpace(mediaType))
		}
	}

	mimeType := headerMIME
	if mimeType == "" || mimeType == "application/octet-stream" || mimeType == "binary/octet-stream" {
		if len(head) > 0 {
			detected := http.DetectContentType(head)
			if mediaType, _, err := mime.ParseMediaType(detected); err == nil {
				mimeType = strings.ToLower(strings.TrimSpace(mediaType))
			}
		}
	}

	// Refine SVG when sniffed as text/xml or text/plain.
	if (mimeType == "" || mimeType == "text/plain" || mimeType == "text/xml" || mimeType == "application/xml") && looksLikeSVG(head) {
		return "image/svg+xml"
	}

	// Refine generic MIME from known filename extension when sniffing couldn't tell.
	if mimeType == "" || mimeType == "application/octet-stream" || mimeType == "binary/octet-stream" || mimeType == "text/plain" {
		if extMIME := mimeFromExtension(filepath.Ext(filenameHint)); extMIME != "" {
			if mimeType != "text/plain" || extMIME == "text/csv" || extMIME == "text/markdown" || extMIME == "image/svg+xml" || extMIME == "application/json" {
				return extMIME
			}
		}
	}

	if mimeType == "" {
		return "application/octet-stream"
	}
	return mimeType
}

func looksLikeSVG(head []byte) bool {
	trimmed := bytes.TrimSpace(head)
	if len(trimmed) == 0 {
		return false
	}
	lower := bytes.ToLower(trimmed)
	return bytes.Contains(lower, []byte("<svg"))
}

var mimeToExtension = map[string]string{
	"image/png":       ".png",
	"image/jpeg":      ".jpg",
	"image/jpg":       ".jpg",
	"image/gif":       ".gif",
	"image/webp":      ".webp",
	"image/svg+xml":   ".svg",
	"image/avif":      ".avif",
	"image/bmp":       ".bmp",
	"image/x-icon":    ".ico",
	"application/pdf": ".pdf",
	"text/csv":        ".csv",
	"application/json": ".json",
	"text/plain":      ".txt",
	"text/html":       ".html",
	"text/markdown":   ".md",
	"application/zip": ".zip",
	"application/gzip": ".gz",
	"application/x-gzip": ".gz",
	"video/mp4":       ".mp4",
	"video/webm":      ".webm",
	"video/quicktime": ".mov",
	"audio/mpeg":      ".mp3",
	"audio/wav":       ".wav",
	"audio/x-wav":     ".wav",
	"audio/ogg":       ".ogg",
	"audio/mp4":       ".m4a",
	"audio/flac":      ".flac",
	"audio/aac":       ".aac",
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document":   ".docx",
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":         ".xlsx",
	"application/vnd.openxmlformats-officedocument.presentationml.presentation": ".pptx",
}

var extensionToMIME = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".svg":  "image/svg+xml",
	".avif": "image/avif",
	".pdf":  "application/pdf",
	".csv":  "text/csv",
	".json": "application/json",
	".md":   "text/markdown",
	".zip":  "application/zip",
	".gz":   "application/gzip",
	".mp4":  "video/mp4",
	".webm": "video/webm",
	".mov":  "video/quicktime",
	".mp3":  "audio/mpeg",
	".wav":  "audio/wav",
	".ogg":  "audio/ogg",
	".m4a":  "audio/mp4",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
}

func extensionForMIME(mimeType string) string {
	lower := strings.ToLower(strings.TrimSpace(mimeType))
	if ext, ok := mimeToExtension[lower]; ok {
		return ext
	}
	if lower == "" || lower == "application/octet-stream" {
		return ""
	}
	if exts, err := mime.ExtensionsByType(lower); err == nil && len(exts) > 0 {
		slices.Sort(exts)
		for _, ext := range exts {
			if clean := sanitizeExtension(ext); clean != "" {
				return clean
			}
		}
	}
	return ""
}

func mimeFromExtension(ext string) string {
	return extensionToMIME[strings.ToLower(strings.TrimSpace(ext))]
}

func vaultAssetDirPrefix(assetsDir string) string {
	base := filepath.Base(filepath.Clean(strings.TrimSpace(assetsDir)))
	if base == "" || base == "." || base == string(filepath.Separator) {
		return ".edzet-assets"
	}
	return base
}

func formatDownloadMarkdown(filename, vaultPath, mimeType string) string {
	linkTarget := encodeMarkdownVaultPath(vaultPath)
	if strings.HasPrefix(strings.ToLower(mimeType), "image/") {
		alt := strings.TrimSuffix(filename, filepath.Ext(filename))
		if strings.TrimSpace(alt) == "" {
			alt = filename
		}
		return fmt.Sprintf("![%s](%s)", escapeMarkdownBracket(alt), linkTarget)
	}
	return fmt.Sprintf("[%s](%s)", escapeMarkdownBracket(filename), linkTarget)
}

func encodeMarkdownVaultPath(vaultPath string) string {
	if dir, file, ok := strings.Cut(vaultPath, "/"); ok && dir != "" {
		return dir + "/" + encodeMarkdownFilename(file)
	}
	return ".edzet-assets/" + encodeMarkdownFilename(vaultPath)
}

func escapeMarkdownBracket(text string) string {
	replacer := strings.NewReplacer("[", `\[`, "]", `\]`)
	return replacer.Replace(text)
}

func encodeMarkdownFilename(name string) string {
	var out strings.Builder
	for i := 0; i < len(name); i++ {
		b := name[i]
		if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') ||
			b == '-' || b == '_' || b == '.' || b == '~' {
			out.WriteByte(b)
		} else if b >= 0x80 {
			// Preserve UTF-8 multibyte filenames (e.g. Dhivehi/Thaana) while encoding
			// ASCII whitespace and Markdown delimiters.
			out.WriteByte(b)
		} else {
			fmt.Fprintf(&out, "%%%02X", b)
		}
	}
	return out.String()
}

func safeRefererHeader(rawReferer string, target *url.URL) string {
	if strings.TrimSpace(rawReferer) == "" || target == nil {
		return ""
	}
	ref, err := url.Parse(strings.TrimSpace(rawReferer))
	if err != nil {
		return ""
	}
	refScheme := strings.ToLower(ref.Scheme)
	targetScheme := strings.ToLower(target.Scheme)
	if refScheme != "http" && refScheme != "https" {
		return ""
	}
	// Standard no-referrer-when-downgrade policy.
	if refScheme == "https" && targetScheme == "http" {
		return ""
	}
	ref.User = nil
	ref.Fragment = ""
	return ref.String()
}

func defaultDownloadUserAgent() string {
	major := strings.SplitN(DefaultChromiumVersion, ".", 2)[0]
	if major == "" {
		major = "146"
	}
	switch runtime.GOOS {
	case "darwin":
		return fmt.Sprintf("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s.0.0.0 Safari/537.36", major)
	case "windows":
		return fmt.Sprintf("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s.0.0.0 Safari/537.36", major)
	default:
		return fmt.Sprintf("Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s.0.0.0 Safari/537.36", major)
	}
}
