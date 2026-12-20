---
name: spreadsheet-modeling
description: Build auditable financial models with clear assumptions, scenario comparisons and checks on key metrics.
license: AGPL-3.0
metadata:
  title: Spreadsheet Modeling & Financial Analysis
  category: Sheets & Data
---

## Define the model

Write the question the workbook must answer. Establish currency, scale, calendar, time step, sign convention and whether each metric is a balance or a flow. Preserve the source data and identify the grain of one row. Check for duplicated keys before joining tables.

## Separate inputs, calculations and outputs

- Put assumptions in labeled cells with units, source, effective date and owner. Distinguish observed values from forecasts. Use one input for each driver and reference it throughout.
- Build short formulas that copy consistently across periods. Anchor fixed references and allow time references to move. Break a complex expression into named intermediate steps. Keep rounding for display unless a transaction rule requires it earlier.
- Define every KPI with numerator, denominator and period. For an overall margin, divide total profit by total revenue. Averaging row margins gives each row equal weight regardless of revenue.

## Test the numbers

Reconcile totals to source records. Check that opening balance plus movements equals closing balance and that the next period starts there. Inspect the first, middle and last formulas in each series. Test a zero denominator, a missing input and a deliberately extreme value. Surface errors explicitly.

## Explain the sensitivity

Compare base, downside and upside cases using the same formulas. List changed assumptions, then move one driver at a time to identify which matters most. Report the baseline, range, break-even condition and decision implication. Distinguish calculated results from estimates and state which checks were actually run.
