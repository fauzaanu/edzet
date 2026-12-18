package spreadsheets

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const AnalysisSchema = 1
const AnalysisEngine = "edzet-stats/1"

type AnalysisCalculation struct {
	Name  string `json:"name" yaml:"name"`
	Left  string `json:"left" yaml:"left"`
	Op    string `json:"op" yaml:"op"`
	Right string `json:"right" yaml:"right"`
}

// AnalysisSpec is a local typed recipe. Its materialized results never become
// part of the workbook or the user's revision history.
type AnalysisSpec struct {
	Inference      *InferenceOptions     `json:"inference,omitempty" yaml:"inference,omitempty"`
	Forecast       *ForecastOptions      `json:"forecast,omitempty" yaml:"forecast,omitempty"`
	Model          *ModelOptions         `json:"model,omitempty" yaml:"model,omitempty"`
	Multivariate   *MultivariateOptions  `json:"multivariate,omitempty" yaml:"multivariate,omitempty"`
	Survival       *SurvivalOptions      `json:"survival,omitempty" yaml:"survival,omitempty"`
	Mixed          *MixedOptions         `json:"mixed,omitempty" yaml:"mixed,omitempty"`
	QuantileMethod string                `json:"quantileMethod,omitempty" yaml:"quantileMethod,omitempty"`
	WhiskerRule    string                `json:"whiskerRule,omitempty" yaml:"whiskerRule,omitempty"`
	WeightMeaning  string                `json:"weightMeaning,omitempty" yaml:"weightMeaning,omitempty"`
	Schema         int                   `json:"schema" yaml:"schema"`
	ID             string                `json:"id" yaml:"id"`
	Method         string                `json:"method" yaml:"method"`
	Range          string                `json:"range" yaml:"range"`
	Headers        string                `json:"headers,omitempty" yaml:"headers,omitempty"`
	Groups         []string              `json:"groups,omitempty" yaml:"groups,omitempty"`
	Values         []string              `json:"values" yaml:"values"`
	Weight         string                `json:"weight,omitempty" yaml:"weight,omitempty"`
	Quantile       float64               `json:"quantile,omitempty" yaml:"quantile,omitempty"`
	Columns        []string              `json:"columns,omitempty" yaml:"columns,omitempty"`
	Measures       []string              `json:"measures,omitempty" yaml:"measures,omitempty"`
	DateBins       map[string]string     `json:"dateBins,omitempty" yaml:"dateBins,omitempty"`
	Totals         bool                  `json:"totals,omitempty" yaml:"totals,omitempty"`
	ShowAs         string                `json:"showAs,omitempty" yaml:"showAs,omitempty"`
	Top            int                   `json:"top,omitempty" yaml:"top,omitempty"`
	Sort           string                `json:"sort,omitempty" yaml:"sort,omitempty"`
	Calculations   []AnalysisCalculation `json:"calculations,omitempty" yaml:"calculations,omitempty"`
	Engine         string                `json:"engine,omitempty" yaml:"engine,omitempty"`
	SourceVersion  int                   `json:"sourceVersion,omitempty" yaml:"sourceVersion,omitempty"`
	SourceHash     string                `json:"sourceHash,omitempty" yaml:"sourceHash,omitempty"`
	Extra          map[string]any        `json:"extra,omitempty" yaml:",inline"`
}

type AnalysisRow struct {
	Inference    *InferenceResult    `json:"inference,omitempty"`
	Forecast     *ForecastHorizon    `json:"forecast,omitempty"`
	Multivariate *MultivariateResult `json:"multivariate,omitempty"`
	Survival     *SurvivalResult     `json:"survival,omitempty"`
	Mixed        *MixedResult        `json:"mixed,omitempty"`
	Raw         *float64         `json:"raw,omitempty"`
	Denominator *float64         `json:"denominator,omitempty"`
	Frequency   int64            `json:"frequency,omitempty"`
	ConstantX   bool             `json:"constantX,omitempty"`
	ConstantY   bool             `json:"constantY,omitempty"`
	Group       []string         `json:"group,omitempty"`
	Column      []string         `json:"column,omitempty"`
	Field       string           `json:"field"`
	Other       string           `json:"other,omitempty"`
	Metric      string           `json:"metric"`
	Estimate    *float64         `json:"estimate,omitempty"`
	Count       int              `json:"count"`
	Missing     int              `json:"missing"`
	Status      string           `json:"status"`
	sourceRows  []int
	diagnostics []RegressionDiagnostic
}

type analysisData struct {
	firstRow, rows int
	fields         map[string][]Value
}

func analysisLabel(v Value) string {
	switch v.Kind {
	case KindNumber:
		if v.Num == 0 {
			return "number:0"
		}
		return "number:" + strconv.FormatFloat(v.Num, 'g', -1, 64)
	case KindBool:
		return "boolean:" + v.String()
	case KindText:
		return "text:" + v.Text
	case KindError:
		return "error:" + v.Text
	default:
		return "empty:"
	}
}

func (s AnalysisSpec) normalized() (AnalysisSpec, error) {
	for i := 0; i < reflect.TypeOf(s).NumField(); i++ {
		key := reflect.TypeOf(s).Field(i).Tag.Get("yaml")
		if key, _, _ = strings.Cut(key, ","); key != "" {
			if _, ok := s.Extra[key]; ok {
				return s, fmt.Errorf("analysis extra conflicts with %q", key)
			}
		}
	}
	if s.Schema != AnalysisSchema {
		return s, fmt.Errorf("unsupported analysis schema %d", s.Schema)
	}
	if !utf8.ValidString(s.ID) || len(s.ID) > 128 || strings.TrimSpace(s.ID) == "" {
		return s, fmt.Errorf("analysis ID must contain 1 to 128 bytes")
	}
	if s.Engine != "" && s.Engine != AnalysisEngine {
		return s, fmt.Errorf("unsupported analysis engine %q", s.Engine)
	}
	s.Engine = AnalysisEngine
	if s.Headers == "" {
		s.Headers = "auto"
	}
	if s.Headers != "auto" && s.Headers != "none" && s.Headers != "first" {
		return s, fmt.Errorf("headers must be auto, first or none")
	}
	maxValues := 16
	minValues := 1
	switch s.Method {
	case "multivariate":
		maxValues = 32
	case "survival":
		minValues = 0
	case "mixed":
		maxValues = 17
	}
	if len(s.Values) < minValues || len(s.Values) > maxValues || len(s.Groups) > 4 || len(s.Columns) > 4 || len(s.Calculations) > 8 || len(s.Measures) > 5 {
		if maxValues == 16 && minValues == 1 {
			return s, fmt.Errorf("choose 1–16 value fields, at most four row and four column groups, five measures and eight calculations")
		}
		return s, fmt.Errorf("choose %d–%d value fields, at most four row and four column groups, five measures and eight calculations", minValues, maxValues)
	}
	if s.Method != "pivot" && (len(s.Columns) > 0 || len(s.Measures) > 0 || len(s.DateBins) > 0 || len(s.Calculations) > 0 || s.Totals || s.Top != 0 || s.ShowAs != "" || s.Sort != "") {
		return s, fmt.Errorf("only pivot analyses support pivot settings")
	}
	if s.Forecast != nil && s.Method != "forecast" {
		return s, fmt.Errorf("forecast settings require the forecast method")
	}
	if s.Inference != nil && s.Method != "hypothesis" {
		return s, fmt.Errorf("inference settings require the hypothesis method")
	}
	if s.Model != nil && s.Method != "model" {
		return s, fmt.Errorf("model settings require the model method")
	}
	if s.Multivariate != nil && s.Method != "multivariate" {
		return s, fmt.Errorf("multivariate settings require the multivariate method")
	}
	if s.Survival != nil && s.Method != "survival" {
		return s, fmt.Errorf("survival settings require the survival method")
	}
	if s.Mixed != nil && s.Method != "mixed" {
		return s, fmt.Errorf("mixed settings require the mixed method")
	}
	if s.Method != "summary" && (s.Quantile != 0 || s.QuantileMethod != "" || s.WhiskerRule != "") {
		return s, fmt.Errorf("quantile settings require a summary")
	}
	if s.Weight != "" {
		if s.Method != "summary" && s.Method != "correlation" && s.Method != "crosstab" {
			return s, fmt.Errorf("weights require a summary, correlation or crosstab")
		}
		if s.WeightMeaning != "" && s.WeightMeaning != "frequency" {
			return s, fmt.Errorf("only frequency weights are supported")
		}
		s.WeightMeaning = "frequency"
	} else if s.WeightMeaning != "" {
		return s, fmt.Errorf("weight meaning requires a weight field")
	}
	switch s.Method {
	case "hypothesis":
		if err := normalizeInference(&s); err != nil {
			return s, err
		}
	case "forecast":
		if err := validateForecast(s); err != nil {
			return s, err
		}
	case "model":
		if err := validateModel(s); err != nil {
			return s, err
		}
	case "crosstab":
		if len(s.Values) != 2 {
			return s, fmt.Errorf("crosstab requires two category fields")
		}
	case "summary":
		if s.QuantileMethod != "" && s.QuantileMethod != "type7" || s.WhiskerRule != "" && s.WhiskerRule != "1.5iqr" {
			return s, fmt.Errorf("use type7 quantiles and 1.5iqr whiskers")
		}
		s.QuantileMethod = "type7"
		s.WhiskerRule = "1.5iqr"
		if s.Quantile == 0 {
			s.Quantile = .5
		}
		if !(s.Quantile > 0 && s.Quantile <= 1) {
			return s, fmt.Errorf("use a quantile above zero and at most one")
		}
	case "regression":
		if len(s.Values) != 2 {
			return s, fmt.Errorf("regression needs exactly two value columns, predictor then outcome")
		}
	case "correlation":
		if len(s.Values) < 2 {
			return s, fmt.Errorf("correlation needs at least two value columns")
		}
	case "multivariate":
		if err := normalizeMultivariate(&s); err != nil {
			return s, err
		}
	case "survival":
		if err := normalizeSurvival(&s); err != nil {
			return s, err
		}
	case "mixed":
		if err := normalizeMixed(&s); err != nil {
			return s, err
		}
	case "pivot":
		if len(s.Measures) == 0 {
			s.Measures = []string{"sum"}
		}
		if s.ShowAs == "" {
			s.ShowAs = "value"
		}
		if s.Sort == "" {
			s.Sort = "source"
		}
	default:
		return s, fmt.Errorf("method must be summary, correlation, crosstab, regression, model, forecast, hypothesis, multivariate, survival, mixed or pivot")
	}
	return s, nil
}

func (s AnalysisSpec) clone() AnalysisSpec {
	if s.Inference != nil {
		s.Inference = s.Inference.clone()
	}
	if s.Forecast != nil {
		v := *s.Forecast
		s.Forecast = &v
	}
	if s.Model != nil {
		m := *s.Model
		m.Factors = maps.Clone(m.Factors)
		m.Interactions = slices.Clone(m.Interactions)
		s.Model = &m
	}
	if s.Multivariate != nil {
		s.Multivariate = s.Multivariate.clone()
	}
	if s.Survival != nil {
		v := *s.Survival
		s.Survival = &v
	}
	if s.Mixed != nil {
		v := *s.Mixed
		s.Mixed = &v
	}
	s.Groups = slices.Clone(s.Groups)
	s.Values = slices.Clone(s.Values)
	s.Columns = slices.Clone(s.Columns)
	s.Measures = slices.Clone(s.Measures)
	s.Calculations = slices.Clone(s.Calculations)
	s.DateBins = maps.Clone(s.DateBins)
	s.Extra = maps.Clone(s.Extra)
	return s
}

func validateSheetAnalyses(sheet *Sheet) error {
	if len(sheet.Analyses) > 64 {
		return fmt.Errorf("at most 64 saved analyses per sheet")
	}
	seen := map[string]bool{}
	for _, s := range sheet.Analyses {
		if seen[s.ID] {
			return fmt.Errorf("duplicate analysis ID %q", s.ID)
		}
		seen[s.ID] = true
		if s.Range == "#REF!" {
			if _, err := s.normalized(); err != nil {
				return err
			}
			continue
		}
		if _, _, _, err := validateAnalysis(s); err != nil {
			return fmt.Errorf("analysis %q: %w", s.ID, err)
		}
	}
	return nil
}
