package spreadsheets

import (
	stdcmp "cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
)

const (
	inferenceMinResamples    = 100
	inferenceMaxResamples    = 10000
	inferenceMaxResampleWork = 2_000_000
	inferenceMaxAnovaGroups  = 32
	inferenceMaxTableCells   = 4096
	inferenceMaxFisherSupport = 1_000_000
)

// InferenceOptions configures M2 statistical hypothesis testing (method: "hypothesis").
type InferenceOptions struct {
	Test        string  `json:"test" yaml:"test"`
	Alternative string  `json:"alternative,omitempty" yaml:"alternative,omitempty"`
	Adjust      string  `json:"adjust,omitempty" yaml:"adjust,omitempty"`
	Alpha       float64 `json:"alpha,omitempty" yaml:"alpha,omitempty"`
	PairID      string  `json:"pairId,omitempty" yaml:"pairId,omitempty"`
	PostHoc     *bool   `json:"postHoc,omitempty" yaml:"postHoc,omitempty"`
	Seed        uint64  `json:"seed,omitempty" yaml:"seed,omitempty"`
	Resamples   int     `json:"resamples,omitempty" yaml:"resamples,omitempty"`
}

func (o *InferenceOptions) clone() *InferenceOptions {
	if o == nil {
		return nil
	}
	cp := *o
	if o.PostHoc != nil {
		v := *o.PostHoc
		cp.PostHoc = &v
	}
	return &cp
}

// InferenceResult holds structured test statistics, effect estimates, intervals,
// raw/adjusted p-values, diagnostics, and optional resampling metadata.
type InferenceResult struct {
	Test           string      `json:"test"`
	Alternative    string      `json:"alternative"`
	Alpha          float64     `json:"alpha"`
	EffectName     string      `json:"effectName,omitempty"`
	Effect         *float64    `json:"effect,omitempty"`
	SE             *float64    `json:"se,omitempty"`
	CILower        *float64    `json:"ciLower,omitempty"`
	CIUpper        *float64    `json:"ciUpper,omitempty"`
	StatisticName  string      `json:"statisticName"`
	Statistic      *float64    `json:"statistic,omitempty"`
	DF1            *float64    `json:"df1,omitempty"`
	DF2            *float64    `json:"df2,omitempty"`
	PValue         *float64    `json:"pValue,omitempty"`
	LogP           *float64    `json:"logP,omitempty"`
	AdjustedP      *float64    `json:"adjustedP,omitempty"`
	AdjustMethod   string      `json:"adjustMethod,omitempty"`
	AdjustFamily   string      `json:"adjustFamily,omitempty"`
	FamilySize     int         `json:"familySize,omitempty"`
	Groups         []string    `json:"groups,omitempty"`
	GroupCounts    []int       `json:"groupCounts,omitempty"`
	ExcludedPairs  int         `json:"excludedPairs,omitempty"`
	ZeroDiffs      int         `json:"zeroDiffs,omitempty"`
	TieCount       int         `json:"tieCount,omitempty"`
	SSBetween      *float64    `json:"ssBetween,omitempty"`
	SSWithin       *float64    `json:"ssWithin,omitempty"`
	MSBetween      *float64    `json:"msBetween,omitempty"`
	MSWithin       *float64    `json:"msWithin,omitempty"`
	EtaSquared     *float64    `json:"etaSquared,omitempty"`
	CramersV       *float64    `json:"cramersV,omitempty"`
	MinExpected    *float64    `json:"minExpected,omitempty"`
	SparseCellsLT5 int         `json:"sparseCellsLT5,omitempty"`
	SparseCellsLT1 int         `json:"sparseCellsLT1,omitempty"`
	Expected       [][]float64 `json:"expected,omitempty"`
	Approximation  string      `json:"approximation,omitempty"`
	Resamples      int         `json:"resamples,omitempty"`
	Seed           uint64      `json:"seed,omitempty"`
	RNG            string      `json:"rng,omitempty"`
	ResampleP      *float64    `json:"resampleP,omitempty"`
	MonteCarloSE   *float64    `json:"monteCarloSE,omitempty"`
	BootstrapLower *float64    `json:"bootstrapLower,omitempty"`
	BootstrapUpper *float64    `json:"bootstrapUpper,omitempty"`
	Warnings       []string    `json:"warnings,omitempty"`
}

func fptr(v float64) *float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	return &v
}

func normalizeInference(s *AnalysisSpec) error {
	if s.Inference == nil {
		return errors.New("hypothesis analysis requires inference options")
	}
	if s.Weight != "" {
		return errors.New("hypothesis tests do not accept frequency weights")
	}
	opt := s.Inference.clone()
	switch opt.Test {
	case "welch_t", "student_t", "paired_t", "mann_whitney", "wilcoxon_signed", "anova", "chi_square", "fisher_exact":
	default:
		return errors.New("inference.test must be welch_t, student_t, paired_t, mann_whitney, wilcoxon_signed, anova, chi_square or fisher_exact")
	}
	if opt.Alternative == "" {
		opt.Alternative = "two.sided"
	}
	switch opt.Alternative {
	case "two.sided", "less", "greater":
	default:
		return errors.New("inference.alternative must be two.sided, less or greater")
	}
	if (opt.Test == "anova" || opt.Test == "chi_square") && opt.Alternative != "two.sided" {
		return fmt.Errorf("%s uses an upper-tail omnibus test; set alternative to two.sided", opt.Test)
	}
	if opt.Alpha == 0 {
		opt.Alpha = 0.05
	}
	if !(opt.Alpha > 0 && opt.Alpha < 1) || math.IsNaN(opt.Alpha) {
		return errors.New("inference.alpha must be strictly between 0 and 1")
	}
	if opt.Adjust == "" {
		if opt.Test == "anova" || len(s.Values) > 1 && len(s.Groups) >= 1 {
			opt.Adjust = "holm"
		} else {
			opt.Adjust = "none"
		}
	}
	switch opt.Adjust {
	case "none", "holm", "bh":
	default:
		return errors.New("inference.adjust must be none, holm or bh")
	}
	if opt.PairID != "" && opt.Test != "paired_t" && opt.Test != "wilcoxon_signed" {
		return errors.New("inference.pairId is only supported for paired_t and wilcoxon_signed")
	}
	if opt.PostHoc != nil && opt.Test != "anova" {
		return errors.New("inference.postHoc is only supported for anova")
	}
	if opt.Resamples != 0 && (opt.Resamples < inferenceMinResamples || opt.Resamples > inferenceMaxResamples) {
		return fmt.Errorf("inference.resamples must be 0 or between %d and %d", inferenceMinResamples, inferenceMaxResamples)
	}
	if opt.Resamples == 0 && opt.Seed != 0 {
		return errors.New("inference.seed requires inference.resamples between 100 and 10000")
	}

	// Column layout checks per test family.
	switch opt.Test {
	case "welch_t", "student_t", "mann_whitney":
		if len(s.Groups) == 0 && len(s.Values) == 2 {
			// Wide 2-sample comparison: Values[0] vs Values[1].
		} else if len(s.Groups) == 1 && len(s.Values) >= 1 {
			// Long 2-sample comparison: each Value split by Groups[0] (must have 2 levels).
		} else {
			return fmt.Errorf("%s requires either 2 value columns (wide) or 1 group column and 1-16 value columns (long)", opt.Test)
		}
	case "paired_t", "wilcoxon_signed":
		if len(s.Groups) == 0 && len(s.Values) == 2 {
			// Wide matched row-pair columns, optional PairID validation column.
		} else if len(s.Groups) == 1 && len(s.Values) >= 1 && opt.PairID != "" {
			// Long paired layout: PairID + 2-level condition column in Groups[0] + Value column(s).
		} else {
			return fmt.Errorf("%s requires either 2 matched value columns or 1 group column, 1-16 value columns and pairId", opt.Test)
		}
	case "anova":
		if len(s.Groups) == 1 && len(s.Values) >= 1 {
			// Long one-way ANOVA.
		} else if len(s.Groups) == 0 && len(s.Values) >= 2 {
			// Wide one-way ANOVA (each column is a group).
		} else {
			return errors.New("anova requires either 1 group column and 1-16 value columns (long) or 2-16 value columns (wide)")
		}
	case "chi_square", "fisher_exact":
		if len(s.Values) != 2 {
			return fmt.Errorf("%s requires exactly 2 categorical value columns", opt.Test)
		}
	}
	s.Inference = opt
	return nil
}

// ---------- Pure Go Distribution Functions (Stdlib Math Only) ----------

func normCDF(z float64) float64 {
	return 0.5 * math.Erfc(-z/math.Sqrt2)
}

func normSF(z float64) float64 {
	return 0.5 * math.Erfc(z/math.Sqrt2)
}

func logNormSF(z float64) float64 {
	if z <= 6.0 {
		sf := normSF(z)
		if sf <= 0 {
			return math.Inf(-1)
		}
		return math.Log(sf)
	}
	// Laplace continued fraction for Mills ratio sf(z)/phi(z) = 1/(z + 1/(z + 2/(z + ...))).
	cf := 0.0
	for k := 40; k >= 1; k-- {
		cf = float64(k) / (z + cf)
	}
	mills := 1.0 / (z + cf)
	return -0.5*z*z - 0.5*math.Log(2*math.Pi) + math.Log(mills)
}

func logNormCDF(z float64) float64 {
	return logNormSF(-z)
}

// normQuantile computes Phi^{-1}(p) for p in (0, 1) to full float64 precision.
func normQuantile(p float64) float64 {
	if p <= 0 {
		return math.Inf(-1)
	}
	if p >= 1 {
		return math.Inf(1)
	}
	if p == 0.5 {
		return 0
	}
	// Acklam's rational approximation.
	const (
		a1 = -3.969683028665376e+01
		a2 = 2.209460984245205e+02
		a3 = -2.759285104469687e+02
		a4 = 1.383577518672690e+02
		a5 = -3.066479806614716e+01
		a6 = 2.506628277459239e+00

		b1 = -5.447609879822406e+01
		b2 = 1.615858368580409e+02
		b3 = -1.556989798598866e+02
		b4 = 6.680131188771972e+01
		b5 = -1.328068155288572e+01

		c1 = -7.784894002430293e-03
		c2 = -3.223964580411365e-01
		c3 = -2.400758277161838e+00
		c4 = -2.549732539343734e+00
		c5 = 4.374664141464968e+00
		c6 = 2.938163982698783e+00

		d1 = 7.784695709041462e-03
		d2 = 3.224671290700398e-01
		d3 = 2.445134137142996e+00
		d4 = 3.754408661907416e+00

		pLow  = 0.02425
		pHigh = 1 - pLow
	)
	var x float64
	if p < pLow {
		q := math.Sqrt(-2 * math.Log(p))
		x = (((((c1*q+c2)*q+c3)*q+c4)*q+c5)*q + c6) / ((((d1*q+d2)*q+d3)*q+d4)*q + 1)
	} else if p <= pHigh {
		q := p - 0.5
		r := q * q
		x = (((((a1*r+a2)*r+a3)*r+a4)*r+a5)*r + a6) * q / (((((b1*r+b2)*r+b3)*r+b4)*r+b5)*r + 1)
	} else {
		q := math.Sqrt(-2 * math.Log(1-p))
		x = -(((((c1*q+c2)*q+c3)*q+c4)*q+c5)*q + c6) / ((((d1*q+d2)*q+d3)*q+d4)*q + 1)
	}
	// Two Halley refinement steps for full 53-bit precision.
	invSqrt2Pi := 1.0 / math.Sqrt(2*math.Pi)
	for range 2 {
		err := normCDF(x) - p
		pdf := invSqrt2Pi * math.Exp(-0.5*x*x)
		if pdf == 0 {
			break
		}
		u := err / pdf
		x -= u / (1 + 0.5*x*u)
	}
	return x
}

func betaIncCF(a, b, x float64) (float64, error) {
	guard := func(v float64) float64 {
		if math.Abs(v) < 1e-290 {
			return math.Copysign(1e-290, v)
		}
		return v
	}
	c := 1.0
	d := 1.0 / guard(1-(a+b)*x/(a+1))
	h := d
	for k := 1; k <= 1000; k++ {
		m := float64(k)
		even := m * (b - m) * x / ((a + 2*m - 1) * (a + 2*m))
		odd := -(a + m) * (a + b + m) * x / ((a + 2*m) * (a + 2*m + 1))
		for _, v := range [...]float64{even, odd} {
			d = 1.0 / guard(1+v*d)
			c = guard(1 + v/c)
			h *= c * d
		}
		if math.Abs(c*d-1) < 4e-15 {
			return h, nil
		}
	}
	return 0, errors.New("incomplete beta continued fraction did not converge")
}

// logBetaInc computes log(I_x(a, b)) using logX = log(x) and logY = log(1-x)
// so extreme tail probabilities never underflow to zero.
func logBetaInc(a, b, logX, logY float64) (float64, error) {
	if a <= 0 || b <= 0 {
		return 0, errors.New("incomplete beta requires positive shape parameters")
	}
	x := math.Exp(logX)
	if x <= 0 && math.IsInf(logX, -1) {
		return math.Inf(-1), nil
	}
	if math.IsInf(logY, -1) {
		return 0, nil
	}
	ab, _ := math.Lgamma(a + b)
	la, _ := math.Lgamma(a)
	lb, _ := math.Lgamma(b)
	logFront := a*logX + b*logY + (ab - la - lb)
	complement := x > (a+1)/(a+b+2)
	if complement {
		a, b = b, a
		x = math.Exp(logY)
	}
	cf, err := betaIncCF(a, b, x)
	if err != nil {
		return 0, err
	}
	logVal := logFront + math.Log(cf/a)
	if complement {
		if math.IsNaN(logVal) || logVal > 1e-12 {
			return 0, errors.New("failed to evaluate incomplete beta probability")
		}
		if logVal >= 0 {
			return math.Inf(-1), nil
		}
		logVal = math.Log1p(-math.Exp(logVal))
	}
	if math.IsNaN(logVal) || logVal > 1e-12 {
		return 0, errors.New("failed to evaluate incomplete beta probability")
	}
	if logVal > 0 {
		logVal = 0
	}
	return logVal, nil
}

// studentTLogP2 returns log of the two-sided Student t tail P(|T_df| >= |t|)
// for any positive real df (supporting Welch-Satterthwaite fractional df).
func studentTLogP2(t, df float64) (float64, error) {
	if !(df > 0) || math.IsNaN(t) || math.IsInf(t, 0) || math.IsInf(df, 0) {
		return 0, errors.New("invalid Student t statistic or degrees of freedom")
	}
	if t == 0 {
		return 0, nil
	}
	r := math.Abs(t) / math.Sqrt(df)
	var logX, logY float64
	if r > 1 {
		logY = -math.Log1p(1 / (r * r))
		logX = logY - 2*math.Log(r)
	} else {
		if r == 0 {
			return 0, nil
		}
		logX = -math.Log1p(r * r)
		logY = logX + 2*math.Log(r)
	}
	return logBetaInc(df/2, 0.5, logX, logY)
}

func studentTLogP(t, df float64, alt string) (p, logP float64, err error) {
	lp2, err := studentTLogP2(t, df)
	if err != nil {
		return 0, 0, err
	}
	switch alt {
	case "two.sided":
		return math.Exp(lp2), lp2, nil
	case "greater":
		if t >= 0 {
			lp := lp2 - math.Ln2
			return math.Exp(lp), lp, nil
		}
		half := 0.5 * math.Exp(lp2)
		return 1 - half, math.Log1p(-half), nil
	case "less":
		if t <= 0 {
			lp := lp2 - math.Ln2
			return math.Exp(lp), lp, nil
		}
		half := 0.5 * math.Exp(lp2)
		return 1 - half, math.Log1p(-half), nil
	default:
		return 0, 0, fmt.Errorf("unknown alternative %q", alt)
	}
}

// studentTCrit returns t > 0 such that P(|T_df| >= t) = twoSidedTail for df > 0.
func studentTCrit(twoSidedTail, df float64) (float64, error) {
	if !(twoSidedTail > 0 && twoSidedTail < 1) || !(df > 0) {
		return 0, errors.New("invalid Student t critical value arguments")
	}
	target := math.Log(twoSidedTail)
	lo, hi := 0.0, max(2.0, math.Abs(normQuantile(1-twoSidedTail/2))*1.2)
	for range 80 {
		lp, err := studentTLogP2(hi, df)
		if err != nil {
			return 0, err
		}
		if lp <= target {
			break
		}
		lo = hi
		hi *= 2
	}
	for range 70 {
		mid := 0.5 * (lo + hi)
		lp, err := studentTLogP2(mid, df)
		if err != nil {
			return 0, err
		}
		if lp > target {
			lo = mid
		} else {
			hi = mid
		}
		if hi-lo <= 1e-14*max(1.0, hi) {
			break
		}
	}
	return 0.5 * (lo + hi), nil
}

// fDistLogSF returns log(P(F_{df1, df2} >= f)) for f >= 0, df1 > 0, df2 > 0.
func fDistLogSF(f, df1, df2 float64) (float64, error) {
	if !(df1 > 0 && df2 > 0) || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
		return 0, errors.New("invalid F distribution arguments")
	}
	if f == 0 {
		return 0, nil
	}
	u := df1 * f / df2
	var logX, logY float64
	if u > 1 {
		logY = -math.Log1p(1 / u)
		logX = logY - math.Log(u)
	} else {
		logX = -math.Log1p(u)
		logY = logX + math.Log(u)
	}
	return logBetaInc(df2/2, df1/2, logX, logY)
}

// gammaIncLogQ computes log(Q(a, x)) = log(1 - P(a, x)) for a > 0, x >= 0.
// Used for Chi-square upper tail P(Chi2_df >= chi2) = Q(df/2, chi2/2).
func gammaIncLogQ(a, x float64) (float64, error) {
	if !(a > 0) || math.IsNaN(x) || math.IsInf(x, 0) || x < 0 {
		return 0, errors.New("invalid incomplete gamma arguments")
	}
	if x == 0 {
		return 0, nil
	}
	lg, _ := math.Lgamma(a)
	if x < a+1 {
		// Series for lower regularized gamma P(a, x).
		ap := a
		term := 1.0 / a
		sum := term
		for k := 1; k <= 2000; k++ {
			ap += 1
			term *= x / ap
			sum += term
			if math.Abs(term) <= math.Abs(sum)*4e-16 {
				logP := a*math.Log(x) - x - lg + math.Log(sum)
				p := math.Exp(logP)
				if p >= 1 {
					return math.Inf(-1), nil
				}
				return math.Log1p(-p), nil
			}
		}
		return 0, errors.New("incomplete gamma series did not converge")
	}
	// Modified Lentz continued fraction for upper gamma Q(a, x).
	guard := func(v float64) float64 {
		if math.Abs(v) < 1e-290 {
			return math.Copysign(1e-290, v)
		}
		return v
	}
	b := x + 1 - a
	c := 1e290
	d := 1.0 / guard(b)
	h := d
	for k := 1; k <= 2000; k++ {
		an := -float64(k) * (float64(k) - a)
		b += 2
		d = guard(an*d + b)
		c = guard(b + an/c)
		d = 1.0 / d
		del := d * c
		h *= del
		if math.Abs(del-1) < 4e-15 {
			logQ := a*math.Log(x) - x - lg + math.Log(h)
			if logQ > 0 {
				logQ = 0
			}
			return logQ, nil
		}
	}
	return 0, errors.New("incomplete gamma continued fraction did not converge")
}

func logChoose(n, k int) float64 {
	if k < 0 || k > n {
		return math.Inf(-1)
	}
	ln, _ := math.Lgamma(float64(n + 1))
	lk, _ := math.Lgamma(float64(k + 1))
	lnk, _ := math.Lgamma(float64(n - k + 1))
	return ln - lk - lnk
}

func logSumExp(vals []float64) float64 {
	if len(vals) == 0 {
		return math.Inf(-1)
	}
	m := vals[0]
	for _, v := range vals[1:] {
		if v > m {
			m = v
		}
	}
	if math.IsInf(m, -1) {
		return m
	}
	var s statsSum
	for _, v := range vals {
		s.add(math.Exp(v - m))
	}
	return m + math.Log(s.total())
}

// ---------- Numerically Stable Moments & Ranks ----------

func shiftedMeanVar(xs []float64) (mean, sampleVar float64) {
	n := len(xs)
	if n == 0 {
		return math.NaN(), math.NaN()
	}
	x0 := xs[0]
	var delta statsSum
	for _, v := range xs {
		delta.add(v - x0)
	}
	dm := delta.total() / float64(n)
	mean = x0 + dm
	if n < 2 {
		return mean, math.NaN()
	}
	var ss statsSum
	for _, v := range xs {
		d := (v - x0) - dm
		ss.add(d * d)
	}
	return mean, ss.total() / float64(n-1)
}

func shiftedSS(xs []float64) (mean, ss float64) {
	n := len(xs)
	if n == 0 {
		return math.NaN(), 0
	}
	x0 := xs[0]
	var delta statsSum
	for _, v := range xs {
		delta.add(v - x0)
	}
	dm := delta.total() / float64(n)
	mean = x0 + dm
	var sumSq statsSum
	for _, v := range xs {
		d := (v - x0) - dm
		sumSq.add(d * d)
	}
	return mean, sumSq.total()
}

type rankedItem struct {
	val   float64
	group int
	sign  int
}

// midranks sorts items by val ascending and returns midranks (1-based) aligned
// with the sorted slice, tie correction sum(t^3 - t), and number of tied items.
func midranks(items []rankedItem) (ranks []float64, tieTerm float64, tieCount int) {
	slices.SortFunc(items, func(a, b rankedItem) int {
		return stdcmp.Compare(a.val, b.val)
	})
	n := len(items)
	ranks = make([]float64, n)
	for i := 0; i < n; {
		j := i + 1
		for j < n && items[j].val == items[i].val {
			j++
		}
		avg := 0.5 * float64(i+1+j)
		for k := i; k < j; k++ {
			ranks[k] = avg
		}
		if t := j - i; t > 1 {
			tf := float64(t)
			tieTerm += tf*tf*tf - tf
			tieCount += t
		}
		i = j
	}
	return ranks, tieTerm, tieCount
}

func quantileType7Sorted(sorted []float64, p float64) float64 {
	n := len(sorted)
	if n == 0 {
		return math.NaN()
	}
	if n == 1 || p <= 0 {
		return sorted[0]
	}
	if p >= 1 {
		return sorted[n-1]
	}
	h := float64(n-1) * p
	lo := int(math.Floor(h))
	hi := int(math.Ceil(h))
	if lo == hi {
		return sorted[lo]
	}
	return sorted[lo] + (h-float64(lo))*(sorted[hi]-sorted[lo])
}

// ---------- Multiple Testing Adjustment ----------

func adjustPValues(rows []AnalysisRow, indices []int, method, family string) {
	if len(indices) == 0 {
		return
	}
	type entry struct {
		rowIdx int
		p      float64
	}
	valid := make([]entry, 0, len(indices))
	for _, idx := range indices {
		inf := rows[idx].Inference
		if inf == nil {
			continue
		}
		inf.AdjustMethod = method
		inf.AdjustFamily = family
		if inf.PValue != nil {
			valid = append(valid, entry{rowIdx: idx, p: *inf.PValue})
		}
	}
	m := len(valid)
	for _, idx := range indices {
		if rows[idx].Inference != nil {
			rows[idx].Inference.FamilySize = m
		}
	}
	if m == 0 {
		return
	}
	if method == "none" {
		for _, e := range valid {
			rows[e.rowIdx].Inference.AdjustedP = fptr(e.p)
		}
		return
	}
	slices.SortStableFunc(valid, func(a, b entry) int {
		return stdcmp.Compare(a.p, b.p)
	})
	adj := make([]float64, m)
	switch method {
	case "holm":
		runningMax := 0.0
		for i, e := range valid {
			val := min(1.0, float64(m-i)*e.p)
			if val > runningMax {
				runningMax = val
			}
			adj[i] = runningMax
		}
	case "bh":
		runningMin := 1.0
		for i := m - 1; i >= 0; i-- {
			val := min(1.0, (float64(m)/float64(i+1))*valid[i].p)
			if val < runningMin {
				runningMin = val
			}
			adj[i] = runningMin
		}
	}
	for i, e := range valid {
		rows[e.rowIdx].Inference.AdjustedP = fptr(adj[i])
	}
}

// ---------- Core Test Implementations ----------

func runTwoSampleT(ctx context.Context, opt *InferenceOptions, x, y []float64, xRows, yRows []int, groupNames []string, field, other string, missing int) (AnalysisRow, error) {
	if err := ctx.Err(); err != nil {
		return AnalysisRow{}, err
	}
	n1, n2 := len(x), len(y)
	srcRows := slices.Concat(xRows, yRows)
	slices.Sort(srcRows)
	inf := &InferenceResult{
		Test:          opt.Test,
		Alternative:   opt.Alternative,
		Alpha:         opt.Alpha,
		EffectName:    "meanDifference",
		StatisticName: "t",
		Groups:        groupNames,
		GroupCounts:   []int{n1, n2},
		Approximation: "exact",
	}
	if opt.Test == "welch_t" {
		inf.Approximation = "welch_satterthwaite"
	}
	row := AnalysisRow{
		Field:      field,
		Other:      other,
		Metric:     opt.Test,
		Count:      n1 + n2,
		Missing:    missing,
		Status:     "ok",
		Inference:  inf,
		sourceRows: srcRows,
	}
	if n1 < 2 || n2 < 2 {
		row.Status = "insufficient"
		inf.Warnings = append(inf.Warnings, fmt.Sprintf("%s requires at least 2 numeric observations in each group (found %d and %d)", opt.Test, n1, n2))
		return row, nil
	}
	m1, v1 := shiftedMeanVar(x)
	m2, v2 := shiftedMeanVar(y)
	diff := m1 - m2
	inf.Effect = fptr(diff)
	row.Estimate = fptr(diff)

	var se, df float64
	if opt.Test == "welch_t" {
		s1 := v1 / float64(n1)
		s2 := v2 / float64(n2)
		se2 := s1 + s2
		if se2 <= 0 {
			row.Status = "constant"
			inf.SE = fptr(0)
			inf.Warnings = append(inf.Warnings, "both groups have zero variance; analytic t-statistic is undefined")
			return row, nil
		}
		se = math.Sqrt(se2)
		denom := (s1*s1)/float64(n1-1) + (s2*s2)/float64(n2-1)
		if denom <= 0 {
			row.Status = "constant"
			inf.SE = fptr(se)
			return row, nil
		}
		df = (se2 * se2) / denom
	} else {
		df = float64(n1 + n2 - 2)
		sp2 := (float64(n1-1)*v1 + float64(n2-1)*v2) / df
		if sp2 <= 0 {
			row.Status = "constant"
			inf.SE = fptr(0)
			inf.DF1 = fptr(df)
			inf.Warnings = append(inf.Warnings, "pooled within-group variance is zero; analytic t-statistic is undefined")
			return row, nil
		}
		se = math.Sqrt(sp2 * (1.0/float64(n1) + 1.0/float64(n2)))
	}
	if math.IsNaN(se) || math.IsInf(se, 0) || math.IsNaN(diff) || math.IsInf(diff, 0) || math.IsNaN(df) || math.IsInf(df, 0) {
		return AnalysisRow{}, errors.New("two-sample t-test variance or difference overflows float64; rescale values")
	}
	tStat := diff / se
	p, logP, err := studentTLogP(tStat, df, opt.Alternative)
	if err != nil {
		return AnalysisRow{}, err
	}
	inf.SE = fptr(se)
	inf.Statistic = fptr(tStat)
	inf.DF1 = fptr(df)
	inf.PValue = fptr(p)
	inf.LogP = fptr(logP)
	if err := fillTConfidenceInterval(inf, diff, se, df, opt.Alternative, opt.Alpha); err != nil {
		return AnalysisRow{}, err
	}
	if opt.Resamples > 0 {
		if err := resampleTwoSample(ctx, opt, x, y, tStat, inf); err != nil {
			return AnalysisRow{}, err
		}
	}
	return row, nil
}

func fillTConfidenceInterval(inf *InferenceResult, est, se, df float64, alt string, alpha float64) error {
	switch alt {
	case "two.sided":
		crit, err := studentTCrit(alpha, df)
		if err != nil {
			return err
		}
		inf.CILower = fptr(est - crit*se)
		inf.CIUpper = fptr(est + crit*se)
	case "greater":
		if alpha < 0.5 {
			crit, err := studentTCrit(2*alpha, df)
			if err != nil {
				return err
			}
			inf.CILower = fptr(est - crit*se)
		} else if alpha == 0.5 {
			inf.CILower = fptr(est)
		} else {
			crit, err := studentTCrit(2*(1-alpha), df)
			if err != nil {
				return err
			}
			inf.CILower = fptr(est + crit*se)
		}
	case "less":
		if alpha < 0.5 {
			crit, err := studentTCrit(2*alpha, df)
			if err != nil {
				return err
			}
			inf.CIUpper = fptr(est + crit*se)
		} else if alpha == 0.5 {
			inf.CIUpper = fptr(est)
		} else {
			crit, err := studentTCrit(2*(1-alpha), df)
			if err != nil {
				return err
			}
			inf.CIUpper = fptr(est - crit*se)
		}
	}
	return nil
}

func runPairedT(ctx context.Context, opt *InferenceOptions, diffs []float64, srcRows []int, groupNames []string, field, other string, excludedPairs int) (AnalysisRow, error) {
	if err := ctx.Err(); err != nil {
		return AnalysisRow{}, err
	}
	n := len(diffs)
	slices.Sort(srcRows)
	inf := &InferenceResult{
		Test:          "paired_t",
		Alternative:   opt.Alternative,
		Alpha:         opt.Alpha,
		EffectName:    "meanPairedDifference",
		StatisticName: "t",
		Groups:        groupNames,
		GroupCounts:   []int{n},
		ExcludedPairs: excludedPairs,
		Approximation: "exact",
	}
	if excludedPairs > 0 {
		inf.Warnings = append(inf.Warnings, fmt.Sprintf("%d incomplete pairs were excluded due to missing numeric values", excludedPairs))
	}
	row := AnalysisRow{
		Field:      field,
		Other:      other,
		Metric:     "paired_t",
		Count:      n,
		Missing:    excludedPairs,
		Status:     "ok",
		Inference:  inf,
		sourceRows: srcRows,
	}
	if n < 2 {
		row.Status = "insufficient"
		inf.Warnings = append(inf.Warnings, fmt.Sprintf("paired_t requires at least 2 complete pairs (found %d)", n))
		return row, nil
	}
	meanD, varD := shiftedMeanVar(diffs)
	inf.Effect = fptr(meanD)
	row.Estimate = fptr(meanD)
	df := float64(n - 1)
	inf.DF1 = fptr(df)
	if math.IsNaN(varD) || math.IsInf(varD, 0) || math.IsNaN(meanD) || math.IsInf(meanD, 0) {
		return AnalysisRow{}, errors.New("paired_t variance or mean difference overflows float64; rescale values")
	}
	if varD <= 0 {
		row.Status = "constant"
		inf.SE = fptr(0)
		inf.Warnings = append(inf.Warnings, "paired differences have zero variance; analytic t-statistic is undefined")
		return row, nil
	}
	se := math.Sqrt(varD / float64(n))
	if math.IsNaN(se) || math.IsInf(se, 0) {
		return AnalysisRow{}, errors.New("paired_t standard error overflows float64; rescale values")
	}
	tStat := meanD / se
	p, logP, err := studentTLogP(tStat, df, opt.Alternative)
	if err != nil {
		return AnalysisRow{}, err
	}
	inf.SE = fptr(se)
	inf.Statistic = fptr(tStat)
	inf.PValue = fptr(p)
	inf.LogP = fptr(logP)
	if err := fillTConfidenceInterval(inf, meanD, se, df, opt.Alternative, opt.Alpha); err != nil {
		return AnalysisRow{}, err
	}
	if opt.Resamples > 0 {
		if err := resamplePaired(ctx, opt, diffs, tStat, inf); err != nil {
			return AnalysisRow{}, err
		}
	}
	return row, nil
}

// mannWhitneyExactCDF computes P(U <= u) for exact Mann-Whitney distribution with no ties.
func mannWhitneyExactCDF(u, n1, n2 int) float64 {
	if u < 0 {
		return 0
	}
	maxU := n1 * n2
	if u >= maxU {
		return 1
	}
	// dp[k][s] = number of ways to pick k elements from {1..m} with shifted rank sum s.
	dp := make([][]float64, n1+1)
	for k := range dp {
		dp[k] = make([]float64, u+1)
	}
	dp[0][0] = 1
	for item := 1; item <= n1+n2; item++ {
		kMax := min(item, n1)
		for k := kMax; k >= 1; k-- {
			shift := item - k
			if shift > u {
				continue
			}
			row := dp[k]
			prev := dp[k-1]
			for s := u; s >= shift; s-- {
				row[s] += prev[s-shift]
			}
		}
	}
	var sum float64
	for s := 0; s <= u; s++ {
		sum += dp[n1][s]
	}
	total := math.Exp(logChoose(n1+n2, n1))
	return min(1.0, sum/total)
}

func runMannWhitney(ctx context.Context, opt *InferenceOptions, x, y []float64, xRows, yRows []int, groupNames []string, field, other string, missing int) (AnalysisRow, error) {
	if err := ctx.Err(); err != nil {
		return AnalysisRow{}, err
	}
	n1, n2 := len(x), len(y)
	srcRows := slices.Concat(xRows, yRows)
	slices.Sort(srcRows)
	inf := &InferenceResult{
		Test:          "mann_whitney",
		Alternative:   opt.Alternative,
		Alpha:         opt.Alpha,
		EffectName:    "hodgesLehmannShift",
		StatisticName: "U",
		Groups:        groupNames,
		GroupCounts:   []int{n1, n2},
	}
	row := AnalysisRow{
		Field:      field,
		Other:      other,
		Metric:     "mann_whitney",
		Count:      n1 + n2,
		Missing:    missing,
		Status:     "ok",
		Inference:  inf,
		sourceRows: srcRows,
	}
	if n1 < 1 || n2 < 1 {
		row.Status = "insufficient"
		inf.Warnings = append(inf.Warnings, fmt.Sprintf("mann_whitney requires at least 1 numeric observation in each group (found %d and %d)", n1, n2))
		return row, nil
	}

	N := n1 + n2
	items := make([]rankedItem, 0, N)
	for _, v := range x {
		items = append(items, rankedItem{val: v, group: 0})
	}
	for _, v := range y {
		items = append(items, rankedItem{val: v, group: 1})
	}
	ranks, tieTerm, tieCount := midranks(items)
	inf.TieCount = tieCount
	if tieCount > 0 {
		inf.Warnings = append(inf.Warnings, fmt.Sprintf("%d tied values detected; using continuity-corrected normal approximation with exact tie variance adjustment", tieCount))
	}
	var rankSum1 statsSum
	for i, it := range items {
		if it.group == 0 {
			rankSum1.add(ranks[i])
		}
	}
	u1 := rankSum1.total() - float64(int64(n1)*int64(n1+1))/2.0
	inf.Statistic = fptr(u1)

	// Hodges-Lehmann location shift estimate.
	n1n2 := int64(n1) * int64(n2)
	var shift float64
	if n1n2 <= 100000 {
		pairDiffs := make([]float64, 0, int(n1n2))
		for _, a := range x {
			for _, b := range y {
				d := a - b
				if math.IsNaN(d) || math.IsInf(d, 0) {
					return AnalysisRow{}, errors.New("mann_whitney pairwise difference overflows float64; rescale values")
				}
				pairDiffs = append(pairDiffs, d)
			}
		}
		slices.Sort(pairDiffs)
		shift = quantileType7Sorted(pairDiffs, 0.5)
	} else {
		xs := slices.Clone(x)
		ys := slices.Clone(y)
		slices.Sort(xs)
		slices.Sort(ys)
		shift = quantileType7Sorted(xs, 0.5) - quantileType7Sorted(ys, 0.5)
		if math.IsNaN(shift) || math.IsInf(shift, 0) {
			return AnalysisRow{}, errors.New("mann_whitney shift estimate overflows float64; rescale values")
		}
	}
	inf.Effect = fptr(shift)
	row.Estimate = fptr(shift)

	mu := float64(n1n2) / 2.0
	var varU float64
	if N > 1 {
		varU = (float64(n1n2) / 12.0) * (float64(N+1) - tieTerm/(float64(N)*float64(N-1)))
	}
	if varU <= 0 {
		row.Status = "constant"
		inf.Warnings = append(inf.Warnings, "all observations are identical across both groups; rank variance is zero")
		return row, nil
	}

	var p, logP float64
	if tieCount == 0 && N <= 50 && n1n2 <= 2000 {
		inf.Approximation = "exact"
		uInt := int(math.Round(u1))
		switch opt.Alternative {
		case "less":
			p = mannWhitneyExactCDF(uInt, n1, n2)
		case "greater":
			p = mannWhitneyExactCDF(n1*n2-uInt, n1, n2)
		case "two.sided":
			tail := min(mannWhitneyExactCDF(uInt, n1, n2), mannWhitneyExactCDF(n1*n2-uInt, n1, n2))
			p = min(1.0, 2.0*tail)
		}
		if p > 0 {
			logP = math.Log(p)
		} else {
			logP = math.Inf(-1)
		}
	} else {
		inf.Approximation = "normal_continuity_tie_corrected"
		sd := math.Sqrt(varU)
		switch opt.Alternative {
		case "two.sided":
			diff := math.Abs(u1 - mu)
			if diff <= 0.5 {
				p, logP = 1.0, 0.0
			} else {
				z := (diff - 0.5) / sd
				logP = min(0.0, logNormSF(z)+math.Ln2)
				p = math.Exp(logP)
			}
		case "greater":
			z := (u1 - mu - 0.5) / sd
			logP = logNormSF(z)
			p = math.Exp(logP)
		case "less":
			z := (u1 - mu + 0.5) / sd
			logP = logNormCDF(z)
			p = math.Exp(logP)
		}
	}
	inf.PValue = fptr(p)
	inf.LogP = fptr(logP)
	if opt.Resamples > 0 {
		if err := resampleTwoSample(ctx, opt, x, y, u1, inf); err != nil {
			return AnalysisRow{}, err
		}
	}
	return row, nil
}

// wilcoxonSignedExactCDF computes P(V <= v) for exact Wilcoxon signed-rank with m <= 40.
func wilcoxonSignedExactCDF(v, m int) float64 {
	if v < 0 {
		return 0
	}
	maxS := m * (m + 1) / 2
	if v >= maxS {
		return 1
	}
	dp := make([]float64, v+1)
	dp[0] = 1
	for r := 1; r <= m; r++ {
		for s := v; s >= r; s-- {
			dp[s] += dp[s-r]
		}
	}
	var sum float64
	for _, c := range dp {
		sum += c
	}
	return min(1.0, math.Ldexp(sum, -m))
}

func runWilcoxonSigned(ctx context.Context, opt *InferenceOptions, diffs []float64, srcRows []int, groupNames []string, field, other string, excludedPairs int) (AnalysisRow, error) {
	if err := ctx.Err(); err != nil {
		return AnalysisRow{}, err
	}
	slices.Sort(srcRows)
	inf := &InferenceResult{
		Test:          "wilcoxon_signed",
		Alternative:   opt.Alternative,
		Alpha:         opt.Alpha,
		EffectName:    "pseudomedian",
		StatisticName: "V",
		Groups:        groupNames,
		GroupCounts:   []int{len(diffs)},
		ExcludedPairs: excludedPairs,
	}
	if excludedPairs > 0 {
		inf.Warnings = append(inf.Warnings, fmt.Sprintf("%d incomplete pairs were excluded due to missing numeric values", excludedPairs))
	}
	row := AnalysisRow{
		Field:      field,
		Other:      other,
		Metric:     "wilcoxon_signed",
		Count:      len(diffs),
		Missing:    excludedPairs,
		Status:     "ok",
		Inference:  inf,
		sourceRows: srcRows,
	}
	if len(diffs) < 1 {
		row.Status = "insufficient"
		inf.Warnings = append(inf.Warnings, "wilcoxon_signed requires at least 1 complete pair")
		return row, nil
	}

	nonZero := make([]float64, 0, len(diffs))
	zeroCount := 0
	for _, d := range diffs {
		if d == 0 {
			zeroCount++
		} else {
			nonZero = append(nonZero, d)
		}
	}
	inf.ZeroDiffs = zeroCount
	if zeroCount > 0 {
		inf.Warnings = append(inf.Warnings, fmt.Sprintf("%d zero-difference pairs were omitted from signed ranks", zeroCount))
	}
	m := len(nonZero)
	if m == 0 {
		row.Status = "constant"
		inf.Effect = fptr(0)
		row.Estimate = fptr(0)
		inf.Statistic = fptr(0)
		inf.Warnings = append(inf.Warnings, "all paired differences are zero; signed-rank statistic is degenerate")
		return row, nil
	}

	// Pseudomedian (median of Walsh averages (d_i + d_j)/2 for i <= j).
	var pseudo float64
	if m <= 500 {
		walsh := make([]float64, 0, m*(m+1)/2)
		for i := 0; i < m; i++ {
			for j := i; j < m; j++ {
				walsh = append(walsh, 0.5*nonZero[i]+0.5*nonZero[j])
			}
		}
		slices.Sort(walsh)
		pseudo = quantileType7Sorted(walsh, 0.5)
	} else {
		cp := slices.Clone(nonZero)
		slices.Sort(cp)
		pseudo = quantileType7Sorted(cp, 0.5)
	}
	inf.Effect = fptr(pseudo)
	row.Estimate = fptr(pseudo)

	items := make([]rankedItem, m)
	for i, d := range nonZero {
		sign := 1
		if d < 0 {
			sign = -1
		}
		items[i] = rankedItem{val: math.Abs(d), sign: sign}
	}
	ranks, tieTerm, tieCount := midranks(items)
	inf.TieCount = tieCount
	if tieCount > 0 {
		inf.Warnings = append(inf.Warnings, fmt.Sprintf("%d tied absolute differences detected; using continuity-corrected normal approximation with exact tie variance adjustment", tieCount))
	}
	var vPos statsSum
	for i, it := range items {
		if it.sign > 0 {
			vPos.add(ranks[i])
		}
	}
	vStat := vPos.total()
	inf.Statistic = fptr(vStat)

	var p, logP float64
	if zeroCount == 0 && tieCount == 0 && m <= 40 {
		inf.Approximation = "exact"
		vInt := int(math.Round(vStat))
		maxS := m * (m + 1) / 2
		switch opt.Alternative {
		case "less":
			p = wilcoxonSignedExactCDF(vInt, m)
		case "greater":
			p = wilcoxonSignedExactCDF(maxS-vInt, m)
		case "two.sided":
			tail := min(wilcoxonSignedExactCDF(vInt, m), wilcoxonSignedExactCDF(maxS-vInt, m))
			p = min(1.0, 2.0*tail)
		}
		if p > 0 {
			logP = math.Log(p)
		} else {
			logP = math.Inf(-1)
		}
	} else {
		inf.Approximation = "normal_continuity_tie_corrected"
		mf := float64(m)
		mu := mf * (mf + 1) / 4.0
		varV := mf*(mf+1)*(2*mf+1)/24.0 - tieTerm/48.0
		if varV <= 0 {
			row.Status = "constant"
			inf.Warnings = append(inf.Warnings, "signed-rank variance is zero")
			return row, nil
		}
		sd := math.Sqrt(varV)
		switch opt.Alternative {
		case "two.sided":
			diff := math.Abs(vStat - mu)
			if diff <= 0.5 {
				p, logP = 1.0, 0.0
			} else {
				z := (diff - 0.5) / sd
				logP = min(0.0, logNormSF(z)+math.Ln2)
				p = math.Exp(logP)
			}
		case "greater":
			z := (vStat - mu - 0.5) / sd
			logP = logNormSF(z)
			p = math.Exp(logP)
		case "less":
			z := (vStat - mu + 0.5) / sd
			logP = logNormCDF(z)
			p = math.Exp(logP)
		}
	}
	inf.PValue = fptr(p)
	inf.LogP = fptr(logP)
	if opt.Resamples > 0 {
		if err := resamplePaired(ctx, opt, diffs, vStat, inf); err != nil {
			return AnalysisRow{}, err
		}
	}
	return row, nil
}

type anovaGroupData struct {
	name   string
	values []float64
	rows   []int
}

func runAnova(ctx context.Context, opt *InferenceOptions, groups []anovaGroupData, field string, missing int) ([]AnalysisRow, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	k := len(groups)
	if k < 2 {
		return nil, fmt.Errorf("anova requires at least 2 groups, found %d", k)
	}
	if k > inferenceMaxAnovaGroups {
		return nil, fmt.Errorf("anova supports at most %d groups, found %d", inferenceMaxAnovaGroups, k)
	}
	names := make([]string, k)
	counts := make([]int, k)
	totalN := 0
	var allRows []int
	for i, g := range groups {
		names[i] = g.name
		counts[i] = len(g.values)
		totalN += len(g.values)
		allRows = append(allRows, g.rows...)
	}
	slices.Sort(allRows)
	inf := &InferenceResult{
		Test:          "anova",
		Alternative:   "two.sided",
		Alpha:         opt.Alpha,
		EffectName:    "etaSquared",
		StatisticName: "F",
		Groups:        names,
		GroupCounts:   counts,
		Approximation: "exact",
	}
	omni := AnalysisRow{
		Field:      field,
		Metric:     "anova",
		Count:      totalN,
		Missing:    missing,
		Status:     "ok",
		Inference:  inf,
		sourceRows: allRows,
	}

	nonEmpty := 0
	for _, g := range groups {
		if len(g.values) > 0 {
			nonEmpty++
		}
	}
	if nonEmpty < 2 || totalN <= nonEmpty {
		omni.Status = "insufficient"
		inf.Warnings = append(inf.Warnings, fmt.Sprintf("anova requires at least 2 nonempty groups and total N > group count (N=%d, groups=%d)", totalN, nonEmpty))
		return []AnalysisRow{omni}, nil
	}

	// Shift all observations by first finite observation for large-offset stability.
	var origin float64
	originSet := false
	for _, g := range groups {
		if len(g.values) > 0 {
			origin = g.values[0]
			originSet = true
			break
		}
	}
	if !originSet {
		omni.Status = "insufficient"
		return []AnalysisRow{omni}, nil
	}
	var grandDelta statsSum
	for _, g := range groups {
		for _, v := range g.values {
			grandDelta.add(v - origin)
		}
	}
	grandMeanDelta := grandDelta.total() / float64(totalN)

	var ssBetween, ssWithin statsSum
	activeK := 0
	for _, g := range groups {
		if len(g.values) == 0 {
			continue
		}
		activeK++
		var gd statsSum
		for _, v := range g.values {
			gd.add(v - origin)
		}
		gmDelta := gd.total() / float64(len(g.values))
		diff := gmDelta - grandMeanDelta
		ssBetween.add(float64(len(g.values)) * diff * diff)
		for _, v := range g.values {
			r := (v - origin) - gmDelta
			ssWithin.add(r * r)
		}
	}
	df1 := float64(activeK - 1)
	df2 := float64(totalN - activeK)
	ssb := ssBetween.total()
	ssw := ssWithin.total()
	msb := ssb / df1
	msw := ssw / df2
	ssTotal := ssb + ssw
	inf.DF1 = fptr(df1)
	inf.DF2 = fptr(df2)
	inf.SSBetween = fptr(ssb)
	inf.SSWithin = fptr(ssw)
	inf.MSBetween = fptr(msb)
	inf.MSWithin = fptr(msw)
	if ssTotal > 0 {
		eta2 := ssb / ssTotal
		inf.EtaSquared = fptr(eta2)
		inf.Effect = fptr(eta2)
	}
	if msw <= 0 {
		omni.Status = "constant"
		if ssb == 0 {
			inf.Warnings = append(inf.Warnings, "all observations across groups are identical; F-statistic is undefined")
		} else {
			inf.Warnings = append(inf.Warnings, "within-group variance is zero; analytic F-statistic is undefined")
		}
	} else {
		fStat := msb / msw
		logP, err := fDistLogSF(fStat, df1, df2)
		if err != nil {
			return nil, err
		}
		p := math.Exp(logP)
		inf.Statistic = fptr(fStat)
		inf.PValue = fptr(p)
		inf.LogP = fptr(logP)
		omni.Estimate = fptr(fStat)
		if opt.Resamples > 0 {
			if err := resampleAnova(ctx, opt, groups, fStat, inf); err != nil {
				return nil, err
			}
		}
	}

	out := []AnalysisRow{omni}
	doPostHoc := true
	if opt.PostHoc != nil {
		doPostHoc = *opt.PostHoc
	}
	if doPostHoc && k >= 2 {
		pairOpt := *opt
		pairOpt.Test = "welch_t"
		pairOpt.Resamples = 0
		pairOpt.Seed = 0
		var contrastIdx []int
		for i := 0; i < k; i++ {
			for j := i + 1; j < k; j++ {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				cRow, err := runTwoSampleT(ctx, &pairOpt, groups[i].values, groups[j].values, groups[i].rows, groups[j].rows, []string{groups[i].name, groups[j].name}, field, groups[i].name+" - "+groups[j].name, 0)
				if err != nil {
					return nil, err
				}
				cRow.Metric = "anova_contrast"
				cRow.Group = []string{groups[i].name, groups[j].name}
				contrastIdx = append(contrastIdx, len(out))
				out = append(out, cRow)
			}
		}
		adjustPValues(out, contrastIdx, opt.Adjust, fmt.Sprintf("anova_pairwise(%d)", len(contrastIdx)))
	}
	return out, nil
}

func runChiSquare(ctx context.Context, opt *InferenceOptions, rowKeys, colKeys []string, counts [][]int, srcRows []int, field, other string, groupLabels []string, missing int) (AnalysisRow, error) {
	if err := ctx.Err(); err != nil {
		return AnalysisRow{}, err
	}
	R, C := len(rowKeys), len(colKeys)
	slices.Sort(srcRows)
	inf := &InferenceResult{
		Test:          "chi_square",
		Alternative:   "two.sided",
		Alpha:         opt.Alpha,
		EffectName:    "cramersV",
		StatisticName: "chi2",
		Groups:        rowKeys,
		Approximation: "chi_square_asymptotic",
	}
	var total int
	rowSums := make([]int, R)
	colSums := make([]int, C)
	for r := 0; r < R; r++ {
		for c := 0; c < C; c++ {
			rowSums[r] += counts[r][c]
			colSums[c] += counts[r][c]
			total += counts[r][c]
		}
	}
	inf.GroupCounts = rowSums
	row := AnalysisRow{
		Group:      groupLabels,
		Field:      field,
		Other:      other,
		Metric:     "chi_square",
		Count:      total,
		Missing:    missing,
		Status:     "ok",
		Inference:  inf,
		sourceRows: srcRows,
	}
	if R < 2 || C < 2 || total == 0 {
		row.Status = "insufficient"
		inf.Warnings = append(inf.Warnings, fmt.Sprintf("chi_square requires at least a 2x2 table with nonempty margins (found %dx%d, N=%d)", R, C, total))
		return row, nil
	}
	df := float64((R - 1) * (C - 1))
	inf.DF1 = fptr(df)

	expected := make([][]float64, R)
	var chi2 statsSum
	minExp := math.Inf(1)
	lt5, lt1 := 0, 0
	for r := 0; r < R; r++ {
		expected[r] = make([]float64, C)
		for c := 0; c < C; c++ {
			e := (float64(rowSums[r]) * float64(colSums[c])) / float64(total)
			expected[r][c] = e
			if e < minExp {
				minExp = e
			}
			if e < 5 {
				lt5++
			}
			if e < 1 {
				lt1++
			}
			if e > 0 {
				d := float64(counts[r][c]) - e
				chi2.add((d * d) / e)
			}
		}
	}
	stat := chi2.total()
	logP, err := gammaIncLogQ(df/2.0, stat/2.0)
	if err != nil {
		return AnalysisRow{}, err
	}
	p := math.Exp(logP)
	cramersV := math.Sqrt(stat / (float64(total) * float64(min(R-1, C-1))))
	inf.Statistic = fptr(stat)
	inf.PValue = fptr(p)
	inf.LogP = fptr(logP)
	inf.CramersV = fptr(cramersV)
	inf.Effect = fptr(cramersV)
	row.Estimate = fptr(stat)
	inf.MinExpected = fptr(minExp)
	inf.SparseCellsLT5 = lt5
	inf.SparseCellsLT1 = lt1
	if R*C <= 64 {
		inf.Expected = expected
	}
	if lt1 > 0 {
		inf.Warnings = append(inf.Warnings, fmt.Sprintf("%d cells have expected count < 1 (min expected %.3g); asymptotic chi-square approximation may be unreliable", lt1, minExp))
	} else if lt5 > 0 {
		inf.Warnings = append(inf.Warnings, fmt.Sprintf("%d cells have expected count < 5 (min expected %.3g); consider Fisher's exact test for 2x2 tables", lt5, minExp))
	}
	if opt.Resamples > 0 {
		if err := resampleContingency(ctx, opt, rowSums, colSums, total, stat, inf); err != nil {
			return AnalysisRow{}, err
		}
	}
	return row, nil
}

func runFisherExact(ctx context.Context, opt *InferenceOptions, rowKeys, colKeys []string, counts [][]int, srcRows []int, field, other string, groupLabels []string, missing int) (AnalysisRow, error) {
	if err := ctx.Err(); err != nil {
		return AnalysisRow{}, err
	}
	R, C := len(rowKeys), len(colKeys)
	if R != 2 || C != 2 {
		return AnalysisRow{}, fmt.Errorf("fisher_exact requires a 2x2 contingency table, found %dx%d; use chi_square for larger tables", R, C)
	}
	a, b, c, d := counts[0][0], counts[0][1], counts[1][0], counts[1][1]
	r1, r2 := a+b, c+d
	c1, c2 := a+c, b+d
	N := r1 + r2
	slices.Sort(srcRows)
	inf := &InferenceResult{
		Test:          "fisher_exact",
		Alternative:   opt.Alternative,
		Alpha:         opt.Alpha,
		EffectName:    "oddsRatio",
		StatisticName: "oddsRatio",
		Groups:        rowKeys,
		GroupCounts:   []int{r1, r2},
		Approximation: "exact_hypergeometric",
	}
	row := AnalysisRow{
		Group:      groupLabels,
		Field:      field,
		Other:      other,
		Metric:     "fisher_exact",
		Count:      N,
		Missing:    missing,
		Status:     "ok",
		Inference:  inf,
		sourceRows: srcRows,
	}
	if N == 0 || r1 == 0 || r2 == 0 || c1 == 0 || c2 == 0 {
		row.Status = "insufficient"
		inf.Warnings = append(inf.Warnings, "fisher_exact requires positive row and column margins")
		return row, nil
	}

	kMin := max(0, r1-c2)
	kMax := min(r1, c1)
	support := kMax - kMin + 1
	if support > inferenceMaxFisherSupport {
		return AnalysisRow{}, fmt.Errorf("fisher_exact hypergeometric support (%d) exceeds maximum of %d", support, inferenceMaxFisherSupport)
	}
	logDenom := logChoose(N, c1)
	logPMF := func(k int) float64 {
		return logChoose(r1, k) + logChoose(r2, c1-k) - logDenom
	}
	obsLogP := logPMF(a)
	var terms []float64
	switch opt.Alternative {
	case "less":
		terms = make([]float64, 0, a-kMin+1)
		for k := kMin; k <= a; k++ {
			if (k-kMin)%4096 == 0 && ctx.Err() != nil {
				return AnalysisRow{}, ctx.Err()
			}
			terms = append(terms, logPMF(k))
		}
	case "greater":
		terms = make([]float64, 0, kMax-a+1)
		for k := a; k <= kMax; k++ {
			if (k-a)%4096 == 0 && ctx.Err() != nil {
				return AnalysisRow{}, ctx.Err()
			}
			terms = append(terms, logPMF(k))
		}
	case "two.sided":
		// R fisher.test minimum-likelihood two-sided exact sum with floating-point tie tolerance.
		threshold := obsLogP + 1e-12
		terms = make([]float64, 0, min(support, 1024))
		for k := kMin; k <= kMax; k++ {
			if (k-kMin)%4096 == 0 && ctx.Err() != nil {
				return AnalysisRow{}, ctx.Err()
			}
			lp := logPMF(k)
			if lp <= threshold {
				terms = append(terms, lp)
			}
		}
	}
	logP := min(0.0, logSumExp(terms))
	p := math.Exp(logP)
	inf.PValue = fptr(p)
	inf.LogP = fptr(logP)
	if b > 0 && c > 0 {
		or := (float64(a) * float64(d)) / (float64(b) * float64(c))
		inf.Effect = fptr(or)
		inf.Statistic = fptr(or)
		row.Estimate = fptr(or)
	} else if a == 0 || d == 0 {
		or := 0.0
		inf.Effect = fptr(or)
		inf.Statistic = fptr(or)
		row.Estimate = fptr(or)
	} else {
		inf.Warnings = append(inf.Warnings, "sample odds ratio is infinite due to a zero off-diagonal cell")
	}
	return row, nil
}

// ---------- Deterministic Seeded Resampling (PCG64, Fixed Reduction Order) ----------

func checkResampleBudget(resamples, n int) error {
	if int64(resamples)*int64(n) > inferenceMaxResampleWork {
		return fmt.Errorf("resampling budget exceeded (%d resamples x %d observations > %d); reduce resamples or sample size", resamples, n, inferenceMaxResampleWork)
	}
	return nil
}

func resampleTwoSample(ctx context.Context, opt *InferenceOptions, x, y []float64, obsStat float64, inf *InferenceResult) error {
	n1, n2 := len(x), len(y)
	N := n1 + n2
	if err := checkResampleBudget(opt.Resamples, N); err != nil {
		return err
	}
	rng := rand.New(rand.NewPCG(opt.Seed, 1))
	pooled := make([]float64, N)
	copy(pooled, x)
	copy(pooled[n1:], y)
	perm := make([]float64, N)

	extreme := 0
	for b := 0; b < opt.Resamples; b++ {
		if b%64 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		copy(perm, pooled)
		for i := N - 1; i > 0; i-- {
			j := rng.IntN(i + 1)
			perm[i], perm[j] = perm[j], perm[i]
		}
		px, py := perm[:n1], perm[n1:]
		var stat float64
		switch opt.Test {
		case "welch_t":
			m1, v1 := shiftedMeanVar(px)
			m2, v2 := shiftedMeanVar(py)
			se := math.Sqrt(v1/float64(n1) + v2/float64(n2))
			if se > 0 {
				stat = (m1 - m2) / se
			}
		case "student_t":
			m1, v1 := shiftedMeanVar(px)
			m2, v2 := shiftedMeanVar(py)
			sp2 := (float64(n1-1)*v1 + float64(n2-1)*v2) / float64(n1+n2-2)
			se := math.Sqrt(sp2 * (1.0/float64(n1) + 1.0/float64(n2)))
			if se > 0 {
				stat = (m1 - m2) / se
			}
		case "mann_whitney":
			items := make([]rankedItem, N)
			for i, v := range px {
				items[i] = rankedItem{val: v, group: 0}
			}
			for i, v := range py {
				items[n1+i] = rankedItem{val: v, group: 1}
			}
			ranks, _, _ := midranks(items)
			var rs statsSum
			for i, it := range items {
				if it.group == 0 {
					rs.add(ranks[i])
				}
			}
			stat = rs.total() - float64(int64(n1)*int64(n1+1))/2.0
		}
		if isExtremeStat(stat, obsStat, opt.Test, opt.Alternative, float64(int64(n1)*int64(n2))/2.0) {
			extreme++
		}
	}
	resP := float64(extreme+1) / float64(opt.Resamples+1)

	// Bootstrap percentile CI matching the reported EffectName estimator.
	boot := make([]float64, opt.Resamples)
	bx := make([]float64, n1)
	by := make([]float64, n2)
	useHLBoot := opt.Test == "mann_whitney" && int64(n1)*int64(n2) <= 4096
	var pairBuf []float64
	if useHLBoot {
		pairBuf = make([]float64, n1*n2)
	}
	for b := 0; b < opt.Resamples; b++ {
		if b%64 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		for i := range n1 {
			bx[i] = x[rng.IntN(n1)]
		}
		for i := range n2 {
			by[i] = y[rng.IntN(n2)]
		}
		if opt.Test == "mann_whitney" {
			if useHLBoot {
				idx := 0
				for _, a := range bx {
					for _, bv := range by {
						pairBuf[idx] = a - bv
						idx++
					}
				}
				slices.Sort(pairBuf)
				boot[b] = quantileType7Sorted(pairBuf, 0.5)
			} else {
				slices.Sort(bx)
				slices.Sort(by)
				boot[b] = quantileType7Sorted(bx, 0.5) - quantileType7Sorted(by, 0.5)
			}
		} else {
			m1, _ := shiftedMeanVar(bx)
			m2, _ := shiftedMeanVar(by)
			boot[b] = m1 - m2
		}
	}
	slices.Sort(boot)
	fillBootstrapCI(inf, boot, opt.Alternative, opt.Alpha)
	inf.Resamples = opt.Resamples
	inf.Seed = opt.Seed
	inf.RNG = "pcg64(seed,1)"
	inf.ResampleP = fptr(resP)
	inf.MonteCarloSE = fptr(math.Sqrt(resP * (1 - resP) / float64(opt.Resamples+1)))
	inf.Warnings = append(inf.Warnings, "permutation p-value assumes exchangeability of group labels under the null hypothesis")
	return nil
}

func resamplePaired(ctx context.Context, opt *InferenceOptions, diffs []float64, obsStat float64, inf *InferenceResult) error {
	n := len(diffs)
	if err := checkResampleBudget(opt.Resamples, n); err != nil {
		return err
	}
	rng := rand.New(rand.NewPCG(opt.Seed, 1))
	flipped := make([]float64, n)
	extreme := 0
	var nullCenter float64
	if opt.Test == "wilcoxon_signed" {
		m := 0
		for _, d := range diffs {
			if d != 0 {
				m++
			}
		}
		nullCenter = float64(int64(m)*int64(m+1)) / 4.0
	}
	for b := 0; b < opt.Resamples; b++ {
		if b%64 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		for i, d := range diffs {
			if rng.IntN(2) == 0 {
				flipped[i] = d
			} else {
				flipped[i] = -d
			}
		}
		var stat float64
		if opt.Test == "paired_t" {
			mD, vD := shiftedMeanVar(flipped)
			if vD > 0 {
				stat = mD / math.Sqrt(vD/float64(n))
			}
		} else {
			items := make([]rankedItem, 0, n)
			for _, d := range flipped {
				if d == 0 {
					continue
				}
				sign := 1
				if d < 0 {
					sign = -1
				}
				items = append(items, rankedItem{val: math.Abs(d), sign: sign})
			}
			ranks, _, _ := midranks(items)
			var rs statsSum
			for i, it := range items {
				if it.sign > 0 {
					rs.add(ranks[i])
				}
			}
			stat = rs.total()
		}
		if isExtremeStat(stat, obsStat, opt.Test, opt.Alternative, nullCenter) {
			extreme++
		}
	}
	resP := float64(extreme+1) / float64(opt.Resamples+1)

	boot := make([]float64, opt.Resamples)
	sample := make([]float64, n)
	useWalshBoot := opt.Test == "wilcoxon_signed" && n <= 128
	var walshBuf []float64
	if useWalshBoot {
		walshBuf = make([]float64, 0, n*(n+1)/2)
	}
	for b := 0; b < opt.Resamples; b++ {
		if b%64 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		for i := range n {
			sample[i] = diffs[rng.IntN(n)]
		}
		if opt.Test == "wilcoxon_signed" {
			if useWalshBoot {
				walshBuf = walshBuf[:0]
				for i := 0; i < n; i++ {
					if sample[i] == 0 {
						continue
					}
					for j := i; j < n; j++ {
						if sample[j] == 0 {
							continue
						}
						walshBuf = append(walshBuf, 0.5*sample[i]+0.5*sample[j])
					}
				}
				if len(walshBuf) == 0 {
					boot[b] = 0
				} else {
					slices.Sort(walshBuf)
					boot[b] = quantileType7Sorted(walshBuf, 0.5)
				}
			} else {
				slices.Sort(sample)
				boot[b] = quantileType7Sorted(sample, 0.5)
			}
		} else {
			mD, _ := shiftedMeanVar(sample)
			boot[b] = mD
		}
	}
	slices.Sort(boot)
	fillBootstrapCI(inf, boot, opt.Alternative, opt.Alpha)
	inf.Resamples = opt.Resamples
	inf.Seed = opt.Seed
	inf.RNG = "pcg64(seed,1)"
	inf.ResampleP = fptr(resP)
	inf.MonteCarloSE = fptr(math.Sqrt(resP * (1 - resP) / float64(opt.Resamples+1)))
	inf.Warnings = append(inf.Warnings, "paired sign-flip permutation assumes symmetric paired differences under the null hypothesis")
	return nil
}

func resampleAnova(ctx context.Context, opt *InferenceOptions, groups []anovaGroupData, obsF float64, inf *InferenceResult) error {
	totalN := 0
	sizes := make([]int, 0, len(groups))
	for _, g := range groups {
		if len(g.values) > 0 {
			sizes = append(sizes, len(g.values))
			totalN += len(g.values)
		}
	}
	if err := checkResampleBudget(opt.Resamples, totalN); err != nil {
		return err
	}
	pooled := make([]float64, 0, totalN)
	for _, g := range groups {
		pooled = append(pooled, g.values...)
	}
	origin := pooled[0]
	centered := make([]float64, totalN)
	var sum statsSum
	for i, v := range pooled {
		centered[i] = v - origin
		sum.add(centered[i])
	}
	grandMean := sum.total() / float64(totalN)
	var ssTotalSum statsSum
	for i := range centered {
		centered[i] -= grandMean
		ssTotalSum.add(centered[i] * centered[i])
	}
	ssTotal := ssTotalSum.total()
	df1 := float64(len(sizes) - 1)
	df2 := float64(totalN - len(sizes))

	rng := rand.New(rand.NewPCG(opt.Seed, 1))
	perm := make([]float64, totalN)
	extreme := 0
	for b := 0; b < opt.Resamples; b++ {
		if b%64 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		copy(perm, centered)
		for i := totalN - 1; i > 0; i-- {
			j := rng.IntN(i + 1)
			perm[i], perm[j] = perm[j], perm[i]
		}
		var ssb statsSum
		pos := 0
		for _, sz := range sizes {
			var gs statsSum
			for _, v := range perm[pos : pos+sz] {
				gs.add(v)
			}
			gm := gs.total() / float64(sz)
			ssb.add(float64(sz) * gm * gm)
			pos += sz
		}
		bVal := ssb.total()
		wVal := max(0.0, ssTotal-bVal)
		var f float64
		if wVal > 0 {
			f = (bVal / df1) / (wVal / df2)
		} else if bVal > 0 {
			f = math.Inf(1)
		}
		if f >= obsF-1e-12*max(1.0, math.Abs(obsF)) {
			extreme++
		}
	}
	resP := float64(extreme+1) / float64(opt.Resamples+1)
	inf.Resamples = opt.Resamples
	inf.Seed = opt.Seed
	inf.RNG = "pcg64(seed,1)"
	inf.ResampleP = fptr(resP)
	inf.MonteCarloSE = fptr(math.Sqrt(resP * (1 - resP) / float64(opt.Resamples+1)))
	inf.Warnings = append(inf.Warnings, "permutation ANOVA p-value assumes exchangeability across groups under the null hypothesis")
	return nil
}

func resampleContingency(ctx context.Context, opt *InferenceOptions, rowSums, colSums []int, total int, obsChi2 float64, inf *InferenceResult) error {
	if err := checkResampleBudget(opt.Resamples, total); err != nil {
		return err
	}
	R, C := len(rowSums), len(colSums)
	colLabels := make([]int, 0, total)
	for c, cnt := range colSums {
		for range cnt {
			colLabels = append(colLabels, c)
		}
	}
	rng := rand.New(rand.NewPCG(opt.Seed, 1))
	perm := make([]int, total)
	table := make([]int, R*C)
	extreme := 0
	for b := 0; b < opt.Resamples; b++ {
		if b%64 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		copy(perm, colLabels)
		for i := total - 1; i > 0; i-- {
			j := rng.IntN(i + 1)
			perm[i], perm[j] = perm[j], perm[i]
		}
		clear(table)
		pos := 0
		for r, cnt := range rowSums {
			for range cnt {
				table[r*C+perm[pos]]++
				pos++
			}
		}
		var chi2 statsSum
		for r := 0; r < R; r++ {
			for c := 0; c < C; c++ {
				e := (float64(rowSums[r]) * float64(colSums[c])) / float64(total)
				if e > 0 {
					d := float64(table[r*C+c]) - e
					chi2.add((d * d) / e)
				}
			}
		}
		if chi2.total() >= obsChi2-1e-12*max(1.0, obsChi2) {
			extreme++
		}
	}
	resP := float64(extreme+1) / float64(opt.Resamples+1)
	inf.Resamples = opt.Resamples
	inf.Seed = opt.Seed
	inf.RNG = "pcg64(seed,1)"
	inf.ResampleP = fptr(resP)
	inf.MonteCarloSE = fptr(math.Sqrt(resP * (1 - resP) / float64(opt.Resamples+1)))
	inf.Warnings = append(inf.Warnings, "permutation chi-square p-value conditions on fixed row and column margins")
	return nil
}

func isExtremeStat(stat, obsStat float64, test, alt string, nullCenter float64) bool {
	tol := 1e-12 * max(1.0, math.Abs(obsStat-nullCenter))
	switch alt {
	case "greater":
		return stat >= obsStat-tol
	case "less":
		return stat <= obsStat+tol
	default:
		return math.Abs(stat-nullCenter) >= math.Abs(obsStat-nullCenter)-tol
	}
}

func fillBootstrapCI(inf *InferenceResult, sorted []float64, alt string, alpha float64) {
	switch alt {
	case "two.sided":
		inf.BootstrapLower = fptr(quantileType7Sorted(sorted, alpha/2))
		inf.BootstrapUpper = fptr(quantileType7Sorted(sorted, 1-alpha/2))
	case "greater":
		inf.BootstrapLower = fptr(quantileType7Sorted(sorted, alpha))
	case "less":
		inf.BootstrapUpper = fptr(quantileType7Sorted(sorted, 1-alpha))
	}
}

// ---------- Main Analysis Entrypoint ----------

func inferenceCategoryLabel(v Value) (string, bool) {
	p := statsCategory(v)
	if p == nil {
		return "", false
	}
	return *p, true
}

func analyzeInference(ctx context.Context, s AnalysisSpec, d *analysisData) ([]AnalysisRow, []string, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	opt := s.Inference
	if opt == nil {
		return nil, nil, errors.New("hypothesis analysis requires inference options")
	}
	var topWarnings []string

	switch opt.Test {
	case "welch_t", "student_t", "mann_whitney":
		return analyzeTwoSample(ctx, s, d)
	case "paired_t", "wilcoxon_signed":
		return analyzePaired(ctx, s, d)
	case "anova":
		return analyzeAnova(ctx, s, d)
	case "chi_square", "fisher_exact":
		return analyzeCategorical(ctx, s, d)
	default:
		return nil, topWarnings, fmt.Errorf("unsupported hypothesis test %q", opt.Test)
	}
}

func analyzeTwoSample(ctx context.Context, s AnalysisSpec, d *analysisData) ([]AnalysisRow, []string, error) {
	opt := s.Inference
	var results []AnalysisRow
	var warnings []string

	if len(s.Groups) == 0 && len(s.Values) == 2 {
		// Wide layout: Values[0] vs Values[1].
		c1, c2 := s.Values[0], s.Values[1]
		var x, y []float64
		var xRows, yRows []int
		missing := 0
		for i := range d.rows {
			if i%256 == 0 && ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			row := d.firstRow + i
			v1, v2 := d.fields[c1][i], d.fields[c2][i]
			if statsNumber(v1) {
				x = append(x, v1.Num)
				xRows = append(xRows, row)
			} else {
				missing++
			}
			if statsNumber(v2) {
				y = append(y, v2.Num)
				yRows = append(yRows, row)
			} else {
				missing++
			}
		}
		var r AnalysisRow
		var err error
		if opt.Test == "mann_whitney" {
			r, err = runMannWhitney(ctx, opt, x, y, xRows, yRows, []string{c1, c2}, c1, c2, missing)
		} else {
			r, err = runTwoSampleT(ctx, opt, x, y, xRows, yRows, []string{c1, c2}, c1, c2, missing)
		}
		if err != nil {
			return nil, nil, err
		}
		results = append(results, r)
		adjustPValues(results, []int{0}, opt.Adjust, "single")
		warnings = append(warnings, r.Inference.Warnings...)
		return results, warnings, nil
	}

	// Long layout: Groups[0] defines 2 levels; each column in Values is tested.
	gCol := s.Groups[0]
	var groupOrder []string
	groupIndices := map[string][]int{}
	missingGroup := 0
	for i := range d.rows {
		if i%256 == 0 && ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		lbl, ok := inferenceCategoryLabel(d.fields[gCol][i])
		if !ok {
			missingGroup++
			continue
		}
		if _, exists := groupIndices[lbl]; !exists {
			groupOrder = append(groupOrder, lbl)
		}
		groupIndices[lbl] = append(groupIndices[lbl], i)
	}
	if len(groupOrder) != 2 {
		if len(groupOrder) > 2 {
			return nil, nil, fmt.Errorf("%s requires exactly 2 groups in %s, found %d; use anova for 3 or more groups", opt.Test, gCol, len(groupOrder))
		}
		return nil, nil, fmt.Errorf("%s requires exactly 2 groups in %s, found %d", opt.Test, gCol, len(groupOrder))
	}
	g1, g2 := groupOrder[0], groupOrder[1]
	idxs := make([]int, 0, len(s.Values))
	for _, valCol := range s.Values {
		var x, y []float64
		var xRows, yRows []int
		missing := missingGroup
		for _, i := range groupIndices[g1] {
			v := d.fields[valCol][i]
			if statsNumber(v) {
				x = append(x, v.Num)
				xRows = append(xRows, d.firstRow+i)
			} else {
				missing++
			}
		}
		for _, i := range groupIndices[g2] {
			v := d.fields[valCol][i]
			if statsNumber(v) {
				y = append(y, v.Num)
				yRows = append(yRows, d.firstRow+i)
			} else {
				missing++
			}
		}
		var r AnalysisRow
		var err error
		if opt.Test == "mann_whitney" {
			r, err = runMannWhitney(ctx, opt, x, y, xRows, yRows, []string{g1, g2}, valCol, g1+" vs "+g2, missing)
		} else {
			r, err = runTwoSampleT(ctx, opt, x, y, xRows, yRows, []string{g1, g2}, valCol, g1+" vs "+g2, missing)
		}
		if err != nil {
			return nil, nil, err
		}
		r.Group = []string{g1, g2}
		idxs = append(idxs, len(results))
		results = append(results, r)
	}
	family := "single"
	if len(idxs) > 1 {
		family = fmt.Sprintf("outcomes(%d)", len(idxs))
	}
	adjustPValues(results, idxs, opt.Adjust, family)
	for _, r := range results {
		warnings = append(warnings, r.Inference.Warnings...)
	}
	return results, warnings, nil
}

func analyzePaired(ctx context.Context, s AnalysisSpec, d *analysisData) ([]AnalysisRow, []string, error) {
	opt := s.Inference
	var results []AnalysisRow
	var warnings []string

	if len(s.Groups) == 0 && len(s.Values) == 2 {
		// Wide matched row-pair columns, optional PairID validation column.
		c1, c2 := s.Values[0], s.Values[1]
		seenPair := map[string]int{}
		var diffs []float64
		var srcRows []int
		excludedPairs := 0
		for i := range d.rows {
			if i%256 == 0 && ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			row := d.firstRow + i
			v1, v2 := d.fields[c1][i], d.fields[c2][i]
			has1, has2 := statsNumber(v1), statsNumber(v2)
			if opt.PairID != "" {
				pid, ok := inferenceCategoryLabel(d.fields[opt.PairID][i])
				if !ok {
					if has1 || has2 {
						return nil, nil, fmt.Errorf("%s%d: missing pairing ID for row with data", opt.PairID, row)
					}
					excludedPairs++
					continue
				}
				if prevRow, dup := seenPair[pid]; dup {
					return nil, nil, fmt.Errorf("%s%d: duplicate pairing ID %q (first seen at %s%d)", opt.PairID, row, pid, opt.PairID, prevRow)
				}
				seenPair[pid] = row
			}
			if !has1 || !has2 {
				excludedPairs++
				continue
			}
			diff := v1.Num - v2.Num
			if math.IsNaN(diff) || math.IsInf(diff, 0) {
				return nil, nil, fmt.Errorf("%s%d: paired difference overflows float64; rescale values", c1, row)
			}
			diffs = append(diffs, diff)
			srcRows = append(srcRows, row)
		}
		var r AnalysisRow
		var err error
		if opt.Test == "wilcoxon_signed" {
			r, err = runWilcoxonSigned(ctx, opt, diffs, srcRows, []string{c1, c2}, c1, c2, excludedPairs)
		} else {
			r, err = runPairedT(ctx, opt, diffs, srcRows, []string{c1, c2}, c1, c2, excludedPairs)
		}
		if err != nil {
			return nil, nil, err
		}
		results = append(results, r)
		adjustPValues(results, []int{0}, opt.Adjust, "single")
		warnings = append(warnings, r.Inference.Warnings...)
		return results, warnings, nil
	}

	// Long paired layout: PairID + Groups[0] (2 conditions) + Values.
	gCol := s.Groups[0]
	pCol := opt.PairID
	var condOrder []string
	condIndex := map[string]int{}
	type pairSlot struct {
		rows [2]int // 1-based row numbers; 0 means unseen
		idx  [2]int // 0-based indices into d.fields
	}
	var pairOrder []string
	pairs := map[string]*pairSlot{}
	for i := range d.rows {
		if i%256 == 0 && ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		row := d.firstRow + i
		pid, hasPID := inferenceCategoryLabel(d.fields[pCol][i])
		cond, hasCond := inferenceCategoryLabel(d.fields[gCol][i])
		if !hasPID && !hasCond {
			continue
		}
		if !hasPID {
			return nil, nil, fmt.Errorf("%s%d: missing pairing ID", pCol, row)
		}
		if !hasCond {
			return nil, nil, fmt.Errorf("%s%d: missing group condition for pairing ID %q", gCol, row, pid)
		}
		ci, exists := condIndex[cond]
		if !exists {
			if len(condOrder) >= 2 {
				return nil, nil, fmt.Errorf("%s%d: %s requires exactly 2 paired conditions in %s, found %q", gCol, row, opt.Test, gCol, cond)
			}
			ci = len(condOrder)
			condIndex[cond] = ci
			condOrder = append(condOrder, cond)
		}
		slot := pairs[pid]
		if slot == nil {
			slot = &pairSlot{}
			pairs[pid] = slot
			pairOrder = append(pairOrder, pid)
		}
		if slot.rows[ci] != 0 {
			return nil, nil, fmt.Errorf("%s%d: duplicate pairing ID %q in group %q (first seen at %s%d)", pCol, row, pid, cond, pCol, slot.rows[ci])
		}
		slot.rows[ci] = row
		slot.idx[ci] = i
	}
	if len(condOrder) != 2 {
		return nil, nil, fmt.Errorf("%s requires exactly 2 paired conditions in %s, found %d", opt.Test, gCol, len(condOrder))
	}
	// Strictly reject unpaired IDs (present in only one condition).
	for _, pid := range pairOrder {
		slot := pairs[pid]
		if slot.rows[0] == 0 {
			return nil, nil, fmt.Errorf("%s%d: unpaired pairing ID %q appears only in group %q", pCol, slot.rows[1], pid, condOrder[1])
		}
		if slot.rows[1] == 0 {
			return nil, nil, fmt.Errorf("%s%d: unpaired pairing ID %q appears only in group %q", pCol, slot.rows[0], pid, condOrder[0])
		}
	}

	idxs := make([]int, 0, len(s.Values))
	for _, valCol := range s.Values {
		var diffs []float64
		var srcRows []int
		excludedPairs := 0
		for _, pid := range pairOrder {
			slot := pairs[pid]
			v1 := d.fields[valCol][slot.idx[0]]
			v2 := d.fields[valCol][slot.idx[1]]
			if !statsNumber(v1) || !statsNumber(v2) {
				excludedPairs++
				continue
			}
			diff := v1.Num - v2.Num
			if math.IsNaN(diff) || math.IsInf(diff, 0) {
				return nil, nil, fmt.Errorf("%s%d: paired difference overflows float64; rescale values", valCol, slot.rows[0])
			}
			diffs = append(diffs, diff)
			srcRows = append(srcRows, slot.rows[0], slot.rows[1])
		}
		var r AnalysisRow
		var err error
		if opt.Test == "wilcoxon_signed" {
			r, err = runWilcoxonSigned(ctx, opt, diffs, srcRows, condOrder, valCol, condOrder[0]+" - "+condOrder[1], excludedPairs)
		} else {
			r, err = runPairedT(ctx, opt, diffs, srcRows, condOrder, valCol, condOrder[0]+" - "+condOrder[1], excludedPairs)
		}
		if err != nil {
			return nil, nil, err
		}
		r.Group = slices.Clone(condOrder)
		idxs = append(idxs, len(results))
		results = append(results, r)
	}
	family := "single"
	if len(idxs) > 1 {
		family = fmt.Sprintf("outcomes(%d)", len(idxs))
	}
	adjustPValues(results, idxs, opt.Adjust, family)
	for _, r := range results {
		warnings = append(warnings, r.Inference.Warnings...)
	}
	return results, warnings, nil
}

func analyzeAnova(ctx context.Context, s AnalysisSpec, d *analysisData) ([]AnalysisRow, []string, error) {
	opt := s.Inference
	var allResults []AnalysisRow
	var warnings []string

	if len(s.Groups) == 0 && len(s.Values) >= 2 {
		// Wide one-way ANOVA: each column in s.Values is a group.
		groups := make([]anovaGroupData, len(s.Values))
		missing := 0
		for gIdx, col := range s.Values {
			groups[gIdx].name = col
			for i := range d.rows {
				if i%256 == 0 && ctx.Err() != nil {
					return nil, nil, ctx.Err()
				}
				v := d.fields[col][i]
				if statsNumber(v) {
					groups[gIdx].values = append(groups[gIdx].values, v.Num)
					groups[gIdx].rows = append(groups[gIdx].rows, d.firstRow+i)
				} else {
					missing++
				}
			}
		}
		rows, err := runAnova(ctx, opt, groups, strings.Join(s.Values, ","), missing)
		if err != nil {
			return nil, nil, err
		}
		for _, r := range rows {
			warnings = append(warnings, r.Inference.Warnings...)
		}
		return rows, warnings, nil
	}

	// Long one-way ANOVA: Groups[0] defines groups, each column in Values is analyzed.
	gCol := s.Groups[0]
	var groupOrder []string
	groupIndices := map[string][]int{}
	missingGroup := 0
	for i := range d.rows {
		if i%256 == 0 && ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		lbl, ok := inferenceCategoryLabel(d.fields[gCol][i])
		if !ok {
			missingGroup++
			continue
		}
		if _, exists := groupIndices[lbl]; !exists {
			if len(groupOrder) >= inferenceMaxAnovaGroups {
				return nil, nil, fmt.Errorf("anova supports at most %d groups in %s", inferenceMaxAnovaGroups, gCol)
			}
			groupOrder = append(groupOrder, lbl)
		}
		groupIndices[lbl] = append(groupIndices[lbl], i)
	}
	var omniIndices []int
	for _, valCol := range s.Values {
		groups := make([]anovaGroupData, len(groupOrder))
		missing := missingGroup
		for gi, gName := range groupOrder {
			groups[gi].name = gName
			for _, i := range groupIndices[gName] {
				v := d.fields[valCol][i]
				if statsNumber(v) {
					groups[gi].values = append(groups[gi].values, v.Num)
					groups[gi].rows = append(groups[gi].rows, d.firstRow+i)
				} else {
					missing++
				}
			}
		}
		rows, err := runAnova(ctx, opt, groups, valCol, missing)
		if err != nil {
			return nil, nil, err
		}
		omniIndices = append(omniIndices, len(allResults))
		allResults = append(allResults, rows...)
	}
	if len(omniIndices) > 1 {
		adjustPValues(allResults, omniIndices, opt.Adjust, fmt.Sprintf("anova_outcomes(%d)", len(omniIndices)))
	} else if len(omniIndices) == 1 {
		adjustPValues(allResults, omniIndices, "none", "omnibus")
	}
	for _, r := range allResults {
		warnings = append(warnings, r.Inference.Warnings...)
	}
	return allResults, warnings, nil
}

func analyzeCategorical(ctx context.Context, s AnalysisSpec, d *analysisData) ([]AnalysisRow, []string, error) {
	opt := s.Inference
	rCol, cCol := s.Values[0], s.Values[1]

	type stratum struct {
		labels  []string
		indices []int
	}
	var strata []stratum
	byKey := map[[4]string]int{}
	for i := range d.rows {
		if i%256 == 0 && ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		var key [4]string
		for j, gCol := range s.Groups {
			key[j] = analysisLabel(d.fields[gCol][i])
		}
		idx, ok := byKey[key]
		if !ok {
			if len(strata) >= statsMaxRows {
				return nil, nil, statsLimitError()
			}
			idx = len(strata)
			byKey[key] = idx
			strata = append(strata, stratum{labels: slices.Clone(key[:len(s.Groups)])})
		}
		strata[idx].indices = append(strata[idx].indices, i)
	}

	results := make([]AnalysisRow, 0, len(strata))
	idxs := make([]int, 0, len(strata))
	var warnings []string
	for _, st := range strata {
		var rowOrder, colOrder []string
		rowIdxMap := map[string]int{}
		colIdxMap := map[string]int{}
		type obsPair struct{ r, c, row int }
		obs := make([]obsPair, 0, len(st.indices))
		missing := 0
		for idx, i := range st.indices {
			if idx%256 == 0 && ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			rl, ok1 := inferenceCategoryLabel(d.fields[rCol][i])
			cl, ok2 := inferenceCategoryLabel(d.fields[cCol][i])
			if !ok1 || !ok2 {
				missing++
				continue
			}
			ri, ok := rowIdxMap[rl]
			if !ok {
				ri = len(rowOrder)
				rowIdxMap[rl] = ri
				rowOrder = append(rowOrder, rl)
			}
			ci, ok := colIdxMap[cl]
			if !ok {
				ci = len(colOrder)
				colIdxMap[cl] = ci
				colOrder = append(colOrder, cl)
			}
			if len(rowOrder)*len(colOrder) > inferenceMaxTableCells {
				return nil, nil, fmt.Errorf("contingency table exceeds %d cells", inferenceMaxTableCells)
			}
			obs = append(obs, obsPair{r: ri, c: ci, row: d.firstRow + i})
		}
		counts := make([][]int, len(rowOrder))
		for r := range counts {
			counts[r] = make([]int, len(colOrder))
		}
		srcRows := make([]int, 0, len(obs))
		for _, o := range obs {
			counts[o.r][o.c]++
			srcRows = append(srcRows, o.row)
		}
		var res AnalysisRow
		var err error
		if opt.Test == "fisher_exact" {
			res, err = runFisherExact(ctx, opt, rowOrder, colOrder, counts, srcRows, rCol, cCol, st.labels, missing)
		} else {
			res, err = runChiSquare(ctx, opt, rowOrder, colOrder, counts, srcRows, rCol, cCol, st.labels, missing)
		}
		if err != nil {
			return nil, nil, err
		}
		idxs = append(idxs, len(results))
		results = append(results, res)
	}
	family := "single"
	if len(idxs) > 1 {
		family = fmt.Sprintf("strata(%d)", len(idxs))
	}
	adjustPValues(results, idxs, opt.Adjust, family)
	for _, r := range results {
		warnings = append(warnings, r.Inference.Warnings...)
	}
	return results, warnings, nil
}
