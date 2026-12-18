# Edzet regression models

This package computes a fit from complete rows offline. It has no workbook, UI, or network dependencies. Keep chart trendlines and the existing two-column regression on their current paths.

## Calling the package

Import `edzet/internal/spreadsheets/regressionfit`. The following example adjusts a group comparison for baseline, with a separate slope for each group.

```go
d := regressionfit.Data{
    Rows: []int{2, 3, 5, 6, 7, 8, 11, 12},
    Y: []float64{4, 5, 6, 9, 8, 10, 9, 20},
    Fields: []regressionfit.Field{
        {Name: "baseline", Values: []float64{0, 0, 1, 1, 2, 2, 3, 3}},
        {Name: "group", Levels: []string{"A", "B"},
            Labels: []string{"A", "B", "A", "B", "A", "B", "A", "B"}},
    },
    Interactions: []regressionfit.Interaction{{Left: "baseline", Right: "group"}},
}
fit, err := regressionfit.Fit(ctx, d, regressionfit.Options{Family: regressionfit.Linear})
```

The coefficient order is intercept, baseline, group[B], baseline:group[B]. The group coefficient compares B with A at baseline zero. Omit the interaction for a common slope. The first declared level is the reference. Each additional level contributes one indicator. Interactions multiply all pairs of columns from the two fields. Use distinct field names and levels up to 128 bytes each.

- Pass positive unique physical row numbers in source order, with one value per included row in each vector. Supply numeric Values or categorical Labels and Levels. Inputs remain caller-owned. The caller resolves errors, blanks, filters and missingness before fitting, records reasons and retains the source revision, stable identity mapping, recipe and resolved options. No row is dropped here.
- Call `Workspace(n, p)` before admission, counting the intercept, expanded main effects and interaction products in p. Its byte estimate covers working storage and results, excluding inputs, runtime overhead and serialization. Fit checks n > p, n ≤ 100000, p ≤ 64 and np ≤ 1500000 before matrix allocation. Reserve the estimate across concurrent jobs in the host.
- Pass the revision's cancellation context. On any error discard the job. Use errors.As for *RankError and errors.Is for ErrSeparation, ErrConvergence and context cancellation. Separation detection is heuristic. A boundary response, stalled logistic search or tiny weights at iteration exhaustion can indicate separation. No fallback model is substituted.
- Present Coefficients and Warnings together. Page Diagnostics in input order and use Row for drill-through. For a reversible sensitivity fit, retain the original recipe and run a second fit with an explicit row exclusion. Keep raw inputs and full diagnostics out of summary payloads. Styling can reuse the same fit. Workbook invalidation, exclusion history, job admission, transport and rendering belong to the host.

## Interpretation and limits

The default Linear family assumes independent Gaussian errors with constant variance for interval inference. Binomial accepts individual 0/1 responses with a logit link. Poisson accepts nonnegative whole counts through 2^53 with a log link. Optional Offset is additive on the link scale with coefficient one. Use log(exposure) for positive Poisson exposures. No observation weights, grouped trials, robust covariance, new-data predictions or automated model selection are implemented.

The solver centers and scales expanded columns and uses column-pivoted Householder QR. A remaining column norm at most n times machine epsilon times the first pivot norm triggers RankError. For extreme units, center predictors before forming products. Full rank alone does not guarantee precise coefficients. GLMs use damped iterative reweighted least squares with a maximum absolute coefficient increment below 1e-10 on the scaled design. MaxIterations defaults to 50 and accepts 1–100. Iterations counts solves, including the convergence check.

Confidence95 and Mean95 are pointwise two-sided intervals for coefficients and fitted means. Linear fits use Student t with n−p degrees of freedom and add residual variance for Prediction95 of one future observation. GLMs use asymptotic normal Wald intervals with unit dispersion and transform mean endpoints through the inverse link. GLM prediction intervals are absent. Dispersion is the Pearson sum of squares divided by n−p. Above 1.5 a GLM warning prompts review without changing the standard errors. RSquared is available for nonconstant linear responses.

Residual is on the response scale. Influence contains internally standardized residuals (Pearson for GLMs), Cook's distance, the square root of the absolute standardized residual and a theoretical normal quantile using R ppoints conventions with stable tie ordering. GLM influence uses the final weighted linearization. Influence is absent for leverage within 1e-12 of one and for numerically perfect linear fits (residual scale ≤ 1e-14 times the largest absolute centered adjusted response). No diagnostic implies causation.

## Reproduction

Run from this directory with Go alone.

```sh
go test -race -shuffle=on .
go test -cover .
go vet .
go test -run '^$' -bench . -benchmem -benchtime=30x .
```

The checked-in R 4.6.0 references cover a factor interaction, Bernoulli regression, Poisson exposure and the Longley model. The generator refreshes GLM working weights at the converged coefficients. The tests also restore Longley to [NIST StRD units](https://www.itl.nist.gov/div898/strd/lls/data/LINKS/DATA/Longley.dat) and compare certified coefficients, standard errors, residual sum of squares, residual standard deviation and R squared. Absolute tolerance is 1e-12 + 1e-9 × |reference|.

For optional regeneration, copy testdata/reference.R and testdata/generate.mjs to a disposable directory, install webr@0.6.1 and ws@8.23.3 there and run `node generate.mjs > reference.json` in that directory. Compare against testdata/reference.json. These packages are unnecessary for building or testing Edzet.
