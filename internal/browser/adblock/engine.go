package adblock

import (
	"bytes"
	"errors"
	"io"
	"net/netip"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/net/publicsuffix"
)

const (
	maxFilterFiles      = 64
	maxFilterFileBytes  = 10 * 1024 * 1024 // 10 MiB per filter file
	maxTotalFilterBytes = 50 * 1024 * 1024 // 50 MiB total across custom lists
)

// Options configures a new ad-blocker Engine.
type Options struct {
	// Enabled controls whether ad blocking starts enabled.
	// When nil, blocking defaults to enabled (true).
	Enabled *bool
	// FiltersDir is an optional directory containing additional *.txt filter
	// lists (e.g., <appData>/browser-filters/) merged with built-in defaults.
	FiltersDir string
	// Allowlist is an optional initial list of paused site hosts or URLs.
	Allowlist []string
}

// Bool returns a pointer to v for convenience when setting Options.Enabled.
func Bool(v bool) *bool { return &v }

// DefaultOptions returns Options with ad blocking enabled.
func DefaultOptions() Options {
	return Options{Enabled: Bool(true)}
}

// EngineStats summarizes the current configuration and compiled filter counts.
type EngineStats struct {
	Enabled           bool     `json:"enabled"`
	RuleCount         int      `json:"ruleCount"`
	DomainRuleCount   int      `json:"domainRuleCount"`
	CosmeticRuleCount int      `json:"cosmeticRuleCount"`
	Allowlist         []string `json:"allowlist"`
}

type allowlistSet struct {
	domains map[string]struct{}
	sorted  []string
}

func newAllowlistSet(domains map[string]struct{}) *allowlistSet {
	if len(domains) == 0 {
		return &allowlistSet{
			domains: nil,
			sorted:  []string{},
		}
	}
	cp := make(map[string]struct{}, len(domains))
	sorted := make([]string, 0, len(domains))
	for d := range domains {
		cp[d] = struct{}{}
		sorted = append(sorted, d)
	}
	sort.Strings(sorted)
	return &allowlistSet{
		domains: cp,
		sorted:  sorted,
	}
}

func (a *allowlistSet) matches(host string) bool {
	if a == nil || len(a.domains) == 0 || host == "" {
		return false
	}
	matched := false
	walkHostSuffixes(host, func(suffix string) bool {
		if _, ok := a.domains[suffix]; ok {
			matched = true
			return false
		}
		return true
	})
	return matched
}

// Engine evaluates network requests and produces cosmetic hiding CSS using
// lock-free atomic snapshots so hot-path callbacks never block on locks.
type Engine struct {
	enabled   atomic.Bool
	version   atomic.Uint64
	rules     atomic.Pointer[compiledRuleSet]
	allowlist atomic.Pointer[allowlistSet]
	tabCounts sync.Map // map[string]*atomic.Int64

	onChangeMu sync.RWMutex
	onChange   func()

	mu sync.Mutex // serializes updates to enabled, rules, allowlist, and version
}

// NewEngine creates an ad-blocker Engine initialized with Edzet's built-in
// curated filter list, optional custom filters from opts.FiltersDir, and an
// optional site allowlist. Blocking is enabled by default unless opts.Enabled
// explicitly points to false.
func NewEngine(opts Options) *Engine {
	e := &Engine{}
	if opts.Enabled == nil || *opts.Enabled {
		e.enabled.Store(true)
	}

	e.SetAllowlist(opts.Allowlist)

	if opts.FiltersDir != "" {
		if err := e.LoadFromDir(opts.FiltersDir); err == nil {
			e.version.Store(1)
			return e
		}
	}

	b := newRuleBuilder()
	b.parseString(defaultFilterList)
	e.rules.Store(b.build())
	e.version.Store(1)
	return e
}

// SetOnChange registers an optional callback invoked whenever ad-block
// configuration, allowlist, or compiled rules change.
func (e *Engine) SetOnChange(fn func()) {
	if e == nil {
		return
	}
	e.onChangeMu.Lock()
	e.onChange = fn
	e.onChangeMu.Unlock()
}

func (e *Engine) notifyChanged() {
	if e == nil {
		return
	}
	e.onChangeMu.RLock()
	fn := e.onChange
	e.onChangeMu.RUnlock()
	if fn != nil {
		fn()
	}
}

// Version returns the monotonically increasing snapshot generation counter.
func (e *Engine) Version() uint64 {
	if e == nil {
		return 0
	}
	return e.version.Load()
}

// Enabled reports whether ad blocking is currently active.
func (e *Engine) Enabled() bool {
	if e == nil {
		return false
	}
	return e.enabled.Load()
}

// SetEnabled toggles ad blocking on or off atomically.
func (e *Engine) SetEnabled(enabled bool) {
	if e == nil {
		return
	}
	e.mu.Lock()
	changed := e.enabled.Swap(enabled) != enabled
	if changed {
		e.version.Add(1)
	}
	e.mu.Unlock()
	if changed {
		e.notifyChanged()
	}
}

// Allowlist returns a sorted copy of all paused site hosts.
func (e *Engine) Allowlist() []string {
	if e == nil {
		return []string{}
	}
	al := e.allowlist.Load()
	if al == nil || len(al.sorted) == 0 {
		return []string{}
	}
	out := make([]string, len(al.sorted))
	copy(out, al.sorted)
	return out
}

// SetAllowlist atomically replaces the paused site allowlist with the given
// URLs or hostnames (normalized to lowercase hosts without ports).
func (e *Engine) SetAllowlist(domains []string) {
	if e == nil {
		return
	}
	set := make(map[string]struct{}, len(domains))
	for _, raw := range domains {
		if h := NormalizeHost(raw); h != "" {
			set[h] = struct{}{}
		}
	}
	next := newAllowlistSet(set)
	e.mu.Lock()
	prev := e.allowlist.Load()
	changed := prev == nil || !slices.Equal(prev.sorted, next.sorted)
	e.allowlist.Store(next)
	if changed {
		e.version.Add(1)
	}
	e.mu.Unlock()
	if changed {
		e.notifyChanged()
	}
}

// PauseSite normalizes rawURLOrHost to a lowercase host without port, adds it
// to the allowlist, and returns the normalized host (or "" if invalid).
func (e *Engine) PauseSite(rawURLOrHost string) string {
	host := NormalizeHost(rawURLOrHost)
	if e == nil || host == "" {
		return host
	}
	e.mu.Lock()
	cur := e.allowlist.Load()
	if cur != nil {
		if _, exists := cur.domains[host]; exists {
			e.mu.Unlock()
			return host
		}
	}
	next := make(map[string]struct{}, 1)
	if cur != nil {
		next = make(map[string]struct{}, len(cur.domains)+1)
		for k := range cur.domains {
			next[k] = struct{}{}
		}
	}
	next[host] = struct{}{}
	e.allowlist.Store(newAllowlistSet(next))
	e.version.Add(1)
	e.mu.Unlock()
	e.notifyChanged()
	return host
}

// ResumeSite normalizes rawURLOrHost to a lowercase host without port, removes
// it from the allowlist, and returns the normalized host.
func (e *Engine) ResumeSite(rawURLOrHost string) string {
	host := NormalizeHost(rawURLOrHost)
	if e == nil || host == "" {
		return host
	}
	e.mu.Lock()
	cur := e.allowlist.Load()
	if cur == nil || len(cur.domains) == 0 {
		e.mu.Unlock()
		return host
	}
	if _, exists := cur.domains[host]; !exists {
		e.mu.Unlock()
		return host
	}
	next := make(map[string]struct{}, len(cur.domains)-1)
	for k := range cur.domains {
		if k != host {
			next[k] = struct{}{}
		}
	}
	e.allowlist.Store(newAllowlistSet(next))
	e.version.Add(1)
	e.mu.Unlock()
	e.notifyChanged()
	return host
}

// IsSitePaused reports whether rawURLOrHost (or one of its parent domains) is
// currently paused in the allowlist.
func (e *Engine) IsSitePaused(rawURLOrHost string) bool {
	if e == nil {
		return false
	}
	host := NormalizeHost(rawURLOrHost)
	if host == "" {
		return false
	}
	return e.allowlist.Load().matches(host)
}

// ShouldBlock evaluates whether requestURL (loaded by pageURL with the given
// CEF/Chromium resourceType) should be blocked. If blocked, it atomically
// increments the per-tab blocked counter for tabID and returns true.
//
// This method is lock-free and safe for high-frequency concurrent calls on the
// CEF OnBeforeResourceLoad hot path.
func (e *Engine) ShouldBlock(tabID, requestURL, pageURL, resourceType string) bool {
	if e == nil || !e.enabled.Load() {
		return false
	}

	rtMask, isMainFrame := normalizeResourceType(resourceType)
	if isMainFrame {
		return false
	}

	reqHost, hostAndRest, afterHostRaw, pathAndQuery, ok := parseRequestURLFast(requestURL)
	if !ok {
		return false
	}

	pageHost := extractHostFast(pageURL)
	if pageHost != "" {
		if al := e.allowlist.Load(); al != nil && al.matches(pageHost) {
			return false
		}
	}

	rs := e.rules.Load()
	if rs == nil {
		return false
	}

	ctx := matchContext{reqHost: reqHost, pageHost: pageHost}

	// Step 1: Check block rules first so benign requests skip exception scans.
	blocked := false
	walkHostSuffixes(reqHost, func(suffix string) bool {
		if _, found := rs.plainBlockDomains[suffix]; found {
			blocked = true
			return false
		}
		if rules := rs.optBlockDomains[suffix]; len(rules) > 0 {
			for i := range rules {
				if rules[i].matchesDomainAnchored(afterHostRaw, pathAndQuery, rtMask, pageHost, &ctx) {
					blocked = true
					return false
				}
			}
		}
		return true
	})

	if !blocked {
		blocked = rs.patternBlock.matches(requestURL, hostAndRest, rtMask, pageHost, &ctx)
	}
	if !blocked {
		return false
	}

	// Step 2: Check exception rules (always take precedence over block rules).
	if rs.isDocumentExcepted(pageURL, pageHost) {
		return false
	}

	excepted := false
	walkHostSuffixes(reqHost, func(suffix string) bool {
		if _, found := rs.plainAllowDomains[suffix]; found {
			excepted = true
			return false
		}
		if rules := rs.optAllowDomains[suffix]; len(rules) > 0 {
			for i := range rules {
				if rules[i].matchesDomainAnchored(afterHostRaw, pathAndQuery, rtMask, pageHost, &ctx) {
					excepted = true
					return false
				}
			}
		}
		return true
	})
	if excepted {
		return false
	}

	if rs.patternAllow.matches(requestURL, hostAndRest, rtMask, pageHost, &ctx) {
		return false
	}

	e.incrementTabCount(tabID)
	return true
}

func (rs *compiledRuleSet) isDocumentExcepted(pageURL, pageHost string) bool {
	if pageHost == "" || (len(rs.docAllowDomains) == 0 && len(rs.docAllowPatterns.rules) == 0) {
		return false
	}
	_, hostAndRest, afterHostRaw, pathAndQuery, _ := parseRequestURLFast(pageURL)
	ctx := matchContext{reqHost: pageHost, pageHost: pageHost, computed: true, third: false}

	if len(rs.docAllowDomains) > 0 {
		matched := false
		walkHostSuffixes(pageHost, func(suffix string) bool {
			if rules := rs.docAllowDomains[suffix]; len(rules) > 0 {
				for i := range rules {
					if rules[i].matchesDomainAnchored(afterHostRaw, pathAndQuery, resDocument, pageHost, &ctx) {
						matched = true
						return false
					}
				}
			}
			return true
		})
		if matched {
			return true
		}
	}

	if len(rs.docAllowPatterns.rules) > 0 && pageURL != "" {
		return rs.docAllowPatterns.matches(pageURL, hostAndRest, resDocument, pageHost, &ctx)
	}
	return false
}

func (e *Engine) incrementTabCount(tabID string) {
	e.RecordBlocked(tabID, 1)
}

// RecordBlocked adds count blocked requests to the per-tab counter for tabID.
// Used both internally by ShouldBlock and by in-process backends (such as
// Electron) flushing batched blocked-request telemetry back to Go.
func (e *Engine) RecordBlocked(tabID string, count int) {
	if e == nil || tabID == "" || count <= 0 {
		return
	}
	delta := int64(count)
	if v, ok := e.tabCounts.Load(tabID); ok {
		v.(*atomic.Int64).Add(delta)
		return
	}
	counter := &atomic.Int64{}
	counter.Store(delta)
	if actual, loaded := e.tabCounts.LoadOrStore(tabID, counter); loaded {
		actual.(*atomic.Int64).Add(delta)
	}
}

// BlockedCount returns the total number of blocked requests recorded for tabID.
func (e *Engine) BlockedCount(tabID string) int {
	if e == nil || tabID == "" {
		return 0
	}
	if v, ok := e.tabCounts.Load(tabID); ok {
		return int(v.(*atomic.Int64).Load())
	}
	return 0
}

// ResetTab resets the blocked request counter for tabID to zero.
func (e *Engine) ResetTab(tabID string) {
	if e == nil || tabID == "" {
		return
	}
	if v, ok := e.tabCounts.Load(tabID); ok {
		v.(*atomic.Int64).Store(0)
	}
}

// RemoveTab deletes the blocked request counter state for tabID.
func (e *Engine) RemoveTab(tabID string) {
	if e == nil || tabID == "" {
		return
	}
	e.tabCounts.Delete(tabID)
}

// CosmeticCSS returns minimal CSS (`selector1, selector2 { display: none !important; }`)
// scoped to pageURL. Returns an empty string if ad blocking is disabled, pageURL
// is paused or non-web/loopback, or no cosmetic selectors apply.
func (e *Engine) CosmeticCSS(pageURL string) string {
	if e == nil || !e.enabled.Load() {
		return ""
	}
	pageHost := extractHostFast(pageURL)
	if pageHost == "" || isLoopbackHost(pageHost) {
		return ""
	}
	if al := e.allowlist.Load(); al != nil && al.matches(pageHost) {
		return ""
	}
	rs := e.rules.Load()
	if rs == nil || rs.cosmetic == nil {
		return ""
	}
	if rs.isDocumentExcepted(pageURL, pageHost) {
		return ""
	}
	return rs.cosmetic.cssForHost(pageHost)
}

// Stats returns a snapshot of the engine's state, rule counts, and allowlist.
func (e *Engine) Stats() EngineStats {
	if e == nil {
		return EngineStats{Allowlist: []string{}}
	}
	stats := EngineStats{
		Enabled:   e.enabled.Load(),
		Allowlist: e.Allowlist(),
	}
	if rs := e.rules.Load(); rs != nil {
		stats.RuleCount = rs.totalRules
		stats.DomainRuleCount = rs.domainRules
		stats.CosmeticRuleCount = rs.cosmeticRules
	}
	return stats
}

// CompiledRule is a JSON-serializable representation of a single compiled
// network blocking or exception rule preserving full matching fidelity for
// synchronous in-process evaluation in Electron.
type CompiledRule struct {
	Segments          []string `json:"segments,omitempty"`
	AnchorStart       bool     `json:"anchorStart,omitempty"`
	AnchorEnd         bool     `json:"anchorEnd,omitempty"`
	DomainAnchor      bool     `json:"domainAnchor,omitempty"`
	MatchRawAfterHost bool     `json:"matchRawAfterHost,omitempty"`
	MatchCase         bool     `json:"matchCase,omitempty"`
	Party             uint8    `json:"party,omitempty"`        // 0=any, 1=third-party, 2=first-party
	IncludeTypes      uint16   `json:"includeTypes,omitempty"` // resourceTypeMask bitmask
	ExcludeTypes      uint16   `json:"excludeTypes,omitempty"` // resourceTypeMask bitmask
	IncludeDomains    []string `json:"includeDomains,omitempty"`
	ExcludeDomains    []string `json:"excludeDomains,omitempty"`
}

// CompiledSnapshot is a deterministic, JSON-serializable snapshot of Engine's
// active state, allowlist, and compiled network rules for in-process evaluation.
type CompiledSnapshot struct {
	Version           uint64                    `json:"version"`
	Enabled           bool                      `json:"enabled"`
	Allowlist         []string                  `json:"allowlist"`
	PlainBlockDomains []string                  `json:"plainBlockDomains"`
	PlainAllowDomains []string                  `json:"plainAllowDomains"`
	OptBlockDomains   map[string][]CompiledRule `json:"optBlockDomains,omitempty"`
	OptAllowDomains   map[string][]CompiledRule `json:"optAllowDomains,omitempty"`
	DocAllowDomains   map[string][]CompiledRule `json:"docAllowDomains,omitempty"`
	DocAllowPatterns  []CompiledRule            `json:"docAllowPatterns,omitempty"`
	PatternBlock      []CompiledRule            `json:"patternBlock,omitempty"`
	PatternAllow      []CompiledRule            `json:"patternAllow,omitempty"`
}

// Snapshot returns a deterministic, JSON-serializable export of the engine's
// current enabled state, allowlist, generation version, and compiled network
// rules so an in-process matcher (such as Electron main) can evaluate requests
// synchronously with full parity.
func (e *Engine) Snapshot() CompiledSnapshot {
	snap := CompiledSnapshot{
		Allowlist:         []string{},
		PlainBlockDomains: []string{},
		PlainAllowDomains: []string{},
	}
	if e == nil {
		return snap
	}

	e.mu.Lock()
	snap.Version = e.version.Load()
	snap.Enabled = e.enabled.Load()
	al := e.allowlist.Load()
	rs := e.rules.Load()
	e.mu.Unlock()

	if al != nil && len(al.sorted) > 0 {
		snap.Allowlist = append([]string(nil), al.sorted...)
	}
	if rs == nil {
		return snap
	}

	snap.PlainBlockDomains = sortedMapKeys(rs.plainBlockDomains)
	snap.PlainAllowDomains = sortedMapKeys(rs.plainAllowDomains)
	snap.OptBlockDomains = exportCompiledDomainRules(rs.optBlockDomains)
	snap.OptAllowDomains = exportCompiledDomainRules(rs.optAllowDomains)
	snap.DocAllowDomains = exportCompiledDomainRules(rs.docAllowDomains)
	snap.DocAllowPatterns = exportCompiledRuleSlice(rs.docAllowPatterns.rules)
	snap.PatternBlock = exportCompiledRuleSlice(rs.patternBlock.rules)
	snap.PatternAllow = exportCompiledRuleSlice(rs.patternAllow.rules)
	return snap
}

func exportCompiledDomainRules(src map[string][]networkRule) map[string][]CompiledRule {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string][]CompiledRule, len(src))
	for domain, rules := range src {
		if len(rules) == 0 {
			continue
		}
		out[domain] = exportCompiledRuleSlice(rules)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func exportCompiledRuleSlice(rules []networkRule) []CompiledRule {
	if len(rules) == 0 {
		return nil
	}
	out := make([]CompiledRule, len(rules))
	for i, r := range rules {
		out[i] = toCompiledRule(r)
	}
	return out
}

func toCompiledRule(r networkRule) CompiledRule {
	var segs []string
	if len(r.segments) > 0 {
		segs = append([]string(nil), r.segments...)
	}
	var incDomains, excDomains []string
	if len(r.domains.include) > 0 {
		incDomains = append([]string(nil), r.domains.include...)
		sort.Strings(incDomains)
	}
	if len(r.domains.exclude) > 0 {
		excDomains = append([]string(nil), r.domains.exclude...)
		sort.Strings(excDomains)
	}
	return CompiledRule{
		Segments:          segs,
		AnchorStart:       r.anchorStart,
		AnchorEnd:         r.anchorEnd,
		DomainAnchor:      r.domainAnchor,
		MatchRawAfterHost: r.matchRawAfterHost,
		MatchCase:         r.matchCase,
		Party:             uint8(r.party),
		IncludeTypes:      uint16(r.includeTypes),
		ExcludeTypes:      uint16(r.excludeTypes),
		IncludeDomains:    incDomains,
		ExcludeDomains:    excDomains,
	}
}

// ContentBlockerParty specifies first-party vs third-party load matching for
// exported content-blocker rules.
type ContentBlockerParty string

const (
	ContentBlockerPartyAny   ContentBlockerParty = ""
	ContentBlockerPartyFirst ContentBlockerParty = "first-party"
	ContentBlockerPartyThird ContentBlockerParty = "third-party"
)

// ContentBlockerRule represents a structured network block or exception rule
// exported from Engine for native content-blocker compilation (e.g., WebKit
// WKContentRuleList).
type ContentBlockerRule struct {
	Domain        string              `json:"domain,omitempty"`
	Segments      []string            `json:"segments,omitempty"`
	AnchorStart   bool                `json:"anchorStart,omitempty"`
	AnchorEnd     bool                `json:"anchorEnd,omitempty"`
	DomainAnchor  bool                `json:"domainAnchor,omitempty"`
	MatchCase     bool                `json:"matchCase,omitempty"`
	Party         ContentBlockerParty `json:"party,omitempty"`
	ResourceTypes []string            `json:"resourceTypes,omitempty"`
	IfDomains     []string            `json:"ifDomains,omitempty"`
	UnlessDomains []string            `json:"unlessDomains,omitempty"`
	IsException   bool                `json:"isException,omitempty"`
}

// ContentBlockerSnapshot is a deterministic, sorted, read-only export of
// Engine's network block/exception rules and user allowlist domains.
type ContentBlockerSnapshot struct {
	Enabled           bool                 `json:"enabled"`
	Allowlist         []string             `json:"allowlist"`
	PlainBlockDomains []string             `json:"plainBlockDomains"`
	PlainAllowDomains []string             `json:"plainAllowDomains"`
	BlockRules        []ContentBlockerRule `json:"blockRules"`
	AllowRules        []ContentBlockerRule `json:"allowRules"`
	DocAllowDomains   []string             `json:"docAllowDomains,omitempty"`
}

// SnapshotForContentBlocker returns a deterministic, read-only snapshot of
// active network block rules, exception rules, and user allowlist domains so
// native content blockers (such as macOS WebKit WKContentRuleList) can compile
// them without duplicating filter-list parsing.
func (e *Engine) SnapshotForContentBlocker() ContentBlockerSnapshot {
	snap := ContentBlockerSnapshot{
		Allowlist:         []string{},
		PlainBlockDomains: []string{},
		PlainAllowDomains: []string{},
		BlockRules:        []ContentBlockerRule{},
		AllowRules:        []ContentBlockerRule{},
	}
	if e == nil {
		return snap
	}
	snap.Enabled = e.enabled.Load()
	snap.Allowlist = e.Allowlist()

	rs := e.rules.Load()
	if rs == nil {
		return snap
	}

	snap.PlainBlockDomains = sortedMapKeys(rs.plainBlockDomains)
	snap.PlainAllowDomains = sortedMapKeys(rs.plainAllowDomains)

	if len(rs.docAllowDomains) > 0 {
		docDomains := make([]string, 0, len(rs.docAllowDomains))
		for d := range rs.docAllowDomains {
			docDomains = append(docDomains, d)
		}
		sort.Strings(docDomains)
		snap.DocAllowDomains = docDomains
	}

	snap.BlockRules = exportNetworkRules(rs.optBlockDomains, rs.patternBlock.rules, false)
	snap.AllowRules = exportNetworkRules(rs.optAllowDomains, rs.patternAllow.rules, true)
	return snap
}

func sortedMapKeys(m map[string]struct{}) []string {
	if len(m) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func exportNetworkRules(optByDomain map[string][]networkRule, patterns []networkRule, isException bool) []ContentBlockerRule {
	total := len(patterns)
	for _, list := range optByDomain {
		total += len(list)
	}
	if total == 0 {
		return []ContentBlockerRule{}
	}
	out := make([]ContentBlockerRule, 0, total)

	if len(optByDomain) > 0 {
		domains := make([]string, 0, len(optByDomain))
		for d := range optByDomain {
			domains = append(domains, d)
		}
		sort.Strings(domains)
		for _, d := range domains {
			for _, r := range optByDomain[d] {
				out = append(out, toContentBlockerRule(d, r, isException))
			}
		}
	}
	for _, r := range patterns {
		out = append(out, toContentBlockerRule("", r, isException))
	}
	return out
}

func toContentBlockerRule(domain string, r networkRule, isException bool) ContentBlockerRule {
	var party ContentBlockerParty
	switch r.party {
	case partyFirst:
		party = ContentBlockerPartyFirst
	case partyThird:
		party = ContentBlockerPartyThird
	}

	var segs []string
	if len(r.segments) > 0 {
		segs = append([]string(nil), r.segments...)
	}
	var ifDomains, unlessDomains []string
	if len(r.domains.include) > 0 {
		ifDomains = append([]string(nil), r.domains.include...)
		sort.Strings(ifDomains)
	}
	if len(r.domains.exclude) > 0 {
		unlessDomains = append([]string(nil), r.domains.exclude...)
		sort.Strings(unlessDomains)
	}

	return ContentBlockerRule{
		Domain:        domain,
		Segments:      segs,
		AnchorStart:   r.anchorStart,
		AnchorEnd:     r.anchorEnd,
		DomainAnchor:  r.domainAnchor,
		MatchCase:     r.matchCase,
		Party:         party,
		ResourceTypes: exportResourceTypes(r.includeTypes, r.excludeTypes),
		IfDomains:     ifDomains,
		UnlessDomains: unlessDomains,
		IsException:   isException,
	}
}

func exportResourceTypes(include, exclude resourceTypeMask) []string {
	if include == 0 && exclude == 0 {
		return nil
	}
	effective := include
	if effective == 0 {
		effective = resAllSubresources
	}
	effective &^= exclude
	effective &^= resDocument
	if effective == 0 || effective == resAllSubresources {
		return nil
	}

	type mapping struct {
		mask resourceTypeMask
		name string
	}
	mappings := []mapping{
		{resScript, "script"},
		{resImage, "image"},
		{resStylesheet, "style-sheet"},
		{resSubdocument, "document"},
		{resMedia, "media"},
		{resFont, "font"},
		{resPing, "ping"},
		{resXHR | resWebSocket | resObject | resOther, "raw"},
	}
	var out []string
	for _, m := range mappings {
		if (effective & m.mask) != 0 {
			out = append(out, m.name)
		}
	}
	return out
}

// LoadFromDir loads all regular top-level *.txt filter files safely from dir
// using os.Root confinement (rejecting symlinks, traversal, and oversized files),
// merges them with Edzet's built-in defaults, and atomically swaps the compiled
// rule table.
func (e *Engine) LoadFromDir(dir string) error {
	return e.loadFromDirWithLimits(dir, maxFilterFiles, maxFilterFileBytes, maxTotalFilterBytes)
}

func (e *Engine) loadFromDirWithLimits(dir string, maxFiles int, maxFileBytes, maxTotalBytes int64) error {
	if e == nil {
		return errors.New("adblock: nil engine")
	}
	if strings.TrimSpace(dir) == "" {
		return errors.New("adblock: empty filter directory")
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()

	dirFile, err := root.Open(".")
	if err != nil {
		return err
	}
	entries, err := dirFile.ReadDir(-1)
	_ = dirFile.Close()
	if err != nil {
		return err
	}

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(strings.ToLower(name), ".txt") {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)

	b := newRuleBuilder()
	b.parseString(defaultFilterList)

	var totalRead int64
	loadedFiles := 0
	for _, name := range names {
		if loadedFiles >= maxFiles {
			break
		}
		info, err := root.Lstat(name)
		if err != nil {
			continue
		}
		// Reject symlinks, directories, FIFOs, devices, and oversized files.
		if !info.Mode().IsRegular() {
			continue
		}
		if info.Size() > maxFileBytes {
			continue
		}
		if totalRead+info.Size() > maxTotalBytes {
			continue
		}

		f, err := root.Open(name)
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
		_ = f.Close()
		if err != nil || int64(len(data)) > maxFileBytes {
			continue
		}
		if totalRead+int64(len(data)) > maxTotalBytes {
			continue
		}
		totalRead += int64(len(data))
		loadedFiles++

		if err := b.parseReader(bytes.NewReader(data)); err != nil {
			continue
		}
	}

	compiled := b.build()
	e.mu.Lock()
	e.rules.Store(compiled)
	e.version.Add(1)
	e.mu.Unlock()
	e.notifyChanged()
	return nil
}

// LoadRules compiles raw filter lists (merged after built-in defaults) and
// atomically replaces the engine's compiled rule set.
func (e *Engine) LoadRules(rawLists ...string) {
	if e == nil {
		return
	}
	b := newRuleBuilder()
	b.parseString(defaultFilterList)
	for _, raw := range rawLists {
		b.parseString(raw)
	}
	compiled := b.build()
	e.mu.Lock()
	e.rules.Store(compiled)
	e.version.Add(1)
	e.mu.Unlock()
	e.notifyChanged()
}

// loadOnlyCustomRules replaces the engine's rule set with only the provided
// filter lists (without built-in defaults). Used for deterministic unit tests.
func (e *Engine) loadOnlyCustomRules(rawLists ...string) {
	b := newRuleBuilder()
	for _, raw := range rawLists {
		b.parseString(raw)
	}
	compiled := b.build()
	e.mu.Lock()
	e.rules.Store(compiled)
	e.version.Add(1)
	e.mu.Unlock()
	e.notifyChanged()
}

// NormalizeHost extracts and normalizes a hostname from a full URL or bare host
// string to lowercase ASCII without port or trailing dot. Returns "" for empty,
// invalid, or non-host URLs (such as about:blank, data:, or file:///...).
func NormalizeHost(rawURLOrHost string) string {
	s := strings.TrimSpace(rawURLOrHost)
	if s == "" {
		return ""
	}
	for i := 0; i < len(s); i++ {
		if s[i] <= 0x20 || s[i] == 0x7f || s[i] == '\\' {
			return ""
		}
	}

	var authority string
	if idx := strings.Index(s, "://"); idx >= 0 {
		scheme := s[:idx]
		if scheme == "" || !isValidScheme(scheme) {
			return ""
		}
		// file:///path has empty authority; non-web schemes with no host return "".
		if strings.EqualFold(scheme, "file") ||
			strings.EqualFold(scheme, "data") ||
			strings.EqualFold(scheme, "about") ||
			strings.EqualFold(scheme, "javascript") ||
			strings.EqualFold(scheme, "blob") {
			return ""
		}
		rest := s[idx+3:]
		authority = cutAuthority(rest)
	} else if strings.HasPrefix(s, "//") {
		authority = cutAuthority(s[2:])
	} else {
		// Handle bare IPv6 (e.g., "::1" or "[::1]:8080") vs scheme:opaque (e.g., "about:blank")
		// vs bare host/path/port (e.g., "Example.com:8080/path").
		if s[0] == '[' {
			authority = cutAuthority(s)
		} else if colon := strings.IndexByte(s, ':'); colon >= 0 {
			// Multiple colons without brackets => check bare IPv6 literal.
			if strings.IndexByte(s[colon+1:], ':') >= 0 {
				if addr, err := netip.ParseAddr(s); err == nil {
					return strings.ToLower(addr.String())
				}
				return ""
			}
			// Single colon: either host:port[/...] or scheme:opaque (about:blank, data:...).
			afterColon := s[colon+1:]
			portEnd := len(afterColon)
			for i := 0; i < len(afterColon); i++ {
				if afterColon[i] == '/' || afterColon[i] == '?' || afterColon[i] == '#' {
					portEnd = i
					break
				}
			}
			portPart := afterColon[:portEnd]
			if !isAllDigits(portPart) {
				// Not a numeric port => non-hierarchical scheme like about:blank or data:...
				return ""
			}
			authority = cutAuthority(s)
		} else {
			authority = cutAuthority(s)
		}
	}

	if authority == "" {
		return ""
	}
	if at := strings.LastIndexByte(authority, '@'); at >= 0 {
		authority = authority[at+1:]
	}
	if authority == "" {
		return ""
	}

	var host string
	if authority[0] == '[' {
		closeIdx := strings.IndexByte(authority, ']')
		if closeIdx <= 1 {
			return ""
		}
		host = authority[1:closeIdx]
		if addr, err := netip.ParseAddr(host); err == nil {
			return strings.ToLower(addr.String())
		}
		return ""
	}

	if colon := strings.LastIndexByte(authority, ':'); colon >= 0 {
		port := authority[colon+1:]
		if !isAllDigits(port) {
			return ""
		}
		host = authority[:colon]
	} else {
		host = authority
	}

	host = strings.TrimRight(host, ".")
	if host == "" {
		return ""
	}
	if !isLowerASCII(host) {
		host = strings.ToLower(host)
	}
	// Validate characters for hostnames / IPv4 addresses.
	for i := 0; i < len(host); i++ {
		b := host[i]
		if !isAlphaNum(b) && b != '-' && b != '.' && b != '_' {
			return ""
		}
	}
	if host[0] == '.' || strings.Contains(host, "..") {
		return ""
	}
	return host
}

func cutAuthority(s string) string {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '/', '?', '#':
			return s[:i]
		}
	}
	return s
}

func isValidScheme(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		b := s[i]
		if i == 0 {
			if !((b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')) {
				return false
			}
			continue
		}
		if !isAlphaNum(b) && b != '+' && b != '-' && b != '.' {
			return false
		}
	}
	return true
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isLowerASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			return false
		}
	}
	return true
}

// parseRequestURLFast extracts host and path slices from an HTTP(S)/WS(S) URL
// with zero heap allocations for normal lowercase URLs. Returns ok=false for
// non-network schemes (about:, data:, file:, blob:, javascript:, etc.) and
// loopback destinations.
func parseRequestURLFast(raw string) (host, hostAndRest, afterHostRaw, pathAndQuery string, ok bool) {
	if len(raw) < 7 {
		return "", "", "", "", false
	}
	// Find "://" within the first 8 bytes (http, https, ws, wss).
	schemeEnd := -1
	limit := len(raw) - 2
	if limit > 8 {
		limit = 8
	}
	for i := 0; i < limit; i++ {
		if raw[i] == ':' && raw[i+1] == '/' && raw[i+2] == '/' {
			schemeEnd = i
			break
		}
	}
	if schemeEnd < 2 {
		return "", "", "", "", false
	}
	if !isWebScheme(raw[:schemeEnd]) {
		return "", "", "", "", false
	}

	hostAndRest = raw[schemeEnd+3:]
	authEnd := len(hostAndRest)
	for i := 0; i < len(hostAndRest); i++ {
		switch hostAndRest[i] {
		case '/', '?', '#':
			authEnd = i
			i = len(hostAndRest)
		}
	}
	if authEnd == 0 {
		return "", "", "", "", false
	}

	auth := hostAndRest[:authEnd]
	hostStart := 0
	if at := strings.LastIndexByte(auth, '@'); at >= 0 {
		hostStart = at + 1
		auth = auth[hostStart:]
		hostAndRest = hostAndRest[hostStart:]
		authEnd -= hostStart
	}
	if authEnd == 0 {
		return "", "", "", "", false
	}

	var rawHost string
	var rawHostEnd int
	if auth[0] == '[' {
		closeIdx := strings.IndexByte(auth, ']')
		if closeIdx <= 1 {
			return "", "", "", "", false
		}
		rawHost = auth[1:closeIdx]
		rawHostEnd = closeIdx + 1
	} else if colon := strings.LastIndexByte(auth, ':'); colon >= 0 {
		rawHost = auth[:colon]
		rawHostEnd = colon
	} else {
		rawHost = auth
		rawHostEnd = authEnd
	}

	for len(rawHost) > 0 && rawHost[len(rawHost)-1] == '.' {
		rawHost = rawHost[:len(rawHost)-1]
	}
	if rawHost == "" {
		return "", "", "", "", false
	}

	host = rawHost
	if !isLowerASCII(host) {
		host = strings.ToLower(host)
	}
	if isLoopbackHost(host) {
		return "", "", "", "", false
	}

	afterHostRaw = hostAndRest[rawHostEnd:]
	pathAndQuery = hostAndRest[authEnd:]
	return host, hostAndRest, afterHostRaw, pathAndQuery, true
}

// extractHostFast extracts the lowercase host (without port) from a page URL
// with zero heap allocations on normal lowercase HTTP(S) URLs.
func extractHostFast(raw string) string {
	if raw == "" {
		return ""
	}
	// Fast path for standard http(s):// URLs.
	schemeEnd := -1
	limit := len(raw) - 2
	if limit > 16 {
		limit = 16
	}
	for i := 0; i < limit; i++ {
		if raw[i] == ':' && raw[i+1] == '/' && raw[i+2] == '/' {
			schemeEnd = i
			break
		}
	}
	if schemeEnd > 0 {
		scheme := raw[:schemeEnd]
		if !isWebScheme(scheme) {
			return ""
		}
		rest := raw[schemeEnd+3:]
		authEnd := len(rest)
		for i := 0; i < len(rest); i++ {
			switch rest[i] {
			case '/', '?', '#':
				authEnd = i
				i = len(rest)
			}
		}
		if authEnd == 0 {
			return ""
		}
		auth := rest[:authEnd]
		if at := strings.LastIndexByte(auth, '@'); at >= 0 {
			auth = auth[at+1:]
		}
		if auth == "" {
			return ""
		}
		var host string
		if auth[0] == '[' {
			closeIdx := strings.IndexByte(auth, ']')
			if closeIdx <= 1 {
				return ""
			}
			host = auth[1:closeIdx]
		} else if colon := strings.LastIndexByte(auth, ':'); colon >= 0 {
			host = auth[:colon]
		} else {
			host = auth
		}
		for len(host) > 0 && host[len(host)-1] == '.' {
			host = host[:len(host)-1]
		}
		if host == "" {
			return ""
		}
		if !isLowerASCII(host) {
			host = strings.ToLower(host)
		}
		return host
	}
	return NormalizeHost(raw)
}

func isWebScheme(s string) bool {
	switch len(s) {
	case 2:
		return (s[0] == 'w' || s[0] == 'W') && (s[1] == 's' || s[1] == 'S')
	case 3:
		return (s[0] == 'w' || s[0] == 'W') && (s[1] == 's' || s[1] == 'S') && (s[2] == 's' || s[2] == 'S')
	case 4:
		return (s[0] == 'h' || s[0] == 'H') &&
			(s[1] == 't' || s[1] == 'T') &&
			(s[2] == 't' || s[2] == 'T') &&
			(s[3] == 'p' || s[3] == 'P')
	case 5:
		return (s[0] == 'h' || s[0] == 'H') &&
			(s[1] == 't' || s[1] == 'T') &&
			(s[2] == 't' || s[2] == 'T') &&
			(s[3] == 'p' || s[3] == 'P') &&
			(s[4] == 's' || s[4] == 'S')
	default:
		return false
	}
}

func isLoopbackHost(host string) bool {
	if host == "" {
		return false
	}
	if host == "localhost" || host == "::1" || host == "0.0.0.0" || host == "::" {
		return true
	}
	if strings.HasSuffix(host, ".localhost") {
		return true
	}
	if strings.HasPrefix(host, "127.") || strings.IndexByte(host, ':') >= 0 {
		if addr, err := netip.ParseAddr(host); err == nil {
			return addr.IsLoopback() || addr.IsUnspecified()
		}
	}
	return false
}

// walkHostSuffixes invokes fn with host and each parent domain suffix
// (e.g., "a.b.example.com" -> "a.b.example.com", "b.example.com", "example.com")
// without heap allocations. Stops early if fn returns false.
func walkHostSuffixes(host string, fn func(suffix string) bool) {
	if host == "" {
		return
	}
	cur := host
	for {
		if !fn(cur) {
			return
		}
		dot := strings.IndexByte(cur, '.')
		if dot < 0 {
			return
		}
		cur = cur[dot+1:]
		if cur == "" {
			return
		}
	}
}

type matchContext struct {
	reqHost  string
	pageHost string
	computed bool
	third    bool
}

func (c *matchContext) isThirdParty() bool {
	if c.computed {
		return c.third
	}
	c.computed = true
	if c.pageHost == "" || c.reqHost == "" || c.reqHost == c.pageHost {
		c.third = false
		return false
	}
	c.third = registrableDomain(c.reqHost) != registrableDomain(c.pageHost)
	return c.third
}

func registrableDomain(host string) string {
	// Skip publicsuffix lookup for IP literals.
	if len(host) > 0 && ((host[0] >= '0' && host[0] <= '9') || strings.IndexByte(host, ':') >= 0) {
		if _, err := netip.ParseAddr(host); err == nil {
			return host
		}
	}
	if etld, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil && etld != "" {
		return etld
	}
	return host
}

func normalizeResourceType(rt string) (resourceTypeMask, bool) {
	if rt == "" {
		return resOther, false
	}
	// Fast lowercase copy into stack buffer (zero heap allocations).
	var buf [40]byte
	n := 0
	for i := 0; i < len(rt); i++ {
		b := rt[i]
		if b == ' ' || b == '\t' {
			continue
		}
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		if n >= len(buf) {
			return resOther, false
		}
		buf[n] = b
		n++
	}
	s := string(buf[:n])
	if strings.HasPrefix(s, "rt_") {
		s = s[3:]
	}
	switch s {
	case "main_frame", "document", "navigation_preload_main_frame":
		return resDocument, true
	case "sub_frame", "subdocument", "frame", "iframe", "navigation_preload_sub_frame":
		return resSubdocument, false
	case "script", "worker", "shared_worker", "service_worker":
		return resScript, false
	case "image", "img", "favicon":
		return resImage, false
	case "stylesheet", "css":
		return resStylesheet, false
	case "xmlhttprequest", "xhr", "fetch":
		return resXHR, false
	case "ping", "beacon", "csp_report":
		return resPing, false
	case "media":
		return resMedia, false
	case "font", "font_resource":
		return resFont, false
	case "object", "plugin_resource", "object_subrequest":
		return resObject, false
	case "websocket", "ws", "wss":
		return resWebSocket, false
	default:
		return resOther, false
	}
}
