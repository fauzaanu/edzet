package mcp

import (
	"context"
	"strings"

	"edzet/internal/dhivehi"
	"edzet/internal/model"
	"edzet/internal/plugins"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

var dhivehiToolNames = []string{
	"edzet_lookup_dhivehi",
	"edzet_search_dhivehi_dictionary",
	"edzet_check_dhivehi",
}

type lookupDhivehiInput struct {
	Word      string `json:"word" jsonschema:"Dhivehi word in Thaana script to look up"`
	ProjectID string `json:"projectId,omitempty" jsonschema:"Optional project ID for vault glossary lookup"`
}

type searchDhivehiInput struct {
	Query     string `json:"query" jsonschema:"Search query in Thaana or English"`
	ProjectID string `json:"projectId,omitempty" jsonschema:"Optional project ID for vault glossary search"`
	Limit     int    `json:"limit,omitempty" jsonschema:"Maximum number of results (default 25, max 100)"`
}

type searchDhivehiResult struct {
	Entries         []dhivehi.Entry `json:"entries"`
	DictionaryReady bool            `json:"dictionaryReady"`
}

type checkDhivehiInput struct {
	Text              string `json:"text" jsonschema:"Markdown or Dhivehi text to check"`
	ProjectID         string `json:"projectId,omitempty" jsonschema:"Optional project ID for vault glossary"`
	CheckOrthography  *bool  `json:"checkOrthography,omitempty" jsonschema:"Check Thaana orthography (default true)"`
	CheckUnknownWords *bool  `json:"checkUnknownWords,omitempty" jsonschema:"Check unknown words against installed dictionary (default true)"`
	CheckPunctuation  *bool  `json:"checkPunctuation,omitempty" jsonschema:"Flag ASCII punctuation and stray bidi marks (default false)"`
}

func registerDhivehiTools(cat *toolCatalog) {
	const category = "dhivehi language"

	tool(cat, category, "lookup_dhivehi", "Look up a Dhivehi word in the offline Radheef/Wiktionary dictionary and custom glossaries, with lemma resolution, orthography checks, and spelling suggestions.", func(ctx context.Context, _ *sdk.CallToolRequest, in lookupDhivehiInput) (dhivehi.LookupResult, error) {
		if cat.dhivehi == nil {
			return dhivehi.LookupResult{}, &model.Error{Code: model.ErrUnavailable, Message: "Dhivehi language service is not initialized"}
		}
		if strings.TrimSpace(in.Word) == "" {
			return dhivehi.LookupResult{}, &model.Error{Code: model.ErrValidation, Message: "word is required"}
		}
		res, err := cat.dhivehi.LookupWord(ctx, in.Word, in.ProjectID)
		if err != nil {
			return dhivehi.LookupResult{}, &model.Error{Code: model.ErrValidation, Message: err.Error()}
		}
		return res, nil
	})

	tool(cat, category, "search_dhivehi_dictionary", "Search the offline Dhivehi Radheef/Wiktionary dictionary and custom glossaries by Thaana prefix or English/Dhivehi definition text.", func(ctx context.Context, _ *sdk.CallToolRequest, in searchDhivehiInput) (searchDhivehiResult, error) {
		if cat.dhivehi == nil {
			return searchDhivehiResult{}, &model.Error{Code: model.ErrUnavailable, Message: "Dhivehi language service is not initialized"}
		}
		if strings.TrimSpace(in.Query) == "" {
			return searchDhivehiResult{}, &model.Error{Code: model.ErrValidation, Message: "query is required"}
		}
		entries, ready, err := cat.dhivehi.Search(ctx, in.Query, in.ProjectID, in.Limit)
		if err != nil {
			return searchDhivehiResult{}, &model.Error{Code: model.ErrValidation, Message: err.Error()}
		}
		return searchDhivehiResult{Entries: entries, DictionaryReady: ready}, nil
	})

	tool(cat, category, "check_dhivehi", "Check Markdown or Dhivehi text for Thaana orthography errors (missing/stacked/orphan fili, foreign Arabic leaks) and unknown words against the offline dictionary.", func(ctx context.Context, _ *sdk.CallToolRequest, in checkDhivehiInput) (dhivehi.CheckResult, error) {
		if cat.dhivehi == nil {
			return dhivehi.CheckResult{}, &model.Error{Code: model.ErrUnavailable, Message: "Dhivehi language service is not initialized"}
		}
		opts := dhivehi.CheckOptions{
			CheckOrthography:  true,
			CheckUnknownWords: true,
			CheckPunctuation:  false,
		}
		if in.CheckOrthography != nil {
			opts.CheckOrthography = *in.CheckOrthography
		}
		if in.CheckUnknownWords != nil {
			opts.CheckUnknownWords = *in.CheckUnknownWords
		}
		if in.CheckPunctuation != nil {
			opts.CheckPunctuation = *in.CheckPunctuation
		}
		res, err := cat.dhivehi.CheckText(ctx, in.Text, in.ProjectID, opts)
		if err != nil {
			return dhivehi.CheckResult{}, &model.Error{Code: model.ErrValidation, Message: err.Error()}
		}
		return res, nil
	})

	cat.gate(plugins.Dhivehi, dhivehiToolNames...)
}
