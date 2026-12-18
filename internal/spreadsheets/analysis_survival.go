package spreadsheets

import (
	stdcmp "cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	kmMaxN            = 50_000
	kmMaxStrata       = 20
	kmMaxRiskRows     = 128
	kmMaxCensorMarks  = 128
	coxMaxN           = 20_000
	coxMaxP           = 16
	coxMaxIter        = 50
)

// SurvivalOptions configures method: "survival" (Kaplan-Meier or Cox PH).
type SurvivalOptions struct {
	Task       string  `json:"task" yaml:"task"`
	Time       string  `json:"time" yaml:"time"`
	Event      string  `json:"event" yaml:"event"`
	TimeOrigin string  `json:"timeOrigin,omitempty" yaml:"timeOrigin,omitempty"`
	Ties       string  `json:"ties,omitempty" yaml:"ties,omitempty"`
	Alpha      float64 `json:"alpha,omitempty" yaml:"alpha,omitempty"`
}

// SurvivalResult holds Kaplan-Meier or Cox PH output attached to AnalysisRow.Survival.
type SurvivalResult struct {
	Task         string               `json:"task"`
	TimeField    string               `json:"timeField"`
	EventField   string               `json:"eventField"`
	TimeOrigin   string               `json:"timeOrigin"`
	Ties         string               `json:"ties,omitempty"`
	Alpha        float64              `json:"alpha"`
	Observations int                  `json:"observations"`
	Events       int                  `json:"events"`
	Censored     int                  `json:"censored"`
	Strata       []KaplanMeierStratum `json:"strata,omitempty"`
	LogRank      *LogRankResult       `json:"logRank,omitempty"`
	Cox          *CoxResult           `json:"cox,omitempty"`
	Warnings     []string             `json:"warnings,omitempty"`
}

type SurvivalRiskRow struct {
	Time     float64  `json:"time"`
	AtRisk   int      `json:"atRisk"`
	Events   int      `json:"events"`
	Censored int      `json:"censored"`
	Survival float64  `json:"survival"`
	SE       float64  `json:"se"`
	CILower  *float64 `json:"ciLower,omitempty"`
	CIUpper  *float64 `json:"ciUpper,omitempty"`
}

type SurvivalCensorMark struct {
	Time     float64 `json:"time"`
	Count    int     `json:"count"`
	Survival float64 `json:"survival"`
}

type KaplanMeierStratum struct {
	Stratum          string               `json:"stratum"`
	Observations     int                  `json:"observations"`
	Events           int                  `json:"events"`
	Censored         int                  `json:"censored"`
	Median           *float64             `json:"median,omitempty"`
	MedianLower      *float64             `json:"medianLower,omitempty"`
	MedianUpper      *float64             `json:"medianUpper,omitempty"`
	RiskTableTotal   int                  `json:"riskTableTotal"`
	RiskTableSampled bool                 `json:"riskTableSampled,omitempty"`
	RiskTable        []SurvivalRiskRow    `json:"riskTable"`
	CensorMarks      []SurvivalCensorMark `json:"censorMarks,omitempty"`
}

type LogRankResult struct {
	ChiSquare float64            `json:"chiSquare"`
	DF        int                `json:"df"`
	PValue    float64            `json:"pValue"`
	LogP      float64            `json:"logP"`
	Observed  map[string]float64 `json:"observed"`
	Expected  map[string]float64 `json:"expected"`
}

type CoxTerm struct {
	Term        string  `json:"term"`
	Coef        float64 `json:"coef"`
	HazardRatio float64 `json:"hazardRatio"`
	SE          float64 `json:"se"`
	WaldZ       float64 `json:"waldZ"`
	PValue      float64 `json:"pValue"`
	LogP        float64 `json:"logP"`
	HRLower     float64 `json:"hrLower"`
	HRUpper     float64 `json:"hrUpper"`
}

type SchoenfeldTerm struct {
	Term      string  `json:"term"`
	Rho       float64 `json:"rho"`
	ChiSquare float64 `json:"chiSquare"`
	DF        int     `json:"df"`
	PValue    float64 `json:"pValue"`
	LogP      float64 `json:"logP"`
	Violated  bool    `json:"violated,omitempty"`
}

type SchoenfeldDiagnostic struct {
	Transform string           `json:"transform"`
	Terms     []SchoenfeldTerm `json:"terms"`
	GlobalChi float64          `json:"globalChiSquare"`
	GlobalDF  int              `json:"globalDF"`
	GlobalP   float64          `json:"globalPValue"`
	GlobalLogP float64         `json:"globalLogP"`
	Violated  bool             `json:"violated,omitempty"`
}

type CoxResult struct {
	Terms       []CoxTerm             `json:"terms"`
	LogLik      float64               `json:"logLik"`
	NullLogLik  float64               `json:"nullLogLik"`
	LRStat      float64               `json:"lrStat"`
	LRDF        int                   `json:"lrDF"`
	LRPValue    float64               `json:"lrPValue"`
	LRLogP      float64               `json:"lrLogP"`
	Concordance float64               `json:"concordance"`
	Iterations  int                   `json:"iterations"`
	Schoenfeld  *SchoenfeldDiagnostic `json:"schoenfeld,omitempty"`
}

func normalizeSurvival(s *AnalysisSpec) error {
	if s.Survival == nil {
		return errors.New("survival analysis requires survival options")
	}
	if s.Weight != "" {
		return errors.New("survival analysis does not accept frequency weights")
	}
	opt := *s.Survival
	if opt.Time == "" || opt.Event == "" {
		return errors.New("survival analysis requires explicit time and event column letters")
	}
	if opt.Time == opt.Event {
		return errors.New("survival time and event must be distinct columns")
	}
	if opt.Alpha == 0 {
		opt.Alpha = 0.05
	}
	if !(opt.Alpha > 0 && opt.Alpha < 1) || math.IsNaN(opt.Alpha) {
		return errors.New("survival.alpha must be strictly between 0 and 1")
	}
	if opt.TimeOrigin != "" && (!utf8.ValidString(opt.TimeOrigin) || len(opt.TimeOrigin) > 256) {
		return errors.New("survival.timeOrigin must be valid UTF-8 up to 256 bytes")
	}
	switch opt.Task {
	case "kaplan_meier":
		if len(s.Groups) > 1 {
			return errors.New("kaplan_meier accepts at most one stratification group column")
		}
		if len(s.Values) != 0 && !(len(s.Values) == 2 && s.Values[0] == opt.Time && s.Values[1] == opt.Event) {
			return errors.New("kaplan_meier uses survival.time, survival.event and optional groups; leave values empty or [time, event]")
		}
		if opt.Ties != "" {
			return errors.New("survival.ties is only applicable to cox regression")
		}
	case "cox":
		if len(s.Groups) > 0 {
			return errors.New("cox regression does not accept stratification groups; include covariates in values")
		}
		if len(s.Values) < 1 || len(s.Values) > coxMaxP {
			return fmt.Errorf("cox regression requires 1–%d numeric covariate columns in values", coxMaxP)
		}
		if slices.Contains(s.Values, opt.Time) || slices.Contains(s.Values, opt.Event) {
			return errors.New("cox covariates must be distinct from time and event columns")
		}
		if opt.Ties == "" {
			opt.Ties = "efron"
		}
		if opt.Ties != "efron" && opt.Ties != "breslow" {
			return errors.New("survival.ties must be efron or breslow")
		}
	default:
		return errors.New("survival.task must be kaplan_meier or cox")
	}
	s.Survival = &opt
	return nil
}

func analyzeSurvival(ctx context.Context, s AnalysisSpec, d *analysisData) ([]AnalysisRow, []string, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err := normalizeSurvival(&s); err != nil {
		return nil, nil, err
	}
	switch s.Survival.Task {
	case "kaplan_meier":
		return analyzeKaplanMeier(ctx, s, d)
	case "cox":
		return analyzeCox(ctx, s, d)
	default:
		return nil, nil, fmt.Errorf("unsupported survival task %q", s.Survival.Task)
	}
}

// parseSurvivalTimeEvent validates time (nonnegative finite) and event (strict binary 0 or 1).
// Returns (time, event, included, err). Empty cells are treated as missing (included=false);
// non-empty invalid codings (e.g. negative time, event=2, event="yes") return an actionable error.
func parseSurvivalTimeEvent(timeCol, eventCol string, row int, tv, ev Value) (float64, int, bool, error) {
	if tv.Kind == KindEmpty || ev.Kind == KindEmpty {
		return 0, 0, false, nil
	}
	if !statsNumber(tv) || tv.Num < 0 {
		return 0, 0, false, fmt.Errorf("%s%d: survival time must be a finite nonnegative number", timeCol, row)
	}
	if !statsNumber(ev) || (ev.Num != 0 && ev.Num != 1) {
		return 0, 0, false, fmt.Errorf("%s%d: survival event coding must be strictly 0 (censored) or 1 (event)", eventCol, row)
	}
	return tv.Num, int(ev.Num), true, nil
}

type kmObs struct {
	time  float64
	event int
	row   int
}

// ---------- 2A. Kaplan-Meier + Risk Table + Mantel-Haenszel Log-Rank ----------

func analyzeKaplanMeier(ctx context.Context, s AnalysisSpec, d *analysisData) ([]AnalysisRow, []string, error) {
	opt := s.Survival
	timeCol, eventCol := opt.Time, opt.Event
	if len(d.fields[timeCol]) != d.rows || len(d.fields[eventCol]) != d.rows {
		return nil, nil, errors.New("survival time or event field does not span the source")
	}
	groupCol := ""
	if len(s.Groups) == 1 {
		groupCol = s.Groups[0]
		if len(d.fields[groupCol]) != d.rows {
			return nil, nil, fmt.Errorf("survival group field %s does not span the source", groupCol)
		}
	}

	type stratumBucket struct {
		label string
		obs   []kmObs
		rows  []int
	}
	buckets := make([]*stratumBucket, 0, 4)
	byLabel := map[string]*stratumBucket{}

	totalN := 0
	totalEvents := 0
	for i := range d.rows {
		if i%256 == 0 && ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		row := d.firstRow + i
		tVal, eVal, ok, err := parseSurvivalTimeEvent(timeCol, eventCol, row, d.fields[timeCol][i], d.fields[eventCol][i])
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			continue
		}
		key := "all"
		display := "all"
		if groupCol != "" {
			gv := d.fields[groupCol][i]
			cat := statsCategory(gv)
			if cat == nil {
				continue
			}
			key = *cat
			display = gv.String()
		}
		totalN++
		if totalN > kmMaxN {
			return nil, nil, fmt.Errorf("kaplan_meier supports at most %d complete observations", kmMaxN)
		}
		totalEvents += eVal
		b := byLabel[key]
		if b == nil {
			if len(buckets) >= kmMaxStrata {
				return nil, nil, fmt.Errorf("kaplan_meier supports at most %d strata", kmMaxStrata)
			}
			b = &stratumBucket{label: display}
			byLabel[key] = b
			buckets = append(buckets, b)
		}
		b.obs = append(b.obs, kmObs{time: tVal, event: eVal, row: row})
		b.rows = append(b.rows, row)
	}
	if len(buckets) > 1 {
		displayCount := make(map[string]int, len(buckets))
		for _, b := range buckets {
			displayCount[b.label]++
		}
		for key, b := range byLabel {
			if displayCount[b.label] > 1 {
				b.label = key
			}
		}
	}
	if totalN == 0 {
		return nil, nil, errors.New("no complete survival observations")
	}
	wsBytes := int64(totalN)*64 + 65536
	release, err := reserveSpecialistWorkspace(wsBytes)
	if err != nil {
		return nil, nil, err
	}
	defer release()

	var warnings []string
	origin := strings.TrimSpace(opt.TimeOrigin)
	if origin == "" {
		origin = "t = 0 (origin as recorded in time column)"
		warnings = append(warnings, "Time origin was not explicitly specified; assuming t = 0 as recorded in the time column.")
	}
	if totalEvents == 0 {
		warnings = append(warnings, "No events observed (all observations are right-censored); survival remains 1.0 across follow-up.")
	}

	zCrit := normQuantile(1.0 - opt.Alpha/2.0)
	strata := make([]KaplanMeierStratum, len(buckets))
	for g, b := range buckets {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		st, sampled := computeKMStratum(b.label, b.obs, zCrit)
		if sampled {
			warnings = append(warnings, fmt.Sprintf("Risk table for stratum %q displays %d of %d distinct time points; median and log-rank use all observations.", b.label, len(st.RiskTable), st.RiskTableTotal))
		}
		strata[g] = st
	}

	var logRank *LogRankResult
	if len(buckets) >= 2 {
		obsByStratum := make([][]kmObs, len(buckets))
		labels := make([]string, len(buckets))
		for g, b := range buckets {
			obsByStratum[g] = b.obs
			labels[g] = b.label
		}
		lr, lrWarn, err := computeLogRank(ctx, labels, obsByStratum)
		if err != nil {
			return nil, nil, err
		}
		logRank = lr
		if lrWarn != "" {
			warnings = append(warnings, lrWarn)
		}
	}

	res := &SurvivalResult{
		Task:         "kaplan_meier",
		TimeField:    timeCol,
		EventField:   eventCol,
		TimeOrigin:   origin,
		Alpha:        opt.Alpha,
		Observations: totalN,
		Events:       totalEvents,
		Censored:     totalN - totalEvents,
		Strata:       strata,
		LogRank:      logRank,
		Warnings:     slices.Clone(warnings),
	}

	missing := d.rows - totalN
	out := make([]AnalysisRow, len(strata))
	for g, st := range strata {
		row := AnalysisRow{
			Field:      timeCol,
			Other:      eventCol,
			Metric:     "medianSurvival",
			Estimate:   st.Median,
			Count:      st.Observations,
			Missing:    missing,
			Status:     "ok",
			sourceRows: buckets[g].rows,
		}
		if st.Median == nil {
			row.Status = "notReached"
		}
		if groupCol != "" {
			row.Group = []string{st.Stratum}
		}
		if g == 0 {
			row.Survival = res
		}
		out[g] = row
	}
	return out, warnings, nil
}

func computeKMStratum(label string, obs []kmObs, zCrit float64) (KaplanMeierStratum, bool) {
	sorted := slices.Clone(obs)
	slices.SortStableFunc(sorted, func(a, b kmObs) int {
		if c := stdcmp.Compare(a.time, b.time); c != 0 {
			return c
		}
		return stdcmp.Compare(a.row, b.row)
	})
	n := len(sorted)
	atRisk := n
	surv := 1.0
	var greenwood statsSum
	eventsTotal := 0

	var fullTable []SurvivalRiskRow
	var censorMarks []SurvivalCensorMark

	for i := 0; i < n; {
		t := sorted[i].time
		dCount := 0
		cCount := 0
		j := i
		for j < n && sorted[j].time == t {
			if sorted[j].event == 1 {
				dCount++
			} else {
				cCount++
			}
			j++
		}
		eventsTotal += dCount
		if dCount > 0 {
			surv *= float64(atRisk-dCount) / float64(atRisk)
			if atRisk > dCount {
				greenwood.add(float64(dCount) / (float64(atRisk) * float64(atRisk-dCount)))
			}
		}
		se, lo, hi := kmLogLogCI(surv, greenwood.total(), zCrit)
		fullTable = append(fullTable, SurvivalRiskRow{
			Time:     t,
			AtRisk:   atRisk,
			Events:   dCount,
			Censored: cCount,
			Survival: surv,
			SE:       se,
			CILower:  lo,
			CIUpper:  hi,
		})
		if cCount > 0 {
			censorMarks = append(censorMarks, SurvivalCensorMark{
				Time:     t,
				Count:    cCount,
				Survival: surv,
			})
		}
		atRisk -= dCount + cCount
		i = j
	}

	med := kmQuantile50(fullTable, func(r SurvivalRiskRow) (float64, bool) { return r.Survival, true })
	medLo := kmQuantile50(fullTable, func(r SurvivalRiskRow) (float64, bool) {
		if r.CILower == nil {
			return 0, false
		}
		return *r.CILower, true
	})
	medHi := kmQuantile50(fullTable, func(r SurvivalRiskRow) (float64, bool) {
		if r.CIUpper == nil {
			return 0, false
		}
		return *r.CIUpper, true
	})

	sampled := len(fullTable) > kmMaxRiskRows
	riskOut := fullTable
	if sampled {
		idx := sampleIndicesEven(len(fullTable), kmMaxRiskRows)
		riskOut = make([]SurvivalRiskRow, len(idx))
		for i, k := range idx {
			riskOut[i] = fullTable[k]
		}
	}
	if len(censorMarks) > kmMaxCensorMarks {
		idx := sampleIndicesEven(len(censorMarks), kmMaxCensorMarks)
		trimmed := make([]SurvivalCensorMark, len(idx))
		for i, k := range idx {
			trimmed[i] = censorMarks[k]
		}
		censorMarks = trimmed
	}

	return KaplanMeierStratum{
		Stratum:          label,
		Observations:     n,
		Events:           eventsTotal,
		Censored:         n - eventsTotal,
		Median:           med,
		MedianLower:      medLo,
		MedianUpper:      medHi,
		RiskTableTotal:   len(fullTable),
		RiskTableSampled: sampled,
		RiskTable:        riskOut,
		CensorMarks:      censorMarks,
	}, sampled
}

func kmLogLogCI(s, g, z float64) (se float64, lower, upper *float64) {
	if s <= 0 {
		z0 := 0.0
		return 0, &z0, &z0
	}
	if s >= 1 || g <= 0 {
		one := 1.0
		return 0, &one, &one
	}
	se = s * math.Sqrt(g)
	logS := math.Log(s)
	seLogLog := math.Sqrt(g) / (-logS)
	lo := math.Exp(logS * math.Exp(z*seLogLog))
	hi := math.Exp(logS * math.Exp(-z*seLogLog))
	lo = min(max(lo, 0.0), 1.0)
	hi = min(max(hi, 0.0), 1.0)
	return se, fptr(lo), fptr(hi)
}

// kmQuantile50 implements the Brookmeyer-Crowley / R survfit median rule:
// smallest t with curve(t) <= 0.5, or midpoint 0.5*(t_k + t_{k+1}) when curve hits 0.5 exactly
// and stays flat until the next drop below 0.5.
func kmQuantile50(table []SurvivalRiskRow, get func(SurvivalRiskRow) (float64, bool)) *float64 {
	const eps = 1e-12
	for i, r := range table {
		v, ok := get(r)
		if !ok {
			continue
		}
		if v < 0.5-eps {
			return fptr(r.Time)
		}
		if math.Abs(v-0.5) <= eps {
			for j := i + 1; j < len(table); j++ {
				vj, okj := get(table[j])
				if !okj {
					continue
				}
				if vj < 0.5-eps {
					return fptr(0.5 * (r.Time + table[j].Time))
				}
			}
			// Never drops strictly below 0.5 after touching 0.5: R survfit reports NA (nil).
			return nil
		}
	}
	return nil
}

func computeLogRank(ctx context.Context, labels []string, strata [][]kmObs) (*LogRankResult, string, error) {
	k := len(strata)
	type pooled struct {
		time    float64
		event   int
		stratum int
	}
	totalN := 0
	for _, st := range strata {
		totalN += len(st)
	}
	all := make([]pooled, 0, totalN)
	atRisk := make([]int, k)
	for g, st := range strata {
		atRisk[g] = len(st)
		for _, o := range st {
			all = append(all, pooled{time: o.time, event: o.event, stratum: g})
		}
	}
	slices.SortStableFunc(all, func(a, b pooled) int {
		if c := stdcmp.Compare(a.time, b.time); c != 0 {
			return c
		}
		return stdcmp.Compare(a.stratum, b.stratum)
	})

	obsSum := make([]statsSum, k)
	expSum := make([]statsSum, k)
	uSum := make([]statsSum, k)
	vSum := make([][]statsSum, k)
	for g := range k {
		vSum[g] = make([]statsSum, k)
	}

	evAtT := make([]int, k)
	leftAtT := make([]int, k)
	nTotal := totalN

	for i := 0; i < len(all); {
		if i%512 == 0 && ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		t := all[i].time
		clear(evAtT)
		clear(leftAtT)
		dTotal := 0
		j := i
		for j < len(all) && all[j].time == t {
			g := all[j].stratum
			leftAtT[g]++
			if all[j].event == 1 {
				evAtT[g]++
				dTotal++
			}
			j++
		}
		if dTotal > 0 && nTotal > 0 {
			nf := float64(nTotal)
			df := float64(dTotal)
			for g := range k {
				if evAtT[g] > 0 {
					obsSum[g].add(float64(evAtT[g]))
				}
				eg := float64(atRisk[g]) * df / nf
				expSum[g].add(eg)
				uSum[g].add(float64(evAtT[g]) - eg)
			}
			if nTotal > 1 && dTotal < nTotal {
				factor := df * (nf - df) / (nf * nf * (nf - 1.0))
				for g := range k {
					ng := float64(atRisk[g])
					vSum[g][g].add(ng * (nf - ng) * factor)
					for h := g + 1; h < k; h++ {
						val := -ng * float64(atRisk[h]) * factor
						vSum[g][h].add(val)
						vSum[h][g].add(val)
					}
				}
			}
		}
		for g := range k {
			atRisk[g] -= leftAtT[g]
			nTotal -= leftAtT[g]
		}
		i = j
	}

	u := make([]float64, k)
	vMat := make([][]float64, k)
	observed := make(map[string]float64, k)
	expected := make(map[string]float64, k)
	for g := range k {
		u[g] = uSum[g].total()
		observed[labels[g]] = obsSum[g].total()
		expected[labels[g]] = expSum[g].total()
		vMat[g] = make([]float64, k)
		for h := range k {
			vMat[g][h] = vSum[g][h].total()
		}
	}

	// Compute generalized quadratic form U^T V^+ U using symmetric eigendecomposition
	// (exact for K=2 as U_0^2 / V_00 and exact for any K >= 3 even if a stratum has zero variance).
	eigVals, eigVecs, err := jacobiSymmetric(ctx, vMat)
	if err != nil {
		return nil, "", err
	}
	maxEig := 0.0
	for _, ev := range eigVals {
		if ev > maxEig {
			maxEig = ev
		}
	}
	if maxEig <= 1e-15 {
		return &LogRankResult{
			ChiSquare: 0,
			DF:        0,
			PValue:    1,
			LogP:      0,
			Observed:  observed,
			Expected:  expected,
		}, "Log-rank test variance is zero (no comparable events across strata).", nil
	}
	rank := 0
	var chi2 statsSum
	for idx, ev := range eigVals {
		if ev <= 1e-11*maxEig {
			continue
		}
		rank++
		var dot statsSum
		for g := range k {
			dot.add(u[g] * eigVecs[idx][g])
		}
		d := dot.total()
		chi2.add((d * d) / ev)
	}
	stat := max(0.0, chi2.total())
	logP, err := gammaIncLogQ(float64(rank)/2.0, stat/2.0)
	if err != nil {
		return nil, "", err
	}
	return &LogRankResult{
		ChiSquare: stat,
		DF:        rank,
		PValue:    math.Exp(logP),
		LogP:      logP,
		Observed:  observed,
		Expected:  expected,
	}, "", nil
}

// ---------- 2B. Cox Proportional Hazards + Efron/Breslow + Schoenfeld PH Diagnostic ----------

type coxObs struct {
	time  float64
	event int
	row   int
	x     []float64 // centered covariates
}

type coxBlock struct {
	time   float64
	start  int
	end    int // exclusive
	events int
}

func analyzeCox(ctx context.Context, s AnalysisSpec, d *analysisData) ([]AnalysisRow, []string, error) {
	opt := s.Survival
	timeCol, eventCol := opt.Time, opt.Event
	predCols := s.Values
	p := len(predCols)

	for _, col := range append([]string{timeCol, eventCol}, predCols...) {
		if len(d.fields[col]) != d.rows {
			return nil, nil, fmt.Errorf("cox field %s does not span the source", col)
		}
	}

	// First pass: validate coding and count complete observations before allocation.
	nComplete := 0
	nEvents := 0
	for i := range d.rows {
		if i%256 == 0 && ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		row := d.firstRow + i
		_, eVal, ok, err := parseSurvivalTimeEvent(timeCol, eventCol, row, d.fields[timeCol][i], d.fields[eventCol][i])
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			continue
		}
		covOK := true
		for _, col := range predCols {
			if !statsNumber(d.fields[col][i]) {
				covOK = false
				break
			}
		}
		if !covOK {
			continue
		}
		nComplete++
		nEvents += eVal
		if nComplete > coxMaxN {
			return nil, nil, fmt.Errorf("cox regression supports at most %d complete observations", coxMaxN)
		}
	}
	if nComplete < p+2 {
		return nil, nil, fmt.Errorf("cox regression requires at least %d complete observations for %d covariates (found %d)", p+2, p, nComplete)
	}
	if nEvents < p {
		return nil, nil, fmt.Errorf("cox regression requires at least %d events for %d covariates (found %d events)", p, p, nEvents)
	}
	wsBytes := int64(nComplete)*int64(p+4)*16 + int64(p)*int64(p)*128 + 131072
	release, err := reserveSpecialistWorkspace(wsBytes)
	if err != nil {
		return nil, nil, err
	}
	defer release()

	// Extract complete observations.
	rawFlat := make([]float64, nComplete*p)
	obs := make([]coxObs, nComplete)
	rows := make([]int, nComplete)
	idx := 0
	for i := range d.rows {
		if i%256 == 0 && ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		row := d.firstRow + i
		tVal, eVal, ok, err := parseSurvivalTimeEvent(timeCol, eventCol, row, d.fields[timeCol][i], d.fields[eventCol][i])
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			continue
		}
		covOK := true
		for _, col := range predCols {
			if !statsNumber(d.fields[col][i]) {
				covOK = false
				break
			}
		}
		if !covOK {
			continue
		}
		xRow := rawFlat[idx*p : (idx+1)*p]
		for j, col := range predCols {
			xRow[j] = d.fields[col][i].Num
		}
		obs[idx] = coxObs{time: tVal, event: eVal, row: row, x: xRow}
		rows[idx] = row
		idx++
	}

	// Center covariates internally (partial likelihood is shift-invariant; improves conditioning).
	colBuf := make([]float64, nComplete)
	sds := make([]float64, p)
	for j := range p {
		for i := range nComplete {
			colBuf[i] = obs[i].x[j]
		}
		mean, variance := shiftedMeanVar(colBuf)
		sd := 0.0
		if variance > 0 {
			sd = math.Sqrt(variance)
		}
		if !isNonConstantSD(sd, mean) {
			return nil, nil, fmt.Errorf("covariate %s has zero variance and cannot be included in Cox regression", predCols[j])
		}
		sds[j] = sd
		for i := range nComplete {
			obs[i].x[j] -= mean
		}
	}

	// Sort by ascending time, deterministic tie-break by source row.
	slices.SortStableFunc(obs, func(a, b coxObs) int {
		if c := stdcmp.Compare(a.time, b.time); c != 0 {
			return c
		}
		return stdcmp.Compare(a.row, b.row)
	})
	var blocks []coxBlock
	for i := 0; i < nComplete; {
		j := i + 1
		evCnt := obs[i].event
		for j < nComplete && obs[j].time == obs[i].time {
			evCnt += obs[j].event
			j++
		}
		blocks = append(blocks, coxBlock{time: obs[i].time, start: i, end: j, events: evCnt})
		i = j
	}

	beta := make([]float64, p)
	nullLL, _, _, err := coxEval(ctx, obs, blocks, beta, opt.Ties, false)
	if err != nil {
		return nil, nil, err
	}

	ll := nullLL
	var score []float64
	var info [][]float64
	converged := false
	iters := 0
	cand := make([]float64, p)

	for iter := 1; iter <= coxMaxIter; iter++ {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		iters = iter
		llCur, sc, inf, err := coxEval(ctx, obs, blocks, beta, opt.Ties, true)
		if err != nil {
			return nil, nil, err
		}
		ll = llCur
		score = sc
		info = inf

		chol, _, ok := choleskyDecomp(info)
		if !ok {
			return nil, nil, errors.New("cox regression information matrix is singular (collinear covariates or monotone likelihood)")
		}
		delta := choleskySolve(chol, score)

		maxRelStep := 0.0
		maxScaledBeta := 0.0
		for j := range p {
			if math.IsNaN(delta[j]) || math.IsInf(delta[j], 0) {
				return nil, nil, errors.New("cox regression encountered non-finite Newton step (possible monotone likelihood)")
			}
			if r := math.Abs(delta[j]) / (1.0 + math.Abs(beta[j])); r > maxRelStep {
				maxRelStep = r
			}
			if sb := math.Abs(beta[j]) * sds[j]; sb > maxScaledBeta {
				maxScaledBeta = sb
			}
		}
		if maxScaledBeta > 25 {
			return nil, nil, errors.New("cox regression detected monotone likelihood or separation; hazard ratio diverges")
		}

		// Step-halving line search to guarantee monotone partial log-likelihood ascent.
		step := 1.0
		accepted := false
		nextLL := ll
		for range 25 {
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			for j := range p {
				cand[j] = beta[j] + step*delta[j]
			}
			cLL, _, _, cErr := coxEval(ctx, obs, blocks, cand, opt.Ties, false)
			if cErr != nil && ctx.Err() != nil {
				return nil, nil, cErr
			}
			if cErr == nil && !math.IsNaN(cLL) && !math.IsInf(cLL, 0) && cLL >= ll-1e-12*max(1.0, math.Abs(ll)) {
				nextLL = cLL
				accepted = true
				break
			}
			step *= 0.5
		}
		if !accepted {
			return nil, nil, errors.New("cox regression Newton line search failed to improve partial log-likelihood")
		}
		copy(beta, cand)
		dLL := math.Abs(nextLL - ll)
		ll = nextLL

		if step*maxRelStep <= 1e-10 && dLL <= 1e-10*(1.0+math.Abs(ll)) {
			converged = true
			break
		}
	}
	if !converged {
		return nil, nil, fmt.Errorf("cox regression did not converge within %d iterations (possible monotone likelihood)", coxMaxIter)
	}

	// Re-evaluate final logLik, score, and information matrix at converged beta.
	ll, _, info, err = coxEval(ctx, obs, blocks, beta, opt.Ties, true)
	if err != nil {
		return nil, nil, err
	}
	chol, _, ok := choleskyDecomp(info)
	if !ok {
		return nil, nil, errors.New("cox regression final information matrix is singular")
	}
	cov := choleskyInverse(chol)
	for j := range p {
		if math.Abs(beta[j])*sds[j] > 22 || math.Sqrt(max(0.0, cov[j][j]))*sds[j] > 50 {
			return nil, nil, errors.New("cox regression detected monotone likelihood or separation at convergence")
		}
	}

	var warnings []string
	origin := strings.TrimSpace(opt.TimeOrigin)
	if origin == "" {
		origin = "t = 0 (origin as recorded in time column)"
		warnings = append(warnings, "Time origin was not explicitly specified; assuming t = 0 as recorded in the time column.")
	}

	zCrit := normQuantile(1.0 - opt.Alpha/2.0)
	terms := make([]CoxTerm, p)
	for j, name := range predCols {
		se := math.Sqrt(cov[j][j])
		z := beta[j] / se
		logP := logNormSF(math.Abs(z)) + math.Ln2
		if logP > 0 {
			logP = 0
		}
		hr := math.Exp(beta[j])
		hrLower := math.Exp(beta[j] - zCrit*se)
		hrUpper := math.Exp(beta[j] + zCrit*se)
		if math.IsNaN(hr) || math.IsInf(hr, 0) || math.IsNaN(hrLower) || math.IsInf(hrLower, 0) || math.IsNaN(hrUpper) || math.IsInf(hrUpper, 0) {
			return nil, nil, fmt.Errorf("covariate %s hazard ratio overflows float64 (beta=%.4g); rescale covariate %s to larger units", name, beta[j], name)
		}
		terms[j] = CoxTerm{
			Term:        name,
			Coef:        beta[j],
			HazardRatio: hr,
			SE:          se,
			WaldZ:       z,
			PValue:      math.Exp(logP),
			LogP:        logP,
			HRLower:     hrLower,
			HRUpper:     hrUpper,
		}
	}

	lrStat := max(0.0, 2.0*(ll-nullLL))
	lrLogP, err := gammaIncLogQ(float64(p)/2.0, lrStat/2.0)
	if err != nil {
		return nil, nil, err
	}

	eta := make([]float64, nComplete)
	for i := range nComplete {
		var e statsSum
		for j := range p {
			e.add(obs[i].x[j] * beta[j])
		}
		eta[i] = e.total()
	}
	concordance := harrellConcordance(obs, blocks, eta)

	schoenfeld, phWarnings, err := computeSchoenfeldPH(ctx, obs, blocks, predCols, beta, cov, opt.Ties, nEvents)
	if err != nil {
		return nil, nil, err
	}
	warnings = append(warnings, phWarnings...)

	res := &SurvivalResult{
		Task:         "cox",
		TimeField:    timeCol,
		EventField:   eventCol,
		TimeOrigin:   origin,
		Ties:         opt.Ties,
		Alpha:        opt.Alpha,
		Observations: nComplete,
		Events:       nEvents,
		Censored:     nComplete - nEvents,
		Cox: &CoxResult{
			Terms:       terms,
			LogLik:      ll,
			NullLogLik:  nullLL,
			LRStat:      lrStat,
			LRDF:        p,
			LRPValue:    math.Exp(lrLogP),
			LRLogP:      lrLogP,
			Concordance: concordance,
			Iterations:  iters,
			Schoenfeld:  schoenfeld,
		},
		Warnings: slices.Clone(warnings),
	}

	missing := d.rows - nComplete
	out := make([]AnalysisRow, p)
	for j, term := range terms {
		row := AnalysisRow{
			Field:      term.Term,
			Other:      timeCol,
			Metric:     "hazardRatio",
			Estimate:   fptr(term.HazardRatio),
			Count:      nComplete,
			Missing:    missing,
			Status:     "ok",
			sourceRows: rows,
		}
		if j == 0 {
			row.Survival = res
		}
		out[j] = row
	}
	return out, warnings, nil
}

// coxEval evaluates the Cox partial log-likelihood, score vector, and negative Hessian
// in O(n p^2) via a dynamically shifted backward risk-set scan (overflow- and underflow-free).
func coxEval(ctx context.Context, obs []coxObs, blocks []coxBlock, beta []float64, ties string, needDeriv bool) (ll float64, score []float64, info [][]float64, err error) {
	p := len(beta)
	var llSum statsSum
	var scoreSum []statsSum
	var infoSum [][]statsSum
	if needDeriv {
		scoreSum = make([]statsSum, p)
		infoSum = make([][]statsSum, p)
		for a := range p {
			infoSum[a] = make([]statsSum, p)
		}
	}

	s0 := 0.0
	s1 := make([]float64, p)
	s2 := make([][]float64, p)
	for a := range p {
		s2[a] = make([]float64, p)
	}
	d1 := make([]float64, p)
	d2 := make([][]float64, p)
	for a := range p {
		d2[a] = make([]float64, p)
	}
	sumX := make([]float64, p)
	xbar := make([]float64, p)
	etaBlock := make([]float64, 0, 16)
	shift := math.Inf(-1)

	for bi := len(blocks) - 1; bi >= 0; bi-- {
		if (len(blocks)-1-bi)%256 == 0 && ctx.Err() != nil {
			return 0, nil, nil, ctx.Err()
		}
		blk := blocks[bi]
		m := blk.end - blk.start
		if cap(etaBlock) < m {
			etaBlock = make([]float64, m)
		} else {
			etaBlock = etaBlock[:m]
		}
		blockMax := math.Inf(-1)
		for idx := range m {
			o := obs[blk.start+idx]
			var e statsSum
			for j := range p {
				e.add(o.x[j] * beta[j])
			}
			ev := e.total()
			if math.IsNaN(ev) || math.IsInf(ev, 0) {
				return 0, nil, nil, errors.New("non-finite linear predictor in Cox evaluation")
			}
			etaBlock[idx] = ev
			if ev > blockMax {
				blockMax = ev
			}
		}
		if s0 == 0 {
			shift = blockMax
		} else if blockMax > shift {
			scale := math.Exp(shift - blockMax)
			s0 *= scale
			for a := range p {
				s1[a] *= scale
				for b := a; b < p; b++ {
					s2[a][b] *= scale
				}
			}
			shift = blockMax
		}

		d0 := 0.0
		clear(d1)
		clear(sumX)
		if needDeriv {
			for a := range p {
				clear(d2[a])
			}
		}
		var sumEta statsSum
		for idx := range m {
			o := obs[blk.start+idx]
			w := math.Exp(etaBlock[idx] - shift)
			s0 += w
			for a := range p {
				wxa := w * o.x[a]
				s1[a] += wxa
				if needDeriv {
					for b := a; b < p; b++ {
						s2[a][b] += wxa * o.x[b]
					}
				}
			}
			if o.event == 1 {
				sumEta.add(etaBlock[idx])
				d0 += w
				for a := range p {
					sumX[a] += o.x[a]
					wxa := w * o.x[a]
					d1[a] += wxa
					if needDeriv {
						for b := a; b < p; b++ {
							d2[a][b] += wxa * o.x[b]
						}
					}
				}
			}
		}

		if blk.events == 0 {
			continue
		}
		dk := float64(blk.events)
		if ties == "breslow" || blk.events == 1 {
			llSum.add(sumEta.total() - dk*(shift+math.Log(s0)))
			if needDeriv {
				invS0 := 1.0 / s0
				for a := range p {
					xbar[a] = s1[a] * invS0
					scoreSum[a].add(sumX[a] - dk*xbar[a])
				}
				for a := range p {
					for b := a; b < p; b++ {
						infoSum[a][b].add(dk * (s2[a][b]*invS0 - xbar[a]*xbar[b]))
					}
				}
			}
		} else {
			// Efron tie handling.
			llSum.add(sumEta.total())
			if needDeriv {
				for a := range p {
					scoreSum[a].add(sumX[a])
				}
			}
			for r := range blk.events {
				frac := float64(r) / dk
				denom := s0 - frac*d0
				if !(denom > 0) {
					return 0, nil, nil, errors.New("degenerate risk set in Efron tie calculation")
				}
				llSum.add(-(shift + math.Log(denom)))
				if needDeriv {
					invD := 1.0 / denom
					for a := range p {
						xbar[a] = (s1[a] - frac*d1[a]) * invD
						scoreSum[a].add(-xbar[a])
					}
					for a := range p {
						for b := a; b < p; b++ {
							infoSum[a][b].add((s2[a][b]-frac*d2[a][b])*invD - xbar[a]*xbar[b])
						}
					}
				}
			}
		}
	}

	if !needDeriv {
		return llSum.total(), nil, nil, nil
	}
	score = make([]float64, p)
	info = make([][]float64, p)
	for a := range p {
		score[a] = scoreSum[a].total()
		info[a] = make([]float64, p)
	}
	for a := range p {
		for b := a; b < p; b++ {
			v := infoSum[a][b].total()
			info[a][b] = v
			info[b][a] = v
		}
	}
	return llSum.total(), score, info, nil
}

// harrellConcordance computes Harrell's exact concordance index C in O(n log n)
// using a Fenwick tree over compressed linear predictor ranks.
func harrellConcordance(obs []coxObs, blocks []coxBlock, eta []float64) float64 {
	n := len(obs)
	sortedEta := slices.Clone(eta)
	slices.Sort(sortedEta)
	uniq := slices.Compact(sortedEta)
	m := len(uniq)
	rankOf := make([]int, n)
	for i, e := range eta {
		pos, _ := slices.BinarySearch(uniq, e)
		rankOf[i] = pos + 1 // 1-based Fenwick index
	}

	bit := make([]int, m+1)
	add := func(i int) {
		for ; i <= m; i += i & -i {
			bit[i]++
		}
	}
	prefix := func(i int) int {
		s := 0
		for ; i > 0; i -= i & -i {
			s += bit[i]
		}
		return s
	}

	totalInTree := 0
	concordant := 0.0
	tiedRisk := 0.0
	comparable := 0.0

	for bi := len(blocks) - 1; bi >= 0; bi-- {
		blk := blocks[bi]
		// Censored observations at the same time t are comparable to events at t (event occurred before censor).
		for i := blk.start; i < blk.end; i++ {
			if obs[i].event == 0 {
				add(rankOf[i])
				totalInTree++
			}
		}
		// Query all events at time t against strictly later observations and same-time censored observations.
		for i := blk.start; i < blk.end; i++ {
			if obs[i].event == 1 {
				r := rankOf[i]
				less := prefix(r - 1)
				le := prefix(r)
				eq := le - less
				concordant += float64(less)
				tiedRisk += float64(eq)
				comparable += float64(totalInTree)
			}
		}
		// Now insert events at time t so earlier events can compare against them.
		for i := blk.start; i < blk.end; i++ {
			if obs[i].event == 1 {
				add(rankOf[i])
				totalInTree++
			}
		}
	}
	if comparable == 0 {
		return 0.5
	}
	return (concordant + 0.5*tiedRisk) / comparable
}

// computeSchoenfeldPH computes Grambsch-Therneau Schoenfeld residual proportional-hazards tests
// using rank-transformed event times (matching R survival::cox.zph(..., transform="rank")).
func computeSchoenfeldPH(ctx context.Context, obs []coxObs, blocks []coxBlock, predCols []string, beta []float64, cov [][]float64, ties string, nEvents int) (*SchoenfeldDiagnostic, []string, error) {
	if nEvents < 3 {
		return nil, []string{"Fewer than 3 events observed; Schoenfeld proportional-hazards test skipped."}, nil
	}
	p := len(beta)

	// Collect raw Schoenfeld residuals r_k = x_k - xbar(t_k) for every event.
	type eventResid struct {
		time float64
		r    []float64
	}
	resids := make([]eventResid, 0, nEvents)

	s0 := 0.0
	s1 := make([]float64, p)
	d1 := make([]float64, p)
	xbar := make([]float64, p)
	shift := math.Inf(-1)

	for bi := len(blocks) - 1; bi >= 0; bi-- {
		if bi%64 == 0 && ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		blk := blocks[bi]
		m := blk.end - blk.start
		etaBlock := make([]float64, m)
		blockMax := math.Inf(-1)
		for idx := range m {
			o := obs[blk.start+idx]
			var e statsSum
			for j := range p {
				e.add(o.x[j] * beta[j])
			}
			etaBlock[idx] = e.total()
			if etaBlock[idx] > blockMax {
				blockMax = etaBlock[idx]
			}
		}
		if s0 == 0 {
			shift = blockMax
		} else if blockMax > shift {
			scale := math.Exp(shift - blockMax)
			s0 *= scale
			for a := range p {
				s1[a] *= scale
			}
			shift = blockMax
		}
		d0 := 0.0
		clear(d1)
		for idx := range m {
			o := obs[blk.start+idx]
			w := math.Exp(etaBlock[idx] - shift)
			s0 += w
			for a := range p {
				s1[a] += w * o.x[a]
			}
			if o.event == 1 {
				d0 += w
				for a := range p {
					d1[a] += w * o.x[a]
				}
			}
		}
		if blk.events == 0 {
			continue
		}
		clear(xbar)
		if ties == "breslow" || blk.events == 1 {
			invS0 := 1.0 / s0
			for a := range p {
				xbar[a] = s1[a] * invS0
			}
		} else {
			dk := float64(blk.events)
			for r := range blk.events {
				frac := float64(r) / dk
				denom := s0 - frac*d0
				if !(denom > 0) || math.IsNaN(denom) || math.IsInf(denom, 0) {
					return nil, nil, errors.New("degenerate risk set in Schoenfeld Efron tie calculation")
				}
				invD := 1.0 / denom
				for a := range p {
					xbar[a] += (s1[a] - frac*d1[a]) * invD / dk
				}
			}
		}
		for idx := range m {
			o := obs[blk.start+idx]
			if o.event == 1 {
				r := make([]float64, p)
				for a := range p {
					r[a] = o.x[a] - xbar[a]
				}
				resids = append(resids, eventResid{time: o.time, r: r})
			}
		}
	}

	// Reverse into ascending event-time order and compute rank-transformed times g_k.
	slices.Reverse(resids)
	m := len(resids)
	ranked := make([]rankedItem, m)
	for k := range m {
		ranked[k] = rankedItem{val: resids[k].time}
	}
	g, _, _ := midranks(ranked)
	gMean, gNorm2 := shiftedSS(g)
	if gNorm2 <= 1e-15 {
		return nil, []string{"All events occurred at a single tied time; Schoenfeld proportional-hazards test is undefined."}, nil
	}
	gC := make([]float64, m)
	for k := range m {
		gC[k] = g[k] - gMean
	}

	// Compute scaled residuals s_k = m * Cov * r_k and Grambsch-Therneau statistics.
	mf := float64(m)
	scaled := make([][]float64, p)
	for j := range p {
		scaled[j] = make([]float64, m)
	}
	uRaw := make([]statsSum, p)
	for k := range m {
		rk := resids[k].r
		for j := range p {
			uRaw[j].add(gC[k] * rk[j])
			var dot statsSum
			for l := range p {
				dot.add(cov[j][l] * rk[l])
			}
			scaled[j][k] = mf * dot.total()
		}
	}

	terms := make([]SchoenfeldTerm, p)
	var warnings []string
	anyViolated := false

	for j, name := range predCols {
		sMean, sNorm2 := shiftedSS(scaled[j])
		var num statsSum
		for k := range m {
			num.add(gC[k] * (scaled[j][k] - sMean))
		}
		rho := 0.0
		if sNorm2 > 0 {
			rho = num.total() / math.Sqrt(gNorm2*sNorm2)
			rho = min(max(rho, -1.0), 1.0)
		}
		// Exact Grambsch-Therneau per-term chi2 = (sum g_c * s_{kj})^2 / (m * gNorm2 * Cov[j,j]).
		var zj statsSum
		for k := range m {
			zj.add(gC[k] * scaled[j][k])
		}
		chi2 := (zj.total() * zj.total()) / (mf * gNorm2 * cov[j][j])
		logP, err := gammaIncLogQ(0.5, chi2/2.0)
		if err != nil {
			return nil, nil, err
		}
		pval := math.Exp(logP)
		violated := pval < 0.05
		if violated {
			anyViolated = true
			warnings = append(warnings, fmt.Sprintf("Proportional hazards assumption may be violated for %s (Schoenfeld rank test p = %.4g, rho = %.3f).", name, pval, rho))
		}
		terms[j] = SchoenfeldTerm{
			Term:      name,
			Rho:       rho,
			ChiSquare: chi2,
			DF:        1,
			PValue:    pval,
			LogP:      logP,
			Violated:  violated,
		}
	}

	// Global Grambsch-Therneau chi2 = (m / gNorm2) * uRaw^T * Cov * uRaw, df = p.
	var quad statsSum
	for a := range p {
		ua := uRaw[a].total()
		for b := range p {
			quad.add(ua * cov[a][b] * uRaw[b].total())
		}
	}
	gChi := max(0.0, (mf/gNorm2)*quad.total())
	gLogP, err := gammaIncLogQ(float64(p)/2.0, gChi/2.0)
	if err != nil {
		return nil, nil, err
	}
	gP := math.Exp(gLogP)
	globalViolated := gP < 0.05
	if globalViolated && !anyViolated {
		warnings = append(warnings, fmt.Sprintf("Global proportional hazards assumption may be violated (Schoenfeld global p = %.4g).", gP))
	}

	return &SchoenfeldDiagnostic{
		Transform:  "rank",
		Terms:      terms,
		GlobalChi:  gChi,
		GlobalDF:   p,
		GlobalP:    gP,
		GlobalLogP: gLogP,
		Violated:   globalViolated || anyViolated,
	}, warnings, nil
}
