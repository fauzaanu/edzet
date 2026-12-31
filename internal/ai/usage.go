package ai

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"edzet/internal/version"
)

// QuotaWindow is how much of one subscription limit window a CLI reports as
// left. It never counts Edzet runs: the CLIs own the quota.
type QuotaWindow struct {
	// Group names a set of models that share the window (Antigravity); empty otherwise.
	Group string `json:"group,omitempty"`
	// Period is the window length, such as "5h" or "7d".
	Period string `json:"period"`
	// LeftPercent is the share of the window still available, 0 to 100.
	LeftPercent int    `json:"leftPercent"`
	ResetAt     string `json:"resetAt,omitempty"`
	// Paused marks a window the CLI says does not currently apply.
	Paused bool `json:"paused,omitempty"`
}

// CreditBalance is the provider's remaining amount in either a currency or a named unit.
type CreditBalance struct {
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency,omitempty"`
	Unit     string  `json:"unit,omitempty"`
}

type HarnessUsage struct {
	Harness                string         `json:"harness"`
	Label                  string         `json:"label"`
	Available              bool           `json:"available"`
	Plan                   string         `json:"plan"`
	Quota                  []QuotaWindow  `json:"quota"`
	Balance                *CreditBalance `json:"balance,omitempty"`
	PermissionsUnavailable bool           `json:"permissionsUnavailable,omitempty"`
	// ObservedAt is when the provider reported usage. Claude Code reports it only
	// while it runs, so this can be older than CheckedAt.
	ObservedAt string `json:"observedAt,omitempty"`
	// Unavailable explains why the provider reported no usage.
	Unavailable string `json:"unavailable,omitempty"`
	CheckedAt   string `json:"checkedAt"`
}

const (
	quotaUnavailableCodex       = "Codex did not report rate limits. Sign in with a ChatGPT plan to see them."
	quotaUnavailableClaude      = "Claude Code reports quota only during a run. It appears after your next Claude run with a Claude subscription."
	quotaUnavailableAntigravity = "agy usage reported no quota. It reads the agy CLI's own sign-in, not Edzet's Antigravity profile, so sign in with agy in a terminal to see it."
	quotaUnavailableGrok        = "Grok Build did not report usage limits. Run /usage inside grok to check your plan."
	claudeQuotaFile             = "claude-quota.json"
)

func usageHarness(id string) string {
	if id == "antigravity" {
		return "agy"
	}
	return id
}

// usageTTL is how long a quota reading is reused. Each reading starts up to
// three CLI processes, and the sidebar asks often.
const usageTTL = 30 * time.Second

// usageFlight is one reading in progress that later callers wait on.
type usageFlight struct {
	done   chan struct{}
	result []HarnessUsage
}

func cloneUsage(usage []HarnessUsage) []HarnessUsage {
	out := slices.Clone(usage)
	for i := range out {
		if balance := out[i].Balance; balance != nil {
			copy := *balance
			out[i].Balance = &copy
		}
		out[i].Quota = slices.Clone(out[i].Quota)
		if out[i].Quota == nil {
			out[i].Quota = []QuotaWindow{}
		}
	}
	return out
}

// usageHarnesses lists the harnesses with only what a quota reading needs.
// It skips the `codex login status` probe that ListHarnesses runs to learn
// about image support.
func (r *Runner) usageHarnesses() []Harness {
	list := []Harness{
		{ID: "codex", Label: "Codex"},
		{ID: "claude", Label: "Claude Code"},
		{ID: "antigravity", Label: "Antigravity"},
		{ID: "grok", Label: "Grok Build"},
	}
	for i := range list {
		_, err := executable(list[i].ID)
		list[i].Available = err == nil
	}
	for _, d := range r.pluginDrivers() {
		list = append(list, Harness{ID: d.ID(), Label: d.Label(), Source: "plugin"})
	}
	return list
}

// Usage reports quota left per CLI from each CLI's supported source: the
// Codex app-server rateLimits API, the `agy usage --json` command, and the
// last rate_limit_event Claude Code streamed during an Edzet run. A reading
// is reused for usageTTL and callers that overlap share one set of probes.
func (r *Runner) Usage(ctx context.Context) ([]HarnessUsage, error) {
	return r.usageSnapshot(ctx, false)
}

// RefreshUsage bypasses the usageTTL cache and starts a fresh set of probes,
// replacing the cached reading when it completes.
func (r *Runner) RefreshUsage(ctx context.Context) ([]HarnessUsage, error) {
	return r.usageSnapshot(ctx, true)
}

func (r *Runner) usageSnapshot(ctx context.Context, force bool) ([]HarnessUsage, error) {
	r.usageMu.Lock()
	if !force && r.usageCached != nil && time.Since(r.usageAt) < usageTTL {
		usage := cloneUsage(r.usageCached)
		r.usageMu.Unlock()
		return usage, nil
	}
	var flight *usageFlight
	if !force {
		flight = r.usageFlight
	}
	if flight == nil {
		flight = &usageFlight{done: make(chan struct{})}
		r.usageFlight = flight
		// The probes outlive the caller that started them, so a caller that
		// gives up does not fail the ones still waiting.
		probeCtx := r.root
		if probeCtx == nil {
			probeCtx = context.Background()
		}
		go func() {
			flight.result = r.readUsage(probeCtx)
			r.usageMu.Lock()
			// A reading that missed a provider change is not reused.
			if r.usageFlight == flight {
				if probeCtx.Err() == nil {
					r.usageCached, r.usageAt = flight.result, time.Now()
				}
				r.usageFlight = nil
			}
			r.usageMu.Unlock()
			close(flight.done)
		}()
	}
	r.usageMu.Unlock()
	select {
	case <-flight.done:
		return cloneUsage(flight.result), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (r *Runner) readUsage(ctx context.Context) []HarnessUsage {
	harnesses := r.usageHarnesses()
	usage := make([]HarnessUsage, len(harnesses))
	var probes sync.WaitGroup
	now := time.Now().UTC()
	for i, harness := range harnesses {
		entry := &usage[i]
		*entry = HarnessUsage{Harness: usageHarness(harness.ID), Label: harness.Label, Available: harness.Available,
			Quota: []QuotaWindow{}, CheckedAt: now.Format(time.RFC3339)}
		switch {
		case harness.Source == "plugin":
			probes.Go(func() { r.pluginUsage(ctx, harness.ID, entry) })
			continue
		case !harness.Available:
			continue
		}
		entry.Plan = "Local CLI"
		probes.Go(func() { r.probeUsage(ctx, harness.ID, entry, now) })
	}
	probes.Wait()
	for i := range usage {
		entry := &usage[i]
		if entry.Available && len(entry.Quota) == 0 && entry.Unavailable == "" {
			switch entry.Harness {
			case "codex":
				entry.Unavailable = quotaUnavailableCodex
			case "claude":
				entry.Unavailable = quotaUnavailableClaude
			case "agy":
				entry.Unavailable = quotaUnavailableAntigravity
			case "grok":
				entry.Unavailable = quotaUnavailableGrok
			}
		}
	}
	return usage
}

// refreshCachedClaudeQuota puts the quota a Claude run just reported into the
// reused reading, so it shows without waiting for usageTTL.
func (r *Runner) refreshCachedClaudeQuota(now time.Time) {
	r.usageMu.Lock()
	defer r.usageMu.Unlock()
	for i := range r.usageCached {
		entry := &r.usageCached[i]
		if entry.Harness != "claude" || !entry.Available {
			continue
		}
		fresh := HarnessUsage{Quota: []QuotaWindow{}}
		r.loadClaudeQuota(&fresh, now)
		if len(fresh.Quota) == 0 {
			continue
		}
		entry.Quota, entry.ObservedAt, entry.Unavailable = fresh.Quota, fresh.ObservedAt, ""
	}
}

func (r *Runner) probeUsage(ctx context.Context, harness string, entry *HarnessUsage, now time.Time) {
	path, err := executable(harness)
	if err != nil {
		return
	}
	var args []string
	timeout := 4 * time.Second
	switch harness {
	case "codex":
		args = []string{"app-server"}
	case "claude":
		r.loadClaudeQuota(entry, now)
		args = []string{"auth", "status"}
	case "antigravity":
		// `agy usage` is the CLI's own quota command; the ACP-only antigravity-acp binary has none.
		if filepath.Base(path) != "agy" {
			return
		}
		args, timeout = []string{"usage", "--json"}, 10*time.Second
	case "grok":
		args, timeout = []string{"usage", "--json"}, 3*time.Second
	default:
		return
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	stopKill := configureProcess(cmd)
	defer stopKill()
	cmd.Dir, cmd.Env, cmd.Stderr = r.dir, childEnv(), io.Discard
	if harness == "grok" {
		cmd.Env = grokProbeEnv()
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return
	}
	defer stdin.Close()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	defer stdout.Close()
	if err := cmd.Start(); err != nil {
		return
	}
	stopReading := context.AfterFunc(ctx, func() { _ = stdout.Close() })
	defer stopReading()
	defer func() {
		_ = stdin.Close()
		_ = cmd.Cancel()
		_ = cmd.Wait()
		stopKill()
	}()

	switch harness {
	case "codex":
		readCodexUsage(stdin, stdout, entry)
	case "claude":
		_ = stdin.Close()
		readClaudePlan(stdout, entry)
	case "antigravity":
		_ = stdin.Close()
		readAntigravityUsage(stdout, entry)
	case "grok":
		_ = stdin.Close()
		readGrokUsage(stdout, entry)
	}
	if len(entry.Quota) > 0 && entry.ObservedAt == "" {
		entry.ObservedAt = now.Format(time.RFC3339)
	}
}

func readClaudePlan(output io.Reader, entry *HarnessUsage) {
	var status struct {
		LoggedIn     bool   `json:"loggedIn"`
		AuthMethod   string `json:"authMethod"`
		Subscription string `json:"subscriptionType"`
	}
	if json.NewDecoder(io.LimitReader(output, 32<<10)).Decode(&status) != nil || !status.LoggedIn || status.AuthMethod != "claude.ai" {
		return
	}
	switch status.Subscription {
	case "pro":
		entry.Plan = "Pro"
	case "max":
		entry.Plan = "Max"
	case "team":
		entry.Plan = "Team"
	case "enterprise":
		entry.Plan = "Enterprise"
	}
}

func readCodexUsage(input io.Writer, output io.Reader, entry *HarnessUsage) {
	scanner := bufio.NewScanner(io.LimitReader(output, 256<<10))
	readResult := func(id int) json.RawMessage {
		for scanner.Scan() {
			var response struct {
				ID     *int            `json:"id"`
				Result json.RawMessage `json:"result"`
			}
			if json.Unmarshal(scanner.Bytes(), &response) == nil && response.ID != nil && *response.ID == id {
				return response.Result
			}
		}
		return nil
	}
	if _, err := io.WriteString(input, "{\"method\":\"initialize\",\"id\":1,\"params\":{\"clientInfo\":{\"name\":\"edzet\",\"title\":\"Edzet\",\"version\":\""+version.Version+"\"}}}\n"); err != nil || readResult(1) == nil {
		return
	}
	if _, err := io.WriteString(input, "{\"method\":\"initialized\"}\n{\"method\":\"account/rateLimits/read\",\"id\":2}\n"); err != nil {
		return
	}
	parseCodexLimits(readResult(2), entry)
}

type codexQuotaWindow struct {
	UsedPercent *float64 `json:"usedPercent"`
	Minutes     int      `json:"windowDurationMins"`
	ResetsAt    int64    `json:"resetsAt"`
}

type codexQuotaBucket struct {
	LimitID   string            `json:"limitId"`
	Plan      string            `json:"planType"`
	Primary   *codexQuotaWindow `json:"primary"`
	Secondary *codexQuotaWindow `json:"secondary"`
}

func parseCodexLimits(data []byte, entry *HarnessUsage) {
	var result struct {
		Limits   codexQuotaBucket            `json:"rateLimits"`
		ByBucket map[string]codexQuotaBucket `json:"rateLimitsByLimitId"`
	}
	if json.Unmarshal(data, &result) != nil {
		return
	}
	bucket, ok := result.ByBucket["codex"]
	if !ok {
		bucket = result.Limits
		if bucket.LimitID != "" && bucket.LimitID != "codex" {
			return
		}
	}
	var windows []QuotaWindow
	for _, quota := range []*codexQuotaWindow{bucket.Primary, bucket.Secondary} {
		if quota == nil || quota.UsedPercent == nil || *quota.UsedPercent < 0 || *quota.UsedPercent > 100 || quota.Minutes <= 0 {
			continue
		}
		windows = append(windows, QuotaWindow{Period: periodLabel(quota.Minutes), LeftPercent: leftPercent(1 - *quota.UsedPercent/100),
			ResetAt: unixReset(quota.ResetsAt)})
	}
	entry.Quota = append(entry.Quota, sortedWindows(windows)...)
	if plan, ok := codexPlans[strings.ToLower(bucket.Plan)]; ok {
		entry.Plan = plan
	}
}

// codexPlans labels the PlanType values in the Codex 0.172 app-server schema.
// Unknown values show no plan.
var codexPlans = map[string]string{
	"free": "Free", "go": "Go", "plus": "Plus", "pro": "Pro", "prolite": "Pro Lite", "promax": "Pro Max",
	"team": "Business", "business": "Business", "self_serve_business_prolite": "Business",
	"self_serve_business_usage_based": "Business",
	"enterprise":                      "Enterprise", "ent26": "Enterprise", "enterprise_cbp_automation": "Enterprise",
	"enterprise_cbp_usage_based": "Enterprise",
	"edu":                        "Edu", "edu_plus": "Edu Plus", "edu_pro": "Edu Pro", "sci": "Science", "sci_plus": "Science Plus",
}

// readAntigravityUsage parses `agy usage --json`, whose command.data lists
// model groups, each with windows reporting remaining_fraction.
func readAntigravityUsage(output io.Reader, entry *HarnessUsage) {
	var result struct {
		Status  string `json:"status"`
		Command struct {
			Name string `json:"name"`
			Data struct {
				Groups []struct {
					Name    string `json:"name"`
					Buckets []struct {
						Window    string   `json:"window"`
						Remaining *float64 `json:"remaining_fraction"`
						ResetTime string   `json:"reset_time"`
						Disabled  bool     `json:"disabled"`
					} `json:"buckets"`
				} `json:"groups"`
			} `json:"data"`
		} `json:"command"`
	}
	if json.NewDecoder(io.LimitReader(output, 256<<10)).Decode(&result) != nil || result.Command.Name != "usage" ||
		(result.Status != "" && result.Status != "SUCCESS") {
		return
	}
	for _, group := range result.Command.Data.Groups {
		name := cleanLabel(group.Name)
		var windows []QuotaWindow
		for _, bucket := range group.Buckets {
			period := antigravityPeriod(bucket.Window)
			if period == "" || bucket.Remaining == nil || *bucket.Remaining < 0 || *bucket.Remaining > 1 {
				continue
			}
			window := QuotaWindow{Group: name, Period: period, LeftPercent: leftPercent(*bucket.Remaining), Paused: bucket.Disabled}
			if at, err := time.Parse(time.RFC3339, bucket.ResetTime); err == nil && !bucket.Disabled {
				window.ResetAt = at.UTC().Format(time.RFC3339)
			}
			windows = append(windows, window)
		}
		entry.Quota = append(entry.Quota, sortedWindows(windows)...)
	}
}

func antigravityPeriod(window string) string {
	switch strings.ToLower(strings.TrimSpace(window)) {
	case "5h", "five_hour", "5-hour":
		return "5h"
	case "weekly", "7d", "week":
		return "7d"
	case "daily", "1d", "day":
		return "1d"
	}
	return ""
}

// claudeQuota is the last rate_limit_event Claude Code streamed in a
// Edzet run. Claude Code has no command that reports quota on demand.
type claudeQuota struct {
	ObservedAt string        `json:"observedAt"`
	Windows    []QuotaWindow `json:"windows"`
}

type claudeWindow struct {
	Utilization *float64 `json:"utilization"`
	ResetsAt    int64    `json:"resetsAt"`
	Status      string   `json:"status"`
}

// parseClaudeRateLimit reads the stream-json rate_limit_event. Its
// rate_limit_info names the window that applies (rateLimitType) and, when the
// CLI includes them, per-window utilization fractions.
func parseClaudeRateLimit(data []byte) []QuotaWindow {
	var info struct {
		Status    string                  `json:"status"`
		ResetsAt  int64                   `json:"resetsAt"`
		Type      string                  `json:"rateLimitType"`
		Used      *float64                `json:"utilization"`
		ByWindows map[string]claudeWindow `json:"unifiedWindows"`
	}
	if json.Unmarshal(data, &info) != nil {
		return nil
	}
	windows := map[string]claudeWindow{}
	for _, key := range []string{"five_hour", "seven_day"} {
		if window, ok := info.ByWindows[key]; ok {
			windows[key] = window
		}
	}
	if _, ok := windows[info.Type]; !ok && (info.Type == "five_hour" || info.Type == "seven_day") {
		used := info.Used
		if used == nil && info.Status == "rejected" {
			full := 1.0
			used = &full
		}
		windows[info.Type] = claudeWindow{Utilization: used, ResetsAt: info.ResetsAt, Status: info.Status}
	}
	var quota []QuotaWindow
	for _, key := range []string{"five_hour", "seven_day"} {
		window, ok := windows[key]
		if !ok || window.Utilization == nil || *window.Utilization < 0 {
			continue
		}
		used := *window.Utilization
		// Utilization is a 0–1 fraction; values above 1 mean the window is spent.
		left := leftPercent(1 - min(used, 1))
		if window.Status == "rejected" {
			left = 0
		}
		quota = append(quota, QuotaWindow{Period: map[string]string{"five_hour": "5h", "seven_day": "7d"}[key], LeftPercent: left,
			ResetAt: unixReset(window.ResetsAt)})
	}
	return quota
}

func (r *Runner) saveClaudeQuota(windows []QuotaWindow, observed time.Time) {
	if len(windows) == 0 || r.dir == "" {
		return
	}
	if r.writeClaudeQuota(windows, observed) {
		r.refreshCachedClaudeQuota(time.Now().UTC())
	}
}

func (r *Runner) writeClaudeQuota(windows []QuotaWindow, observed time.Time) bool {
	r.quotaMu.Lock()
	defer r.quotaMu.Unlock()
	data, err := json.Marshal(claudeQuota{ObservedAt: observed.UTC().Format(time.RFC3339), Windows: windows})
	if err != nil {
		return false
	}
	file, err := os.CreateTemp(r.dir, ".claude-quota-")
	if err != nil {
		return false
	}
	name := file.Name()
	_, writeErr := file.Write(data)
	if closeErr := file.Close(); writeErr != nil || closeErr != nil || os.Rename(name, filepath.Join(r.dir, claudeQuotaFile)) != nil {
		_ = os.Remove(name)
		return false
	}
	return true
}

func (r *Runner) loadClaudeQuota(entry *HarnessUsage, now time.Time) {
	if r.dir == "" {
		return
	}
	r.quotaMu.Lock()
	data, err := os.ReadFile(filepath.Join(r.dir, claudeQuotaFile))
	r.quotaMu.Unlock()
	var saved claudeQuota
	if err != nil || len(data) > 16<<10 || json.Unmarshal(data, &saved) != nil {
		return
	}
	observed, err := time.Parse(time.RFC3339, saved.ObservedAt)
	if err != nil {
		return
	}
	for _, window := range saved.Windows {
		if window.Period == "" || window.LeftPercent < 0 || window.LeftPercent > 100 {
			continue
		}
		// A window that reset since the run starts over with its whole quota.
		if at, err := time.Parse(time.RFC3339, window.ResetAt); err == nil && !at.After(now) {
			window.LeftPercent, window.ResetAt = 100, ""
		}
		entry.Quota = append(entry.Quota, QuotaWindow{Period: cleanLabel(window.Period), LeftPercent: window.LeftPercent, ResetAt: window.ResetAt})
	}
	if len(entry.Quota) > 0 {
		entry.ObservedAt = observed.UTC().Format(time.RFC3339)
	}
}

func leftPercent(fraction float64) int {
	if math.IsNaN(fraction) {
		return 0
	}
	return int(math.Round(max(0, min(1, fraction)) * 100))
}

func unixReset(seconds int64) string {
	if seconds <= 0 || seconds > 253402300799 {
		return ""
	}
	return time.Unix(seconds, 0).UTC().Format(time.RFC3339)
}

func periodLabel(minutes int) string {
	switch {
	case minutes%1440 == 0:
		return strconv.Itoa(minutes/1440) + "d"
	case minutes%60 == 0:
		return strconv.Itoa(minutes/60) + "h"
	}
	return strconv.Itoa(minutes) + "m"
}

// sortedWindows puts shorter windows first so 5h precedes 7d.
func sortedWindows(windows []QuotaWindow) []QuotaWindow {
	minutes := func(period string) int {
		if len(period) < 2 {
			return math.MaxInt
		}
		value, err := strconv.Atoi(period[:len(period)-1])
		if err != nil {
			return math.MaxInt
		}
		return value * map[byte]int{'m': 1, 'h': 60, 'd': 1440}[period[len(period)-1]]
	}
	slices.SortStableFunc(windows, func(a, b QuotaWindow) int { return cmp.Compare(minutes(a.Period), minutes(b.Period)) })
	return windows
}

// cleanLabel keeps CLI-provided names short, printable and single-line.
func cleanLabel(value string) string {
	value = strings.Join(strings.FieldsFunc(value, func(r rune) bool { return r < ' ' || r == 0x7f }), " ")
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) > 48 {
		value = string([]rune(value)[:48])
	}
	return value
}
