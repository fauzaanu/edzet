package ai

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	"fusedocs/internal/store"
)

type UsageWindow struct {
	UsedPercent    *int   `json:"usedPercent,omitempty"`
	ResetAt        string `json:"resetAt,omitempty"`
	LocalRuns      int64  `json:"localRuns"`
	LocalEstTokens int64  `json:"localEstTokens"`
	Source         string `json:"source"`
}

type HarnessUsage struct {
	Harness   string      `json:"harness"`
	Label     string      `json:"label"`
	Available bool        `json:"available"`
	Plan      string      `json:"plan"`
	FiveHour  UsageWindow `json:"fiveHour"`
	Weekly    UsageWindow `json:"weekly"`
	CheckedAt string      `json:"checkedAt"`
}

func usageHarness(id string) string {
	if id == "antigravity" {
		return "agy"
	}
	return id
}

func (r *Runner) Usage(ctx context.Context, db *store.Store) ([]HarnessUsage, error) {
	harnesses := r.ListHarnesses()
	usage := make([]HarnessUsage, len(harnesses))
	var probes sync.WaitGroup
	for i, harness := range harnesses {
		entry := &usage[i]
		*entry = HarnessUsage{Harness: usageHarness(harness.ID), Label: harness.Label, Available: harness.Available,
			FiveHour: UsageWindow{Source: "local"}, Weekly: UsageWindow{Source: "local"}}
		if harness.ID == openRouterID {
			entry.Plan = "API"
		} else if harness.Available {
			entry.Plan = "Local CLI"
			probes.Go(func() {
				r.probeUsage(ctx, harness.ID, entry)
			})
		}
	}
	probes.Wait()

	now := time.Now().UTC()
	totals, err := db.AIUsage(ctx, now)
	if err != nil {
		return nil, err
	}
	byHarness := make(map[string]store.AIUsageTotals, len(totals))
	for _, total := range totals {
		byHarness[total.Harness] = total
	}
	for i := range usage {
		entry := &usage[i]
		total := byHarness[entry.Harness]
		entry.FiveHour.LocalRuns, entry.FiveHour.LocalEstTokens = total.FiveHourRuns, total.FiveHourTokens
		entry.Weekly.LocalRuns, entry.Weekly.LocalEstTokens = total.WeeklyRuns, total.WeeklyTokens
		entry.CheckedAt = now.Format(time.RFC3339)
	}
	return usage, nil
}

func (r *Runner) probeUsage(ctx context.Context, harness string, entry *HarnessUsage) {
	// Antigravity documents /usage as an interactive view with separate model
	// buckets. Use the local counters when there is no headless quota command.
	var args []string
	switch harness {
	case "codex":
		args = []string{"app-server"}
	case "claude":
		args = []string{"auth", "status"}
	default:
		return
	}
	path, err := executable(harness)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	configureProcess(cmd)
	cmd.Dir, cmd.Env, cmd.Stderr = r.dir, childEnv(), io.Discard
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
		_ = cmd.Cancel()
		_ = cmd.Wait()
	}()

	if harness == "codex" {
		readCodexUsage(stdin, stdout, entry)
	} else {
		_ = stdin.Close()
		readClaudePlan(stdout, entry)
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
	if _, err := io.WriteString(input, "{\"method\":\"initialize\",\"id\":1,\"params\":{\"clientInfo\":{\"name\":\"fusedocs\",\"title\":\"FuseDocs\",\"version\":\"1\"}}}\n"); err != nil || readResult(1) == nil {
		return
	}
	if _, err := io.WriteString(input, "{\"method\":\"initialized\"}\n{\"method\":\"account/rateLimits/read\",\"id\":2}\n"); err != nil {
		return
	}
	parseCodexLimits(readResult(2), entry)
}

type codexQuotaWindow struct {
	UsedPercent *int  `json:"usedPercent"`
	Minutes     int   `json:"windowDurationMins"`
	ResetsAt    int64 `json:"resetsAt"`
}

type codexQuotaBucket struct {
	LimitID   string           `json:"limitId"`
	Plan      string           `json:"planType"`
	Primary   codexQuotaWindow `json:"primary"`
	Secondary codexQuotaWindow `json:"secondary"`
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
	for _, quota := range []codexQuotaWindow{bucket.Primary, bucket.Secondary} {
		var window *UsageWindow
		switch quota.Minutes {
		case int(store.AIUsageFiveHours / time.Minute):
			window = &entry.FiveHour
		case int(store.AIUsageWeek / time.Minute):
			window = &entry.Weekly
		default:
			continue
		}
		if quota.UsedPercent == nil || *quota.UsedPercent < 0 || *quota.UsedPercent > 100 {
			continue
		}
		window.UsedPercent, window.Source = quota.UsedPercent, "cli"
		if quota.ResetsAt > 0 && quota.ResetsAt <= 253402300799 {
			window.ResetAt = time.Unix(quota.ResetsAt, 0).UTC().Format(time.RFC3339)
		}
	}
	switch strings.ToLower(bucket.Plan) {
	case "free":
		entry.Plan = "Free"
	case "go":
		entry.Plan = "Go"
	case "plus":
		entry.Plan = "Plus"
	case "pro":
		entry.Plan = "Pro"
	case "team", "business":
		entry.Plan = "Business"
	case "enterprise":
		entry.Plan = "Enterprise"
	case "edu":
		entry.Plan = "Edu"
	}
}
