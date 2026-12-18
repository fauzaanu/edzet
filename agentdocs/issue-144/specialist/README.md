# Edzet Issue #144 — M5 Specialist Statistics Backend (`multivariate`, `survival`, `mixed`)

Pure Go standard-library implementation of the M5 specialist statistical modules under `internal/spreadsheets`, exposed through `AnalysisSpec` (`schema: 1`, `engine: "edzet-stats/1"`), `internal/app` (`RunAnalysis`, `GetAnalysis`, `PreviewChart`, `ApplyChartChanges`), and MCP (`run_analysis`, `get_analysis`).

## Methods & Mathematical Conventions

### 1. Multivariate & Predictive Classification (`method: "multivariate"`)

- **`pca` (Principal Component Analysis)**
  - **Preprocessing:** Optional centering (`center`, default `true`) and sample-SD scaling (`scale`, default `false`) explicitly recorded on the normalized recipe. When `scale: true`, any zero-variance column (`sd <= 1e-15 * max(1, |mean|)`) is rejected with an actionable error naming the column.
  - **Decomposition:** Symmetric cross-product/covariance matrix $C = (Z^T Z)/(n - 1)$ assembled in fixed row-major order with Neumaier compensated summation (`statsSum`), diagonalized via pure-Go Jacobi symmetric eigendecomposition to off-diagonal residual $\le 10^{-15} \|C\|_\infty$.
  - **Sign convention & ties:** Each eigenvector is oriented so its largest-magnitude loading is positive (tie-break by smallest feature index). Adjacent eigenvalues satisfying $|\lambda_k - \lambda_{k+1}| \le 10^{-6}\max(1, |\lambda_k|)$ set `tiedEigenvalues: true` and emit a rotational-ambiguity warning (only the spanned subspace is invariant).
  - **Output:** Scree table (`eigenvalue`, `stdDev`, `varianceRatio`, `cumulativeVariance`), full loadings, score extrema, bounded biplot points ($\le 128$ evenly sampled points when $n > 128$, disclosed explicitly), and full row drill-through via `AnalysisRow.Drill`.

- **`kmeans` (K-Means Clustering)**
  - **Initialization & solver:** Deterministic seeded K-means++ using `math/rand/v2` `PCG(seed, 1)` across `restarts` ($1\text{–}50$, default `10`) with Lloyd iterations capped at `200`, selecting the lowest total WCSS with deterministic tie-breaking and canonical cluster ordering by centroid coordinates.
  - **Metrics:** Per-cluster sizes, WCSS, centroids (working and original feature units), `totalSS`, `totalWithinSS`, `betweenSS`, row drill-through per cluster, and silhouette score (exact $O(n^2)$ for $n \le 2{,}000$; deterministic `PCG(seed, 2)` sample of $2{,}000$ for $n > 2{,}000$ with `silhouetteSampled: true` and warning).

- **`hclust` (Hierarchical Agglomerative Clustering)**
  - **Distances & linkages:** Euclidean (`euclidean`) or Manhattan (`manhattan`) distances with exact Lance–Williams updates for `average` (UPGMA), `complete`, `single`, and `ward` (Ward.D2, requiring Euclidean distance). Ties break deterministically by lowest `(left, right)` cluster IDs.
  - **Pre-allocation cap (`gates.md` L232):** Complete observation count is streamed and rejected *before* allocating the condensed $n(n-1)/2$ pairwise distance matrix whenever $n > 1{,}024$. Verified in tests that $n = 100{,}000$ (which would require ~38.1 GiB) rejects in $< 1\text{ ms}$ with near-zero allocation.

- **`classify` (Binary Logistic Regression with Grouped K-Fold CV)**
  - **Cross-validation & zero leakage:** Optional `groupFold` column places every observation sharing a group label strictly into the same fold using deterministic shuffled greedy balancing (`PCG(seed, 1)`). Without `groupFold`, stratified deterministic k-fold splitting preserves class balance. Centering and scaling are fit strictly inside each training fold.
  - **Solver:** Damped IRLS with Cholesky Fisher information solve, backtracking step-halving, and explicit rejection of complete/quasi-complete separation, singular Fisher matrices, or non-convergence (never presents a failed fold as valid).
  - **Held-out diagnostics:** Out-of-fold confusion matrix (threshold `0.5`: TP, FP, TN, FN, accuracy, precision, recall, specificity, F1), exact trapezoidal ROC AUC and bounded ROC curve ($\le 65$ points), exact Average Precision and PR curve ($\le 65$ points), 10-bin calibration table, Brier score, log-loss, and per-fold accuracy/AUC with held-out row drill-through.

### 2. Survival Analysis (`method: "survival"`)

- **Coding invariants:** Requires explicit `time` (finite nonnegative; negative values rejected with cell coordinate), `event` (strict numeric `0` = censored, `1` = event; any non-empty ambiguous coding rejected with cell coordinate), and `timeOrigin` note (defaults to `"t = 0 (origin as recorded in time column)"` with a warning if omitted).
- **`kaplan_meier`:** Product-limit survival $\hat S(t)$, Greenwood SE, Kalbfleisch–Prentice log-log $(1-\alpha)$ CI clamped to $[0, 1]$, Brookmeyer–Crowley median survival & CI (handling exact $0.5$ flat segments and not-reached medians), censor marks, structured risk table (bounded to $\le 128$ displayed rows when distinct times exceed 128, with exact computation on all rows), and exact Mantel–Haenszel log-rank test ($\chi^2$, $\text{df}$, $p$, $\ln p$, observed/expected counts) via symmetric eigendecomposition when $\ge 2$ strata are present.
- **`cox`:** Cox proportional hazards partial likelihood via Newton–Raphson with dynamically shifted $O(n p^2)$ backward risk-set scan (overflow- and underflow-free) supporting both `efron` (default) and `breslow` tie handling. Rejects monotone likelihood, separation, zero-variance covariates, and collinear designs cleanly. Returns $\hat\beta$, $\text{HR} = e^{\hat\beta}$, SE, Wald $z$, two-sided $p$ and $\ln p$ (exact log-scale tail), $(1-\alpha)$ HR CI, log partial likelihood, likelihood-ratio test, exact Harrell's concordance index $C$ in $O(n \log n)$ via Fenwick tree, and Grambsch–Therneau Schoenfeld residual proportional-hazards test (rank-time transform, per-predictor $\rho$, $\chi^2$, $p$, global $\chi^2$, and explicit non-PH warning when $p < 0.05$).

### 3. Linear Mixed Effects (`method: "mixed"`)

- **Model:** Random-intercept linear mixed model $y_{ij} = x_{ij}^T \beta + u_i + \varepsilon_{ij}$ with $u_i \sim \mathcal{N}(0, \sigma_u^2)$ and $\varepsilon_{ij} \sim \mathcal{N}(0, \sigma_e^2)$, clustered by `groups[0]` (synced with optional `mixed.group`), outcome in `values[0]`, and $0\text{–}16$ numeric fixed predictors in `values[1:]`. Supports `reml` (default) and `ml`.
- **Numerical formulation:** Centers $y$ and standardizes fixed predictors internally for large-offset invariance (exact original-scale transformation of $\hat\beta$, $\text{Cov}(\hat\beta)$, and REML $\log|X^T V^{-1} X|$ constant). Uses a single within-group Householder QR reduction ($O(N p^2)$) plus exact Woodbury/block-diagonal GLS evaluation ($O(G p^2)$ per profile evaluation, zero $N \times N$ covariance matrices) so RSS is a strictly nonnegative sum of squares immune to catastrophic cancellation. Optimizes $\theta = \sigma_u / \sigma_e \ge 0$ via a 74-point deterministic grid (including $\theta = 0$) followed by safeguarded Brent minimization.
- **Inference & diagnostics:** Fixed effects with SE, $t$, approximate Satterthwaite df (from the $2\times 2$ REML observed Hessian on $(\sigma_u^2, \sigma_e^2)$, falling back to $N - p$ on singular boundary), two-sided $p$, $\ln p$, and $(1-\alpha)$ CI; variance components ($\sigma_{\text{group}}$, $\sigma_{\text{residual}}$, ICC); criterion ($-2\ell$), $\log L$, AIC, BIC; per-group BLUPs $\hat u_i$ with conditional SE and $(1-\alpha)$ intervals (bounded to 256 published groups when $G > 256$ while fitting all groups); and explicit **`isSingular`** detection + warning whenever $\sigma_{\text{group}} / \sigma_{\text{residual}} \le 10^{-5}$.

## Dimension Caps & Workspace Admission

All specialist analyses reserve estimated workspace bytes against a shared **128 MiB** working-set cap (`specialistWorkspaceLimit`) before allocating solver arrays and check `ctx.Err()` cooperatively between passes/iterations (leaving no partial fit marked valid).

| Method / Task | Max $n$ | Max $p$ | Extra Caps | Notes |
|---|---:|---:|---|---|
| `multivariate` / `pca` | 50,000 | 32 | $p \ge 2$ | Biplot capped at 128 points |
| `multivariate` / `kmeans` | 50,000 | 32 | $k \in [2, 20]$, restarts $\in [1, 50]$ | Exact silhouette $\le 2{,}000$; sampled above |
| `multivariate` / `hclust` | **1,024** | 32 | $k \in [2, 20]$ | Pre-allocation cap on $n(n-1)/2$ distance matrix |
| `multivariate` / `classify` | 20,000 | 16 | folds $\in [2, 10]$ | Strictly 2 classes; $\ge \text{folds}$ groups when grouped |
| `survival` / `kaplan_meier` | 50,000 | — | strata $\le 20$ | Risk table capped at 128 displayed rows |
| `survival` / `cox` | 20,000 | 16 | events $\ge p$ | Rejects monotone likelihood / separation |
| `mixed` | 20,000 | 16 pred (+1 int) | groups $\in [2, 2{,}000]$ | Requires $\ge 1$ group with $n_i \ge 2$; BLUP table capped at 256 published groups |

## Reference Validation & Conditioning Exceptions

Validated in `internal/spreadsheets/analysis_m5_test.go` against an independent 60-digit `decimal.Decimal` oracle (`internal/spreadsheets/testdata/m5_reference.json`):

- **PCA (cov & corr), K-Means (TotalSS, WCSS, BetweenSS, Silhouette, permutation-invariant centroids), HClust (all 4 linkages + Manhattan), Classify metrics (ROC AUC, AP, Brier), Kaplan–Meier + Log-Rank, Cox PH (Efron & Breslow, Harrell's $C$, Schoenfeld rank $\rho$ & $\chi^2$), and Mixed Effects criterion / $\log L$:** match within gate tolerance $\le 10^{-12} + 10^{-9}|\text{ref}|$.
- **Mixed Effects 1D profile optimum ($\theta$, $\sigma_{\text{group}}$, $\sigma_{\text{residual}}$, ICC, SE, BLUPs):** Brent's function-only 1D minimization on a smooth quadratic minimum has theoretical $\sqrt{\varepsilon_{\text{mach}}} \approx 1.5\times 10^{-8}$ sensitivity in $\theta$ while the criterion itself matches to $\le 10^{-12}$; tests verify $\le 10^{-7} + 10^{-6}|\text{ref}|$ on variance components and $\le 10^{-8}$ on fixed effects.
- **Tied PCA eigenvalues:** Verified via invariant subspace projection matrix $P = v_2 v_2^T + v_3 v_3^T$ to $\le 10^{-12}$.

## Benchmarks (Apple M4, `darwin/arm64`, Go stdlib)

Measured with `go test -run='^$' -bench='^BenchmarkM5' -benchmem -benchtime=200ms ./internal/spreadsheets`:

| Benchmark | Workload | Time / op | Memory / op | Allocs / op |
|---|---|---:|---:|---:|
| `BenchmarkM5PCA` | $n=5{,}000,\; p=8$, scaled | 3.05 ms | 1.03 MiB | 88 |
| `BenchmarkM5KMeans` | $n=5{,}000,\; p=6,\; k=4$, 5 restarts + silhouette | 72.87 ms | 1.09 MiB | 245 |
| `BenchmarkM5KaplanMeier` | $n=5{,}000$, 2 strata + Mantel–Haenszel log-rank | 3.05 ms | 1.03 MiB | 11,452 |
| `BenchmarkM5Cox` | $n=2{,}000,\; p=4$, Efron + Harrell's $C$ + Schoenfeld | 1.84 ms | 544 KiB | 2,004 |
| `BenchmarkM5Mixed` | $n=5{,}000,\; p=4$, 50 groups, REML + Satterthwaite + BLUPs | 1.60 ms | 1.14 MiB | 22,018 |
