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
	"sync/atomic"
	"unicode/utf8"
)

const (
	specialistWorkspaceLimit = 128 << 20 // 128 MiB working-set admission cap across specialist fits

	pcaMaxN        = 50_000
	pcaMaxP        = 32
	kmeansMaxN     = 50_000
	kmeansMaxP     = 32
	kmeansMaxK     = 20
	kmeansMaxRest  = 50
	kmeansMaxIter  = 200
	hclustMaxN     = 1_024
	hclustMaxP     = 32
	classifyMaxN   = 20_000
	classifyMaxP   = 16
	classifyMaxFld = 10

	silhouetteExactCap = 2_000
	biplotMaxPoints    = 128
	curveMaxPoints     = 65
)

var specialistWorkspace atomic.Int64

func reserveSpecialistWorkspace(bytes int64) (func(), error) {
	if bytes < 0 || bytes > specialistWorkspaceLimit {
		return nil, fmt.Errorf("specialist analysis requires %d MiB workspace, exceeding the %d MiB admission limit", (bytes+(1<<20)-1)>>20, specialistWorkspaceLimit>>20)
	}
	reserved := specialistWorkspace.Add(bytes)
	if reserved > specialistWorkspaceLimit {
		specialistWorkspace.Add(-bytes)
		return nil, errors.New("specialist analysis workspace busy, retry after another analysis finishes")
	}
	return func() { specialistWorkspace.Add(-bytes) }, nil
}

// hclustDistanceBytes returns the byte footprint of a condensed pairwise
// distance matrix (n*(n-1)/2 float64s) and rejects dimensions above hclustMaxN
// BEFORE any allocation can occur.
func hclustDistanceBytes(n int) (int64, error) {
	if n < 2 {
		return 0, errors.New("hierarchical clustering requires at least 2 complete observations")
	}
	if n > hclustMaxN {
		// Compute exact memory requirement without overflowing int64 for huge n.
		pairs := int64(n) * int64(n-1) / 2
		mib := (pairs*8 + (1 << 20) - 1) >> 20
		return 0, fmt.Errorf("hierarchical clustering supports at most %d observations (n=%d would require %d MiB for the pairwise distance matrix); reduce rows or use kmeans", hclustMaxN, n, mib)
	}
	return int64(n) * int64(n-1) / 2 * 8, nil
}

// MultivariateOptions configures method: "multivariate" (PCA, K-Means, HClust, Classify).
type MultivariateOptions struct {
	Task          string `json:"task" yaml:"task"`
	Center        *bool  `json:"center,omitempty" yaml:"center,omitempty"`
	Scale         bool   `json:"scale,omitempty" yaml:"scale,omitempty"`
	Components    int    `json:"components,omitempty" yaml:"components,omitempty"`
	Clusters      int    `json:"clusters,omitempty" yaml:"clusters,omitempty"`
	Distance      string `json:"distance,omitempty" yaml:"distance,omitempty"`
	Linkage       string `json:"linkage,omitempty" yaml:"linkage,omitempty"`
	Restarts      int    `json:"restarts,omitempty" yaml:"restarts,omitempty"`
	Seed          uint64 `json:"seed,omitempty" yaml:"seed,omitempty"`
	Folds         int    `json:"folds,omitempty" yaml:"folds,omitempty"`
	GroupFold     string `json:"groupFold,omitempty" yaml:"groupFold,omitempty"`
	PositiveLabel string `json:"positiveLabel,omitempty" yaml:"positiveLabel,omitempty"`
}

func (o *MultivariateOptions) clone() *MultivariateOptions {
	if o == nil {
		return nil
	}
	cp := *o
	if o.Center != nil {
		v := *o.Center
		cp.Center = &v
	}
	return &cp
}

func (o *MultivariateOptions) centerValue() bool {
	if o == nil || o.Center == nil {
		return true
	}
	return *o.Center
}

// MultivariateResult holds structured output for PCA, clustering, or classification.
type MultivariateResult struct {
	Task         string          `json:"task"`
	Center       bool            `json:"center"`
	Scale        bool            `json:"scale"`
	Distance     string          `json:"distance,omitempty"`
	Linkage      string          `json:"linkage,omitempty"`
	Restarts     int             `json:"restarts,omitempty"`
	Seed         uint64          `json:"seed,omitempty"`
	RNG          string          `json:"rng,omitempty"`
	Observations int             `json:"observations"`
	Features     int             `json:"features"`
	FeatureNames []string        `json:"featureNames,omitempty"`
	PCA          *PCAResult      `json:"pca,omitempty"`
	Cluster      *ClusterResult  `json:"cluster,omitempty"`
	Classify     *ClassifyResult `json:"classify,omitempty"`
	Warnings     []string        `json:"warnings,omitempty"`
}

type PCAComponent struct {
	Name               string    `json:"name"`
	Eigenvalue         float64   `json:"eigenvalue"`
	StdDev             float64   `json:"stdDev"`
	VarianceRatio      float64   `json:"varianceRatio"`
	CumulativeVariance float64   `json:"cumulativeVariance"`
	Loadings           []float64 `json:"loadings"`
	ScoreMin           float64   `json:"scoreMin"`
	ScoreMax           float64   `json:"scoreMax"`
}

type PCABiplotPoint struct {
	Row int     `json:"row"`
	PC1 float64 `json:"pc1"`
	PC2 float64 `json:"pc2,omitempty"`
}

type PCAResult struct {
	TotalVariance   float64          `json:"totalVariance"`
	FeatureMeans    []float64        `json:"featureMeans"`
	FeatureStdDevs  []float64        `json:"featureStdDevs"`
	TiedEigenvalues bool             `json:"tiedEigenvalues,omitempty"`
	Components      []PCAComponent   `json:"components"`
	BiplotTotal     int              `json:"biplotTotal"`
	BiplotSampled   bool             `json:"biplotSampled,omitempty"`
	Biplot          []PCABiplotPoint `json:"biplot,omitempty"`
}

type ClusterSummary struct {
	Cluster        int       `json:"cluster"`
	Size           int       `json:"size"`
	WithinSS       float64   `json:"withinSS"`
	MeanSilhouette *float64  `json:"meanSilhouette,omitempty"`
	Centroid       []float64 `json:"centroid"`
	CentroidRaw    []float64 `json:"centroidRaw,omitempty"`
}

type DendrogramMerge struct {
	Step      int     `json:"step"`
	Left      int     `json:"left"`
	Right     int     `json:"right"`
	ClusterID int     `json:"clusterId"`
	Height    float64 `json:"height"`
	Size      int     `json:"size"`
}

type ClusterResult struct {
	Clusters             []ClusterSummary  `json:"clusters"`
	TotalSS              float64           `json:"totalSS"`
	TotalWithinSS        float64           `json:"totalWithinSS"`
	BetweenSS            float64           `json:"betweenSS"`
	Silhouette           *float64          `json:"silhouette,omitempty"`
	SilhouetteSampled    bool              `json:"silhouetteSampled,omitempty"`
	SilhouetteSampleSize int               `json:"silhouetteSampleSize,omitempty"`
	Iterations           int               `json:"iterations,omitempty"`
	Converged            bool              `json:"converged,omitempty"`
	BestRestart          int               `json:"bestRestart,omitempty"`
	Dendrogram           []DendrogramMerge `json:"dendrogram,omitempty"`
}

type ConfusionMatrix struct {
	Threshold   float64 `json:"threshold"`
	TP          int     `json:"tp"`
	FP          int     `json:"fp"`
	TN          int     `json:"tn"`
	FN          int     `json:"fn"`
	Accuracy    float64 `json:"accuracy"`
	Precision   float64 `json:"precision"`
	Recall      float64 `json:"recall"`
	Specificity float64 `json:"specificity"`
	F1          float64 `json:"f1"`
}

type ROCPoint struct {
	Threshold float64 `json:"threshold"`
	FPR       float64 `json:"fpr"`
	TPR       float64 `json:"tpr"`
}

type PRPoint struct {
	Threshold float64 `json:"threshold"`
	Recall    float64 `json:"recall"`
	Precision float64 `json:"precision"`
}

type CalibrationBin struct {
	BinLower      float64 `json:"binLower"`
	BinUpper      float64 `json:"binUpper"`
	Count         int     `json:"count"`
	MeanPredicted float64 `json:"meanPredicted"`
	ObservedRate  float64 `json:"observedRate"`
}

type FoldMetrics struct {
	Fold        int      `json:"fold"`
	TrainCount  int      `json:"trainCount"`
	TestCount   int      `json:"testCount"`
	GroupCount  int      `json:"groupCount,omitempty"`
	Accuracy    float64  `json:"accuracy"`
	ROCAUC      *float64 `json:"rocAUC,omitempty"`
	BrierScore  float64  `json:"brierScore"`
	LogLoss     float64  `json:"logLoss"`
	Iterations  int      `json:"iterations"`
}

type ClassifyResult struct {
	OutcomeField     string           `json:"outcomeField"`
	PositiveLabel    string           `json:"positiveLabel"`
	NegativeLabel    string           `json:"negativeLabel"`
	Folds            int              `json:"folds"`
	GroupFold        string           `json:"groupFold,omitempty"`
	GroupCount       int              `json:"groupCount,omitempty"`
	Prevalence       float64          `json:"prevalence"`
	Confusion        ConfusionMatrix  `json:"confusion"`
	ROCAUC           float64          `json:"rocAUC"`
	AveragePrecision float64          `json:"averagePrecision"`
	BrierScore       float64          `json:"brierScore"`
	LogLoss          float64          `json:"logLoss"`
	ROC              []ROCPoint       `json:"roc"`
	PR               []PRPoint        `json:"pr"`
	Calibration      []CalibrationBin `json:"calibration"`
	FoldResults      []FoldMetrics    `json:"foldResults"`
}

func normalizeMultivariate(s *AnalysisSpec) error {
	if s.Multivariate == nil {
		return errors.New("multivariate analysis requires multivariate options")
	}
	if len(s.Groups) > 0 || s.Weight != "" {
		return errors.New("multivariate analysis does not accept groups or frequency weights")
	}
	opt := s.Multivariate.clone()
	if opt.Center == nil {
		t := true
		opt.Center = &t
	}
	switch opt.Task {
	case "pca":
		if len(s.Values) < 2 || len(s.Values) > pcaMaxP {
			return fmt.Errorf("pca requires 2–%d numeric value columns", pcaMaxP)
		}
		if opt.Components == 0 {
			opt.Components = len(s.Values)
		}
		if opt.Components < 1 || opt.Components > len(s.Values) {
			return fmt.Errorf("multivariate.components must be between 1 and %d", len(s.Values))
		}
		if opt.Clusters != 0 || opt.Linkage != "" || opt.Restarts != 0 || opt.Folds != 0 || opt.GroupFold != "" || opt.PositiveLabel != "" {
			return errors.New("pca only accepts center, scale and components")
		}
	case "kmeans":
		if len(s.Values) < 1 || len(s.Values) > kmeansMaxP {
			return fmt.Errorf("kmeans requires 1–%d numeric value columns", kmeansMaxP)
		}
		if opt.Clusters == 0 {
			opt.Clusters = 3
		}
		if opt.Clusters < 2 || opt.Clusters > kmeansMaxK {
			return fmt.Errorf("multivariate.clusters must be between 2 and %d", kmeansMaxK)
		}
		if opt.Distance == "" {
			opt.Distance = "euclidean"
		}
		if opt.Distance != "euclidean" {
			return errors.New("kmeans minimizes squared euclidean distance; use hclust for manhattan distance")
		}
		if opt.Restarts == 0 {
			opt.Restarts = 10
		}
		if opt.Restarts < 1 || opt.Restarts > kmeansMaxRest {
			return fmt.Errorf("multivariate.restarts must be between 1 and %d", kmeansMaxRest)
		}
		if opt.Seed == 0 {
			opt.Seed = 1
		}
		if opt.Components != 0 || opt.Linkage != "" || opt.Folds != 0 || opt.GroupFold != "" || opt.PositiveLabel != "" {
			return errors.New("kmeans does not accept components, linkage, folds, groupFold or positiveLabel")
		}
	case "hclust":
		if len(s.Values) < 1 || len(s.Values) > hclustMaxP {
			return fmt.Errorf("hclust requires 1–%d numeric value columns", hclustMaxP)
		}
		if opt.Clusters == 0 {
			opt.Clusters = 3
		}
		if opt.Clusters < 2 || opt.Clusters > kmeansMaxK {
			return fmt.Errorf("multivariate.clusters must be between 2 and %d", kmeansMaxK)
		}
		if opt.Distance == "" {
			opt.Distance = "euclidean"
		}
		if opt.Distance != "euclidean" && opt.Distance != "manhattan" {
			return errors.New("multivariate.distance must be euclidean or manhattan")
		}
		if opt.Linkage == "" {
			opt.Linkage = "average"
		}
		switch opt.Linkage {
		case "average", "complete", "single", "ward":
		default:
			return errors.New("multivariate.linkage must be average, complete, single or ward")
		}
		if opt.Linkage == "ward" && opt.Distance != "euclidean" {
			return errors.New("ward linkage requires euclidean distance")
		}
		if opt.Components != 0 || opt.Restarts != 0 || opt.Folds != 0 || opt.GroupFold != "" || opt.PositiveLabel != "" {
			return errors.New("hclust does not accept components, restarts, folds, groupFold or positiveLabel")
		}
	case "classify":
		if len(s.Values) < 2 || len(s.Values) > classifyMaxP+1 {
			return fmt.Errorf("classify requires an outcome column and 1–%d numeric predictors", classifyMaxP)
		}
		if opt.Folds == 0 {
			opt.Folds = 5
		}
		if opt.Folds < 2 || opt.Folds > classifyMaxFld {
			return fmt.Errorf("multivariate.folds must be between 2 and %d", classifyMaxFld)
		}
		if opt.Seed == 0 {
			opt.Seed = 1
		}
		if opt.PositiveLabel != "" && (!utf8.ValidString(opt.PositiveLabel) || len(opt.PositiveLabel) > 256) {
			return errors.New("multivariate.positiveLabel must be valid UTF-8 up to 256 bytes")
		}
		if opt.Components != 0 || opt.Clusters != 0 || opt.Distance != "" || opt.Linkage != "" || opt.Restarts != 0 {
			return errors.New("classify does not accept components, clusters, distance, linkage or restarts")
		}
	default:
		return errors.New("multivariate.task must be pca, kmeans, hclust or classify")
	}
	s.Multivariate = opt
	return nil
}

// ---------- Shared Pure-Go Linear Algebra Primitives ----------

// jacobiSymmetric computes the eigendecomposition of a real symmetric p×p matrix A.
// Returns eigenvalues sorted descending and corresponding unit eigenvectors (each length p),
// with deterministic sign convention: the largest-magnitude entry of each eigenvector is positive.
func jacobiSymmetric(ctx context.Context, a [][]float64) ([]float64, [][]float64, error) {
	p := len(a)
	if p == 0 {
		return nil, nil, errors.New("empty matrix for eigendecomposition")
	}
	m := make([][]float64, p)
	v := make([][]float64, p)
	scale := 0.0
	for i := range p {
		m[i] = make([]float64, p)
		v[i] = make([]float64, p)
		v[i][i] = 1
		for j := range p {
			val := 0.5 * (a[i][j] + a[j][i])
			if math.IsNaN(val) || math.IsInf(val, 0) {
				return nil, nil, errors.New("non-finite matrix entry in eigendecomposition")
			}
			m[i][j] = val
			if av := math.Abs(val); av > scale {
				scale = av
			}
		}
	}
	if scale == 0 {
		vals := make([]float64, p)
		return vals, v, nil
	}
	tol := 1e-15 * scale
	maxSweeps := 200 * p * p
	if maxSweeps < 500 {
		maxSweeps = 500
	}
	converged := false
	for iter := range maxSweeps {
		if iter%128 == 0 && ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		// Find largest off-diagonal element |m[ip][iq]| with ip < iq.
		ip, iq := 0, 1
		maxOff := 0.0
		for i := range p {
			for j := i + 1; j < p; j++ {
				if av := math.Abs(m[i][j]); av > maxOff {
					maxOff = av
					ip, iq = i, j
				}
			}
		}
		if maxOff <= tol {
			converged = true
			break
		}
		apq := m[ip][iq]
		tau := (m[iq][iq] - m[ip][ip]) / (2 * apq)
		var t float64
		if tau >= 0 {
			t = 1.0 / (tau + math.Hypot(1.0, tau))
		} else {
			t = -1.0 / (-tau + math.Hypot(1.0, tau))
		}
		c := 1.0 / math.Hypot(1.0, t)
		s := t * c
		rho := s / (1.0 + c)

		m[ip][ip] -= t * apq
		m[iq][iq] += t * apq
		m[ip][iq] = 0
		m[iq][ip] = 0
		for r := range p {
			if r == ip || r == iq {
				continue
			}
			mrp := m[r][ip]
			mrq := m[r][iq]
			nrp := mrp - s*(mrq+rho*mrp)
			nrq := mrq + s*(mrp-rho*mrq)
			m[r][ip], m[ip][r] = nrp, nrp
			m[r][iq], m[iq][r] = nrq, nrq
		}
		for r := range p {
			vrp := v[r][ip]
			vrq := v[r][iq]
			v[r][ip] = vrp - s*(vrq+rho*vrp)
			v[r][iq] = vrq + s*(vrp-rho*vrq)
		}
	}
	if !converged {
		return nil, nil, errors.New("symmetric eigendecomposition did not converge")
	}
	type pair struct {
		val float64
		idx int
	}
	order := make([]pair, p)
	for i := range p {
		order[i] = pair{val: m[i][i], idx: i}
	}
	slices.SortStableFunc(order, func(x, y pair) int {
		if c := stdcmp.Compare(y.val, x.val); c != 0 {
			return c
		}
		return stdcmp.Compare(x.idx, y.idx)
	})
	vals := make([]float64, p)
	vecs := make([][]float64, p)
	for k, ord := range order {
		vals[k] = ord.val
		vec := make([]float64, p)
		bestIdx := 0
		bestAbs := -1.0
		var norm2 statsSum
		for r := range p {
			vec[r] = v[r][ord.idx]
			norm2.add(vec[r] * vec[r])
		}
		invNorm := 1.0 / math.Sqrt(norm2.total())
		for r := range p {
			vec[r] *= invNorm
			if av := math.Abs(vec[r]); av > bestAbs+1e-14 {
				bestAbs = av
				bestIdx = r
			}
		}
		if vec[bestIdx] < 0 {
			for r := range p {
				vec[r] = -vec[r]
			}
		}
		vecs[k] = vec
	}
	return vals, vecs, nil
}

// choleskyDecomp computes lower-triangular L such that L * L^T = A for symmetric positive definite A.
// Returns L, log(det(A)), and ok=true when A is numerically SPD.
func choleskyDecomp(a [][]float64) ([][]float64, float64, bool) {
	p := len(a)
	if p == 0 {
		return nil, 0, false
	}
	maxDiag := 0.0
	for i := range p {
		if a[i][i] > maxDiag {
			maxDiag = a[i][i]
		}
	}
	if !(maxDiag > 0) || math.IsInf(maxDiag, 0) || math.IsNaN(maxDiag) {
		return nil, 0, false
	}
	l := make([][]float64, p)
	logDet := 0.0
	for i := range p {
		l[i] = make([]float64, p)
		for j := 0; j <= i; j++ {
			var sum statsSum
			for k := 0; k < j; k++ {
				sum.add(l[i][k] * l[j][k])
			}
			diff := 0.5*(a[i][j]+a[j][i]) - sum.total()
			if i == j {
				if !(diff > 1e-14*maxDiag) || math.IsNaN(diff) || math.IsInf(diff, 0) {
					return nil, 0, false
				}
				d := math.Sqrt(diff)
				l[i][i] = d
				logDet += 2 * math.Log(d)
			} else {
				l[i][j] = diff / l[j][j]
			}
		}
	}
	return l, logDet, true
}

func choleskySolve(l [][]float64, b []float64) []float64 {
	p := len(l)
	y := make([]float64, p)
	for i := range p {
		var sum statsSum
		for k := 0; k < i; k++ {
			sum.add(l[i][k] * y[k])
		}
		y[i] = (b[i] - sum.total()) / l[i][i]
	}
	x := make([]float64, p)
	for i := p - 1; i >= 0; i-- {
		var sum statsSum
		for k := i + 1; k < p; k++ {
			sum.add(l[k][i] * x[k])
		}
		x[i] = (y[i] - sum.total()) / l[i][i]
	}
	return x
}

func choleskyInverse(l [][]float64) [][]float64 {
	p := len(l)
	inv := make([][]float64, p)
	for i := range p {
		inv[i] = make([]float64, p)
	}
	e := make([]float64, p)
	for j := range p {
		if j > 0 {
			e[j-1] = 0
		}
		e[j] = 1
		col := choleskySolve(l, e)
		for i := range p {
			inv[i][j] = col[i]
		}
	}
	// Symmetrize minor float rounding.
	for i := range p {
		for j := i + 1; j < p; j++ {
			avg := 0.5 * (inv[i][j] + inv[j][i])
			inv[i][j], inv[j][i] = avg, avg
		}
	}
	return inv
}

// ---------- Multivariate Entry Point ----------

func analyzeMultivariate(ctx context.Context, s AnalysisSpec, d *analysisData) ([]AnalysisRow, []string, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err := normalizeMultivariate(&s); err != nil {
		return nil, nil, err
	}
	switch s.Multivariate.Task {
	case "pca":
		return analyzePCA(ctx, s, d)
	case "kmeans":
		return analyzeKMeans(ctx, s, d)
	case "hclust":
		return analyzeHClust(ctx, s, d)
	case "classify":
		return analyzeClassify(ctx, s, d)
	default:
		return nil, nil, fmt.Errorf("unsupported multivariate task %q", s.Multivariate.Task)
	}
}

// extractNumericMatrix performs complete-case numeric extraction across cols with
// a hard pre-allocation upper bound maxN.
func extractNumericMatrix(ctx context.Context, d *analysisData, cols []string, maxN int, limitErr func(n int) error) (x [][]float64, rows []int, missing int, err error) {
	p := len(cols)
	for _, col := range cols {
		if len(d.fields[col]) != d.rows {
			return nil, nil, 0, fmt.Errorf("multivariate field %s does not span the source", col)
		}
	}
	// First pass: count complete rows without allocating the full matrix, stopping early if > maxN.
	nComplete := 0
	for i := range d.rows {
		if i%256 == 0 && ctx.Err() != nil {
			return nil, nil, 0, ctx.Err()
		}
		ok := true
		for _, col := range cols {
			if !statsNumber(d.fields[col][i]) {
				ok = false
				break
			}
		}
		if ok {
			nComplete++
			if nComplete > maxN {
				return nil, nil, 0, limitErr(d.rows)
			}
		}
	}
	if nComplete == 0 {
		return nil, nil, d.rows, errors.New("no complete numeric observations")
	}
	missing = d.rows - nComplete
	flat := make([]float64, nComplete*p)
	x = make([][]float64, nComplete)
	rows = make([]int, nComplete)
	idx := 0
	for i := range d.rows {
		if i%256 == 0 && ctx.Err() != nil {
			return nil, nil, 0, ctx.Err()
		}
		ok := true
		for _, col := range cols {
			if !statsNumber(d.fields[col][i]) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		rowSlice := flat[idx*p : (idx+1)*p]
		for j, col := range cols {
			rowSlice[j] = d.fields[col][i].Num
		}
		x[idx] = rowSlice
		rows[idx] = d.firstRow + i
		idx++
	}
	return x, rows, missing, nil
}

// standardizeMatrix computes sample means and sample standard deviations per feature
// and returns a working transformed matrix Z (centered and/or scaled according to options).
// isNonConstantSD reports whether a column with sample standard deviation sd
// and mean is non-constant without falsely rejecting small-scale data.
func isNonConstantSD(sd, mean float64) bool {
	if math.IsNaN(sd) || math.IsInf(sd, 0) || !(sd > 0) {
		return false
	}
	if mean == 0 {
		return true
	}
	return sd > 1e-15*math.Abs(mean)
}

func standardizeMatrix(ctx context.Context, x [][]float64, cols []string, center, scale bool) (z [][]float64, means, sds []float64, err error) {
	n := len(x)
	p := len(cols)
	means = make([]float64, p)
	sds = make([]float64, p)
	colBuf := make([]float64, n)
	for j := range p {
		if err := ctx.Err(); err != nil {
			return nil, nil, nil, err
		}
		for i := range n {
			colBuf[i] = x[i][j]
		}
		mean, variance := shiftedMeanVar(colBuf)
		sd := 0.0
		if variance > 0 {
			sd = math.Sqrt(variance)
		}
		means[j] = mean
		sds[j] = sd
		if scale && !isNonConstantSD(sd, mean) {
			return nil, nil, nil, fmt.Errorf("column %s has zero variance and cannot be scaled; set scale=false or remove the constant column", cols[j])
		}
	}
	flat := make([]float64, n*p)
	z = make([][]float64, n)
	for i := range n {
		if i%512 == 0 && ctx.Err() != nil {
			return nil, nil, nil, ctx.Err()
		}
		row := flat[i*p : (i+1)*p]
		for j := range p {
			val := x[i][j]
			if center {
				val -= means[j]
			}
			if scale {
				val /= sds[j]
			}
			row[j] = val
		}
		z[i] = row
	}
	return z, means, sds, nil
}

// ---------- 1A. Principal Component Analysis (PCA) ----------

func analyzePCA(ctx context.Context, s AnalysisSpec, d *analysisData) ([]AnalysisRow, []string, error) {
	opt := s.Multivariate
	p := len(s.Values)
	x, rows, missing, err := extractNumericMatrix(ctx, d, s.Values, pcaMaxN, func(n int) error {
		return fmt.Errorf("pca supports at most %d complete observations (found >%d)", pcaMaxN, pcaMaxN)
	})
	if err != nil {
		return nil, nil, err
	}
	n := len(x)
	if n < 2 {
		return nil, nil, errors.New("pca requires at least 2 complete observations")
	}
	wsBytes := int64(n)*int64(p)*16 + int64(p)*int64(p)*64 + 65536
	release, err := reserveSpecialistWorkspace(wsBytes)
	if err != nil {
		return nil, nil, err
	}
	defer release()

	center := opt.centerValue()
	z, means, sds, err := standardizeMatrix(ctx, x, s.Values, center, opt.Scale)
	if err != nil {
		return nil, nil, err
	}

	// Build symmetric covariance/cross-product matrix C = (Z^T Z)/(n-1) in fixed row order.
	cov := make([][]float64, p)
	for j := range p {
		cov[j] = make([]float64, p)
	}
	denom := float64(n - 1)
	for j := range p {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		for k := j; k < p; k++ {
			var acc statsSum
			for i := range n {
				acc.add(z[i][j] * z[i][k])
			}
			v := acc.total() / denom
			cov[j][k] = v
			cov[k][j] = v
		}
	}

	eigVals, eigVecs, err := jacobiSymmetric(ctx, cov)
	if err != nil {
		return nil, nil, err
	}

	maxEig := 0.0
	for _, ev := range eigVals {
		if ev > maxEig {
			maxEig = ev
		}
	}
	if maxEig <= 1e-30 {
		return nil, nil, errors.New("pca cannot decompose constant features with zero total variance")
	}
	var totalVarSum statsSum
	for k := range p {
		if eigVals[k] < 0 && eigVals[k] > -1e-12*maxEig {
			eigVals[k] = 0
		}
		if eigVals[k] < 0 {
			eigVals[k] = 0
		}
		totalVarSum.add(eigVals[k])
	}
	totalVar := totalVarSum.total()

	var warnings []string
	tied := false
	for k := 0; k < p-1; k++ {
		scaleRef := max(1.0, math.Abs(eigVals[k]))
		if math.Abs(eigVals[k]-eigVals[k+1]) <= 1e-6*scaleRef && eigVals[k] > 1e-12*maxEig {
			tied = true
			warnings = append(warnings, fmt.Sprintf("PC%d and PC%d have tied eigenvalues (%.6g vs %.6g); individual axes are rotationally non-unique and only their spanned subspace is invariant.", k+1, k+2, eigVals[k], eigVals[k+1]))
		}
	}
	if !center {
		warnings = append(warnings, "PCA was run without centering (uncentered cross-product decomposition).")
	}

	kOut := opt.Components
	components := make([]PCAComponent, kOut)
	cum := 0.0
	pc1Scores := make([]float64, n)
	var pc2Scores []float64
	if kOut >= 2 {
		pc2Scores = make([]float64, n)
	}
	for k := range kOut {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		vr := eigVals[k] / totalVar
		cum += vr
		if cum > 1 && cum < 1+1e-12 {
			cum = 1
		}
		vec := eigVecs[k]
		sMin, sMax := math.Inf(1), math.Inf(-1)
		for i := range n {
			var dot statsSum
			for j := range p {
				dot.add(z[i][j] * vec[j])
			}
			sc := dot.total()
			if sc < sMin {
				sMin = sc
			}
			if sc > sMax {
				sMax = sc
			}
			if k == 0 {
				pc1Scores[i] = sc
			} else if k == 1 {
				pc2Scores[i] = sc
			}
		}
		components[k] = PCAComponent{
			Name:               fmt.Sprintf("PC%d", k+1),
			Eigenvalue:         eigVals[k],
			StdDev:             math.Sqrt(eigVals[k]),
			VarianceRatio:      vr,
			CumulativeVariance: cum,
			Loadings:           slices.Clone(vec),
			ScoreMin:           sMin,
			ScoreMax:           sMax,
		}
	}

	// Deterministic bounded biplot points.
	biplotSampled := n > biplotMaxPoints
	biplotIdx := sampleIndicesEven(n, biplotMaxPoints)
	biplot := make([]PCABiplotPoint, len(biplotIdx))
	for i, idx := range biplotIdx {
		pt := PCABiplotPoint{Row: rows[idx], PC1: pc1Scores[idx]}
		if len(pc2Scores) > 0 {
			pt.PC2 = pc2Scores[idx]
		}
		biplot[i] = pt
	}
	if biplotSampled {
		warnings = append(warnings, fmt.Sprintf("Biplot displays %d evenly sampled points of %d observations; all eigenvalues and loadings use the full dataset.", len(biplot), n))
	}

	res := &MultivariateResult{
		Task:         "pca",
		Center:       center,
		Scale:        opt.Scale,
		Observations: n,
		Features:     p,
		FeatureNames: slices.Clone(s.Values),
		PCA: &PCAResult{
			TotalVariance:   totalVar,
			FeatureMeans:    means,
			FeatureStdDevs:  sds,
			TiedEigenvalues: tied,
			Components:      components,
			BiplotTotal:     n,
			BiplotSampled:   biplotSampled,
			Biplot:          biplot,
		},
		Warnings: slices.Clone(warnings),
	}

	out := make([]AnalysisRow, kOut)
	for k, c := range components {
		ev := c.Eigenvalue
		row := AnalysisRow{
			Field:      c.Name,
			Metric:     "eigenvalue",
			Estimate:   &ev,
			Count:      n,
			Missing:    missing,
			Status:     "ok",
			sourceRows: rows,
		}
		if k == 0 {
			row.Multivariate = res
		}
		out[k] = row
	}
	return out, warnings, nil
}

func sampleIndicesEven(n, limit int) []int {
	if n <= limit {
		out := make([]int, n)
		for i := range n {
			out[i] = i
		}
		return out
	}
	out := make([]int, limit)
	for i := range limit {
		out[i] = i * (n - 1) / (limit - 1)
	}
	return out
}

// ---------- 1B. K-Means Clustering ----------

func analyzeKMeans(ctx context.Context, s AnalysisSpec, d *analysisData) ([]AnalysisRow, []string, error) {
	opt := s.Multivariate
	p := len(s.Values)
	k := opt.Clusters
	x, rows, missing, err := extractNumericMatrix(ctx, d, s.Values, kmeansMaxN, func(n int) error {
		return fmt.Errorf("kmeans supports at most %d complete observations (found >%d)", kmeansMaxN, kmeansMaxN)
	})
	if err != nil {
		return nil, nil, err
	}
	n := len(x)
	if n < k {
		return nil, nil, fmt.Errorf("kmeans needs at least %d complete observations for %d clusters (found %d)", k, k, n)
	}
	wsBytes := int64(n)*int64(p)*16 + int64(n)*24 + int64(k)*int64(p)*32 + 65536
	release, err := reserveSpecialistWorkspace(wsBytes)
	if err != nil {
		return nil, nil, err
	}
	defer release()

	center := opt.centerValue()
	z, means, sds, err := standardizeMatrix(ctx, x, s.Values, center, opt.Scale)
	if err != nil {
		return nil, nil, err
	}

	// Ensure at least k distinct points exist in working space so k-means++ never stalls.
	if !hasAtLeastKDistinct(z, k) {
		return nil, nil, fmt.Errorf("kmeans requires at least %d distinct observations in feature space", k)
	}

	// Compute total sum of squares around overall working mean.
	zMean := make([]float64, p)
	for j := range p {
		var sSum statsSum
		for i := range n {
			sSum.add(z[i][j])
		}
		zMean[j] = sSum.total() / float64(n)
	}
	dataScale := 0.0
	for i := range n {
		for j := range p {
			if av := math.Abs(z[i][j] - zMean[j]); av > dataScale {
				dataScale = av
			}
		}
	}
	if math.IsNaN(dataScale) || math.IsInf(dataScale, 0) {
		return nil, nil, errors.New("kmeans coordinates overflow float64; enable scale=true or rescale values")
	}
	var totalSSAcc statsSum
	for i := range n {
		totalSSAcc.add(sqEuclidean(z[i], zMean))
	}
	totalSS := totalSSAcc.total()
	if math.IsNaN(totalSS) || math.IsInf(totalSS, 0) {
		return nil, nil, errors.New("kmeans squared distances overflow float64; enable scale=true or rescale values")
	}
	shiftTol := 1e-12 * max(dataScale, math.Sqrt(totalSS/float64(n)))
	if shiftTol == 0 {
		shiftTol = 1e-12
	}

	rng := rand.New(rand.NewPCG(opt.Seed, 1))
	bestWCSS := math.Inf(1)
	var bestAssign []int
	var bestCentroids [][]float64
	bestIter := 0
	bestConverged := false
	bestRestart := 1

	assign := make([]int, n)
	d2 := make([]float64, n)
	counts := make([]int, k)

	for r := 1; r <= opt.Restarts; r++ {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		// K-means++ deterministic seeded initialization.
		centroids := make([][]float64, k)
		first := rng.IntN(n)
		centroids[0] = slices.Clone(z[first])
		for i := range n {
			d2[i] = sqEuclidean(z[i], centroids[0])
		}
		for c := 1; c < k; c++ {
			var sumD2 statsSum
			for i := range n {
				sumD2.add(d2[i])
			}
			tot := sumD2.total()
			if math.IsNaN(tot) || math.IsInf(tot, 0) {
				return nil, nil, errors.New("kmeans squared distances overflow float64; enable scale=true or rescale values")
			}
			chosen := 0
			if tot > 0 {
				target := rng.Float64() * tot
				var acc statsSum
				chosen = n - 1
				for i := range n {
					acc.add(d2[i])
					if acc.total() >= target {
						chosen = i
						break
					}
				}
			} else {
				// Fallback to first point with maximal distance (should not happen due to distinct check).
				for i := range n {
					if d2[i] > d2[chosen] {
						chosen = i
					}
				}
			}
			centroids[c] = slices.Clone(z[chosen])
			for i := range n {
				if dist := sqEuclidean(z[i], centroids[c]); dist < d2[i] {
					d2[i] = dist
				}
			}
		}

		// Lloyd iterations.
		for i := range assign {
			assign[i] = -1
		}
		converged := false
		iters := 0
		for iter := 1; iter <= kmeansMaxIter; iter++ {
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			iters = iter
			changed := false
			clear(counts)
			for i := range n {
				bestC := 0
				bestD := sqEuclidean(z[i], centroids[0])
				for c := 1; c < k; c++ {
					if dist := sqEuclidean(z[i], centroids[c]); dist < bestD {
						bestD = dist
						bestC = c
					}
				}
				if assign[i] != bestC {
					assign[i] = bestC
					changed = true
				}
				counts[bestC]++
			}
			// Recover any empty cluster deterministically using the farthest point.
			for c := range k {
				if counts[c] > 0 {
					continue
				}
				farIdx := -1
				farDist := -1.0
				for i := range n {
					if counts[assign[i]] <= 1 {
						continue
					}
					dist := sqEuclidean(z[i], centroids[assign[i]])
					if dist > farDist {
						farDist = dist
						farIdx = i
					}
				}
				if farIdx >= 0 {
					counts[assign[farIdx]]--
					assign[farIdx] = c
					counts[c]++
					changed = true
				}
			}
			// Recompute centroids in fixed row order.
			nextC := make([][]float64, k)
			for c := range k {
				nextC[c] = make([]float64, p)
			}
			sums := make([][]statsSum, k)
			for c := range k {
				sums[c] = make([]statsSum, p)
			}
			for i := range n {
				c := assign[i]
				for j := range p {
					sums[c][j].add(z[i][j])
				}
			}
			maxShift := 0.0
			for c := range k {
				if counts[c] == 0 {
					nextC[c] = centroids[c]
					continue
				}
				inv := 1.0 / float64(counts[c])
				for j := range p {
					nextC[c][j] = sums[c][j].total() * inv
					if sh := math.Abs(nextC[c][j] - centroids[c][j]); sh > maxShift {
						maxShift = sh
					}
				}
			}
			centroids = nextC
			if !changed || maxShift <= shiftTol {
				converged = true
				break
			}
		}

		// Evaluate total WCSS in fixed order.
		var wcssAcc statsSum
		for i := range n {
			wcssAcc.add(sqEuclidean(z[i], centroids[assign[i]]))
		}
		wcss := wcssAcc.total()
		if math.IsNaN(wcss) || math.IsInf(wcss, 0) {
			return nil, nil, errors.New("kmeans within-cluster sum of squares overflows float64; enable scale=true or rescale values")
		}
		if bestAssign == nil || wcss < bestWCSS-1e-12*max(1.0, bestWCSS) {
			bestWCSS = wcss
			bestAssign = slices.Clone(assign)
			bestCentroids = centroids
			bestIter = iters
			bestConverged = converged
			bestRestart = r
		}
	}

	// Canonicalize cluster ordering deterministically by centroid coordinates lexicographically.
	order := make([]int, k)
	for c := range k {
		order[c] = c
	}
	slices.SortStableFunc(order, func(a, b int) int {
		for j := range p {
			if math.Abs(bestCentroids[a][j]-bestCentroids[b][j]) > shiftTol {
				return stdcmp.Compare(bestCentroids[a][j], bestCentroids[b][j])
			}
		}
		return stdcmp.Compare(a, b)
	})
	remap := make([]int, k)
	for newIdx, oldIdx := range order {
		remap[oldIdx] = newIdx
	}
	canonAssign := make([]int, n)
	for i := range n {
		canonAssign[i] = remap[bestAssign[i]]
	}

	var warnings []string
	if !bestConverged {
		warnings = append(warnings, fmt.Sprintf("Best k-means restart reached iteration cap (%d) without full assignment convergence.", kmeansMaxIter))
	}

	silMean, silPerCluster, silSampled, silSampleN, err := computeSilhouette(ctx, z, canonAssign, k, "euclidean", opt.Seed)
	if err != nil {
		return nil, nil, err
	}
	if silSampled {
		warnings = append(warnings, fmt.Sprintf("Silhouette score was estimated on a deterministic sample of %d of %d observations (exact O(n^2) silhouette applies for n <= %d).", silSampleN, n, silhouetteExactCap))
	}

	clusters, clusterRows, totalWithinSS := buildClusterSummaries(z, x, rows, canonAssign, k, silPerCluster)
	if math.IsNaN(totalWithinSS) || math.IsInf(totalWithinSS, 0) {
		return nil, nil, errors.New("kmeans within-cluster sum of squares overflows float64; enable scale=true or rescale values")
	}
	for _, cl := range clusters {
		if math.IsNaN(cl.WithinSS) || math.IsInf(cl.WithinSS, 0) {
			return nil, nil, errors.New("kmeans cluster sum of squares overflows float64; enable scale=true or rescale values")
		}
	}
	betweenSS := max(0.0, totalSS-totalWithinSS)
	_ = means
	_ = sds

	res := &MultivariateResult{
		Task:         "kmeans",
		Center:       center,
		Scale:        opt.Scale,
		Distance:     "euclidean",
		Restarts:     opt.Restarts,
		Seed:         opt.Seed,
		RNG:          "pcg(seed,1)",
		Observations: n,
		Features:     p,
		FeatureNames: slices.Clone(s.Values),
		Cluster: &ClusterResult{
			Clusters:             clusters,
			TotalSS:              totalSS,
			TotalWithinSS:        totalWithinSS,
			BetweenSS:            betweenSS,
			Silhouette:           silMean,
			SilhouetteSampled:    silSampled,
			SilhouetteSampleSize: silSampleN,
			Iterations:           bestIter,
			Converged:            bestConverged,
			BestRestart:          bestRestart,
		},
		Warnings: slices.Clone(warnings),
	}

	out := make([]AnalysisRow, k)
	for c, cl := range clusters {
		row := AnalysisRow{
			Field:      fmt.Sprintf("cluster_%d", cl.Cluster),
			Metric:     "withinSS",
			Estimate:   fptr(cl.WithinSS),
			Count:      cl.Size,
			Missing:    missing,
			Status:     "ok",
			sourceRows: clusterRows[c],
		}
		if c == 0 {
			row.Multivariate = res
		}
		out[c] = row
	}
	return out, warnings, nil
}

func sqEuclidean(a, b []float64) float64 {
	var s statsSum
	for i := range a {
		d := a[i] - b[i]
		s.add(d * d)
	}
	return s.total()
}

func pointDistance(a, b []float64, metric string) float64 {
	if metric == "manhattan" {
		var s statsSum
		for i := range a {
			s.add(math.Abs(a[i] - b[i]))
		}
		return s.total()
	}
	// Overflow- and underflow-safe Euclidean norm via max-component scaling.
	maxDiff := 0.0
	for i := range a {
		if d := math.Abs(a[i] - b[i]); d > maxDiff {
			maxDiff = d
		}
	}
	if maxDiff == 0 || math.IsNaN(maxDiff) || math.IsInf(maxDiff, 0) {
		return maxDiff
	}
	var s statsSum
	for i := range a {
		r := (a[i] - b[i]) / maxDiff
		s.add(r * r)
	}
	return maxDiff * math.Sqrt(s.total())
}

func hasAtLeastKDistinct(z [][]float64, k int) bool {
	if k <= 1 {
		return len(z) >= k
	}
	maxCoord := 0.0
	for _, row := range z {
		for _, v := range row {
			if av := math.Abs(v); av > maxCoord {
				maxCoord = av
			}
		}
	}
	if maxCoord == 0 {
		return false
	}
	tol := 1e-12 * maxCoord
	seen := make([][]float64, 0, k)
	for _, row := range z {
		dup := false
		for _, prev := range seen {
			if pointDistance(row, prev, "euclidean") <= tol {
				dup = true
				break
			}
		}
		if !dup {
			seen = append(seen, row)
			if len(seen) >= k {
				return true
			}
		}
	}
	return false
}

func computeSilhouette(ctx context.Context, z [][]float64, assign []int, k int, metric string, seed uint64) (mean *float64, perCluster []*float64, sampled bool, sampleN int, err error) {
	n := len(z)
	perCluster = make([]*float64, k)
	if n < 2 || k < 2 {
		return nil, perCluster, false, 0, nil
	}
	idx := make([]int, n)
	for i := range n {
		idx[i] = i
	}
	if n > silhouetteExactCap {
		sampled = true
		sampleN = silhouetteExactCap
		rng := rand.New(rand.NewPCG(seed, 2))
		rng.Shuffle(n, func(i, j int) { idx[i], idx[j] = idx[j], idx[i] })
		idx = idx[:silhouetteExactCap]
		slices.Sort(idx)
	} else {
		sampleN = n
	}

	m := len(idx)
	counts := make([]int, k)
	for _, id := range idx {
		counts[assign[id]]++
	}
	var totalSil statsSum
	clusterSil := make([]statsSum, k)
	clusterCnt := make([]int, k)
	sumToCluster := make([]statsSum, k)

	for ii := range m {
		if ii%64 == 0 && ctx.Err() != nil {
			return nil, nil, sampled, sampleN, ctx.Err()
		}
		i := idx[ii]
		ci := assign[i]
		if counts[ci] <= 1 {
			clusterCnt[ci]++
			continue
		}
		for c := range k {
			sumToCluster[c] = statsSum{}
		}
		for jj := range m {
			if ii == jj {
				continue
			}
			j := idx[jj]
			sumToCluster[assign[j]].add(pointDistance(z[i], z[j], metric))
		}
		a := sumToCluster[ci].total() / float64(counts[ci]-1)
		b := math.Inf(1)
		for c := range k {
			if c == ci || counts[c] == 0 {
				continue
			}
			avg := sumToCluster[c].total() / float64(counts[c])
			if avg < b {
				b = avg
			}
		}
		sil := 0.0
		if denom := max(a, b); denom > 0 && !math.IsInf(b, 0) {
			sil = (b - a) / denom
		}
		totalSil.add(sil)
		clusterSil[ci].add(sil)
		clusterCnt[ci]++
	}
	for c := range k {
		if clusterCnt[c] > 0 {
			perCluster[c] = fptr(clusterSil[c].total() / float64(clusterCnt[c]))
		}
	}
	return fptr(totalSil.total() / float64(m)), perCluster, sampled, sampleN, nil
}

func buildClusterSummaries(z, x [][]float64, rows []int, assign []int, k int, silPerCluster []*float64) ([]ClusterSummary, [][]int, float64) {
	n := len(z)
	p := len(z[0])
	clusterRows := make([][]int, k)
	zSums := make([][]statsSum, k)
	xSums := make([][]statsSum, k)
	for c := range k {
		zSums[c] = make([]statsSum, p)
		xSums[c] = make([]statsSum, p)
	}
	for i := range n {
		c := assign[i]
		clusterRows[c] = append(clusterRows[c], rows[i])
		for j := range p {
			zSums[c][j].add(z[i][j])
			xSums[c][j].add(x[i][j])
		}
	}
	centroidsZ := make([][]float64, k)
	centroidsX := make([][]float64, k)
	for c := range k {
		centroidsZ[c] = make([]float64, p)
		centroidsX[c] = make([]float64, p)
		if sz := len(clusterRows[c]); sz > 0 {
			inv := 1.0 / float64(sz)
			for j := range p {
				centroidsZ[c][j] = zSums[c][j].total() * inv
				centroidsX[c][j] = xSums[c][j].total() * inv
			}
		}
	}
	wss := make([]statsSum, k)
	for i := range n {
		c := assign[i]
		wss[c].add(sqEuclidean(z[i], centroidsZ[c]))
	}
	var totalWSS statsSum
	summaries := make([]ClusterSummary, k)
	for c := range k {
		w := wss[c].total()
		totalWSS.add(w)
		summaries[c] = ClusterSummary{
			Cluster:        c + 1,
			Size:           len(clusterRows[c]),
			WithinSS:       w,
			MeanSilhouette: silPerCluster[c],
			Centroid:       centroidsZ[c],
			CentroidRaw:    centroidsX[c],
		}
	}
	return summaries, clusterRows, totalWSS.total()
}

// ---------- 1C. Hierarchical Agglomerative Clustering (HClust) ----------

func analyzeHClust(ctx context.Context, s AnalysisSpec, d *analysisData) ([]AnalysisRow, []string, error) {
	opt := s.Multivariate
	p := len(s.Values)
	k := opt.Clusters

	// Fast streaming complete-case count with pre-allocation cap check BEFORE any distance matrix allocation.
	x, rows, missing, err := extractNumericMatrix(ctx, d, s.Values, hclustMaxN, func(n int) error {
		_, capErr := hclustDistanceBytes(n)
		return capErr
	})
	if err != nil {
		return nil, nil, err
	}
	n := len(x)
	if n < k {
		return nil, nil, fmt.Errorf("hclust needs at least %d complete observations for %d clusters (found %d)", k, k, n)
	}
	distBytes, err := hclustDistanceBytes(n)
	if err != nil {
		return nil, nil, err
	}
	wsBytes := 2*distBytes + int64(n)*int64(p)*16 + int64(n)*128 + 65536
	release, err := reserveSpecialistWorkspace(wsBytes)
	if err != nil {
		return nil, nil, err
	}
	defer release()

	center := opt.centerValue()
	z, _, _, err := standardizeMatrix(ctx, x, s.Values, center, opt.Scale)
	if err != nil {
		return nil, nil, err
	}

	// Build condensed symmetric distance matrix (upper triangle i < j).
	condensedIdx := func(i, j int) int {
		if i > j {
			i, j = j, i
		}
		return i*n - i*(i+1)/2 + (j - i - 1)
	}
	origDist := make([]float64, n*(n-1)/2)
	workDist := make([]float64, n*(n-1)/2)
	for i := range n {
		if i%32 == 0 && ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		for j := i + 1; j < n; j++ {
			dij := pointDistance(z[i], z[j], opt.Distance)
			if math.IsNaN(dij) || math.IsInf(dij, 0) {
				return nil, nil, errors.New("hclust pairwise distance overflows float64; enable scale=true or rescale values")
			}
			pos := condensedIdx(i, j)
			origDist[pos] = dij
			if opt.Linkage == "ward" {
				d2 := dij * dij
				if math.IsNaN(d2) || math.IsInf(d2, 0) {
					return nil, nil, errors.New("hclust Ward squared distance overflows float64; enable scale=true or rescale values")
				}
				workDist[pos] = d2
			} else {
				workDist[pos] = dij
			}
		}
	}

	// Active cluster slots 0..n-1. When merging slot a and slot b (cluster IDs id[a] < id[b]),
	// we store the merged cluster in slot a, deactivate slot b, and assign id[a] = n + step.
	active := make([]bool, n)
	clusterID := make([]int, n)
	size := make([]int, n)
	members := make([][]int, n)
	for i := range n {
		active[i] = true
		clusterID[i] = i
		size[i] = 1
		members[i] = []int{i}
	}

	merges := make([]DendrogramMerge, n-1)
	var cutMembers [][]int
	if k == n {
		cutMembers = make([][]int, n)
		for i := range n {
			cutMembers[i] = []int{i}
		}
	}

	for step := range n - 1 {
		if step%16 == 0 && ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		bestA, bestB := -1, -1
		bestID1, bestID2 := 0, 0
		bestD := math.Inf(1)

		for i := range n {
			if !active[i] {
				continue
			}
			for j := i + 1; j < n; j++ {
				if !active[j] {
					continue
				}
				dij := workDist[condensedIdx(i, j)]
				id1, id2 := clusterID[i], clusterID[j]
				if id1 > id2 {
					id1, id2 = id2, id1
				}
				if bestA < 0 || dij < bestD-1e-15*max(1.0, bestD) || (math.Abs(dij-bestD) <= 1e-15*max(1.0, bestD) && (id1 < bestID1 || (id1 == bestID1 && id2 < bestID2))) {
					bestD = dij
					bestA, bestB = i, j
					bestID1, bestID2 = id1, id2
				}
			}
		}
		if bestA < 0 {
			return nil, nil, errors.New("hclust failed to find merge pair")
		}
		na := size[bestA]
		nb := size[bestB]
		nc := na + nb
		height := bestD
		if opt.Linkage == "ward" {
			height = math.Sqrt(max(0.0, bestD))
		}
		merges[step] = DendrogramMerge{
			Step:      step + 1,
			Left:      bestID1,
			Right:     bestID2,
			ClusterID: n + step,
			Height:    height,
			Size:      nc,
		}

		// Lance-Williams update of distances between merged cluster (slot bestA) and every other active slot m.
		for m := range n {
			if !active[m] || m == bestA || m == bestB {
				continue
			}
			da := workDist[condensedIdx(bestA, m)]
			db := workDist[condensedIdx(bestB, m)]
			var dn float64
			switch opt.Linkage {
			case "single":
				dn = min(da, db)
			case "complete":
				dn = max(da, db)
			case "average":
				dn = (float64(na)*da + float64(nb)*db) / float64(nc)
			case "ward":
				nm := float64(size[m])
				fa, fb := float64(na), float64(nb)
				dn = ((fa+nm)*da + (fb+nm)*db - nm*bestD) / (fa + fb + nm)
				if dn < 0 {
					dn = 0
				}
			}
			if math.IsNaN(dn) || math.IsInf(dn, 0) {
				return nil, nil, errors.New("hclust linkage distance overflowed float64; enable scale=true or rescale values")
			}
			workDist[condensedIdx(bestA, m)] = dn
		}

		members[bestA] = append(members[bestA], members[bestB]...)
		members[bestB] = nil
		size[bestA] = nc
		clusterID[bestA] = n + step
		active[bestB] = false

		// Snapshot exact k-cluster cut when active count reaches k.
		if n-1-step == k {
			cutMembers = make([][]int, 0, k)
			for i := range n {
				if active[i] {
					mCopy := slices.Clone(members[i])
					slices.Sort(mCopy)
					cutMembers = append(cutMembers, mCopy)
				}
			}
		}
	}

	// Canonicalize cluster labels by smallest observation index in each cut cluster.
	slices.SortFunc(cutMembers, func(a, b []int) int {
		return stdcmp.Compare(a[0], b[0])
	})
	assign := make([]int, n)
	for c, mems := range cutMembers {
		for _, obs := range mems {
			assign[obs] = c
		}
	}

	// Exact silhouette using precomputed original pairwise distances.
	silMean, silPerCluster := silhouetteFromCondensed(origDist, n, assign, k)

	// Compute totalSS and cluster summaries.
	zMean := make([]float64, p)
	for j := range p {
		var sSum statsSum
		for i := range n {
			sSum.add(z[i][j])
		}
		zMean[j] = sSum.total() / float64(n)
	}
	var totalSSAcc statsSum
	for i := range n {
		totalSSAcc.add(sqEuclidean(z[i], zMean))
	}
	totalSS := totalSSAcc.total()
	clusters, clusterRows, totalWithinSS := buildClusterSummaries(z, x, rows, assign, k, silPerCluster)

	res := &MultivariateResult{
		Task:         "hclust",
		Center:       center,
		Scale:        opt.Scale,
		Distance:     opt.Distance,
		Linkage:      opt.Linkage,
		Observations: n,
		Features:     p,
		FeatureNames: slices.Clone(s.Values),
		Cluster: &ClusterResult{
			Clusters:             clusters,
			TotalSS:              totalSS,
			TotalWithinSS:        totalWithinSS,
			BetweenSS:            max(0.0, totalSS-totalWithinSS),
			Silhouette:           silMean,
			SilhouetteSampled:    false,
			SilhouetteSampleSize: n,
			Converged:            true,
			Dendrogram:           merges,
		},
	}

	out := make([]AnalysisRow, k)
	for c, cl := range clusters {
		row := AnalysisRow{
			Field:      fmt.Sprintf("cluster_%d", cl.Cluster),
			Metric:     "withinSS",
			Estimate:   fptr(cl.WithinSS),
			Count:      cl.Size,
			Missing:    missing,
			Status:     "ok",
			sourceRows: clusterRows[c],
		}
		if c == 0 {
			row.Multivariate = res
		}
		out[c] = row
	}
	return out, nil, nil
}

func silhouetteFromCondensed(dist []float64, n int, assign []int, k int) (*float64, []*float64) {
	perCluster := make([]*float64, k)
	if n < 2 || k < 2 {
		return nil, perCluster
	}
	counts := make([]int, k)
	for _, c := range assign {
		counts[c]++
	}
	getDist := func(i, j int) float64 {
		if i > j {
			i, j = j, i
		}
		return dist[i*n-i*(i+1)/2+(j-i-1)]
	}
	var totalSil statsSum
	clusterSil := make([]statsSum, k)
	clusterCnt := make([]int, k)
	sumToCluster := make([]statsSum, k)

	for i := range n {
		ci := assign[i]
		if counts[ci] <= 1 {
			clusterCnt[ci]++
			continue
		}
		for c := range k {
			sumToCluster[c] = statsSum{}
		}
		for j := range n {
			if i == j {
				continue
			}
			sumToCluster[assign[j]].add(getDist(i, j))
		}
		a := sumToCluster[ci].total() / float64(counts[ci]-1)
		b := math.Inf(1)
		for c := range k {
			if c == ci || counts[c] == 0 {
				continue
			}
			avg := sumToCluster[c].total() / float64(counts[c])
			if avg < b {
				b = avg
			}
		}
		sil := 0.0
		if denom := max(a, b); denom > 0 && !math.IsInf(b, 0) {
			sil = (b - a) / denom
		}
		totalSil.add(sil)
		clusterSil[ci].add(sil)
		clusterCnt[ci]++
	}
	for c := range k {
		if clusterCnt[c] > 0 {
			perCluster[c] = fptr(clusterSil[c].total() / float64(clusterCnt[c]))
		}
	}
	return fptr(totalSil.total() / float64(n)), perCluster
}

// ---------- 1D. Binary Logistic Classification with Grouped K-Fold CV ----------

func analyzeClassify(ctx context.Context, s AnalysisSpec, d *analysisData) ([]AnalysisRow, []string, error) {
	opt := s.Multivariate
	outcomeCol := s.Values[0]
	predCols := s.Values[1:]
	p := len(predCols)
	folds := opt.Folds

	for _, col := range s.Values {
		if len(d.fields[col]) != d.rows {
			return nil, nil, fmt.Errorf("classify field %s does not span the source", col)
		}
	}
	if opt.GroupFold != "" && len(d.fields[opt.GroupFold]) != d.rows {
		return nil, nil, fmt.Errorf("classify groupFold field %s does not span the source", opt.GroupFold)
	}

	// Stream complete-case count with pre-allocation cap.
	nComplete := 0
	for i := range d.rows {
		if i%256 == 0 && ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if statsCategory(d.fields[outcomeCol][i]) == nil {
			continue
		}
		if opt.GroupFold != "" && statsCategory(d.fields[opt.GroupFold][i]) == nil {
			continue
		}
		ok := true
		for _, col := range predCols {
			if !statsNumber(d.fields[col][i]) {
				ok = false
				break
			}
		}
		if ok {
			nComplete++
			if nComplete > classifyMaxN {
				return nil, nil, fmt.Errorf("classify supports at most %d complete observations", classifyMaxN)
			}
		}
	}
	if nComplete < folds*2 {
		return nil, nil, fmt.Errorf("classify requires at least %d complete observations for %d-fold CV (found %d)", folds*2, folds, nComplete)
	}
	wsBytes := int64(nComplete)*int64(p+2)*16 + int64(nComplete)*48 + 131072
	release, err := reserveSpecialistWorkspace(wsBytes)
	if err != nil {
		return nil, nil, err
	}
	defer release()

	// Materialize complete rows and validate binary target classes.
	flat := make([]float64, nComplete*p)
	x := make([][]float64, nComplete)
	yLabels := make([]string, nComplete)
	rows := make([]int, nComplete)
	var groupKeys []string
	if opt.GroupFold != "" {
		groupKeys = make([]string, nComplete)
	}

	seenLabelVal := map[string]Value{}
	var distinctLabels []string
	idx := 0
	for i := range d.rows {
		if i%256 == 0 && ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		yv := d.fields[outcomeCol][i]
		if statsCategory(yv) == nil {
			continue
		}
		var gk string
		if opt.GroupFold != "" {
			gv := d.fields[opt.GroupFold][i]
			cat := statsCategory(gv)
			if cat == nil {
				continue
			}
			gk = *cat
		}
		ok := true
		for _, col := range predCols {
			if !statsNumber(d.fields[col][i]) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		lbl := yv.String()
		if prev, exists := seenLabelVal[lbl]; exists {
			if prev != yv {
				return nil, nil, fmt.Errorf("%s%d: ambiguous binary outcome label %q across distinct cell types", outcomeCol, d.firstRow+i, lbl)
			}
		} else {
			seenLabelVal[lbl] = yv
			distinctLabels = append(distinctLabels, lbl)
		}
		rowSlice := flat[idx*p : (idx+1)*p]
		for j, col := range predCols {
			rowSlice[j] = d.fields[col][i].Num
		}
		x[idx] = rowSlice
		yLabels[idx] = lbl
		rows[idx] = d.firstRow + i
		if opt.GroupFold != "" {
			groupKeys[idx] = gk
		}
		idx++
	}
	missing := d.rows - nComplete

	if len(distinctLabels) != 2 {
		return nil, nil, fmt.Errorf("binary classification requires exactly 2 distinct classes in %s (found %d)", outcomeCol, len(distinctLabels))
	}
	slices.Sort(distinctLabels)

	var warnings []string
	posLabel, negLabel := "", ""
	if opt.PositiveLabel != "" {
		if opt.PositiveLabel == distinctLabels[0] {
			posLabel, negLabel = distinctLabels[0], distinctLabels[1]
		} else if opt.PositiveLabel == distinctLabels[1] {
			posLabel, negLabel = distinctLabels[1], distinctLabels[0]
		} else {
			return nil, nil, fmt.Errorf("positiveLabel %q not found in outcome column %s (observed classes: %q, %q)", opt.PositiveLabel, outcomeCol, distinctLabels[0], distinctLabels[1])
		}
	} else {
		if distinctLabels[0] == "0" && distinctLabels[1] == "1" {
			posLabel, negLabel = "1", "0"
		} else if strings.EqualFold(distinctLabels[0], "false") && strings.EqualFold(distinctLabels[1], "true") {
			posLabel, negLabel = distinctLabels[1], distinctLabels[0]
		} else {
			posLabel, negLabel = distinctLabels[1], distinctLabels[0]
			warnings = append(warnings, fmt.Sprintf("Positive class defaulted to %q (negative %q); set positiveLabel explicitly to pin class orientation.", posLabel, negLabel))
		}
	}

	y := make([]float64, nComplete)
	posCount := 0
	for i, lbl := range yLabels {
		if lbl == posLabel {
			y[i] = 1
			posCount++
		}
	}
	if posCount < 2 || nComplete-posCount < 2 {
		return nil, nil, fmt.Errorf("binary classification requires at least 2 positive and 2 negative observations (found %d positive, %d negative)", posCount, nComplete-posCount)
	}

	// Build deterministic fold assignments.
	foldOf := make([]int, nComplete)
	foldGroupCounts := make([]int, folds)
	totalGroups := 0
	rng := rand.New(rand.NewPCG(opt.Seed, 1))

	if opt.GroupFold != "" {
		type grp struct {
			key     string
			indices []int
			order   int
		}
		byKey := map[string]*grp{}
		var groups []*grp
		for i, gk := range groupKeys {
			g := byKey[gk]
			if g == nil {
				g = &grp{key: gk}
				byKey[gk] = g
				groups = append(groups, g)
			}
			g.indices = append(g.indices, i)
		}
		totalGroups = len(groups)
		if totalGroups < folds {
			return nil, nil, fmt.Errorf("grouped CV requires at least %d distinct groups in %s for %d folds (found %d)", folds, opt.GroupFold, folds, totalGroups)
		}
		rng.Shuffle(len(groups), func(i, j int) { groups[i], groups[j] = groups[j], groups[i] })
		for i, g := range groups {
			g.order = i
		}
		// Balanced greedy assignment: largest groups first, assign to smallest fold.
		slices.SortFunc(groups, func(a, b *grp) int {
			if c := stdcmp.Compare(len(b.indices), len(a.indices)); c != 0 {
				return c
			}
			return stdcmp.Compare(a.order, b.order)
		})
		foldSizes := make([]int, folds)
		for _, g := range groups {
			bestF := 0
			for f := 1; f < folds; f++ {
				if foldSizes[f] < foldSizes[bestF] {
					bestF = f
				}
			}
			for _, obsIdx := range g.indices {
				foldOf[obsIdx] = bestF
			}
			foldSizes[bestF] += len(g.indices)
			foldGroupCounts[bestF]++
		}
	} else {
		// Stratified deterministic k-fold split.
		posIdx := make([]int, 0, posCount)
		negIdx := make([]int, 0, nComplete-posCount)
		for i, yi := range y {
			if yi == 1 {
				posIdx = append(posIdx, i)
			} else {
				negIdx = append(negIdx, i)
			}
		}
		rng.Shuffle(len(posIdx), func(i, j int) { posIdx[i], posIdx[j] = posIdx[j], posIdx[i] })
		rng.Shuffle(len(negIdx), func(i, j int) { negIdx[i], negIdx[j] = negIdx[j], negIdx[i] })
		for k, i := range posIdx {
			foldOf[i] = k % folds
		}
		for k, i := range negIdx {
			foldOf[i] = k % folds
		}
	}

	center := opt.centerValue()
	oofProb := make([]float64, nComplete)
	foldMetrics := make([]FoldMetrics, folds)
	foldTestRows := make([][]int, folds)

	for f := range folds {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		var trainIdx, testIdx []int
		trainPos := 0
		for i := range nComplete {
			if foldOf[i] == f {
				testIdx = append(testIdx, i)
			} else {
				trainIdx = append(trainIdx, i)
				if y[i] == 1 {
					trainPos++
				}
			}
		}
		if len(testIdx) == 0 || len(trainIdx) <= p+1 {
			return nil, nil, fmt.Errorf("fold %d has insufficient observations (train=%d, test=%d)", f+1, len(trainIdx), len(testIdx))
		}
		if trainPos == 0 || trainPos == len(trainIdx) {
			return nil, nil, fmt.Errorf("fold %d training set contains only one class; adjust folds or groupFold", f+1)
		}

		// Fit preprocessing STRICTLY inside the training fold (zero leakage).
		trainMeans := make([]float64, p)
		trainSDs := make([]float64, p)
		colBuf := make([]float64, len(trainIdx))
		for j := range p {
			for ti, obs := range trainIdx {
				colBuf[ti] = x[obs][j]
			}
			m, v := shiftedMeanVar(colBuf)
			sd := 0.0
			if v > 0 {
				sd = math.Sqrt(v)
			}
			trainMeans[j] = m
			trainSDs[j] = sd
			if opt.Scale && !isNonConstantSD(sd, m) {
				return nil, nil, fmt.Errorf("fold %d: predictor %s has zero variance in training fold", f+1, predCols[j])
			}
		}

		nTrain := len(trainIdx)
		xTrain := make([][]float64, nTrain)
		yTrain := make([]float64, nTrain)
		flatTrain := make([]float64, nTrain*(p+1))
		for ti, obs := range trainIdx {
			row := flatTrain[ti*(p+1) : (ti+1)*(p+1)]
			row[0] = 1.0
			for j := range p {
				val := x[obs][j]
				if center {
					val -= trainMeans[j]
				}
				if opt.Scale {
					val /= trainSDs[j]
				}
				row[j+1] = val
			}
			xTrain[ti] = row
			yTrain[ti] = y[obs]
		}

		beta, iters, err := fitLogisticIRLS(ctx, xTrain, yTrain)
		if err != nil {
			return nil, nil, fmt.Errorf("fold %d logistic fit failed: %w", f+1, err)
		}

		// Predict on held-out fold using ONLY training preprocessing & coefficients.
		testY := make([]float64, len(testIdx))
		testP := make([]float64, len(testIdx))
		testRows := make([]int, len(testIdx))
		var brierAcc, llAcc statsSum
		correct := 0
		for ti, obs := range testIdx {
			var eta statsSum
			eta.add(beta[0])
			for j := range p {
				val := x[obs][j]
				if center {
					val -= trainMeans[j]
				}
				if opt.Scale {
					val /= trainSDs[j]
				}
				eta.add(beta[j+1] * val)
			}
			prob := sigmoid(eta.total())
			oofProb[obs] = prob
			testY[ti] = y[obs]
			testP[ti] = prob
			testRows[ti] = rows[obs]
			diff := prob - y[obs]
			brierAcc.add(diff * diff)
			llAcc.add(binaryLogLoss(y[obs], prob))
			if (prob >= 0.5) == (y[obs] == 1) {
				correct++
			}
		}
		foldTestRows[f] = testRows
		var foldAUC *float64
		if auc, ok := computeROCAUCOnly(testY, testP); ok {
			foldAUC = fptr(auc)
		}
		foldMetrics[f] = FoldMetrics{
			Fold:       f + 1,
			TrainCount: nTrain,
			TestCount:  len(testIdx),
			GroupCount: foldGroupCounts[f],
			Accuracy:   float64(correct) / float64(len(testIdx)),
			ROCAUC:     foldAUC,
			BrierScore: brierAcc.total() / float64(len(testIdx)),
			LogLoss:    llAcc.total() / float64(len(testIdx)),
			Iterations: iters,
		}
	}

	// Aggregate held-out out-of-fold metrics.
	conf := computeConfusion(y, oofProb, 0.5)
	rocPts, rocAUC := computeROC(y, oofProb)
	prPts, avgPrec := computePR(y, oofProb)
	calBins := computeCalibration10(y, oofProb)
	var brierSum, logLossSum statsSum
	for i := range nComplete {
		d := oofProb[i] - y[i]
		brierSum.add(d * d)
		logLossSum.add(binaryLogLoss(y[i], oofProb[i]))
	}
	brier := brierSum.total() / float64(nComplete)
	logLoss := logLossSum.total() / float64(nComplete)

	res := &MultivariateResult{
		Task:         "classify",
		Center:       center,
		Scale:        opt.Scale,
		Seed:         opt.Seed,
		RNG:          "pcg(seed,1)",
		Observations: nComplete,
		Features:     p,
		FeatureNames: slices.Clone(predCols),
		Classify: &ClassifyResult{
			OutcomeField:     outcomeCol,
			PositiveLabel:    posLabel,
			NegativeLabel:    negLabel,
			Folds:            folds,
			GroupFold:        opt.GroupFold,
			GroupCount:       totalGroups,
			Prevalence:       float64(posCount) / float64(nComplete),
			Confusion:        conf,
			ROCAUC:           rocAUC,
			AveragePrecision: avgPrec,
			BrierScore:       brier,
			LogLoss:          logLoss,
			ROC:              rocPts,
			PR:               prPts,
			Calibration:      calBins,
			FoldResults:      foldMetrics,
		},
		Warnings: slices.Clone(warnings),
	}

	// Build summary AnalysisRows + per-fold drill-through rows.
	out := make([]AnalysisRow, 0, 7+folds)
	addSummary := func(metric string, val float64, attach bool) {
		v := val
		r := AnalysisRow{
			Field:      outcomeCol,
			Metric:     metric,
			Estimate:   &v,
			Count:      nComplete,
			Missing:    missing,
			Status:     "ok",
			sourceRows: rows,
		}
		if attach {
			r.Multivariate = res
		}
		out = append(out, r)
	}
	addSummary("rocAUC", rocAUC, true)
	addSummary("averagePrecision", avgPrec, false)
	addSummary("accuracy", conf.Accuracy, false)
	addSummary("precision", conf.Precision, false)
	addSummary("recall", conf.Recall, false)
	addSummary("f1", conf.F1, false)
	addSummary("brierScore", brier, false)
	for f, fm := range foldMetrics {
		acc := fm.Accuracy
		out = append(out, AnalysisRow{
			Field:      fmt.Sprintf("fold_%d", f+1),
			Other:      outcomeCol,
			Metric:     "foldAccuracy",
			Estimate:   &acc,
			Count:      fm.TestCount,
			Missing:    missing,
			Status:     "ok",
			sourceRows: foldTestRows[f],
		})
	}
	return out, warnings, nil
}

func sigmoid(eta float64) float64 {
	if eta >= 0 {
		z := math.Exp(-eta)
		return 1.0 / (1.0 + z)
	}
	z := math.Exp(eta)
	return z / (1.0 + z)
}

func logisticLogLik(x [][]float64, y, beta []float64) float64 {
	var ll statsSum
	for i, row := range x {
		var eta statsSum
		for j, v := range row {
			eta.add(v * beta[j])
		}
		e := eta.total()
		// y*log(sigmoid(e)) + (1-y)*log(1-sigmoid(e)) = y*e - log(1 + exp(e))
		if e >= 0 {
			ll.add(y[i]*e - (e + math.Log1p(math.Exp(-e))))
		} else {
			ll.add(y[i]*e - math.Log1p(math.Exp(e)))
		}
	}
	return ll.total()
}

func binaryLogLoss(y, p float64) float64 {
	const eps = 1e-15
	pc := min(max(p, eps), 1.0-eps)
	if y == 1 {
		return -math.Log(pc)
	}
	return -math.Log1p(-pc)
}

func fitLogisticIRLS(ctx context.Context, x [][]float64, y []float64) ([]float64, int, error) {
	n := len(x)
	k := len(x[0]) // intercept + p predictors

	// Always center and scale predictors internally so small/large feature scales
	// never cause false separation rejections or ill-conditioned Fisher matrices.
	xMeans := make([]float64, k)
	xSDs := make([]float64, k)
	xSDs[0] = 1.0
	colBuf := make([]float64, n)
	for j := 1; j < k; j++ {
		for i := range n {
			colBuf[i] = x[i][j]
		}
		m, v := shiftedMeanVar(colBuf)
		sd := 0.0
		if v > 0 {
			sd = math.Sqrt(v)
		}
		if !isNonConstantSD(sd, m) {
			return nil, 0, errors.New("singular or collinear Fisher information matrix (constant predictor in training fold)")
		}
		xMeans[j] = m
		xSDs[j] = sd
	}
	flatS := make([]float64, n*k)
	xs := make([][]float64, n)
	for i := range n {
		row := flatS[i*k : (i+1)*k]
		row[0] = 1.0
		for j := 1; j < k; j++ {
			row[j] = (x[i][j] - xMeans[j]) / xSDs[j]
		}
		xs[i] = row
	}

	var pos float64
	for _, yi := range y {
		pos += yi
	}
	pBar := pos / float64(n)
	beta := make([]float64, k)
	beta[0] = math.Log(pBar / (1.0 - pBar))

	ll := logisticLogLik(xs, y, beta)
	h := make([][]float64, k)
	for a := range k {
		h[a] = make([]float64, k)
	}
	g := make([]float64, k)
	cand := make([]float64, k)

	const maxIter = 50
	for iter := 1; iter <= maxIter; iter++ {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		maxEta := 0.0
		gSum := make([]statsSum, k)
		hSum := make([][]statsSum, k)
		for a := range k {
			hSum[a] = make([]statsSum, k)
		}
		for i := range n {
			var eta statsSum
			for a := range k {
				eta.add(xs[i][a] * beta[a])
			}
			e := eta.total()
			if ae := math.Abs(e); ae > maxEta {
				maxEta = ae
			}
			mu := sigmoid(e)
			w := mu * (1.0 - mu)
			res := y[i] - mu
			for a := range k {
				xa := xs[i][a]
				gSum[a].add(xa * res)
				wxa := w * xa
				for b := a; b < k; b++ {
					hSum[a][b].add(wxa * xs[i][b])
				}
			}
		}
		for a := range k {
			g[a] = gSum[a].total()
			for b := a; b < k; b++ {
				v := hSum[a][b].total()
				h[a][b] = v
				h[b][a] = v
			}
		}

		// Heuristic separation check: perfect linear separation drives |eta| high and -2*ll -> 0.
		if maxEta > 25 && -2*ll < 1e-4*float64(n) {
			return nil, iter, errors.New("complete or quasi-complete separation detected")
		}

		chol, _, ok := choleskyDecomp(h)
		if !ok {
			return nil, iter, errors.New("singular or collinear Fisher information matrix (possible separation or collinear predictors)")
		}
		delta := choleskySolve(chol, g)

		maxBeta := 0.0
		maxStep := 0.0
		for a := range k {
			if math.IsNaN(delta[a]) || math.IsInf(delta[a], 0) {
				return nil, iter, errors.New("non-finite IRLS step (possible separation)")
			}
			if ab := math.Abs(beta[a]); ab > maxBeta {
				maxBeta = ab
			}
			if ad := math.Abs(delta[a]) / (1.0 + math.Abs(beta[a])); ad > maxStep {
				maxStep = ad
			}
		}
		if maxBeta > 50 {
			return nil, iter, errors.New("diverging logistic coefficients (complete or quasi-complete separation)")
		}

		// Damped backtracking step-halving to guarantee monotone log-likelihood ascent.
		step := 1.0
		accepted := false
		nextLL := ll
		for range 25 {
			for a := range k {
				cand[a] = beta[a] + step*delta[a]
			}
			cLL := logisticLogLik(xs, y, cand)
			if !math.IsNaN(cLL) && !math.IsInf(cLL, 0) && cLL >= ll-1e-12*max(1.0, math.Abs(ll)) {
				nextLL = cLL
				accepted = true
				break
			}
			step *= 0.5
		}
		if !accepted {
			return nil, iter, errors.New("damped IRLS line search failed to improve log-likelihood")
		}
		copy(beta, cand)
		dLL := math.Abs(nextLL - ll)
		ll = nextLL

		if step*maxStep <= 1e-10 && dLL <= 1e-10*(1.0+math.Abs(ll)) {
			// Final sanity check for separation on converged boundary.
			for _, b := range beta {
				if math.Abs(b) > 40 {
					return nil, iter, errors.New("complete or quasi-complete separation detected at convergence")
				}
			}
			// Back-transform coefficients to caller's x coordinates.
			rawBeta := make([]float64, k)
			rawBeta[0] = beta[0]
			for j := 1; j < k; j++ {
				bj := beta[j] / xSDs[j]
				rawBeta[j] = bj
				rawBeta[0] -= bj * xMeans[j]
			}
			return rawBeta, iter, nil
		}
	}
	return nil, maxIter, errors.New("logistic regression IRLS did not converge within 50 iterations")
}

func computeConfusion(y, prob []float64, thresh float64) ConfusionMatrix {
	var cm ConfusionMatrix
	cm.Threshold = thresh
	for i := range y {
		pred := prob[i] >= thresh
		pos := y[i] == 1
		switch {
		case pred && pos:
			cm.TP++
		case pred && !pos:
			cm.FP++
		case !pred && !pos:
			cm.TN++
		default:
			cm.FN++
		}
	}
	n := float64(len(y))
	cm.Accuracy = float64(cm.TP+cm.TN) / n
	if cm.TP+cm.FP > 0 {
		cm.Precision = float64(cm.TP) / float64(cm.TP+cm.FP)
	}
	if cm.TP+cm.FN > 0 {
		cm.Recall = float64(cm.TP) / float64(cm.TP+cm.FN)
	}
	if cm.TN+cm.FP > 0 {
		cm.Specificity = float64(cm.TN) / float64(cm.TN+cm.FP)
	}
	if cm.Precision+cm.Recall > 0 {
		cm.F1 = 2 * cm.Precision * cm.Recall / (cm.Precision + cm.Recall)
	}
	return cm
}

type scoredObs struct {
	prob float64
	y    float64
}

func sortScoredDesc(y, prob []float64) ([]scoredObs, int, int) {
	items := make([]scoredObs, len(y))
	nPos, nNeg := 0, 0
	for i := range y {
		items[i] = scoredObs{prob: prob[i], y: y[i]}
		if y[i] == 1 {
			nPos++
		} else {
			nNeg++
		}
	}
	slices.SortStableFunc(items, func(a, b scoredObs) int {
		return stdcmp.Compare(b.prob, a.prob)
	})
	return items, nPos, nNeg
}

func computeROCAUCOnly(y, prob []float64) (float64, bool) {
	items, nPos, nNeg := sortScoredDesc(y, prob)
	if nPos == 0 || nNeg == 0 {
		return 0, false
	}
	var auc statsSum
	tp, fp := 0.0, 0.0
	prevFPR, prevTPR := 0.0, 0.0
	for i := 0; i < len(items); {
		j := i + 1
		for j < len(items) && items[j].prob == items[i].prob {
			j++
		}
		for k := i; k < j; k++ {
			if items[k].y == 1 {
				tp++
			} else {
				fp++
			}
		}
		fpr := fp / float64(nNeg)
		tpr := tp / float64(nPos)
		auc.add((fpr - prevFPR) * 0.5 * (tpr + prevTPR))
		prevFPR, prevTPR = fpr, tpr
		i = j
	}
	return auc.total(), true
}

func computeROC(y, prob []float64) ([]ROCPoint, float64) {
	items, nPos, nNeg := sortScoredDesc(y, prob)
	full := make([]ROCPoint, 0, len(items)+1)
	full = append(full, ROCPoint{Threshold: 1.0, FPR: 0, TPR: 0})
	var auc statsSum
	tp, fp := 0.0, 0.0
	prevFPR, prevTPR := 0.0, 0.0
	for i := 0; i < len(items); {
		j := i + 1
		for j < len(items) && items[j].prob == items[i].prob {
			j++
		}
		for k := i; k < j; k++ {
			if items[k].y == 1 {
				tp++
			} else {
				fp++
			}
		}
		fpr := fp / float64(nNeg)
		tpr := tp / float64(nPos)
		auc.add((fpr - prevFPR) * 0.5 * (tpr + prevTPR))
		full = append(full, ROCPoint{Threshold: items[i].prob, FPR: fpr, TPR: tpr})
		prevFPR, prevTPR = fpr, tpr
		i = j
	}
	if len(full) <= curveMaxPoints {
		return full, auc.total()
	}
	idx := sampleIndicesEven(len(full), curveMaxPoints)
	out := make([]ROCPoint, len(idx))
	for i, k := range idx {
		out[i] = full[k]
	}
	return out, auc.total()
}

func computePR(y, prob []float64) ([]PRPoint, float64) {
	items, nPos, _ := sortScoredDesc(y, prob)
	full := make([]PRPoint, 0, len(items)+1)
	full = append(full, PRPoint{Threshold: 1.0, Recall: 0, Precision: 1.0})
	var ap statsSum
	tp, fp := 0.0, 0.0
	prevRec := 0.0
	for i := 0; i < len(items); {
		j := i + 1
		for j < len(items) && items[j].prob == items[i].prob {
			j++
		}
		for k := i; k < j; k++ {
			if items[k].y == 1 {
				tp++
			} else {
				fp++
			}
		}
		rec := tp / float64(nPos)
		prec := tp / (tp + fp)
		ap.add((rec - prevRec) * prec)
		full = append(full, PRPoint{Threshold: items[i].prob, Recall: rec, Precision: prec})
		prevRec = rec
		i = j
	}
	if len(full) <= curveMaxPoints {
		return full, ap.total()
	}
	idx := sampleIndicesEven(len(full), curveMaxPoints)
	out := make([]PRPoint, len(idx))
	for i, k := range idx {
		out[i] = full[k]
	}
	return out, ap.total()
}

func computeCalibration10(y, prob []float64) []CalibrationBin {
	bins := make([]CalibrationBin, 10)
	predSum := make([]statsSum, 10)
	obsSum := make([]statsSum, 10)
	for b := range 10 {
		bins[b].BinLower = float64(b) / 10.0
		bins[b].BinUpper = float64(b+1) / 10.0
	}
	for i := range y {
		b := int(math.Floor(prob[i] * 10.0))
		if b < 0 {
			b = 0
		}
		if b >= 10 {
			b = 9
		}
		bins[b].Count++
		predSum[b].add(prob[i])
		obsSum[b].add(y[i])
	}
	for b := range 10 {
		if bins[b].Count > 0 {
			c := float64(bins[b].Count)
			bins[b].MeanPredicted = predSum[b].total() / c
			bins[b].ObservedRate = obsSum[b].total() / c
		}
	}
	return bins
}
