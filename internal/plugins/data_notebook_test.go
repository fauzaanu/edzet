package plugins

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const notebookID = "data-notebook"

func TestDataNotebookBundle(t *testing.T) {
	t.Parallel()
	m := NewManager(t.TempDir(), nil)
	p, err := m.Get(notebookID)
	if err != nil || p.Error != "" || len(p.Warnings) != 0 || p.Enabled || p.Source != SourceBundled ||
		p.Version != "1.0.0" || p.Name != "Data Notebook" || !slices.Equal(p.Skills, []string{notebookID}) {
		t.Fatalf("plugin: %+v, %v", p, err)
	}
	if _, err := m.SetEnabled(notebookID, true); err != nil {
		t.Fatal(err)
	}
	if len(p.FileFormats) != 1 || p.FileFormats[0].ID != notebookID || p.FileFormats[0].Binary ||
		p.FileFormats[0].DefaultExtension != ".edzet-nb" || !slices.Equal(p.FileFormats[0].Extensions, []string{".edzet-nb"}) {
		t.Fatal(p.FileFormats)
	}
	perms := slices.Clone(p.Permissions)
	slices.Sort(perms)
	if !slices.Equal(perms, []string{"ai:tools", "database", "runtime:go", "runtime:python", "ui:chrome", "ui:css", "workspace:read", "workspace:write"}) {
		t.Fatal(perms)
	}
	for _, path := range []string{p.Entry, "styles.css", "helper.py", "runner.go"} {
		if b, err := builtins().read(notebookID, path); err != nil || len(b) == 0 {
			t.Fatal(path, err)
		}
	}
	s, err := m.IssueSession(notebookID)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Sessions().RevokeToken(s.Token)
	if err := m.Sessions().RegisterFileFormat(s, notebookID); err != nil {
		t.Fatal(err)
	}
	if len(p.HeadlessTools) != 1 || p.HeadlessTools[0].Handler != "go" || p.HeadlessTools[0].File != "runner.go" {
		t.Fatal(p.HeadlessTools)
	}
}

func TestDataNotebookGo(t *testing.T) {
	t.Parallel()
	m := NewManager(t.TempDir(), nil)
	m.SetActiveVault(t.TempDir())
	if _, err := m.SetEnabled(notebookID, true); err != nil {
		t.Fatal(err)
	}
	s, err := m.IssueSession(notebookID)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Sessions().RevokeToken(s.Token)
	ctx := t.Context()
	// Exercise both public paths, comparing the structured JSON the webview
	// receives with the standalone MCP result.
	run := func(input map[string]any) map[string]any {
		t.Helper()
		result, err := m.RunScript(ctx, s.Token, "go", ScriptRequest{File: "runner.go", Input: input}, nil)
		if err != nil || !result.OK {
			t.Fatalf("Go: %+v, %v", result, err)
		}
		out, handled, err := m.ExecuteHeadlessTool(ctx, notebookID, "notebook_analyze_go", input, HeadlessEnv{})
		var decoded map[string]any
		if err != nil || !handled || json.Unmarshal([]byte(out), &decoded) != nil {
			t.Fatalf("MCP: %s, %v, %v", out, handled, err)
		}
		raw, _ := json.Marshal(result.Value)
		if string(raw) != out {
			t.Fatalf("Go and MCP disagree: %s / %s", raw, out)
		}
		return decoded
	}
	opts := DBOptions{Scope: ScopeVault}
	_, err = m.DB().Transaction(ctx, s.Token, []DBStatement{
		{SQL: "CREATE TABLE metrics(Quarter TEXT, Revenue REAL)"},
		{SQL: "INSERT INTO metrics VALUES ('Q1', 10), ('Q2', 20), ('Q3', NULL), (?,30)", Params: []any{"<Q4&>"}},
	}, opts)
	if err != nil {
		t.Fatal(err)
	}
	table, err := m.DB().Query(ctx, s.Token, DBStatement{SQL: "SELECT * FROM metrics ORDER BY rowid"}, opts)
	if err != nil {
		t.Fatal(err)
	}
	var rows []any
	for _, row := range table.Rows {
		rows = append(rows, row)
	}
	output := run(map[string]any{"mode": "analyze_rows", "rows": rows})
	want := map[string]any{"column": "Revenue", "sum": 60., "count": 3., "min": 10., "max": 30., "mean": 20., "median": 20., "stdev": 10.}
	if !reflect.DeepEqual(output["json"], want) {
		t.Fatal(output)
	}
	kpis := output["kpis"].([]any)
	if len(kpis) != 3 || kpis[0].(map[string]any)["value"] != 60. || kpis[1].(map[string]any)["value"] != "75.0%" ||
		kpis[2].(map[string]any)["value"] != "<Q4&>" {
		t.Fatal(kpis)
	}
	if svg := output["svg"].(string); !strings.Contains(svg, "viewBox=") || strings.Count(svg, "<rect ") != 3 || !strings.Contains(svg, "&lt;Q4&amp;&gt;") {
		t.Fatal(svg)
	}
	if res := run(map[string]any{"rows": []any{map[string]any{"x": -1.}}, "column": "x"}); res["json"].(map[string]any)["stdev"] != 0. {
		t.Fatal(res)
	}
	cells := []any{
		map[string]any{"kind": "go", "output": map[string]any{"ok": true}},
		map[string]any{"kind": "go", "output": map[string]any{"ok": false}},
		map[string]any{"kind": "markdown", "source": "# Heading"},
	}
	summary := run(map[string]any{"mode": "summarize_notebook", "notebook": map[string]any{"title": "Overview", "cells": cells}})
	if summary["count"] != 3. || summary["byKind"].(map[string]any)["go"] != 2. ||
		!reflect.DeepEqual(summary["byStatus"], map[string]any{"ok": 1., "failed": 1., "pending": 1.}) {
		t.Fatal(summary)
	}
}
