package remote

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"edzet/internal/remote/transport"
)

const (
	ModeLocal                  = "local"
	ModeCloudflareQuick        = "cloudflare_quick"
	ModeCloudflareNamed        = "cloudflare_named"
	ModeRelay                  = "relay"
	DefaultCloudflareLocalPort = 18787

	defaultCloudflaredStartupTimeout = 20 * time.Second
	defaultCloudflaredReadyGrace     = 3 * time.Second
	cloudflaredVersionTimeout        = 3 * time.Second
	tunnelLogMaxLines                = 20
	tunnelLogMaxBytes                = 4 << 10
)

// ErrInvalidTunnelToken is returned when cloudflared rejects the supplied token.
var ErrInvalidTunnelToken = errors.New("Invalid Cloudflare Tunnel token. Check the token in Cloudflare Zero Trust and try again.")

// CloudflaredStatus reports whether the local cloudflared binary is installed.
type CloudflaredStatus struct {
	Available   bool   `json:"available"`
	Version     string `json:"version"`
	InstallHint string `json:"installHint"`
}

// TunnelSpec configures a cloudflared subprocess.
type TunnelSpec struct {
	Mode           string
	LocalURL       string
	Hostname       string
	Token          string
	BinaryPath     string
	StartupTimeout time.Duration
	ReadyGrace     time.Duration
}

// TunnelHandle controls a running tunnel subprocess.
type TunnelHandle interface {
	Endpoint() string
	MetricsAddr() string
	Ready(ctx context.Context) bool
	Done() <-chan struct{}
	Err() error
	Close() error
}

// TunnelStarter launches a tunnel for the given specification.
type TunnelStarter func(ctx context.Context, spec TunnelSpec) (TunnelHandle, error)

var (
	quickURLPattern    = regexp.MustCompile(`https://([a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.trycloudflare\.com)`)
	metricsAddrPattern = regexp.MustCompile(`Starting metrics server on (127\.0\.0\.1:\d+)`)
	jwtOrTokenPattern  = regexp.MustCompile(`eyJ[A-Za-z0-9+/_-]{20,}={0,2}(?:\.[A-Za-z0-9+/_-]{10,}={0,2}){0,2}`)
	flagTokenPattern   = regexp.MustCompile(`(?i)((?:tunnel[_-]?token|--token|authorization:\s*bearer)\s*[=:\s]\s*)\S+`)
)

type cloudflaredVersionKey struct {
	path    string
	size    int64
	modTime int64
}

var (
	cloudflaredVerMu    sync.Mutex
	cloudflaredVerCache = map[cloudflaredVersionKey]string{}
)

// DetectCloudflared checks whether cloudflared is available on this host.
func DetectCloudflared(ctx context.Context) CloudflaredStatus {
	hint := cloudflaredInstallHint(runtime.GOOS)
	binPath, ok := findCloudflared()
	if !ok {
		return CloudflaredStatus{Available: false, InstallHint: hint}
	}
	return CloudflaredStatus{
		Available:   true,
		Version:     cachedCloudflaredVersion(ctx, binPath),
		InstallHint: hint,
	}
}

func cloudflaredInstallHint(goos string) string {
	switch goos {
	case "darwin":
		return "brew install cloudflared"
	case "windows":
		return "winget install Cloudflare.cloudflared"
	default:
		return "https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/downloads/"
	}
}

func findCloudflared() (string, bool) {
	if p, err := exec.LookPath("cloudflared"); err == nil && isExecutableFile(p) {
		return p, true
	}
	home, _ := os.UserHomeDir()
	for _, candidate := range cloudflaredCandidatePaths(runtime.GOOS, home, os.Getenv) {
		if candidate != "" && isExecutableFile(candidate) {
			return candidate, true
		}
	}
	return "", false
}

func cloudflaredCandidatePaths(goos, home string, getenv func(string) string) []string {
	switch goos {
	case "darwin":
		paths := []string{
			"/opt/homebrew/bin/cloudflared",
			"/usr/local/bin/cloudflared",
		}
		if home != "" {
			paths = append(paths, filepath.Join(home, ".local", "bin", "cloudflared"))
		}
		paths = append(paths, "/opt/local/bin/cloudflared")
		return paths
	case "linux":
		paths := []string{
			"/usr/local/bin/cloudflared",
			"/usr/bin/cloudflared",
		}
		if home != "" {
			paths = append(paths, filepath.Join(home, ".local", "bin", "cloudflared"))
		}
		paths = append(paths, "/snap/bin/cloudflared")
		return paths
	case "windows":
		var paths []string
		if pf := getenv("ProgramFiles"); pf != "" {
			paths = append(paths, filepath.Join(pf, "cloudflared", "cloudflared.exe"))
		}
		if pf86 := getenv("ProgramFiles(x86)"); pf86 != "" {
			paths = append(paths, filepath.Join(pf86, "cloudflared", "cloudflared.exe"))
		}
		if lad := getenv("LocalAppData"); lad != "" {
			paths = append(paths, filepath.Join(lad, "Microsoft", "WinGet", "Links", "cloudflared.exe"))
		}
		if up := getenv("USERPROFILE"); up != "" {
			paths = append(paths, filepath.Join(up, "scoop", "shims", "cloudflared.exe"))
		}
		return paths
	default:
		return nil
	}
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		return false
	}
	return true
}

func cachedCloudflaredVersion(ctx context.Context, path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	key := cloudflaredVersionKey{
		path:    path,
		size:    info.Size(),
		modTime: info.ModTime().UnixNano(),
	}
	cloudflaredVerMu.Lock()
	if v, ok := cloudflaredVerCache[key]; ok {
		cloudflaredVerMu.Unlock()
		return v
	}
	cloudflaredVerMu.Unlock()

	if ctx == nil {
		ctx = context.Background()
	}
	vctx, cancel := context.WithTimeout(ctx, cloudflaredVersionTimeout)
	defer cancel()
	cmd := exec.CommandContext(vctx, path, "--version")
	configureCloudflaredProc(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return ""
	}
	version := firstLine(string(out), 120)
	if version != "" {
		cloudflaredVerMu.Lock()
		cloudflaredVerCache[key] = version
		cloudflaredVerMu.Unlock()
	}
	return version
}

func firstLine(s string, maxLen int) string {
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			if len(line) > maxLen {
				return line[:maxLen]
			}
			return line
		}
	}
	return ""
}

// normalizeCloudflareHostname accepts edzet.example.com, https://edzet.example.com,
// or wss://edzet.example.com and returns a canonical wss:// origin validated by
// transport.ValidRelayURL.
func normalizeCloudflareHostname(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 512 {
		return "", errors.New("Enter a valid tunnel hostname such as edzet.example.com.")
	}
	for _, r := range s {
		if r <= 0x20 || r == 0x7f {
			return "", errors.New("Tunnel hostname cannot contain spaces or control characters.")
		}
	}
	if strings.ContainsAny(s, "?#") {
		return "", errors.New("Tunnel hostname cannot include a query or fragment.")
	}
	lower := strings.ToLower(s)
	switch {
	case strings.HasPrefix(lower, "wss://"):
		s = "wss://" + s[len("wss://"):]
	case strings.HasPrefix(lower, "https://"):
		s = "wss://" + s[len("https://"):]
	case strings.Contains(s, "://"):
		return "", errors.New("Use a hostname or https:///wss:// origin for Cloudflare Tunnel.")
	default:
		s = "wss://" + s
	}
	u, err := url.Parse(s)
	if err != nil || !transport.ValidRelayURL(s) || !strings.Contains(u.Hostname(), ".") {
		return "", errors.New("Enter a valid tunnel hostname such as edzet.example.com without a path or query.")
	}
	host := strings.ToLower(u.Hostname())
	if port := u.Port(); port != "" {
		return "wss://" + host + ":" + port, nil
	}
	return "wss://" + host, nil
}

func validateTunnelToken(raw string) (string, error) {
	tok := strings.TrimSpace(raw)
	if tok == "" || len(tok) > 4096 {
		return "", errors.New("Enter a valid Cloudflare Tunnel token.")
	}
	for _, r := range tok {
		if r <= 0x20 || r == 0x7f {
			return "", errors.New("Cloudflare Tunnel token cannot contain whitespace.")
		}
	}
	return tok, nil
}

func validateLocalPort(port int) (int, error) {
	if port == 0 {
		return DefaultCloudflareLocalPort, nil
	}
	if port < 1024 || port > 65535 {
		return 0, errors.New("Choose a local port between 1024 and 65535.")
	}
	return port, nil
}

func sanitizeTunnelEnv(base []string, tunnelToken string) []string {
	env := make([]string, 0, len(base)+1)
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if strings.EqualFold(k, "TUNNEL_TOKEN") {
			continue
		}
		env = append(env, kv)
	}
	if tunnelToken != "" {
		env = append(env, "TUNNEL_TOKEN="+tunnelToken)
	}
	return env
}

func redactTunnelLine(line, token string) string {
	if token != "" {
		line = strings.ReplaceAll(line, token, "[REDACTED]")
	}
	line = flagTokenPattern.ReplaceAllString(line, "${1}[REDACTED]")
	line = jwtOrTokenPattern.ReplaceAllString(line, "[REDACTED]")
	return line
}

type tunnelLogRing struct {
	mu    sync.Mutex
	lines []string
	bytes int
}

func (r *tunnelLogRing) add(line string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(line) > 512 {
		line = line[:512]
	}
	r.lines = append(r.lines, line)
	r.bytes += len(line) + 1
	for len(r.lines) > tunnelLogMaxLines || (r.bytes > tunnelLogMaxBytes && len(r.lines) > 1) {
		r.bytes -= len(r.lines[0]) + 1
		r.lines = r.lines[1:]
	}
}

func (r *tunnelLogRing) lastNonEmpty() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := len(r.lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(r.lines[i]); l != "" {
			return l
		}
	}
	return ""
}

type cloudflaredHandle struct {
	cmd       *exec.Cmd
	endpoint  string
	done      chan struct{}
	closeOnce sync.Once

	metricsMu   sync.Mutex
	metricsAddr string

	errMu sync.Mutex
	err   error
}

func (h *cloudflaredHandle) Endpoint() string      { return h.endpoint }
func (h *cloudflaredHandle) Done() <-chan struct{} { return h.done }

func (h *cloudflaredHandle) setMetricsAddr(addr string) {
	h.metricsMu.Lock()
	if h.metricsAddr == "" {
		h.metricsAddr = addr
	}
	h.metricsMu.Unlock()
}

func (h *cloudflaredHandle) MetricsAddr() string {
	h.metricsMu.Lock()
	defer h.metricsMu.Unlock()
	return h.metricsAddr
}

var tunnelReadyHTTPClient = &http.Client{
	Timeout: 2 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func (h *cloudflaredHandle) Ready(ctx context.Context) bool {
	select {
	case <-h.done:
		return false
	default:
	}
	addr := h.MetricsAddr()
	if addr == "" {
		// Older cloudflared without metrics output: treat alive process as ready.
		return true
	}
	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, "http://"+addr+"/ready", nil)
	if err != nil {
		return false
	}
	resp, err := tunnelReadyHTTPClient.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// WaitTunnelReady polls handle.Ready until it returns true, maxWait elapses,
// or ctx/handle finishes.
func WaitTunnelReady(ctx context.Context, handle TunnelHandle, maxWait time.Duration) bool {
	if handle == nil {
		return false
	}
	if handle.Ready(ctx) {
		return true
	}
	if maxWait <= 0 {
		return false
	}
	deadline := time.NewTimer(maxWait)
	defer deadline.Stop()
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-handle.Done():
			return false
		case <-deadline.C:
			return handle.Ready(ctx)
		case <-ticker.C:
			if handle.Ready(ctx) {
				return true
			}
		}
	}
}

func warmQuickTunnelDNS(ctx context.Context, endpoint string, maxWait time.Duration) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() == "" {
		return
	}
	if maxWait <= 0 {
		maxWait = 3 * time.Second
	}
	dnsCtx, cancel := context.WithTimeout(ctx, maxWait)
	defer cancel()
	_, _ = net.DefaultResolver.LookupHost(dnsCtx, u.Hostname())
}

func (h *cloudflaredHandle) setErr(err error) {
	h.errMu.Lock()
	if h.err == nil && err != nil {
		h.err = err
	}
	h.errMu.Unlock()
}

func (h *cloudflaredHandle) Err() error {
	h.errMu.Lock()
	defer h.errMu.Unlock()
	return h.err
}

func (h *cloudflaredHandle) Close() error {
	h.closeOnce.Do(func() {
		terminateCloudflaredProc(h.cmd, h.done)
	})
	<-h.done
	return nil
}

// StartCloudflared launches cloudflared for Quick or Named Tunnel mode,
// waits until the tunnel is ready, and returns a handle that owns the child
// process group.
func StartCloudflared(ctx context.Context, spec TunnelSpec) (TunnelHandle, error) {
	binPath := spec.BinaryPath
	if binPath == "" {
		var ok bool
		binPath, ok = findCloudflared()
		if !ok {
			return nil, fmt.Errorf("cloudflared is not installed. Install it (%s) to use Cloudflare Tunnel.", cloudflaredInstallHint(runtime.GOOS))
		}
	} else if !isExecutableFile(binPath) {
		return nil, errors.New("cloudflared binary is not executable.")
	}

	var (
		args     []string
		endpoint string
		token    string
	)
	switch spec.Mode {
	case ModeCloudflareQuick:
		localURL := strings.TrimSpace(spec.LocalURL)
		u, err := url.Parse(localURL)
		if err != nil || u.Scheme != "http" || (u.Hostname() != "127.0.0.1" && u.Hostname() != "::1" && u.Hostname() != "localhost") || u.Port() == "" {
			return nil, errors.New("invalid local origin for Quick Tunnel")
		}
		if n, err := strconv.ParseUint(u.Port(), 10, 16); err != nil || n == 0 {
			return nil, errors.New("invalid local port for Quick Tunnel")
		}
		args = []string{"tunnel", "--no-autoupdate", "--metrics", "127.0.0.1:0", "--url", localURL}
	case ModeCloudflareNamed:
		var err error
		endpoint, err = normalizeCloudflareHostname(spec.Hostname)
		if err != nil {
			return nil, err
		}
		token, err = validateTunnelToken(spec.Token)
		if err != nil {
			return nil, err
		}
		// Security invariant: NEVER pass the token in argv; use TUNNEL_TOKEN env only.
		args = []string{"tunnel", "--no-autoupdate", "--metrics", "127.0.0.1:0", "run"}
	default:
		return nil, errors.New("unsupported Cloudflare Tunnel mode")
	}

	startupTimeout := spec.StartupTimeout
	if startupTimeout <= 0 {
		startupTimeout = defaultCloudflaredStartupTimeout
	}
	readyGrace := spec.ReadyGrace
	if readyGrace <= 0 {
		readyGrace = defaultCloudflaredReadyGrace
	}

	cmd := exec.Command(binPath, args...)
	cmd.Env = sanitizeTunnelEnv(os.Environ(), token)
	configureCloudflaredProc(cmd)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("could not start cloudflared: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, fmt.Errorf("could not start cloudflared: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("could not start cloudflared: %w", err)
	}

	logs := &tunnelLogRing{}
	h := &cloudflaredHandle{
		cmd:      cmd,
		endpoint: endpoint,
		done:     make(chan struct{}),
	}

	var (
		signalMu    sync.Mutex
		quickURL    string
		registered  bool
		rateLimited bool
		authFailed  bool
		urlCh       = make(chan string, 1)
		regCh       = make(chan struct{}, 1)
		authErrCh   = make(chan struct{}, 1)
	)

	handleLine := func(raw string) {
		if m := metricsAddrPattern.FindStringSubmatch(raw); len(m) == 2 {
			h.setMetricsAddr(m[1])
		}
		lower := strings.ToLower(raw)
		if spec.Mode == ModeCloudflareQuick {
			if m := quickURLPattern.FindStringSubmatch(lower); len(m) == 2 {
				cand := "wss://" + m[1]
				if transport.ValidRelayURL(cand) {
					signalMu.Lock()
					if quickURL == "" {
						quickURL = cand
						select {
						case urlCh <- cand:
						default:
						}
					}
					signalMu.Unlock()
				}
			}
			if strings.Contains(lower, "429") || strings.Contains(lower, "too many requests") {
				signalMu.Lock()
				rateLimited = true
				signalMu.Unlock()
			}
		}
		if strings.Contains(lower, "registered tunnel connection") {
			signalMu.Lock()
			if !registered {
				registered = true
				select {
				case regCh <- struct{}{}:
				default:
				}
			}
			signalMu.Unlock()
		}
		if spec.Mode == ModeCloudflareNamed && isCloudflaredAuthError(lower) {
			signalMu.Lock()
			if !authFailed {
				authFailed = true
				select {
				case authErrCh <- struct{}{}:
				default:
				}
			}
			signalMu.Unlock()
		}
		logs.add(redactTunnelLine(raw, token))
	}

	var drainWG sync.WaitGroup
	drain := func(r io.Reader) {
		defer drainWG.Done()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 4096), 64*1024)
		for sc.Scan() {
			handleLine(sc.Text())
		}
	}
	drainWG.Add(2)
	go drain(stdout)
	go drain(stderr)

	go func() {
		drainWG.Wait()
		waitErr := cmd.Wait()
		signalMu.Lock()
		isAuth := authFailed
		isRate := rateLimited
		signalMu.Unlock()
		switch {
		case isAuth:
			h.setErr(ErrInvalidTunnelToken)
		case isRate:
			h.setErr(errors.New("Cloudflare Quick Tunnel is temporarily rate-limited. Wait a moment and try again, or use a Named Tunnel."))
		case waitErr != nil:
			if last := logs.lastNonEmpty(); last != "" {
				h.setErr(fmt.Errorf("cloudflared exited: %s", last))
			} else {
				h.setErr(fmt.Errorf("cloudflared exited: %w", waitErr))
			}
		}
		close(h.done)
	}()

	failStartup := func(err error) (TunnelHandle, error) {
		_ = h.Close()
		return nil, err
	}

	startupTimer := time.NewTimer(startupTimeout)
	defer startupTimer.Stop()

	if spec.Mode == ModeCloudflareQuick {
		var parsedURL string
		select {
		case parsedURL = <-urlCh:
		case <-ctx.Done():
			return failStartup(ctx.Err())
		case <-h.done:
			if err := h.Err(); err != nil {
				return nil, err
			}
			return nil, errors.New("Cloudflare Quick Tunnel exited before providing a URL.")
		case <-startupTimer.C:
			signalMu.Lock()
			rl := rateLimited
			signalMu.Unlock()
			if rl {
				return failStartup(errors.New("Cloudflare Quick Tunnel is temporarily rate-limited. Wait a moment and try again, or use a Named Tunnel."))
			}
			return failStartup(errors.New("Timed out waiting for Cloudflare Quick Tunnel URL. Check your internet connection and try again."))
		}
		h.endpoint = parsedURL

		// Wait briefly for the tunnel connection to register, proceeding cleanly
		// if the URL was parsed and cloudflared remains alive.
		graceTimer := time.NewTimer(readyGrace)
		defer graceTimer.Stop()
		select {
		case <-regCh:
		case <-graceTimer.C:
		case <-ctx.Done():
			return failStartup(ctx.Err())
		case <-h.done:
			if err := h.Err(); err != nil {
				return nil, err
			}
			return nil, errors.New("Cloudflare Quick Tunnel exited while starting.")
		}
		return h, nil
	}

	// Named Tunnel: require "Registered tunnel connection" before reporting ready.
	select {
	case <-regCh:
		return h, nil
	case <-authErrCh:
		return failStartup(ErrInvalidTunnelToken)
	case <-ctx.Done():
		return failStartup(ctx.Err())
	case <-h.done:
		if err := h.Err(); err != nil {
			return nil, err
		}
		return nil, errors.New("Cloudflare Named Tunnel exited before connecting.")
	case <-startupTimer.C:
		return failStartup(errors.New("Timed out starting Cloudflare Tunnel. Check your internet connection and tunnel token."))
	}
}

func isCloudflaredAuthError(lower string) bool {
	return strings.Contains(lower, "provided tunnel token is not valid") ||
		strings.Contains(lower, "unauthorized") ||
		strings.Contains(lower, "failed to parse") ||
		strings.Contains(lower, "invalid token")
}
