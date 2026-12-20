---
name: data-storytelling
description: Check data quality, choose an honest chart and explain patterns, uncertainty and limitations in plain language.
license: AGPL-3.0
metadata:
  title: Data Analysis & Statistical Narrative
  category: Sheets & Data
---

## Frame one answerable question

Specify the decision, outcome, unit of observation, comparison group and time window. Define the baseline before computing changes. Record the denominator beside each rate so a shift in population cannot masquerade as a change in behavior.

## Inspect the evidence

1. Count rows and unique entities. Check missingness by group, impossible values, duplicates, inconsistent units and gaps in time. Document exclusions and their effect.
2. Examine the distribution before summarizing. For skewed values show a median and spread. Verify outliers against source records and compare results with and without questionable observations.
3. Check selection bias, seasonality and shifts in group composition. Compare the overall direction with subgroup trends. Describe associations cautiously when the design cannot establish cause.

## Choose a visual comparison

Use a line for ordered time, sorted bars with a zero baseline for categories, a scatterplot for paired measurements and a histogram for spread. Label units, time interval, sample size and source. Mark gaps and distinguish forecasts. Use direct labels or patterns so color carries no unique meaning.

## Write the finding

Start with direction, magnitude and context. A rate moving from 20% to 25% rose five percentage points, a 25% relative increase. Choose the form the reader needs and state the baseline. Follow with a plausible explanation labeled as such, a limitation that could change the interpretation and a practical next check. Verify that the headline still holds after the sensitivity checks.
