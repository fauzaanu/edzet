# Edzet workbook models

Choose `method: model` with the outcome first and 1–15 predictors after it. A separate `regression` recipe still takes the predictor first. The following example fits a linear model with a different slope for each level of column C. The coefficient for B gives the slope for the reference group, and the interaction gives the change in slope for each other group.

```yaml
schema: 1
id: adjusted
method: model
range: A1:C14
headers: first
values: [A, B, C]
model:
  family: linear
  factors:
    C: "Control"
  interactions:
    - left: B
      right: C
```

Every model includes an intercept. Each factor requires an exact reference label among the complete rows. Remaining levels follow their first occurrence in those rows. Labels use the unformatted cell string, including uppercase TRUE and FALSE for booleans, and can occupy up to 128 UTF-8 bytes. Distinct values with identical labels cause an error. Interactions expand all pairs of nonreference indicators or numeric columns. Reversing a pair counts as a duplicate.

A row needs finite numbers in the outcome, numeric predictors and optional offset. Factors accept nonblank text, booleans and finite numbers. Blank or erroneous inputs exclude the row. The source profile counts exclusions by column, so a single missing row can affect several columns. Drill-through and diagnostics use the same included worksheet row numbers.

## Interpretation

- Linear fits use ordinary least squares and Student t intervals under independent normal errors with common variance. Fitted mean intervals and prediction intervals for one future observation at the same predictors are distinct.
- Binomial fits use a logit link for individual 0/1 outcomes. Separation detection is heuristic. Poisson fits use a log link for nonnegative whole counts. For an exposure model, set `model.offset` to a separate numeric column containing the precomputed natural log of each positive exposure. All offsets enter the linear predictor with coefficient one.
- Both generalized linear models use unit dispersion for standard errors and asymptotic Wald intervals. Fitted mean limits are on the response scale. Prediction intervals are unavailable. There is no support for weights, grouped trials, robust covariance or new-data prediction.

Each term has an estimate, standard error and lower and upper 95% confidence limits. The summary includes rank, residual degrees of freedom, deviance, Pearson sum of squares and its ratio to residual degrees of freedom. Linear fits report R² when the outcome varies. Generalized linear models report the solve count. Warnings accompany successful fits. Rank failure, convergence failure and suspected boundary fits return errors without partial results.

Diagnostic pages include response residuals, fitted values, leverage and intervals. Influence includes internally standardized residuals, Cook’s distance, the square root of the absolute standardized residual and theoretical normal quantiles. Unit leverage and numerically perfect linear fits suppress influence. See the [solver notes](../../../internal/spreadsheets/regressionfit/README.md) for numerical assumptions and reference generation.

## Bounds and verification

A worksheet analysis spans at most 100,000 cells. Complete rows must outnumber expanded terms. The adapter checks the 64-term and 1,500,000-design-cell limits before fitting and reserves a solver and diagnostic memory estimate against a shared 128 MiB budget during computation. This estimate excludes input cells, serialization and retained pages.

Run `go test -race ./internal/spreadsheets -run '^TestAnalysisModel'` from the repository root. The workbook tests compare three fits to R 4.6.0 reference data, with a skipped worksheet row, factor interaction, binomial fit and Poisson offset. They check coefficient intervals, fitted values, residuals, leverage, influence, mean intervals, linear prediction intervals and deviance at tolerance 1e-12 + 1e-9 × |reference|.
