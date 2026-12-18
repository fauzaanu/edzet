package spreadsheets

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
)

const (
	mixedMaxN           = 20_000
	mixedMaxPredictors  = 16
	mixedMinGroups      = 2
	mixedMaxGroups      = 2_000
	mixedSingularTol    = 1e-5 // matches lme4::isSingular tolerance requirement
	mixedMaxBLUPPublish = 256
)

// MixedOptions configures method: "mixed" (Random-Intercept Linear Mixed Model).
type MixedOptions struct {
	Estimator string  `json:"estimator,omitempty" yaml:"estimator,omitempty"` // "reml" (default) or "ml"
	Group     string  `json:"group,omitempty" yaml:"group,omitempty"`         // optional alias synced with Groups[0]
	Alpha     float64 `json:"alpha,omitempty" yaml:"alpha,omitempty"`         // default 0.05
}

type MixedFixedEffect struct {
	Term     string  `json:"term"`
	Estimate float64 `json:"estimate"`
	SE       float64 `json:"se"`
	TValue   float64 `json:"tValue"`
	DF       float64 `json:"df"`
	PValue   float64 `json:"pValue"`
	LogP     float64 `json:"logP"`
	CILower  float64 `json:"ciLower"`
	CIUpper  float64 `json:"ciUpper"`
}

type MixedRandomEffect struct {
	Group         string  `json:"group"`
	Count         int     `json:"count"`
	Intercept     float64 `json:"intercept"`
	ConditionalSE float64 `json:"conditionalSE"`
	CILower       float64 `json:"ciLower"`
	CIUpper       float64 `json:"ciUpper"`
}

// MixedResult holds structured REML/ML random-intercept linear mixed model output.
type MixedResult struct {
	Estimator              string              `json:"estimator"`
	OutcomeField           string              `json:"outcomeField"`
	GroupField             string              `json:"groupField"`
	Alpha                  float64             `json:"alpha"`
	Observations           int                 `json:"observations"`
	Groups                 int                 `json:"groups"`
	ResidualDF             int                 `json:"residualDF"`
	Theta                  float64             `json:"theta"`
	SigmaGroup             float64             `json:"sigmaGroup"`
	SigmaResidual          float64             `json:"sigmaResidual"`
	ICC                    float64             `json:"icc"`
	IsSingular             bool                `json:"isSingular"`
	SingularTolerance      float64             `json:"singularTolerance"`
	LogLik                 float64             `json:"logLik"`
	Criterion              float64             `json:"criterion"`
	AIC                    float64             `json:"aic"`
	BIC                    float64             `json:"bic"`
	FixedEffects           []MixedFixedEffect  `json:"fixedEffects"`
	RandomEffectsTotal     int                 `json:"randomEffectsTotal"`
	RandomEffectsTruncated bool                `json:"randomEffectsTruncated,omitempty"`
	RandomEffects          []MixedRandomEffect `json:"randomEffects"`
	Warnings               []string            `json:"warnings,omitempty"`
}

func normalizeMixed(s *AnalysisSpec) error {
	if s.Weight != "" {
		return errors.New("mixed effects model does not accept frequency weights")
	}
	var opt MixedOptions
	if s.Mixed != nil {
		opt = *s.Mixed
	}
	if opt.Estimator == "" {
		opt.Estimator = "reml"
	}
	if opt.Estimator != "reml" && opt.Estimator != "ml" {
		return errors.New("mixed.estimator must be reml or ml")
	}
	if opt.Alpha == 0 {
		opt.Alpha = 0.05
	}
	if !(opt.Alpha > 0 && opt.Alpha < 1) || math.IsNaN(opt.Alpha) {
		return errors.New("mixed.alpha must be strictly between 0 and 1")
	}
	// Sync Groups[0] and Mixed.Group cleanly.
	if len(s.Groups) > 1 {
		return errors.New("random-intercept mixed model requires exactly one clustering group column")
	}
	if len(s.Groups) == 1 && opt.Group != "" && s.Groups[0] != opt.Group {
		return errors.New("mixed.group must match groups[0] when both are specified")
	}
	if len(s.Groups) == 0 && opt.Group != "" {
		s.Groups = []string{opt.Group}
	}
	if len(s.Groups) != 1 {
		return errors.New("random-intercept mixed model requires a clustering group column in groups[0] (or mixed.group)")
	}
	opt.Group = s.Groups[0]
	if len(s.Values) < 1 || len(s.Values) > mixedMaxPredictors+1 {
		return fmt.Errorf("mixed model requires outcome in values[0] and 0–%d numeric fixed predictors in values[1:]", mixedMaxPredictors)
	}
	s.Mixed = &opt
	return nil
}

type mixedGroupSummary struct {
	label string
	n     int
	xbar  []float64 // standardized fixed-effect means (length p, xbar[0] = 1)
	ybar  float64   // centered outcome mean
}

type mixedModelData struct {
	n           int
	p           int // 1 + pPred
	pPred       int
	groups      []mixedGroupSummary
	xtxWithin   [][]float64 // p×p within-group X^T X
	xtyWithin   []float64   // length p within-group X^T y
	rWithin     [][]float64 // (pPred+1)×(pPred+1) upper-triangular R from QR([X_w[:,1:], y_w])
	rssWithin0  float64     // for pPred == 0: exact sum of squared within-group y deviations
	sumLogSD    float64     // sum_k log(x_sd[k]) for original-scale REML constant
	reml        bool
}

type mixedEvalResult struct {
	betaS         []float64
	chol          [][]float64
	logDetXtVinvX float64
	logDetV       float64
	rss           float64
	sigma2        float64
	criterion     float64
	ok            bool
}

func (m *mixedModelData) evalTheta(theta float64) mixedEvalResult {
	if theta < 0 || math.IsNaN(theta) || math.IsInf(theta, 0) {
		return mixedEvalResult{ok: false}
	}
	p := m.p
	th2 := theta * theta
	xtx := make([][]float64, p)
	for a := range p {
		xtx[a] = make([]float64, p)
		copy(xtx[a], m.xtxWithin[a])
	}
	xty := slices.Clone(m.xtyWithin)
	var logDetV statsSum
	for _, g := range m.groups {
		nf := float64(g.n)
		denom := 1.0 + nf*th2
		logDetV.add(math.Log(denom))
		w := nf / denom
		for a := range p {
			wxa := w * g.xbar[a]
			xty[a] += wxa * g.ybar
			for b := a; b < p; b++ {
				xtx[a][b] += wxa * g.xbar[b]
			}
		}
	}
	for a := range p {
		for b := a + 1; b < p; b++ {
			xtx[b][a] = xtx[a][b]
		}
	}
	chol, logDetXtVinvX, ok := choleskyDecomp(xtx)
	if !ok {
		return mixedEvalResult{ok: false}
	}
	betaS := choleskySolve(chol, xty)

	// Cancellation-free RSS = rss_within(betaS) + rss_between(betaS, theta).
	var rssWithin float64
	if m.pPred == 0 {
		rssWithin = m.rssWithin0
	} else {
		var s statsSum
		for r := range m.pPred {
			var lin statsSum
			for c := r; c < m.pPred; c++ {
				lin.add(m.rWithin[r][c] * betaS[c+1])
			}
			diff := m.rWithin[r][m.pPred] - lin.total()
			s.add(diff * diff)
		}
		tail := m.rWithin[m.pPred][m.pPred]
		s.add(tail * tail)
		rssWithin = s.total()
	}
	var rssBetween statsSum
	for _, g := range m.groups {
		nf := float64(g.n)
		w := nf / (1.0 + nf*th2)
		var pred statsSum
		for a := range p {
			pred.add(g.xbar[a] * betaS[a])
		}
		d := g.ybar - pred.total()
		rssBetween.add(w * d * d)
	}
	rss := rssWithin + rssBetween.total()
	if !(rss > 0) || math.IsNaN(rss) || math.IsInf(rss, 0) {
		return mixedEvalResult{ok: false}
	}
	ldv := logDetV.total()
	var sigma2, crit float64
	if m.reml {
		df := float64(m.n - p)
		sigma2 = rss / df
		crit = df*(1.0+math.Log(2*math.Pi)+math.Log(sigma2)) + ldv + logDetXtVinvX + 2.0*m.sumLogSD
	} else {
		nf := float64(m.n)
		sigma2 = rss / nf
		crit = nf*(1.0+math.Log(2*math.Pi)+math.Log(sigma2)) + ldv
	}
	return mixedEvalResult{
		betaS:         betaS,
		chol:          chol,
		logDetXtVinvX: logDetXtVinvX,
		logDetV:       ldv,
		rss:           rss,
		sigma2:        sigma2,
		criterion:     crit,
		ok:            true,
	}
}

// negLogLikREMLUnprofiled evaluates -logLik_REML(sigmaU2, sigmaE2) for Satterthwaite Hessian.
func (m *mixedModelData) negLogLikREMLUnprofiled(sigmaU2, sigmaE2 float64) (float64, bool) {
	if !(sigmaE2 > 0) || sigmaU2 < 0 {
		return 0, false
	}
	theta := math.Sqrt(sigmaU2 / sigmaE2)
	ev := m.evalTheta(theta)
	if !ev.ok {
		return 0, false
	}
	df := float64(m.n - m.p)
	nll := 0.5 * (df*math.Log(2*math.Pi) + df*math.Log(sigmaE2) + ev.logDetV + ev.logDetXtVinvX + 2.0*m.sumLogSD + ev.rss/sigmaE2)
	return nll, !math.IsNaN(nll) && !math.IsInf(nll, 0)
}

func analyzeMixed(ctx context.Context, s AnalysisSpec, d *analysisData) ([]AnalysisRow, []string, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err := normalizeMixed(&s); err != nil {
		return nil, nil, err
	}
	opt := s.Mixed
	groupCol := s.Groups[0]
	outcomeCol := s.Values[0]
	predCols := s.Values[1:]
	pPred := len(predCols)
	p := 1 + pPred

	for _, col := range append([]string{groupCol}, s.Values...) {
		if len(d.fields[col]) != d.rows {
			return nil, nil, fmt.Errorf("mixed model field %s does not span the source", col)
		}
	}

	// First pass: count complete rows and groups before allocating matrices.
	nComplete := 0
	groupSizes := map[string]int{}
	groupDisplays := map[string]string{}
	var groupOrder []string
	for i := range d.rows {
		if i%256 == 0 && ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		gv := d.fields[groupCol][i]
		cat := statsCategory(gv)
		if cat == nil {
			continue
		}
		ok := true
		for _, col := range s.Values {
			if !statsNumber(d.fields[col][i]) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		nComplete++
		if nComplete > mixedMaxN {
			return nil, nil, fmt.Errorf("mixed model supports at most %d complete observations", mixedMaxN)
		}
		key := *cat
		if _, exists := groupSizes[key]; !exists {
			if len(groupOrder) >= mixedMaxGroups {
				return nil, nil, fmt.Errorf("mixed model supports at most %d groups", mixedMaxGroups)
			}
			groupOrder = append(groupOrder, key)
			groupDisplays[key] = gv.String()
		}
		groupSizes[key]++
	}
	displayCount := make(map[string]int, len(groupOrder))
	for _, key := range groupOrder {
		displayCount[groupDisplays[key]]++
	}
	groupLabels := make([]string, len(groupOrder))
	for gi, key := range groupOrder {
		if displayCount[groupDisplays[key]] > 1 {
			groupLabels[gi] = key
		} else {
			groupLabels[gi] = groupDisplays[key]
		}
	}
	nGroups := len(groupOrder)
	if nGroups < mixedMinGroups {
		return nil, nil, fmt.Errorf("random-intercept mixed model requires at least %d distinct groups (found %d)", mixedMinGroups, nGroups)
	}
	if nComplete <= p+1 {
		return nil, nil, fmt.Errorf("mixed model requires at least %d complete observations for %d fixed parameters (found %d)", p+2, p, nComplete)
	}
	hasRepeated := false
	for _, sz := range groupSizes {
		if sz >= 2 {
			hasRepeated = true
			break
		}
	}
	if !hasRepeated {
		return nil, nil, errors.New("random-intercept mixed model requires repeated observations within at least one group (all groups have size 1)")
	}

	// Reserve workspace BEFORE allocating observation/QR buffers.
	wsBytes := int64(nComplete)*int64(p+2)*16 + int64(nGroups)*int64(p+2)*16 + 131072
	release, err := reserveSpecialistWorkspace(wsBytes)
	if err != nil {
		return nil, nil, err
	}
	defer release()

	// Extract complete cases.
	groupIndex := make(map[string]int, nGroups)
	for gi, lbl := range groupOrder {
		groupIndex[lbl] = gi
	}
	yRaw := make([]float64, nComplete)
	xRaw := make([][]float64, pPred)
	for j := range pPred {
		xRaw[j] = make([]float64, nComplete)
	}
	grpOf := make([]int, nComplete)
	rows := make([]int, nComplete)

	idx := 0
	for i := range d.rows {
		if i%256 == 0 && ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		gv := d.fields[groupCol][i]
		cat := statsCategory(gv)
		if cat == nil {
			continue
		}
		ok := true
		for _, col := range s.Values {
			if !statsNumber(d.fields[col][i]) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		yRaw[idx] = d.fields[outcomeCol][i].Num
		for j, col := range predCols {
			xRaw[j][idx] = d.fields[col][i].Num
		}
		grpOf[idx] = groupIndex[*cat]
		rows[idx] = d.firstRow + i
		idx++
	}
	missing := d.rows - nComplete

	// Center and scale outcome y internally (overflow-safe even for |y| ~ 1e200),
	// and standardize fixed predictors for numerical stability.
	var yMeanAcc statsSum
	invN := 1.0 / float64(nComplete)
	for _, yv := range yRaw {
		yMeanAcc.add(yv * invN)
	}
	yMean := yMeanAcc.total()
	yScale := 0.0
	for _, yv := range yRaw {
		if d := math.Abs(yv - yMean); d > yScale {
			yScale = d
		}
	}
	if !(yScale > 0) || math.IsNaN(yScale) || math.IsInf(yScale, 0) {
		if math.IsInf(yScale, 0) || math.IsNaN(yScale) {
			return nil, nil, fmt.Errorf("outcome %s exceeds numeric range; rescale values", outcomeCol)
		}
		return nil, nil, fmt.Errorf("outcome %s is constant; cannot fit mixed effects model", outcomeCol)
	}
	yC := make([]float64, nComplete)
	for i := range nComplete {
		yC[i] = (yRaw[i] - yMean) / yScale
	}
	_, yCVar := shiftedMeanVar(yC)
	if !(yCVar > 0) {
		return nil, nil, fmt.Errorf("outcome %s is constant; cannot fit mixed effects model", outcomeCol)
	}

	xMeans := make([]float64, pPred)
	xSDs := make([]float64, pPred)
	xS := make([][]float64, pPred)
	sumLogSD := 0.0
	for j := range pPred {
		m, v := shiftedMeanVar(xRaw[j])
		sd := 0.0
		if v > 0 {
			sd = math.Sqrt(v)
		}
		if !isNonConstantSD(sd, m) {
			return nil, nil, fmt.Errorf("predictor %s has zero variance and cannot be included in mixed model", predCols[j])
		}
		xMeans[j] = m
		xSDs[j] = sd
		sumLogSD += math.Log(sd)
		col := make([]float64, nComplete)
		inv := 1.0 / sd
		for i := range nComplete {
			col[i] = (xRaw[j][i] - m) * inv
		}
		xS[j] = col
	}

	// Build per-group means in fixed row order.
	grpCounts := make([]int, nGroups)
	grpYSum := make([]statsSum, nGroups)
	grpXSum := make([][]statsSum, nGroups)
	for g := range nGroups {
		grpXSum[g] = make([]statsSum, pPred)
	}
	for i := range nComplete {
		g := grpOf[i]
		grpCounts[g]++
		grpYSum[g].add(yC[i])
		for j := range pPred {
			grpXSum[g][j].add(xS[j][i])
		}
	}

	groups := make([]mixedGroupSummary, nGroups)
	for g := range nGroups {
		nf := float64(grpCounts[g])
		xb := make([]float64, p)
		xb[0] = 1.0
		for j := range pPred {
			xb[j+1] = grpXSum[g][j].total() / nf
		}
		groups[g] = mixedGroupSummary{
			label: groupLabels[g],
			n:     grpCounts[g],
			xbar:  xb,
			ybar:  grpYSum[g].total() / nf,
		}
	}

	// Build cancellation-free within-group QR reduction of [X_w[:,1:], y_w].
	xtxWithin := make([][]float64, p)
	for a := range p {
		xtxWithin[a] = make([]float64, p)
	}
	xtyWithin := make([]float64, p)
	var rWithin [][]float64
	var rssWithin0 float64

	if pPred == 0 {
		var sSum statsSum
		for i := range nComplete {
			d := yC[i] - groups[grpOf[i]].ybar
			sSum.add(d * d)
		}
		rssWithin0 = sSum.total()
	} else {
		colsQR := pPred + 1
		aMat := make([][]float64, nComplete)
		flatQR := make([]float64, nComplete*colsQR)
		for i := range nComplete {
			if i%512 == 0 && ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			g := groups[grpOf[i]]
			row := flatQR[i*colsQR : (i+1)*colsQR]
			for j := range pPred {
				row[j] = xS[j][i] - g.xbar[j+1]
			}
			row[pPred] = yC[i] - g.ybar
			aMat[i] = row
		}
		var qrErr error
		rWithin, qrErr = householderQRThinR(ctx, aMat, colsQR)
		if qrErr != nil {
			return nil, nil, qrErr
		}
		for a := range pPred {
			var xy statsSum
			for r := 0; r <= a; r++ {
				xy.add(rWithin[r][a] * rWithin[r][pPred])
			}
			xtyWithin[a+1] = xy.total()
			for b := a; b < pPred; b++ {
				var xx statsSum
				for r := 0; r <= a; r++ {
					xx.add(rWithin[r][a] * rWithin[r][b])
				}
				v := xx.total()
				xtxWithin[a+1][b+1] = v
				xtxWithin[b+1][a+1] = v
			}
		}
	}

	md := &mixedModelData{
		n:          nComplete,
		p:          p,
		pPred:      pPred,
		groups:     groups,
		xtxWithin:  xtxWithin,
		xtyWithin:  xtyWithin,
		rWithin:    rWithin,
		rssWithin0: rssWithin0,
		sumLogSD:   sumLogSD,
		reml:       opt.Estimator == "reml",
	}

	// Verify full fixed-effect rank at theta = 0 before optimizing.
	eval0 := md.evalTheta(0)
	if !eval0.ok {
		return nil, nil, errors.New("fixed-effect design matrix is rank-deficient or residual variance is zero")
	}

	// Deterministic grid + Brent 1D minimization of profiled -2*logLik over theta >= 0.
	const nGrid = 73 // 10^-6 .. 10^3 in 1/8-decade steps
	thetas := make([]float64, nGrid+1)
	crits := make([]float64, nGrid+1)
	thetas[0] = 0
	crits[0] = eval0.criterion
	bestIdx := 0
	bestCrit := eval0.criterion

	for m := range nGrid {
		if m%16 == 0 && ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		th := math.Pow(10.0, -6.0+float64(m)/8.0)
		ev := md.evalTheta(th)
		thetas[m+1] = th
		if ev.ok {
			crits[m+1] = ev.criterion
			if ev.criterion < bestCrit {
				bestCrit = ev.criterion
				bestIdx = m + 1
			}
		} else {
			crits[m+1] = math.Inf(1)
		}
	}

	var lo, hi float64
	if bestIdx == 0 {
		lo, hi = 0.0, thetas[1]
	} else if bestIdx == nGrid {
		lo = thetas[nGrid-1]
		hi = thetas[nGrid]
		for hi < 1e6 {
			next := hi * 10
			ev := md.evalTheta(next)
			if !ev.ok || ev.criterion >= bestCrit {
				hi = next
				break
			}
			lo = hi
			hi = next
			bestCrit = ev.criterion
		}
	} else {
		lo, hi = thetas[bestIdx-1], thetas[bestIdx+1]
	}

	obj := func(th float64) float64 {
		ev := md.evalTheta(th)
		if !ev.ok {
			return math.Inf(1)
		}
		return ev.criterion
	}
	thetaOpt, critOpt, err := brentMinimize(ctx, obj, lo, hi, 1e-12)
	if err != nil {
		return nil, nil, err
	}
	// Check exact boundary theta = 0 cleanly.
	if eval0.criterion <= critOpt+1e-13*max(1.0, math.Abs(critOpt)) {
		thetaOpt = 0
	}
	fit := md.evalTheta(thetaOpt)
	if !fit.ok {
		return nil, nil, errors.New("mixed effects optimization failed at final variance ratio")
	}

	sigmaES := math.Sqrt(fit.sigma2)
	sigmaUS := thetaOpt * sigmaES
	sigmaU2S := sigmaUS * sigmaUS
	sigmaE2S := fit.sigma2
	sigmaE := sigmaES * yScale
	sigmaU := sigmaUS * yScale
	icc := (thetaOpt * thetaOpt) / (1.0 + thetaOpt*thetaOpt)
	isSingular := thetaOpt <= mixedSingularTol

	var warnings []string
	if isSingular {
		warnings = append(warnings, fmt.Sprintf("Boundary (singular) fit: group random-intercept SD ratio sigma_group/sigma_residual = %.3g <= %.0e; random-effect variance is on the boundary of zero.", thetaOpt, mixedSingularTol))
	}
	if opt.Estimator == "reml" {
		warnings = append(warnings, "REML is used for unbiased variance components; switch estimator to ml before comparing AIC/BIC across models with different fixed effects.")
	}

	// Transform beta from standardized coordinates back to original units,
	// keeping Satterthwaite df in y-scaled coordinates (degree-0 invariant in yScale)
	// to prevent overflow/underflow at extreme y magnitudes.
	bMat := make([][]float64, p)
	for a := range p {
		bMat[a] = make([]float64, p)
	}
	bMat[0][0] = 1.0
	for j := range pPred {
		bMat[0][j+1] = -xMeans[j] / xSDs[j]
		bMat[j+1][j+1] = 1.0 / xSDs[j]
	}

	betaRaw := make([]float64, p)
	betaRaw[0] = yMean + yScale*fit.betaS[0]
	for j := range pPred {
		bRaw := (yScale * fit.betaS[j+1]) / xSDs[j]
		betaRaw[j+1] = bRaw
		betaRaw[0] -= bRaw * xMeans[j]
	}

	covScaledAt := func(sU2, sE2 float64) ([]float64, bool) {
		if !(sE2 > 0) || sU2 < 0 {
			return nil, false
		}
		ev := md.evalTheta(math.Sqrt(sU2 / sE2))
		if !ev.ok {
			return nil, false
		}
		invS := choleskyInverse(ev.chol)
		diag := make([]float64, p)
		for k := range p {
			var acc statsSum
			for a := range p {
				if bMat[k][a] == 0 {
					continue
				}
				for b := range p {
					if bMat[k][b] == 0 {
						continue
					}
					acc.add(bMat[k][a] * invS[a][b] * bMat[k][b])
				}
			}
			diag[k] = sE2 * acc.total()
		}
		return diag, true
	}

	varScaled, ok := covScaledAt(sigmaU2S, sigmaE2S)
	if !ok {
		return nil, nil, errors.New("failed to compute fixed-effect covariance matrix")
	}

	// Compute Satterthwaite degrees of freedom in y-scaled coordinates; fallback to residual df N-p on singular boundary.
	residDF := float64(nComplete - p)
	sattDF := computeSatterthwaiteDF(md, sigmaU2S, sigmaE2S, varScaled, covScaledAt, residDF, isSingular)

	termNames := make([]string, p)
	termNames[0] = "(Intercept)"
	for j, col := range predCols {
		termNames[j+1] = col
	}

	fixedEffects := make([]MixedFixedEffect, p)
	for k := range p {
		se := math.Sqrt(max(0.0, varScaled[k])) * yScale
		tVal := 0.0
		if se > 0 {
			tVal = betaRaw[k] / se
		}
		df := sattDF[k]
		pval, logP, pErr := studentTLogP(tVal, df, "two.sided")
		if pErr != nil {
			return nil, nil, pErr
		}
		tCrit, cErr := studentTCrit(opt.Alpha, df)
		if cErr != nil {
			return nil, nil, cErr
		}
		fixedEffects[k] = MixedFixedEffect{
			Term:     termNames[k],
			Estimate: betaRaw[k],
			SE:       se,
			TValue:   tVal,
			DF:       df,
			PValue:   pval,
			LogP:     logP,
			CILower:  betaRaw[k] - tCrit*se,
			CIUpper:  betaRaw[k] + tCrit*se,
		}
	}

	// Per-group BLUP random intercepts u_hat_i and conditional SE / (1-alpha) interval.
	zCrit := normQuantile(1.0 - opt.Alpha/2.0)
	allBLUPs := make([]MixedRandomEffect, nGroups)
	th2 := thetaOpt * thetaOpt
	for g, grp := range groups {
		var pred statsSum
		for a := range p {
			pred.add(grp.xbar[a] * fit.betaS[a])
		}
		rbar := grp.ybar - pred.total()
		nf := float64(grp.n)
		shrink := (nf * th2) / (1.0 + nf*th2)
		uHat := shrink * rbar * yScale
		condSE := 0.0
		if sigmaU2S > 0 {
			condSE = math.Sqrt((sigmaU2S*sigmaE2S)/(nf*sigmaU2S+sigmaE2S)) * yScale
		}
		allBLUPs[g] = MixedRandomEffect{
			Group:         grp.label,
			Count:         grp.n,
			Intercept:     uHat,
			ConditionalSE: condSE,
			CILower:       uHat - zCrit*condSE,
			CIUpper:       uHat + zCrit*condSE,
		}
	}

	blupsTruncated := len(allBLUPs) > mixedMaxBLUPPublish
	publishedBLUPs := allBLUPs
	if blupsTruncated {
		publishedBLUPs = allBLUPs[:mixedMaxBLUPPublish]
		warnings = append(warnings, fmt.Sprintf("Random-effect BLUP table shows the first %d of %d groups to stay within page limits; all %d groups were included in the fit.", mixedMaxBLUPPublish, nGroups, nGroups))
	}

	dfCrit := float64(nComplete)
	if opt.Estimator == "reml" {
		dfCrit = float64(nComplete - p)
	}
	criterion := fit.criterion + 2.0*dfCrit*math.Log(yScale)
	logLik := -0.5 * criterion
	kParams := float64(p + 2)
	aic := criterion + 2.0*kParams
	bic := criterion + kParams*math.Log(float64(nComplete))

	res := &MixedResult{
		Estimator:              opt.Estimator,
		OutcomeField:           outcomeCol,
		GroupField:             groupCol,
		Alpha:                  opt.Alpha,
		Observations:           nComplete,
		Groups:                 nGroups,
		ResidualDF:             nComplete - p,
		Theta:                  thetaOpt,
		SigmaGroup:             sigmaU,
		SigmaResidual:          sigmaE,
		ICC:                    icc,
		IsSingular:             isSingular,
		SingularTolerance:      mixedSingularTol,
		LogLik:                 logLik,
		Criterion:              criterion,
		AIC:                    aic,
		BIC:                    bic,
		FixedEffects:           fixedEffects,
		RandomEffectsTotal:     nGroups,
		RandomEffectsTruncated: blupsTruncated,
		RandomEffects:          publishedBLUPs,
		Warnings:               slices.Clone(warnings),
	}

	// Emit fixed-effect rows + variance component rows.
	out := make([]AnalysisRow, 0, p+3)
	for k, fe := range fixedEffects {
		est := fe.Estimate
		row := AnalysisRow{
			Field:      fe.Term,
			Other:      outcomeCol,
			Metric:     "fixedEffect",
			Estimate:   &est,
			Count:      nComplete,
			Missing:    missing,
			Status:     "ok",
			sourceRows: rows,
		}
		if k == 0 {
			row.Mixed = res
		}
		out = append(out, row)
	}
	sg, se, iccVal := sigmaU, sigmaE, icc
	sgStatus := "ok"
	if isSingular {
		sgStatus = "singular"
	}
	out = append(out,
		AnalysisRow{Field: groupCol, Other: outcomeCol, Metric: "sigmaGroup", Estimate: &sg, Count: nGroups, Missing: missing, Status: sgStatus, sourceRows: rows},
		AnalysisRow{Field: outcomeCol, Metric: "sigmaResidual", Estimate: &se, Count: nComplete, Missing: missing, Status: "ok", sourceRows: rows},
		AnalysisRow{Field: groupCol, Other: outcomeCol, Metric: "icc", Estimate: &iccVal, Count: nGroups, Missing: missing, Status: sgStatus, sourceRows: rows},
	)
	return out, warnings, nil
}

// householderQRThinR computes the (cols × cols) upper-triangular factor R of an n × cols matrix A
// using in-place Householder reflections (n >= cols).
func householderQRThinR(ctx context.Context, a [][]float64, cols int) ([][]float64, error) {
	n := len(a)
	rCols := min(n, cols)
	for k := range rCols {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var norm2 statsSum
		for i := k; i < n; i++ {
			norm2.add(a[i][k] * a[i][k])
		}
		norm := math.Sqrt(norm2.total())
		if norm == 0 {
			continue
		}
		alpha := -math.Copysign(norm, a[k][k])
		v0 := a[k][k] - alpha
		a[k][k] = alpha
		// Reflector v = [v0, a[k+1][k], ..., a[n-1][k]], beta = 2 / (v^T v).
		var vNorm2 statsSum
		vNorm2.add(v0 * v0)
		for i := k + 1; i < n; i++ {
			vNorm2.add(a[i][k] * a[i][k])
		}
		beta := 2.0 / vNorm2.total()
		for j := k + 1; j < cols; j++ {
			var dot statsSum
			dot.add(v0 * a[k][j])
			for i := k + 1; i < n; i++ {
				dot.add(a[i][k] * a[i][j])
			}
			scale := beta * dot.total()
			a[k][j] -= scale * v0
			for i := k + 1; i < n; i++ {
				a[i][j] -= scale * a[i][k]
			}
		}
		for i := k + 1; i < n; i++ {
			a[i][k] = 0
		}
	}
	r := make([][]float64, cols)
	for i := range cols {
		r[i] = make([]float64, cols)
		if i < n {
			for j := i; j < cols; j++ {
				r[i][j] = a[i][j]
			}
		}
	}
	return r, nil
}

// brentMinimize finds a local minimum of f on [a, b] using Brent's method
// (parabolic interpolation safeguarded by golden-section steps).
func brentMinimize(ctx context.Context, f func(float64) float64, a, b, tol float64) (float64, float64, error) {
	const cg = 0.3819660112501051 // (3 - sqrt(5)) / 2
	const eps = 1e-11
	if a > b {
		a, b = b, a
	}
	x := a + cg*(b-a)
	w, v := x, x
	fx := f(x)
	fw, fv := fx, fx
	d, e := 0.0, 0.0

	for iter := range 120 {
		if iter%16 == 0 && ctx.Err() != nil {
			return 0, 0, ctx.Err()
		}
		xm := 0.5 * (a + b)
		tol1 := tol*math.Abs(x) + eps
		tol2 := 2.0 * tol1
		if math.Abs(x-xm) <= tol2-0.5*(b-a) {
			return x, fx, nil
		}
		var u float64
		useGolden := true
		if math.Abs(e) > tol1 {
			r := (x - w) * (fx - fv)
			q := (x - v) * (fx - fw)
			p := (x-v)*q - (x-w)*r
			q = 2.0 * (q - r)
			if q > 0 {
				p = -p
			}
			q = math.Abs(q)
			etemp := e
			e = d
			if math.Abs(p) < math.Abs(0.5*q*etemp) && p > q*(a-x) && p < q*(b-x) {
				d = p / q
				u = x + d
				if (u-a) < tol2 || (b-u) < tol2 {
					if xm-x >= 0 {
						d = tol1
					} else {
						d = -tol1
					}
				}
				useGolden = false
			}
		}
		if useGolden {
			if x >= xm {
				e = a - x
			} else {
				e = b - x
			}
			d = cg * e
		}
		if math.Abs(d) >= tol1 {
			u = x + d
		} else if d >= 0 {
			u = x + tol1
		} else {
			u = x - tol1
		}
		fu := f(u)
		if fu <= fx {
			if u >= x {
				a = x
			} else {
				b = x
			}
			v, fv = w, fw
			w, fw = x, fx
			x, fx = u, fu
		} else {
			if u < x {
				a = u
			} else {
				b = u
			}
			if fu <= fw || w == x {
				v, fv = w, fw
				w, fw = u, fu
			} else if fu <= fv || v == x || v == w {
				v, fv = u, fu
			}
		}
	}
	return x, fx, nil
}

// computeSatterthwaiteDF computes approximate Satterthwaite degrees of freedom for
// each fixed-effect parameter from the 2×2 REML Hessian of (sigma_u^2, sigma_e^2).
func computeSatterthwaiteDF(md *mixedModelData, sigmaU2, sigmaE2 float64, varRaw []float64, covRawAt func(float64, float64) ([]float64, bool), residDF float64, isSingular bool) []float64 {
	p := len(varRaw)
	dfs := make([]float64, p)
	for k := range p {
		dfs[k] = residDF
	}
	if isSingular || !(sigmaU2 > 1e-12*sigmaE2) {
		return dfs
	}

	hu := max(1e-4*sigmaU2, 1e-9*sigmaE2)
	he := 1e-4 * sigmaE2
	if hu >= 0.5*sigmaU2 {
		hu = 0.25 * sigmaU2
	}

	f00, ok00 := md.negLogLikREMLUnprofiled(sigmaU2, sigmaE2)
	fpu, okpu := md.negLogLikREMLUnprofiled(sigmaU2+hu, sigmaE2)
	fmu, okmu := md.negLogLikREMLUnprofiled(sigmaU2-hu, sigmaE2)
	fpe, okpe := md.negLogLikREMLUnprofiled(sigmaU2, sigmaE2+he)
	fme, okme := md.negLogLikREMLUnprofiled(sigmaU2, sigmaE2-he)
	fpp, okpp := md.negLogLikREMLUnprofiled(sigmaU2+hu, sigmaE2+he)
	fpm, okpm := md.negLogLikREMLUnprofiled(sigmaU2+hu, sigmaE2-he)
	fmp, okmp := md.negLogLikREMLUnprofiled(sigmaU2-hu, sigmaE2+he)
	fmm, okmm := md.negLogLikREMLUnprofiled(sigmaU2-hu, sigmaE2-he)
	if !(ok00 && okpu && okmu && okpe && okme && okpp && okpm && okmp && okmm) {
		return dfs
	}

	h11 := (fpu - 2*f00 + fmu) / (hu * hu)
	h22 := (fpe - 2*f00 + fme) / (he * he)
	h12 := (fpp - fpm - fmp + fmm) / (4 * hu * he)
	det := h11*h22 - h12*h12
	if !(h11 > 0 && h22 > 0 && det > 1e-18*h11*h22) {
		return dfs
	}
	a11 := h22 / det
	a22 := h11 / det
	a12 := -h12 / det

	vpu, ok1 := covRawAt(sigmaU2+hu, sigmaE2)
	vmu, ok2 := covRawAt(sigmaU2-hu, sigmaE2)
	vpe, ok3 := covRawAt(sigmaU2, sigmaE2+he)
	vme, ok4 := covRawAt(sigmaU2, sigmaE2-he)
	if !(ok1 && ok2 && ok3 && ok4) {
		return dfs
	}

	for k := range p {
		gu := (vpu[k] - vmu[k]) / (2 * hu)
		ge := (vpe[k] - vme[k]) / (2 * he)
		denom := a11*gu*gu + 2*a12*gu*ge + a22*ge*ge
		if denom > 0 && !math.IsNaN(denom) && !math.IsInf(denom, 0) {
			df := 2.0 * varRaw[k] * varRaw[k] / denom
			if df >= 1.0 && df <= residDF {
				dfs[k] = df
			} else if df < 1.0 {
				dfs[k] = 1.0
			} else {
				dfs[k] = residDF
			}
		}
	}
	return dfs
}
