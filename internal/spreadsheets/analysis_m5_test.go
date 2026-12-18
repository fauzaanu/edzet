package spreadsheets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

type m5Reference struct {
	PCA struct {
		Rows  [][]float64 `json:"rows"`
		Means []float64   `json:"means"`
		SDs   []float64   `json:"sds"`
		Cov   struct {
			Eigenvalues   []float64   `json:"eigenvalues"`
			VarianceRatio []float64   `json:"varianceRatio"`
			Loadings      [][]float64 `json:"loadings"`
			TotalVariance float64     `json:"totalVariance"`
		} `json:"cov"`
		Corr struct {
			Eigenvalues   []float64   `json:"eigenvalues"`
			VarianceRatio []float64   `json:"varianceRatio"`
			Loadings      [][]float64 `json:"loadings"`
			TotalVariance float64     `json:"totalVariance"`
		} `json:"corr"`
	} `json:"pca"`
	Clustering struct {
		Rows   [][]float64 `json:"rows"`
		KMeans struct {
			TotalSS       float64     `json:"totalSS"`
			TotalWithinSS float64     `json:"totalWithinSS"`
			BetweenSS     float64     `json:"betweenSS"`
			Silhouette    float64     `json:"silhouette"`
			CentroidsRaw  [][]float64 `json:"centroidsRaw"`
		} `json:"kmeans"`
		HClust struct {
			AverageEuclideanHeights  []float64 `json:"averageEuclideanHeights"`
			CompleteEuclideanHeights []float64 `json:"completeEuclideanHeights"`
			SingleEuclideanHeights   []float64 `json:"singleEuclideanHeights"`
			WardEuclideanHeights     []float64 `json:"wardEuclideanHeights"`
			AverageManhattanHeights  []float64 `json:"averageManhattanHeights"`
			SilhouetteEuclidean      float64   `json:"silhouetteEuclidean"`
			SilhouetteManhattan      float64   `json:"silhouetteManhattan"`
		} `json:"hclust"`
	} `json:"clustering"`
	ClassifyMetrics struct {
		Y                []float64 `json:"y"`
		Prob             []float64 `json:"prob"`
		ROCAUC           float64   `json:"rocAUC"`
		AveragePrecision float64   `json:"averagePrecision"`
		BrierScore       float64   `json:"brierScore"`
	} `json:"classify_metrics"`
	KaplanMeier struct {
		Rows  [][]any `json:"rows"`
		Treat struct {
			Median *float64 `json:"median"`
			Table  []struct {
				Time     float64 `json:"time"`
				AtRisk   int     `json:"atRisk"`
				Events   int     `json:"events"`
				Censored int     `json:"censored"`
				Survival float64 `json:"survival"`
				SE       float64 `json:"se"`
				CILower  float64 `json:"ciLower"`
				CIUpper  float64 `json:"ciUpper"`
			} `json:"table"`
		} `json:"treat"`
		Control struct {
			Median *float64 `json:"median"`
			Table  []struct {
				Time     float64 `json:"time"`
				AtRisk   int     `json:"atRisk"`
				Events   int     `json:"events"`
				Censored int     `json:"censored"`
				Survival float64 `json:"survival"`
				SE       float64 `json:"se"`
				CILower  float64 `json:"ciLower"`
				CIUpper  float64 `json:"ciUpper"`
			} `json:"table"`
		} `json:"control"`
		LogRank struct {
			ChiSquare       float64 `json:"chiSquare"`
			DF              int     `json:"df"`
			PValue          float64 `json:"pValue"`
			LogP            float64 `json:"logP"`
			ObservedTreat   float64 `json:"observedTreat"`
			ExpectedTreat   float64 `json:"expectedTreat"`
			ObservedControl float64 `json:"observedControl"`
			ExpectedControl float64 `json:"expectedControl"`
		} `json:"logRank"`
	} `json:"kaplan_meier"`
	Cox struct {
		Rows  [][]float64 `json:"rows"`
		Efron struct {
			Terms []struct {
				Coef    float64 `json:"coef"`
				HR      float64 `json:"hr"`
				SE      float64 `json:"se"`
				WaldZ   float64 `json:"waldZ"`
				PValue  float64 `json:"pValue"`
				LogP    float64 `json:"logP"`
				HRLower float64 `json:"hrLower"`
				HRUpper float64 `json:"hrUpper"`
			} `json:"terms"`
			LogLik              float64   `json:"logLik"`
			NullLogLik          float64   `json:"nullLogLik"`
			LRStat              float64   `json:"lrStat"`
			LRPValue            float64   `json:"lrPValue"`
			Concordance         float64   `json:"concordance"`
			SchoenfeldRho       []float64 `json:"schoenfeldRho"`
			SchoenfeldChi       []float64 `json:"schoenfeldChi"`
			SchoenfeldGlobalChi float64   `json:"schoenfeldGlobalChi"`
		} `json:"efron"`
		Breslow struct {
			Terms []struct {
				Coef    float64 `json:"coef"`
				HR      float64 `json:"hr"`
				SE      float64 `json:"se"`
				WaldZ   float64 `json:"waldZ"`
				PValue  float64 `json:"pValue"`
				LogP    float64 `json:"logP"`
				HRLower float64 `json:"hrLower"`
				HRUpper float64 `json:"hrUpper"`
			} `json:"terms"`
			LogLik              float64   `json:"logLik"`
			NullLogLik          float64   `json:"nullLogLik"`
			LRStat              float64   `json:"lrStat"`
			LRPValue            float64   `json:"lrPValue"`
			Concordance         float64   `json:"concordance"`
			SchoenfeldRho       []float64 `json:"schoenfeldRho"`
			SchoenfeldChi       []float64 `json:"schoenfeldChi"`
			SchoenfeldGlobalChi float64   `json:"schoenfeldGlobalChi"`
		} `json:"breslow"`
	} `json:"cox"`
	Mixed struct {
		Rows [][]any `json:"rows"`
		REML struct {
			Theta         float64   `json:"theta"`
			SigmaGroup    float64   `json:"sigmaGroup"`
			SigmaResidual float64   `json:"sigmaResidual"`
			ICC           float64   `json:"icc"`
			Criterion     float64   `json:"criterion"`
			LogLik        float64   `json:"logLik"`
			Beta          []float64 `json:"beta"`
			SE            []float64 `json:"se"`
			BLUPs         []struct {
				Group         string  `json:"group"`
				Intercept     float64 `json:"intercept"`
				ConditionalSE float64 `json:"conditionalSE"`
				CILower       float64 `json:"ciLower"`
				CIUpper       float64 `json:"ciUpper"`
			} `json:"blups"`
		} `json:"reml"`
		ML struct {
			Theta         float64   `json:"theta"`
			SigmaGroup    float64   `json:"sigmaGroup"`
			SigmaResidual float64   `json:"sigmaResidual"`
			ICC           float64   `json:"icc"`
			Criterion     float64   `json:"criterion"`
			LogLik        float64   `json:"logLik"`
			Beta          []float64 `json:"beta"`
			SE            []float64 `json:"se"`
			BLUPs         []struct {
				Group         string  `json:"group"`
				Intercept     float64 `json:"intercept"`
				ConditionalSE float64 `json:"conditionalSE"`
				CILower       float64 `json:"ciLower"`
				CIUpper       float64 `json:"ciUpper"`
			} `json:"blups"`
		} `json:"ml"`
	} `json:"mixed"`
}

func loadM5Ref(t *testing.T) m5Reference {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "m5_reference.json"))
	if err != nil {
		t.Fatal(err)
	}
	var ref m5Reference
	if err := json.Unmarshal(raw, &ref); err != nil {
		t.Fatal(err)
	}
	return ref
}

func assertGateClose(t *testing.T, label string, got, want float64) {
	t.Helper()
	tol := 1e-12 + 1e-9*math.Abs(want)
	if math.IsNaN(got) || math.Abs(got-want) > tol {
		t.Fatalf("%s: got %.15g, want %.15g (diff=%.3g, tol=%.3g)", label, got, want, math.Abs(got-want), tol)
	}
}

func assertApproxClose(t *testing.T, label string, got, want, absTol, relTol float64) {
	t.Helper()
	tol := absTol + relTol*math.Abs(want)
	if math.IsNaN(got) || math.Abs(got-want) > tol {
		t.Fatalf("%s: got %.15g, want %.15g (diff=%.3g, tol=%.3g)", label, got, want, math.Abs(got-want), tol)
	}
}

func makeNumericData(rows [][]float64) *analysisData {
	n := len(rows)
	p := len(rows[0])
	fields := make(map[string][]Value, p)
	for j := range p {
		col := ColumnName(j)
		vals := make([]Value, n)
		for i := range n {
			vals[i] = Number(rows[i][j])
		}
		fields[col] = vals
	}
	return &analysisData{firstRow: 2, rows: n, fields: fields}
}

// ---------- 1A. PCA Tests ----------

func TestM5PCAReferenceAndTiedEigenvalues(t *testing.T) {
	ref := loadM5Ref(t)
	d := makeNumericData(ref.PCA.Rows)

	// Covariance PCA (scale=false)
	covRows, covWarn, err := analyzeMultivariate(t.Context(), AnalysisSpec{
		Schema: 1, ID: "pca-cov", Method: "multivariate", Range: "A1:C13",
		Values: []string{"A", "B", "C"},
		Multivariate: &MultivariateOptions{Task: "pca", Scale: false},
	}, d)
	if err != nil {
		t.Fatal(err)
	}
	if len(covWarn) != 0 || len(covRows) != 3 || covRows[0].Multivariate == nil || covRows[0].Multivariate.PCA == nil {
		t.Fatalf("unexpected PCA cov result: rows=%d warn=%v", len(covRows), covWarn)
	}
	pcaCov := covRows[0].Multivariate.PCA
	assertGateClose(t, "pca.cov.totalVar", pcaCov.TotalVariance, ref.PCA.Cov.TotalVariance)
	for k := range 3 {
		assertGateClose(t, fmt.Sprintf("pca.cov.eig[%d]", k), pcaCov.Components[k].Eigenvalue, ref.PCA.Cov.Eigenvalues[k])
		assertGateClose(t, fmt.Sprintf("pca.cov.vr[%d]", k), pcaCov.Components[k].VarianceRatio, ref.PCA.Cov.VarianceRatio[k])
		for j := range 3 {
			assertGateClose(t, fmt.Sprintf("pca.cov.load[%d][%d]", k, j), pcaCov.Components[k].Loadings[j], ref.PCA.Cov.Loadings[k][j])
		}
	}
	// Drill-through check
	drillRows, total, err := covRows[0].Drill(0)
	if err != nil || total != len(ref.PCA.Rows) || len(drillRows) != len(ref.PCA.Rows) || drillRows[0] != 2 {
		t.Fatalf("unexpected PCA drill: rows=%v total=%d err=%v", drillRows, total, err)
	}

	// Correlation PCA (scale=true)
	corrRows, _, err := analyzeMultivariate(t.Context(), AnalysisSpec{
		Schema: 1, ID: "pca-corr", Method: "multivariate", Range: "A1:C13",
		Values: []string{"A", "B", "C"},
		Multivariate: &MultivariateOptions{Task: "pca", Scale: true},
	}, d)
	if err != nil {
		t.Fatal(err)
	}
	pcaCorr := corrRows[0].Multivariate.PCA
	assertGateClose(t, "pca.corr.totalVar", pcaCorr.TotalVariance, ref.PCA.Corr.TotalVariance)
	for k := range 3 {
		assertGateClose(t, fmt.Sprintf("pca.corr.eig[%d]", k), pcaCorr.Components[k].Eigenvalue, ref.PCA.Corr.Eigenvalues[k])
		for j := range 3 {
			assertGateClose(t, fmt.Sprintf("pca.corr.load[%d][%d]", k, j), pcaCorr.Components[k].Loadings[j], ref.PCA.Corr.Loadings[k][j])
		}
	}

	// Large-offset invariance (+1e8 shift)
	shifted := make([][]float64, len(ref.PCA.Rows))
	for i, r := range ref.PCA.Rows {
		shifted[i] = []float64{r[0] + 1e8, r[1] - 1e8, r[2] + 5e7}
	}
	shRows, _, err := analyzeMultivariate(t.Context(), AnalysisSpec{
		Schema: 1, ID: "pca-shift", Method: "multivariate", Range: "A1:C13",
		Values: []string{"A", "B", "C"},
		Multivariate: &MultivariateOptions{Task: "pca", Scale: false},
	}, makeNumericData(shifted))
	if err != nil {
		t.Fatal(err)
	}
	for k := range 3 {
		assertApproxClose(t, fmt.Sprintf("pca.shift.eig[%d]", k), shRows[0].Multivariate.PCA.Components[k].Eigenvalue, ref.PCA.Cov.Eigenvalues[k], 1e-7, 1e-7)
	}

	// Zero-variance column rejected when scale=true
	constData := makeNumericData([][]float64{{1, 5}, {2, 5}, {3, 5}, {4, 5}})
	if _, _, err := analyzeMultivariate(t.Context(), AnalysisSpec{
		Schema: 1, ID: "pca-zero", Method: "multivariate", Range: "A1:B5",
		Values: []string{"A", "B"},
		Multivariate: &MultivariateOptions{Task: "pca", Scale: true},
	}, constData); err == nil || !strings.Contains(err.Error(), "zero variance") {
		t.Fatalf("expected zero-variance scale error, got: %v", err)
	}

	// Tied eigenvalues: exact degenerate 2D subspace (cov = diag(4, 2, 2))
	// Construct orthogonal rows with exact sample variances 4, 2, 2 and zero covariances.
	s2 := math.Sqrt(2)
	tiedPts := [][]float64{
		{2, 0, 0}, {-2, 0, 0},
		{0, s2, 0}, {0, -s2, 0},
		{0, 0, s2}, {0, 0, -s2},
		{2, 0, 0}, {-2, 0, 0},
		{0, s2, 0}, {0, -s2, 0},
		{0, 0, s2}, {0, 0, -s2},
	}
	tiedRows, tiedWarn, err := analyzeMultivariate(t.Context(), AnalysisSpec{
		Schema: 1, ID: "pca-tied", Method: "multivariate", Range: "A1:C13",
		Values: []string{"A", "B", "C"},
		Multivariate: &MultivariateOptions{Task: "pca", Scale: false},
	}, makeNumericData(tiedPts))
	if err != nil {
		t.Fatal(err)
	}
	tpca := tiedRows[0].Multivariate.PCA
	if !tpca.TiedEigenvalues || len(tiedWarn) == 0 {
		t.Fatalf("expected tied-eigenvalue warning, got tied=%v warn=%v", tpca.TiedEigenvalues, tiedWarn)
	}
	// Subspace check for tied PC2 & PC3: projector P = v2 v2^T + v3 v3^T must equal diag(0, 1, 1)!
	v2, v3 := tpca.Components[1].Loadings, tpca.Components[2].Loadings
	for a := range 3 {
		for b := range 3 {
			proj := v2[a]*v2[b] + v3[a]*v3[b]
			want := 0.0
			if a == b && a >= 1 {
				want = 1.0
			}
			assertGateClose(t, fmt.Sprintf("tied subspace projector[%d][%d]", a, b), proj, want)
		}
	}
}

// ---------- 1B. K-Means Tests ----------

func TestM5KMeansReferenceAndDeterminism(t *testing.T) {
	ref := loadM5Ref(t)
	d := makeNumericData(ref.Clustering.Rows)

	spec := AnalysisSpec{
		Schema: 1, ID: "km-ref", Method: "multivariate", Range: "A1:B10",
		Values: []string{"A", "B"},
		Multivariate: &MultivariateOptions{Task: "kmeans", Clusters: 3, Restarts: 15, Seed: 42},
	}
	rows1, _, err := analyzeMultivariate(t.Context(), spec, d)
	if err != nil {
		t.Fatal(err)
	}
	rows2, _, err := analyzeMultivariate(t.Context(), spec, d)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rows1[0].Multivariate, rows2[0].Multivariate) {
		t.Fatal("seeded k-means was not deterministic")
	}
	cl := rows1[0].Multivariate.Cluster
	assertGateClose(t, "kmeans.totalSS", cl.TotalSS, ref.Clustering.KMeans.TotalSS)
	assertGateClose(t, "kmeans.totalWithinSS", cl.TotalWithinSS, ref.Clustering.KMeans.TotalWithinSS)
	assertGateClose(t, "kmeans.betweenSS", cl.BetweenSS, ref.Clustering.KMeans.BetweenSS)
	assertGateClose(t, "kmeans.silhouette", *cl.Silhouette, ref.Clustering.KMeans.Silhouette)
	if cl.SilhouetteSampled || !cl.Converged {
		t.Fatalf("unexpected kmeans status: sampled=%v converged=%v", cl.SilhouetteSampled, cl.Converged)
	}

	// Permutation-invariant centroid check against reference.
	matched := make([]bool, 3)
	for _, wantC := range ref.Clustering.KMeans.CentroidsRaw {
		found := false
		for ci, gotC := range cl.Clusters {
			if matched[ci] {
				continue
			}
			if math.Abs(gotC.CentroidRaw[0]-wantC[0]) < 1e-12 && math.Abs(gotC.CentroidRaw[1]-wantC[1]) < 1e-12 {
				matched[ci] = true
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("could not match reference centroid %v in %+v", wantC, cl.Clusters)
		}
	}

	// Row drill-through covers every observation exactly once.
	seen := map[int]int{}
	for _, r := range rows1 {
		dr, _, err := r.Drill(0)
		if err != nil {
			t.Fatal(err)
		}
		for _, rowNum := range dr {
			seen[rowNum]++
		}
	}
	if len(seen) != len(ref.Clustering.Rows) {
		t.Fatalf("expected %d unique drilled rows, got %d", len(ref.Clustering.Rows), len(seen))
	}
	for rowNum, cnt := range seen {
		if cnt != 1 {
			t.Fatalf("row %d drilled %d times", rowNum, cnt)
		}
	}

	// Sampled silhouette disclosure when n > 2000.
	rng := rand.New(rand.NewPCG(99, 1))
	bigPts := make([][]float64, 2100)
	for i := range bigPts {
		c := float64(i%3) * 10.0
		bigPts[i] = []float64{c + rng.NormFloat64()*0.3, c + rng.NormFloat64()*0.3}
	}
	bigRows, bigWarn, err := analyzeMultivariate(t.Context(), AnalysisSpec{
		Schema: 1, ID: "km-big", Method: "multivariate", Range: "A1:B2101",
		Values: []string{"A", "B"},
		Multivariate: &MultivariateOptions{Task: "kmeans", Clusters: 3, Restarts: 3, Seed: 7},
	}, makeNumericData(bigPts))
	if err != nil {
		t.Fatal(err)
	}
	if !bigRows[0].Multivariate.Cluster.SilhouetteSampled || bigRows[0].Multivariate.Cluster.SilhouetteSampleSize != silhouetteExactCap || len(bigWarn) == 0 {
		t.Fatalf("expected sampled silhouette disclosure for n=2100: %+v warn=%v", bigRows[0].Multivariate.Cluster, bigWarn)
	}
}

// ---------- 1C. Hierarchical Clustering + 100k x 100k Pre-Allocation Rejection ----------

func TestM5HClustReferenceAndPreAlloc100kRejection(t *testing.T) {
	ref := loadM5Ref(t)
	d := makeNumericData(ref.Clustering.Rows)

	cases := []struct {
		linkage string
		dist    string
		heights []float64
		sil     float64
	}{
		{"average", "euclidean", ref.Clustering.HClust.AverageEuclideanHeights, ref.Clustering.HClust.SilhouetteEuclidean},
		{"complete", "euclidean", ref.Clustering.HClust.CompleteEuclideanHeights, ref.Clustering.HClust.SilhouetteEuclidean},
		{"single", "euclidean", ref.Clustering.HClust.SingleEuclideanHeights, ref.Clustering.HClust.SilhouetteEuclidean},
		{"ward", "euclidean", ref.Clustering.HClust.WardEuclideanHeights, ref.Clustering.HClust.SilhouetteEuclidean},
		{"average", "manhattan", ref.Clustering.HClust.AverageManhattanHeights, ref.Clustering.HClust.SilhouetteManhattan},
	}
	for _, tc := range cases {
		t.Run(tc.linkage+"_"+tc.dist, func(t *testing.T) {
			rows, _, err := analyzeMultivariate(t.Context(), AnalysisSpec{
				Schema: 1, ID: "hc", Method: "multivariate", Range: "A1:B10",
				Values: []string{"A", "B"},
				Multivariate: &MultivariateOptions{Task: "hclust", Clusters: 3, Linkage: tc.linkage, Distance: tc.dist},
			}, d)
			if err != nil {
				t.Fatal(err)
			}
			cl := rows[0].Multivariate.Cluster
			if len(cl.Dendrogram) != len(tc.heights) {
				t.Fatalf("dendrogram length %d != %d", len(cl.Dendrogram), len(tc.heights))
			}
			for i, wantH := range tc.heights {
				assertGateClose(t, fmt.Sprintf("height[%d]", i), cl.Dendrogram[i].Height, wantH)
			}
			assertGateClose(t, "silhouette", *cl.Silhouette, tc.sil)
			for c, cs := range cl.Clusters {
				if cs.Size != 3 {
					t.Fatalf("cluster %d size=%d want 3", c+1, cs.Size)
				}
			}
		})
	}

	// Ward + manhattan must be rejected.
	if _, _, err := analyzeMultivariate(t.Context(), AnalysisSpec{
		Schema: 1, ID: "hc-bad", Method: "multivariate", Range: "A1:B10",
		Values: []string{"A", "B"},
		Multivariate: &MultivariateOptions{Task: "hclust", Clusters: 3, Linkage: "ward", Distance: "manhattan"},
	}, d); err == nil {
		t.Fatal("expected ward+manhattan rejection")
	}

	// CRITICAL gates.md L232: reject 100k x 100k pairwise distance matrix BEFORE allocation!
	if _, err := hclustDistanceBytes(100_000); err == nil || !strings.Contains(err.Error(), "1024") {
		t.Fatalf("expected pre-allocation error for n=100000, got: %v", err)
	}
	nBig := 100_000
	colA := make([]Value, nBig)
	colB := make([]Value, nBig)
	for i := range nBig {
		colA[i] = Number(float64(i))
		colB[i] = Number(float64(i % 7))
	}
	bigData := &analysisData{firstRow: 2, rows: nBig, fields: map[string][]Value{"A": colA, "B": colB}}

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	_, _, err := analyzeMultivariate(t.Context(), AnalysisSpec{
		Schema: 1, ID: "hc-100k", Method: "multivariate", Range: "A1:B100001",
		Values: []string{"A", "B"},
		Multivariate: &MultivariateOptions{Task: "hclust", Clusters: 3, Linkage: "average", Distance: "euclidean"},
	}, bigData)
	elapsed := time.Since(start)
	runtime.ReadMemStats(&after)
	if err == nil || !strings.Contains(err.Error(), "1024") {
		t.Fatalf("expected 100k hclust pre-allocation rejection, got: %v", err)
	}
	if elapsed > 20*time.Millisecond {
		t.Fatalf("100k hclust rejection took too long: %v (must abort early before distance matrix allocation)", elapsed)
	}
	allocDelta := after.TotalAlloc - before.TotalAlloc
	if allocDelta > 1<<20 {
		t.Fatalf("100k hclust rejection allocated %d bytes (expected near-zero before distance matrix)", allocDelta)
	}
}

// ---------- 1D. Binary Logistic Classification with Grouped K-Fold CV ----------

func TestM5ClassifyGroupedCVZeroLeakageAndDiagnostics(t *testing.T) {
	ref := loadM5Ref(t)

	// Verify exact ROC AUC, Average Precision, and Brier Score against 60-digit oracle (with tied scores!).
	_, auc := computeROC(ref.ClassifyMetrics.Y, ref.ClassifyMetrics.Prob)
	_, ap := computePR(ref.ClassifyMetrics.Y, ref.ClassifyMetrics.Prob)
	var brierSum statsSum
	for i := range ref.ClassifyMetrics.Y {
		d := ref.ClassifyMetrics.Prob[i] - ref.ClassifyMetrics.Y[i]
		brierSum.add(d * d)
	}
	brier := brierSum.total() / float64(len(ref.ClassifyMetrics.Y))
	assertGateClose(t, "classify.rocAUC", auc, ref.ClassifyMetrics.ROCAUC)
	assertGateClose(t, "classify.averagePrecision", ap, ref.ClassifyMetrics.AveragePrecision)
	assertGateClose(t, "classify.brierScore", brier, ref.ClassifyMetrics.BrierScore)

	// Build a realistic grouped binary dataset: 10 patients (G0..G9), 6 visits each = 60 rows.
	// Outcome has clear signal plus overlap (no complete separation).
	rng := rand.New(rand.NewPCG(2026, 1))
	nGroups := 10
	perGroup := 6
	n := nGroups * perGroup
	colY := make([]Value, n)
	colX1 := make([]Value, n)
	colX2 := make([]Value, n)
	colG := make([]Value, n)
	rowToGroup := map[int]string{}
	idx := 0
	for g := range nGroups {
		gLabel := fmt.Sprintf("P%02d", g)
		for k := range perGroup {
			x1 := (float64(k) - 2.5) + rng.NormFloat64()*0.8
			x2 := rng.NormFloat64()
			prob := sigmoid(1.3*x1 - 0.7*x2)
			label := "Neg"
			if rng.Float64() < prob {
				label = "Pos"
			}
			colY[idx] = Text(label)
			colX1[idx] = Number(x1)
			colX2[idx] = Number(x2)
			colG[idx] = Text(gLabel)
			rowToGroup[2+idx] = gLabel
			idx++
		}
	}
	d := &analysisData{
		firstRow: 2,
		rows:     n,
		fields:   map[string][]Value{"A": colY, "B": colX1, "C": colX2, "D": colG},
	}

	spec := AnalysisSpec{
		Schema: 1, ID: "clf-grp", Method: "multivariate", Range: "A1:D61",
		Values: []string{"A", "B", "C"},
		Multivariate: &MultivariateOptions{
			Task: "classify", Scale: true, Folds: 5, GroupFold: "D", PositiveLabel: "Pos", Seed: 17,
		},
	}
	rows, _, err := analyzeMultivariate(t.Context(), spec, d)
	if err != nil {
		t.Fatal(err)
	}
	clf := rows[0].Multivariate.Classify
	if clf == nil || clf.GroupFold != "D" || clf.GroupCount != nGroups || clf.PositiveLabel != "Pos" || clf.NegativeLabel != "Neg" {
		t.Fatalf("unexpected classify summary: %+v", clf)
	}
	if clf.ROCAUC < 0.7 || clf.BrierScore >= 0.25 {
		t.Fatalf("expected strong predictive metrics, got AUC=%.3f Brier=%.3f", clf.ROCAUC, clf.BrierScore)
	}
	// Calibration table must have 10 bins summing to n.
	if len(clf.Calibration) != 10 {
		t.Fatalf("expected 10 calibration bins, got %d", len(clf.Calibration))
	}
	calCount := 0
	for _, b := range clf.Calibration {
		calCount += b.Count
	}
	if calCount != n {
		t.Fatalf("calibration bins count=%d != n=%d", calCount, n)
	}
	// Confusion matrix sum == n.
	cm := clf.Confusion
	if cm.TP+cm.FP+cm.TN+cm.FN != n {
		t.Fatalf("confusion matrix total=%d != n=%d", cm.TP+cm.FP+cm.TN+cm.FN, n)
	}

	// STRICT ZERO-LEAKAGE CHECK: inspect every fold_1..fold_5 drill-through row list.
	groupToFold := map[string]int{}
	seenObs := map[int]int{}
	foldIdx := 0
	for _, r := range rows {
		if r.Metric != "foldAccuracy" {
			continue
		}
		foldIdx++
		dr, _, err := r.Drill(0)
		if err != nil {
			t.Fatal(err)
		}
		for _, rowNum := range dr {
			seenObs[rowNum]++
			g := rowToGroup[rowNum]
			if prevFold, exists := groupToFold[g]; exists && prevFold != foldIdx {
				t.Fatalf("GROUP LEAKAGE DETECTED: group %s appeared in both fold %d and fold %d", g, prevFold, foldIdx)
			}
			groupToFold[g] = foldIdx
		}
	}
	if foldIdx != 5 || len(seenObs) != n || len(groupToFold) != nGroups {
		t.Fatalf("incomplete grouped CV partition: folds=%d obs=%d groups=%d", foldIdx, len(seenObs), len(groupToFold))
	}

	// Complete linear separation must be rejected (never present a failed fold as valid!).
	sepY := make([]Value, 30)
	sepX := make([]Value, 30)
	for i := range 30 {
		if i < 15 {
			sepY[i] = Number(0)
			sepX[i] = Number(float64(-10 - i))
		} else {
			sepY[i] = Number(1)
			sepX[i] = Number(float64(10 + i))
		}
	}
	if _, _, err := analyzeMultivariate(t.Context(), AnalysisSpec{
		Schema: 1, ID: "clf-sep", Method: "multivariate", Range: "A1:B31",
		Values: []string{"A", "B"},
		Multivariate: &MultivariateOptions{Task: "classify", Folds: 3, Seed: 1},
	}, &analysisData{firstRow: 2, rows: 30, fields: map[string][]Value{"A": sepY, "B": sepX}}); err == nil {
		t.Fatal("expected complete separation in logistic CV to fail cleanly")
	}
}

// ---------- 2A. Kaplan-Meier + Log-Rank Tests ----------

func TestM5KaplanMeierReferenceAndLogRank(t *testing.T) {
	ref := loadM5Ref(t)
	n := len(ref.KaplanMeier.Rows)
	tCol := make([]Value, n)
	eCol := make([]Value, n)
	gCol := make([]Value, n)
	for i, r := range ref.KaplanMeier.Rows {
		tCol[i] = Number(r[0].(float64))
		eCol[i] = Number(r[1].(float64))
		gCol[i] = Text(r[2].(string))
	}
	d := &analysisData{firstRow: 2, rows: n, fields: map[string][]Value{"A": tCol, "B": eCol, "C": gCol}}

	rows, warn, err := analyzeSurvival(t.Context(), AnalysisSpec{
		Schema: 1, ID: "km-ref", Method: "survival", Range: "A1:C43",
		Groups: []string{"C"},
		Survival: &SurvivalOptions{Task: "kaplan_meier", Time: "A", Event: "B", TimeOrigin: "remission induction", Alpha: 0.05},
	}, d)
	if err != nil {
		t.Fatal(err)
	}
	if len(warn) != 0 || len(rows) != 2 || rows[0].Survival == nil {
		t.Fatalf("unexpected KM output: rows=%d warn=%v", len(rows), warn)
	}
	sr := rows[0].Survival
	if sr.TimeOrigin != "remission induction" || len(sr.Strata) != 2 {
		t.Fatalf("unexpected KM metadata: %+v", sr)
	}

	// Verify both strata tables & medians against 60-digit oracle.
	checkStratum := func(name string, got KaplanMeierStratum, wantMed *float64, wantTblLen int, getRow func(i int) (float64, int, int, int, float64, float64, float64, float64)) {
		if wantMed == nil {
			if got.Median != nil {
				t.Fatalf("%s: expected nil median, got %v", name, *got.Median)
			}
		} else {
			if got.Median == nil {
				t.Fatalf("%s: expected median %v, got nil", name, *wantMed)
			}
			assertGateClose(t, name+".median", *got.Median, *wantMed)
		}
		if len(got.RiskTable) != wantTblLen {
			t.Fatalf("%s: risk table len=%d want=%d", name, len(got.RiskTable), wantTblLen)
		}
		for i, r := range got.RiskTable {
			wt, war, wev, wce, ws, wse, wlo, whi := getRow(i)
			assertGateClose(t, fmt.Sprintf("%s[%d].time", name, i), r.Time, wt)
			if r.AtRisk != war || r.Events != wev || r.Censored != wce {
				t.Fatalf("%s[%d]: counts=(%d,%d,%d) want (%d,%d,%d)", name, i, r.AtRisk, r.Events, r.Censored, war, wev, wce)
			}
			assertGateClose(t, fmt.Sprintf("%s[%d].surv", name, i), r.Survival, ws)
			assertGateClose(t, fmt.Sprintf("%s[%d].se", name, i), r.SE, wse)
			assertGateClose(t, fmt.Sprintf("%s[%d].lo", name, i), *r.CILower, wlo)
			assertGateClose(t, fmt.Sprintf("%s[%d].hi", name, i), *r.CIUpper, whi)
		}
	}
	checkStratum("Treat", sr.Strata[0], ref.KaplanMeier.Treat.Median, len(ref.KaplanMeier.Treat.Table), func(i int) (float64, int, int, int, float64, float64, float64, float64) {
		r := ref.KaplanMeier.Treat.Table[i]
		return r.Time, r.AtRisk, r.Events, r.Censored, r.Survival, r.SE, r.CILower, r.CIUpper
	})
	checkStratum("Control", sr.Strata[1], ref.KaplanMeier.Control.Median, len(ref.KaplanMeier.Control.Table), func(i int) (float64, int, int, int, float64, float64, float64, float64) {
		r := ref.KaplanMeier.Control.Table[i]
		return r.Time, r.AtRisk, r.Events, r.Censored, r.Survival, r.SE, r.CILower, r.CIUpper
	})

	// Exact Mantel-Haenszel Log-Rank check.
	lr := sr.LogRank
	if lr == nil || lr.DF != ref.KaplanMeier.LogRank.DF {
		t.Fatalf("unexpected logRank: %+v", lr)
	}
	assertGateClose(t, "logRank.chiSquare", lr.ChiSquare, ref.KaplanMeier.LogRank.ChiSquare)
	assertGateClose(t, "logRank.pValue", lr.PValue, ref.KaplanMeier.LogRank.PValue)
	assertGateClose(t, "logRank.logP", lr.LogP, ref.KaplanMeier.LogRank.LogP)
	assertGateClose(t, "logRank.obsTreat", lr.Observed["Treat"], ref.KaplanMeier.LogRank.ObservedTreat)
	assertGateClose(t, "logRank.expTreat", lr.Expected["Treat"], ref.KaplanMeier.LogRank.ExpectedTreat)

	// Reject ambiguous event coding and negative times.
	badEvent := &analysisData{firstRow: 2, rows: 3, fields: map[string][]Value{
		"A": {Number(1), Number(2), Number(3)},
		"B": {Number(0), Number(2), Number(1)},
	}}
	if _, _, err := analyzeSurvival(t.Context(), AnalysisSpec{
		Schema: 1, ID: "km-badev", Method: "survival", Range: "A1:B4",
		Survival: &SurvivalOptions{Task: "kaplan_meier", Time: "A", Event: "B"},
	}, badEvent); err == nil || !strings.Contains(err.Error(), "strictly 0") {
		t.Fatalf("expected strict 0/1 event error, got: %v", err)
	}
	badTime := &analysisData{firstRow: 2, rows: 3, fields: map[string][]Value{
		"A": {Number(-1), Number(2), Number(3)},
		"B": {Number(1), Number(0), Number(1)},
	}}
	if _, _, err := analyzeSurvival(t.Context(), AnalysisSpec{
		Schema: 1, ID: "km-badt", Method: "survival", Range: "A1:B4",
		Survival: &SurvivalOptions{Task: "kaplan_meier", Time: "A", Event: "B"},
	}, badTime); err == nil || !strings.Contains(err.Error(), "nonnegative") {
		t.Fatalf("expected nonnegative time error, got: %v", err)
	}
}

// ---------- 2B. Cox PH (Efron vs Breslow + Schoenfeld PH Diagnostic) ----------

func TestM5CoxReferenceTiesAndSchoenfeldPH(t *testing.T) {
	ref := loadM5Ref(t)
	d := makeNumericData(ref.Cox.Rows)

	for _, ties := range []string{"efron", "breslow"} {
		t.Run(ties, func(t *testing.T) {
			rows, _, err := analyzeSurvival(t.Context(), AnalysisSpec{
				Schema: 1, ID: "cox-" + ties, Method: "survival", Range: "A1:D21",
				Values: []string{"C", "D"},
				Survival: &SurvivalOptions{Task: "cox", Time: "A", Event: "B", TimeOrigin: "enrollment", Ties: ties, Alpha: 0.05},
			}, d)
			if err != nil {
				t.Fatal(err)
			}
			cox := rows[0].Survival.Cox
			want := ref.Cox.Efron
			if ties == "breslow" {
				want = ref.Cox.Breslow
			}
			assertGateClose(t, ties+".logLik", cox.LogLik, want.LogLik)
			assertGateClose(t, ties+".nullLogLik", cox.NullLogLik, want.NullLogLik)
			assertGateClose(t, ties+".lrStat", cox.LRStat, want.LRStat)
			assertGateClose(t, ties+".lrPValue", cox.LRPValue, want.LRPValue)
			assertGateClose(t, ties+".concordance", cox.Concordance, want.Concordance)
			for j := range 2 {
				gt, wt := cox.Terms[j], want.Terms[j]
				assertGateClose(t, fmt.Sprintf("%s.coef[%d]", ties, j), gt.Coef, wt.Coef)
				assertGateClose(t, fmt.Sprintf("%s.hr[%d]", ties, j), gt.HazardRatio, wt.HR)
				assertGateClose(t, fmt.Sprintf("%s.se[%d]", ties, j), gt.SE, wt.SE)
				assertGateClose(t, fmt.Sprintf("%s.waldZ[%d]", ties, j), gt.WaldZ, wt.WaldZ)
				assertGateClose(t, fmt.Sprintf("%s.p[%d]", ties, j), gt.PValue, wt.PValue)
				assertGateClose(t, fmt.Sprintf("%s.logP[%d]", ties, j), gt.LogP, wt.LogP)
				assertGateClose(t, fmt.Sprintf("%s.hrLo[%d]", ties, j), gt.HRLower, wt.HRLower)
				assertGateClose(t, fmt.Sprintf("%s.hrHi[%d]", ties, j), gt.HRUpper, wt.HRUpper)
				assertGateClose(t, fmt.Sprintf("%s.schoenRho[%d]", ties, j), cox.Schoenfeld.Terms[j].Rho, want.SchoenfeldRho[j])
				assertGateClose(t, fmt.Sprintf("%s.schoenChi[%d]", ties, j), cox.Schoenfeld.Terms[j].ChiSquare, want.SchoenfeldChi[j])
			}
			assertGateClose(t, ties+".schoenGlobalChi", cox.Schoenfeld.GlobalChi, want.SchoenfeldGlobalChi)
		})
	}

	// Non-proportional hazards (crossing hazards): Group X=1 has high early hazard and low late hazard,
	// while X=0 has low early hazard and high late hazard -> Schoenfeld PH diagnostic MUST flag violation!
	var nphRows [][]float64
	for i := 1; i <= 15; i++ {
		nphRows = append(nphRows, []float64{float64(i), 1, 1})       // early events all in X=1
		nphRows = append(nphRows, []float64{float64(40 + i), 1, 0})  // late events all in X=0
	}
	for i := 1; i <= 10; i++ {
		nphRows = append(nphRows, []float64{float64(20 + i), 1, 0})
		nphRows = append(nphRows, []float64{float64(60 + i), 1, 1})  // surviving X=1 fail much later (crossing!)
	}
	nphOut, nphWarn, err := analyzeSurvival(t.Context(), AnalysisSpec{
		Schema: 1, ID: "cox-nph", Method: "survival", Range: "A1:C51",
		Values: []string{"C"},
		Survival: &SurvivalOptions{Task: "cox", Time: "A", Event: "B", TimeOrigin: "t=0", Ties: "efron"},
	}, makeNumericData(nphRows))
	if err != nil {
		t.Fatal(err)
	}
	sc := nphOut[0].Survival.Cox.Schoenfeld
	if sc == nil || !sc.Violated || sc.Terms[0].PValue >= 0.05 || len(nphWarn) == 0 {
		t.Fatalf("expected Schoenfeld PH violation warning on crossing hazards, got sc=%+v warn=%v", sc, nphWarn)
	}

	// Monotone likelihood / separation must fail cleanly.
	monoRows := make([][]float64, 20)
	for i := range 20 {
		x := 0.0
		if i < 10 {
			x = 1.0 // ALL events occur strictly before ALL x=0 events -> monotone likelihood!
		}
		monoRows[i] = []float64{float64(i + 1), 1, x}
	}
	if _, _, err := analyzeSurvival(t.Context(), AnalysisSpec{
		Schema: 1, ID: "cox-mono", Method: "survival", Range: "A1:C21",
		Values: []string{"C"},
		Survival: &SurvivalOptions{Task: "cox", Time: "A", Event: "B", TimeOrigin: "t=0"},
	}, makeNumericData(monoRows)); err == nil {
		t.Fatal("expected monotone likelihood rejection in Cox PH")
	}
}

// ---------- 3. Linear Mixed Effects (REML/ML + BLUPs + Singular Fit + Large Offset) ----------

func TestM5MixedEffectsReferenceSingularAndLargeOffset(t *testing.T) {
	ref := loadM5Ref(t)
	n := len(ref.Mixed.Rows)
	gCol := make([]Value, n)
	yCol := make([]Value, n)
	xCol := make([]Value, n)
	for i, r := range ref.Mixed.Rows {
		gCol[i] = Text(r[0].(string))
		yCol[i] = Number(r[1].(float64))
		xCol[i] = Number(r[2].(float64))
	}
	d := &analysisData{firstRow: 2, rows: n, fields: map[string][]Value{"A": gCol, "B": yCol, "C": xCol}}

	for _, est := range []string{"reml", "ml"} {
		t.Run(est, func(t *testing.T) {
			rows, _, err := analyzeMixed(t.Context(), AnalysisSpec{
				Schema: 1, ID: "lmm-" + est, Method: "mixed", Range: "A1:C27",
				Groups: []string{"A"}, Values: []string{"B", "C"},
				Mixed: &MixedOptions{Estimator: est, Alpha: 0.05},
			}, d)
			if err != nil {
				t.Fatal(err)
			}
			mx := rows[0].Mixed
			want := ref.Mixed.REML
			if est == "ml" {
				want = ref.Mixed.ML
			}
			if mx.IsSingular {
				t.Fatalf("%s: unexpected singular fit", est)
			}
			// Objective criterion is stationary at optimum -> matches to <= 1e-12 + 1e-9*|ref|.
			assertGateClose(t, est+".criterion", mx.Criterion, want.Criterion)
			assertGateClose(t, est+".logLik", mx.LogLik, want.LogLik)
			// Brent 1D optimization on smooth profile achieves <= 1e-7 relative precision on variance ratio theta
			// and <= 1e-8 on fixed effects, SEs, and BLUPs.
			assertApproxClose(t, est+".theta", mx.Theta, want.Theta, 1e-7, 1e-6)
			assertApproxClose(t, est+".sigmaGroup", mx.SigmaGroup, want.SigmaGroup, 1e-7, 1e-6)
			assertApproxClose(t, est+".sigmaResidual", mx.SigmaResidual, want.SigmaResidual, 1e-7, 1e-6)
			assertApproxClose(t, est+".icc", mx.ICC, want.ICC, 1e-7, 1e-6)
			for k := range 2 {
				assertApproxClose(t, fmt.Sprintf("%s.beta[%d]", est, k), mx.FixedEffects[k].Estimate, want.Beta[k], 1e-8, 1e-8)
				assertApproxClose(t, fmt.Sprintf("%s.se[%d]", est, k), mx.FixedEffects[k].SE, want.SE[k], 1e-7, 1e-6)
			}
			if len(mx.RandomEffects) != len(want.BLUPs) {
				t.Fatalf("%s: blups len=%d want=%d", est, len(mx.RandomEffects), len(want.BLUPs))
			}
			for g, wb := range want.BLUPs {
				gb := mx.RandomEffects[g]
				if gb.Group != wb.Group {
					t.Fatalf("group %d: got %q want %q", g, gb.Group, wb.Group)
				}
				assertApproxClose(t, fmt.Sprintf("%s.blup[%s]", est, wb.Group), gb.Intercept, wb.Intercept, 1e-7, 1e-6)
				assertApproxClose(t, fmt.Sprintf("%s.blupSE[%s]", est, wb.Group), gb.ConditionalSE, wb.ConditionalSE, 1e-7, 1e-6)
				assertApproxClose(t, fmt.Sprintf("%s.blupLo[%s]", est, wb.Group), gb.CILower, wb.CILower, 1e-7, 1e-6)
				assertApproxClose(t, fmt.Sprintf("%s.blupHi[%s]", est, wb.Group), gb.CIUpper, wb.CIUpper, 1e-7, 1e-6)
			}
		})
	}

	// Singular fit detection (isSingular == true when group means are identical -> sigma_group == 0).
	singG := []Value{
		Text("A"), Text("A"), Text("A"), Text("A"),
		Text("B"), Text("B"), Text("B"), Text("B"),
		Text("C"), Text("C"), Text("C"), Text("C"),
	}
	// Identical group mean (10.0) across all 3 groups with strong within-group noise -> exact boundary theta = 0!
	singY := []Value{
		Number(7), Number(9), Number(11), Number(13),
		Number(6), Number(10), Number(10), Number(14),
		Number(8), Number(9), Number(11), Number(12),
	}
	singRows, singWarn, err := analyzeMixed(t.Context(), AnalysisSpec{
		Schema: 1, ID: "lmm-sing", Method: "mixed", Range: "A1:B13",
		Groups: []string{"A"}, Values: []string{"B"},
		Mixed: &MixedOptions{Estimator: "reml"},
	}, &analysisData{firstRow: 2, rows: 12, fields: map[string][]Value{"A": singG, "B": singY}})
	if err != nil {
		t.Fatal(err)
	}
	smx := singRows[0].Mixed
	if !smx.IsSingular || smx.Theta > mixedSingularTol {
		t.Fatalf("expected singular fit detection (isSingular=true, theta<=1e-5), got singular=%v theta=%g", smx.IsSingular, smx.Theta)
	}
	hasSingWarn := false
	for _, w := range singWarn {
		if strings.Contains(strings.ToLower(w), "singular") {
			hasSingWarn = true
		}
	}
	if !hasSingWarn {
		t.Fatalf("expected singular-fit warning, got: %v", singWarn)
	}

	// Large-offset stability (+1e8 on y and +1e6 on x).
	yShift := make([]Value, n)
	xShift := make([]Value, n)
	for i := range n {
		yShift[i] = Number(yCol[i].Num + 1e8)
		xShift[i] = Number(xCol[i].Num + 1e6)
	}
	shRows, _, err := analyzeMixed(t.Context(), AnalysisSpec{
		Schema: 1, ID: "lmm-shift", Method: "mixed", Range: "A1:C27",
		Groups: []string{"A"}, Values: []string{"B", "C"},
		Mixed: &MixedOptions{Estimator: "reml"},
	}, &analysisData{firstRow: 2, rows: n, fields: map[string][]Value{"A": gCol, "B": yShift, "C": xShift}})
	if err != nil {
		t.Fatal(err)
	}
	shMx := shRows[0].Mixed
	assertApproxClose(t, "shifted.slope", shMx.FixedEffects[1].Estimate, ref.Mixed.REML.Beta[1], 1e-6, 1e-6)
	assertApproxClose(t, "shifted.sigmaGroup", shMx.SigmaGroup, ref.Mixed.REML.SigmaGroup, 1e-6, 1e-6)
	assertApproxClose(t, "shifted.sigmaResidual", shMx.SigmaResidual, ref.Mixed.REML.SigmaResidual, 1e-6, 1e-6)

	// Reject all-singleton groups (no repeated measurements).
	uniqG := []Value{Text("G1"), Text("G2"), Text("G3"), Text("G4")}
	uniqY := []Value{Number(1), Number(2), Number(3), Number(4)}
	if _, _, err := analyzeMixed(t.Context(), AnalysisSpec{
		Schema: 1, ID: "lmm-uniq", Method: "mixed", Range: "A1:B5",
		Groups: []string{"A"}, Values: []string{"B"},
		Mixed: &MixedOptions{Estimator: "reml"},
	}, &analysisData{firstRow: 2, rows: 4, fields: map[string][]Value{"A": uniqG, "B": uniqY}}); err == nil {
		t.Fatal("expected error when all groups have size 1")
	}
}

// ---------- 4. Cooperative Cancellation & Edge Cases ----------

func TestM5CancellationAndEdgeCases(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	d := makeNumericData([][]float64{{1, 2}, {3, 4}, {5, 6}, {7, 8}})
	if out, _, err := analyzeMultivariate(ctx, AnalysisSpec{
		Schema: 1, ID: "c1", Method: "multivariate", Range: "A1:B5", Values: []string{"A", "B"},
		Multivariate: &MultivariateOptions{Task: "pca"},
	}, d); !errors.Is(err, context.Canceled) || out != nil {
		t.Fatalf("PCA canceled: out=%v err=%v", out, err)
	}
	if out, _, err := analyzeSurvival(ctx, AnalysisSpec{
		Schema: 1, ID: "c2", Method: "survival", Range: "A1:B5",
		Survival: &SurvivalOptions{Task: "kaplan_meier", Time: "A", Event: "B"},
	}, d); !errors.Is(err, context.Canceled) || out != nil {
		t.Fatalf("KM canceled: out=%v err=%v", out, err)
	}
	if out, _, err := analyzeMixed(ctx, AnalysisSpec{
		Schema: 1, ID: "c3", Method: "mixed", Range: "A1:B5", Groups: []string{"A"}, Values: []string{"B"},
		Mixed: &MixedOptions{Estimator: "reml"},
	}, d); !errors.Is(err, context.Canceled) || out != nil {
		t.Fatalf("Mixed canceled: out=%v err=%v", out, err)
	}

	// All-missing data rejected cleanly across methods.
	emptyData := &analysisData{firstRow: 2, rows: 5, fields: map[string][]Value{
		"A": make([]Value, 5), "B": make([]Value, 5), "C": make([]Value, 5),
	}}
	if _, _, err := analyzeMultivariate(t.Context(), AnalysisSpec{
		Schema: 1, ID: "m1", Method: "multivariate", Range: "A1:B6", Values: []string{"A", "B"},
		Multivariate: &MultivariateOptions{Task: "pca"},
	}, emptyData); err == nil {
		t.Fatal("expected error for all-missing PCA")
	}
	if _, _, err := analyzeSurvival(t.Context(), AnalysisSpec{
		Schema: 1, ID: "m2", Method: "survival", Range: "A1:B6",
		Survival: &SurvivalOptions{Task: "kaplan_meier", Time: "A", Event: "B"},
	}, emptyData); err == nil {
		t.Fatal("expected error for all-missing KM")
	}
	if _, _, err := analyzeMixed(t.Context(), AnalysisSpec{
		Schema: 1, ID: "m3", Method: "mixed", Range: "A1:B6", Groups: []string{"A"}, Values: []string{"B"},
		Mixed: &MixedOptions{Estimator: "reml"},
	}, emptyData); err == nil {
		t.Fatal("expected error for all-missing Mixed")
	}

	// Spec clone isolation.
	orig := AnalysisSpec{
		Schema: 1, ID: "clone", Method: "multivariate", Range: "A1:C10", Values: []string{"A", "B", "C"},
		Multivariate: &MultivariateOptions{Task: "pca"},
	}
	norm, err := orig.normalized()
	if err != nil {
		t.Fatal(err)
	}
	cp := norm.clone()
	*cp.Multivariate.Center = false
	if !*norm.Multivariate.Center {
		t.Fatal("clone mutated original MultivariateOptions.Center")
	}
}

// ---------- 5. Benchmarks ----------

func BenchmarkM5PCA(b *testing.B) {
	rng := rand.New(rand.NewPCG(1, 1))
	n, p := 5000, 8
	rows := make([][]float64, n)
	for i := range n {
		r := make([]float64, p)
		z := rng.NormFloat64()
		for j := range p {
			r[j] = float64(j+1)*z + rng.NormFloat64()*0.5
		}
		rows[i] = r
	}
	d := makeNumericData(rows)
	spec := AnalysisSpec{
		Schema: 1, ID: "bpca", Method: "multivariate", Range: "A1:H5001",
		Values: []string{"A", "B", "C", "D", "E", "F", "G", "H"},
		Multivariate: &MultivariateOptions{Task: "pca", Scale: true},
	}
	b.ResetTimer()
	for range b.N {
		if _, _, err := analyzeMultivariate(b.Context(), spec, d); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkM5KMeans(b *testing.B) {
	rng := rand.New(rand.NewPCG(2, 1))
	n, p := 5000, 6
	rows := make([][]float64, n)
	for i := range n {
		r := make([]float64, p)
		c := float64(i%4) * 5.0
		for j := range p {
			r[j] = c + rng.NormFloat64()
		}
		rows[i] = r
	}
	d := makeNumericData(rows)
	spec := AnalysisSpec{
		Schema: 1, ID: "bkm", Method: "multivariate", Range: "A1:F5001",
		Values: []string{"A", "B", "C", "D", "E", "F"},
		Multivariate: &MultivariateOptions{Task: "kmeans", Clusters: 4, Restarts: 5, Seed: 7},
	}
	b.ResetTimer()
	for range b.N {
		if _, _, err := analyzeMultivariate(b.Context(), spec, d); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkM5KaplanMeier(b *testing.B) {
	rng := rand.New(rand.NewPCG(3, 1))
	n := 5000
	tCol := make([]Value, n)
	eCol := make([]Value, n)
	gCol := make([]Value, n)
	for i := range n {
		grp := "A"
		rate := 0.1
		if i%2 == 1 {
			grp = "B"
			rate = 0.16
		}
		tCol[i] = Number(math.Round(-math.Log(max(1e-9, rng.Float64()))/rate*10) / 10)
		ev := 1.0
		if rng.Float64() < 0.25 {
			ev = 0.0
		}
		eCol[i] = Number(ev)
		gCol[i] = Text(grp)
	}
	d := &analysisData{firstRow: 2, rows: n, fields: map[string][]Value{"A": tCol, "B": eCol, "C": gCol}}
	spec := AnalysisSpec{
		Schema: 1, ID: "bkm-surv", Method: "survival", Range: "A1:C5001",
		Groups: []string{"C"},
		Survival: &SurvivalOptions{Task: "kaplan_meier", Time: "A", Event: "B", TimeOrigin: "t=0"},
	}
	b.ResetTimer()
	for range b.N {
		if _, _, err := analyzeSurvival(b.Context(), spec, d); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkM5Cox(b *testing.B) {
	rng := rand.New(rand.NewPCG(4, 1))
	n := 2000
	rows := make([][]float64, n)
	for i := range n {
		x1 := rng.NormFloat64()
		x2 := rng.NormFloat64()
		x3 := rng.NormFloat64()
		x4 := rng.NormFloat64()
		rate := math.Exp(0.5*x1 - 0.3*x2 + 0.2*x3 - 0.1*x4)
		tm := -math.Log(max(1e-9, rng.Float64())) / rate
		ev := 1.0
		if rng.Float64() < 0.2 {
			ev = 0.0
		}
		rows[i] = []float64{math.Round(tm*100) / 100, ev, x1, x2, x3, x4}
	}
	d := makeNumericData(rows)
	spec := AnalysisSpec{
		Schema: 1, ID: "bcox", Method: "survival", Range: "A1:F2001",
		Values: []string{"C", "D", "E", "F"},
		Survival: &SurvivalOptions{Task: "cox", Time: "A", Event: "B", TimeOrigin: "t=0", Ties: "efron"},
	}
	b.ResetTimer()
	for range b.N {
		if _, _, err := analyzeSurvival(b.Context(), spec, d); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkM5Mixed(b *testing.B) {
	rng := rand.New(rand.NewPCG(5, 1))
	n := 5000
	nGroups := 50
	u := make([]float64, nGroups)
	for g := range nGroups {
		u[g] = rng.NormFloat64() * 2.0
	}
	gCol := make([]Value, n)
	yCol := make([]Value, n)
	x1Col := make([]Value, n)
	x2Col := make([]Value, n)
	x3Col := make([]Value, n)
	x4Col := make([]Value, n)
	for i := range n {
		g := i % nGroups
		x1 := rng.NormFloat64()
		x2 := rng.NormFloat64()
		x3 := rng.NormFloat64()
		x4 := rng.NormFloat64()
		y := 5.0 + 1.5*x1 - 0.8*x2 + 0.4*x3 + 0.2*x4 + u[g] + rng.NormFloat64()
		gCol[i] = Text("G" + strconv.Itoa(g))
		yCol[i] = Number(y)
		x1Col[i] = Number(x1)
		x2Col[i] = Number(x2)
		x3Col[i] = Number(x3)
		x4Col[i] = Number(x4)
	}
	d := &analysisData{firstRow: 2, rows: n, fields: map[string][]Value{
		"A": gCol, "B": yCol, "C": x1Col, "D": x2Col, "E": x3Col, "F": x4Col,
	}}
	spec := AnalysisSpec{
		Schema: 1, ID: "blmm", Method: "mixed", Range: "A1:F5001",
		Groups: []string{"A"}, Values: []string{"B", "C", "D", "E", "F"},
		Mixed: &MixedOptions{Estimator: "reml"},
	}
	b.ResetTimer()
	for range b.N {
		if _, _, err := analyzeMixed(b.Context(), spec, d); err != nil {
			b.Fatal(err)
		}
	}
}

// Sanity check that slices import is used cleanly across tests.
var _ = slices.Equal[[]int]
