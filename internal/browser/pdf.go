package browser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"edzet/internal/browser/cdp"
	"edzet/internal/convert"
)

const (
	// maxSnapshotPDFBytes caps the raw PDF download size fetched inline during
	// edzet_browser_snapshot. Larger PDFs direct the agent to edzet_browser_download
	// + edzet_read_asset.
	maxSnapshotPDFBytes = 32 << 20

	snapshotPDFTimeout = 30 * time.Second

	scannedPDFSnapshotMessage = "PDF has no selectable text (scanned image PDF); use edzet_browser_screenshot to inspect pages visually."
)

var errSnapshotPDFTooLarge = errors.New("pdf exceeds inline snapshot size limit")

// enrichPDFSnapshot checks whether res represents an open PDF tab and, when
// opts.IncludeText is enabled, fetches the PDF bytes through the URLPolicy-checked
// HTTP client with the live tab's cookies, extracts paginated text via
// convert.ExtractPDFPagesContext, and formats it into res.Text within the
// snapshot text budget.
func (m *Manager) enrichPDFSnapshot(ctx context.Context, tabID string, res SnapshotResult, opts SnapshotOptions) SnapshotResult {
	if !opts.IncludeText {
		return res
	}

	var tabURL string
	if tab, err := m.GetTab(tabID); err == nil {
		tabURL = tab.URL
	}

	pdfURL, isPDF := detectPDFSnapshotTarget(res, tabURL)
	if !isPDF {
		return res
	}

	data, finalURL, err := m.fetchPDFBytesForSnapshot(ctx, tabID, pdfURL, tabURL)
	if err != nil {
		if errors.Is(err, errSnapshotPDFTooLarge) {
			res.IsPDF = true
			if res.ContentType == "" {
				res.ContentType = "application/pdf"
			}
			res.Truncated = true
			res.Text = fmt.Sprintf(
				"PDF exceeds the %d MiB inline snapshot limit. Call edzet_browser_download then edzet_read_asset(path, startPage, endPage) to read it by page.",
				maxSnapshotPDFBytes>>20,
			)
		}
		return res
	}

	// Only replace snapshot text when the response is genuinely a PDF document
	// (avoids false positives on HTML login/landing pages whose URL ends in .pdf).
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		return res
	}

	res.IsPDF = true
	if res.ContentType == "" {
		res.ContentType = "application/pdf"
	}
	if strings.TrimSpace(res.Title) == "" {
		if name := filenameFromURL(finalURL); name != "" {
			res.Title = name
		} else if name := filenameFromURL(pdfURL); name != "" {
			res.Title = name
		}
	}

	extractor := m.pdfExtractor
	if extractor == nil {
		extractor = convert.ExtractPDFPagesContext
	}
	pages, err := extractor(ctx, data)
	if err != nil {
		res.Truncated = false
		res.Text = fmt.Sprintf(
			"PDF detected, but automatic text extraction failed (%s). Use edzet_browser_download then edzet_read_asset, or edzet_browser_screenshot to inspect pages visually.",
			RedactError(err),
		)
		return res
	}

	text, truncated := formatPDFSnapshotText(pages, cdp.MaxVisibleTextBytes)
	res.Text = text
	res.Truncated = truncated
	return res
}

func detectPDFSnapshotTarget(res SnapshotResult, tabURL string) (string, bool) {
	ct := baseMediaType(res.ContentType)
	if ct == "application/pdf" {
		target := firstHTTPURL(res.URL, res.PDFURL, tabURL)
		return target, target != ""
	}
	if res.IsPDF {
		target := firstHTTPURL(res.PDFURL, res.URL, tabURL)
		return target, target != ""
	}
	if strings.TrimSpace(res.Text) == "" {
		candidate := firstHTTPURL(res.URL, tabURL)
		if candidate != "" && urlPathEndsWithPDF(candidate) {
			return candidate, true
		}
	}
	return "", false
}

func (m *Manager) fetchPDFBytesForSnapshot(ctx context.Context, tabID, targetURL, tabURL string) ([]byte, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	initialURL, err := m.policy.ValidateDownloadURL(targetURL)
	if err != nil {
		return nil, "", err
	}

	fetchCtx, cancel := context.WithTimeout(ctx, snapshotPDFTimeout)
	defer cancel()

	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 15 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(nextReq *http.Request, via []*http.Request) error {
			if len(via) >= maxDownloadRedirects {
				return errors.New("PDF fetch exceeded maximum redirect hops")
			}
			hopURL := nextReq.URL.String()
			if _, err := m.policy.ValidateDownloadURL(hopURL); err != nil {
				return err
			}
			// Never leak cookies across redirect hops.
			nextReq.Header.Del("Cookie")
			if tabID != "" {
				if cookieHeader := m.cookieHeaderForURL(nextReq.Context(), tabID, hopURL); cookieHeader != "" {
					nextReq.Header.Set("Cookie", cookieHeader)
				}
			}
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

	httpReq, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, initialURL, nil)
	if err != nil {
		return nil, "", err
	}
	httpReq.Header.Set("User-Agent", defaultDownloadUserAgent())
	httpReq.Header.Set("Accept", "application/pdf,*/*;q=0.8")
	if ref := safeRefererHeader(tabURL, httpReq.URL); ref != "" {
		httpReq.Header.Set("Referer", ref)
	}
	if tabID != "" {
		if cookieHeader := m.cookieHeaderForURL(fetchCtx, tabID, initialURL); cookieHeader != "" {
			httpReq.Header.Set("Cookie", cookieHeader)
		}
	}

	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("PDF fetch returned HTTP %d", resp.StatusCode)
	}

	finalURL := initialURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
		if _, err := m.policy.ValidateDownloadURL(finalURL); err != nil {
			return nil, "", err
		}
	}

	if resp.ContentLength > maxSnapshotPDFBytes {
		return nil, finalURL, errSnapshotPDFTooLarge
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSnapshotPDFBytes+1))
	if err != nil {
		return nil, finalURL, err
	}
	if len(data) > maxSnapshotPDFBytes {
		return nil, finalURL, errSnapshotPDFTooLarge
	}
	return data, finalURL, nil
}

// formatPDFSnapshotText formats extracted PDF pages with clear page markers
// ("--- Page 1 of N ---") bounded strictly to maxBytes UTF-8 bytes.
func formatPDFSnapshotText(pages []string, maxBytes int) (string, bool) {
	if maxBytes <= 0 {
		maxBytes = cdp.MaxVisibleTextBytes
	}
	hasText := false
	for _, p := range pages {
		if strings.TrimSpace(p) != "" {
			hasText = true
			break
		}
	}
	if !hasText {
		return scannedPDFSnapshotMessage, false
	}

	total := len(pages)
	blocks := make([]string, total)
	fullLen := 0
	for i, raw := range pages {
		body := strings.TrimSpace(raw)
		if body == "" {
			body = "[Page has no selectable text]"
		}
		block := fmt.Sprintf("--- Page %d of %d ---\n%s", i+1, total, body)
		blocks[i] = block
		if i > 0 {
			fullLen += 2
		}
		fullLen += len(block)
	}

	if fullLen <= maxBytes {
		return strings.Join(blocks, "\n\n"), false
	}

	var b strings.Builder
	b.Grow(maxBytes)
	included := 0
	for i, block := range blocks {
		sepLen := 0
		if i > 0 {
			sepLen = 2
		}
		note := pdfTruncationNote(i+1, total)
		if b.Len()+sepLen+len(block)+len(note) <= maxBytes {
			if i > 0 {
				b.WriteString("\n\n")
			}
			b.WriteString(block)
			included = i + 1
			continue
		}
		break
	}

	if included > 0 {
		b.WriteString(pdfTruncationNote(included, total))
		return b.String(), true
	}

	// Page 1 alone exceeded maxBytes; include a UTF-8-safe prefix of page 1 plus the note.
	partialNote := pdfPartialPageNote(total)
	budget := maxBytes - len(partialNote)
	if budget <= 0 {
		return truncateUTF8Safe(partialNote, maxBytes), true
	}
	prefix := strings.TrimRight(truncateUTF8Safe(blocks[0], budget), " \t\n\r")
	return prefix + partialNote, true
}

func pdfTruncationNote(shownPages, totalPages int) string {
	return fmt.Sprintf(
		"\n\n[Truncated: showing pages 1–%d of %d. Call edzet_browser_download then edzet_read_asset(path, startPage, endPage) to read remaining pages.]",
		shownPages,
		totalPages,
	)
}

func pdfPartialPageNote(totalPages int) string {
	return fmt.Sprintf(
		"\n\n[Truncated: page 1 of %d partially shown. Call edzet_browser_download then edzet_read_asset(path, startPage, endPage) to read full pages.]",
		totalPages,
	)
}

func truncateUTF8Safe(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

func baseMediaType(contentType string) string {
	ct := strings.ToLower(strings.TrimSpace(contentType))
	if semi := strings.IndexByte(ct, ';'); semi >= 0 {
		ct = strings.TrimSpace(ct[:semi])
	}
	return ct
}

func firstHTTPURL(candidates ...string) string {
	for _, raw := range candidates {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		u, err := url.Parse(trimmed)
		if err != nil {
			continue
		}
		scheme := strings.ToLower(u.Scheme)
		if (scheme == "http" || scheme == "https") && u.Host != "" {
			return trimmed
		}
	}
	return ""
}

func urlPathEndsWithPDF(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	return strings.HasSuffix(strings.ToLower(u.Path), ".pdf")
}
