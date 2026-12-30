package desktop

import (
	"context"
	"path/filepath"
	"testing"

	"edzet/internal/plugins"
	"edzet/internal/spreadsheets"
)

func TestPluginDatabaseAndRuntimeHost(t *testing.T) {
	t.Parallel()
	f := newHost(t)
	ctx, host := t.Context(), f.host
	if _, err := f.manager.Create(plugins.CreateInput{ID: "scripts", Name: "Scripts", EntryCode: "export function activate() {}", Permissions: []string{"database", "runtime:go", "runtime:python"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.manager.SetEnabled("scripts", true); err != nil {
		t.Fatal(err)
	}
	token := f.token(t, "scripts")
	other := f.token(t, "beta")
	opts := plugins.DBOptions{}
	stmt := plugins.DBStatement{SQL: "INSERT INTO data VALUES(?)", Params: []any{4}}
	if _, err := host.DBMigrate(ctx, token, []plugins.DBMigration{{Version: 1, SQL: "CREATE TABLE data(n)"}}, opts); err != nil {
		t.Fatal(err)
	}
	if _, err := host.DBExec(ctx, token, stmt, opts); err != nil {
		t.Fatal(err)
	}
	if _, err := host.DBTransaction(ctx, token, []plugins.DBStatement{stmt}, opts); err != nil {
		t.Fatal(err)
	}
	if info, err := host.DBInfo(ctx, token, opts); err != nil || info.SchemaVersion != 1 {
		t.Fatal(info, err)
	}
	rows, err := host.DBQuery(ctx, token, plugins.DBStatement{SQL: "SELECT sum(n) total FROM data"}, opts)
	if err != nil || len(rows.Rows) != 1 {
		t.Fatal(rows, err)
	}
	r, err := host.RunScript(ctx, token, "go", plugins.ScriptRequest{Input: rows.Rows[0], Code: `input["total"]*2`})
	if err != nil || !r.OK || r.Value != int64(16) {
		t.Fatal(r, err)
	}
	if err := host.DBClose(ctx, token, opts); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	f.workspace.SetScriptRuntimeManager(spreadsheets.NewRuntimeManager(spreadsheets.RuntimeManagerOptions{RootDir: root, SubprocessRunner: func(ctx context.Context, req spreadsheets.ScriptRequest, dir string) spreadsheets.ScriptResult {
		if dir != filepath.Join(root, "python") {
			t.Fatal("wrong runtime")
		}
		return spreadsheets.ScriptResult{JSONValue: req.JSON.Input}
	}}))
	if st, err := host.RuntimeStatus(ctx, token); err != nil || !st.Go.Ready {
		t.Fatal(st, err)
	}
	r, err = host.RunScript(ctx, token, "python", plugins.ScriptRequest{Code: "input", Input: true})
	if err != nil || !r.OK || r.Value != true {
		t.Fatal(r, err)
	}
	_, err = host.RunScript(ctx, token, "r", plugins.ScriptRequest{Code: "1"})
	unauthorized(t, "wrong runtime", err)
	f.manager.Sessions().RevokeToken(token)
	for _, bad := range []string{other, token, ""} {
		_, err := host.DBQuery(ctx, bad, stmt, opts)
		unauthorized(t, "query", err)
		_, err = host.DBExec(ctx, bad, stmt, opts)
		unauthorized(t, "exec", err)
		_, err = host.DBTransaction(ctx, bad, nil, opts)
		unauthorized(t, "transaction", err)
		_, err = host.DBMigrate(ctx, bad, nil, opts)
		unauthorized(t, "migrate", err)
		_, err = host.DBInfo(ctx, bad, opts)
		unauthorized(t, "info", err)
		unauthorized(t, "close", host.DBClose(ctx, bad, opts))
		_, err = host.RuntimeStatus(ctx, bad)
		unauthorized(t, "status", err)
		_, err = host.RunScript(ctx, bad, "go", plugins.ScriptRequest{Code: "1"})
		unauthorized(t, "run", err)
	}
}
