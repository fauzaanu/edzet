package desktop

import (
	"context"

	"edzet/internal/plugins"
)

// The capability gate protects the transport. DatabaseStore and RunScript
// resolve the session and check the manifest grant for every operation.
func (s *PluginHostService) DBQuery(ctx context.Context, token string, stmt plugins.DBStatement, opts plugins.DBOptions) (plugins.DBQueryResult, error) {
	if err := s.check(ctx); err != nil {
		return plugins.DBQueryResult{}, err
	}
	return s.plugins.DB().Query(ctx, token, stmt, opts)
}

func (s *PluginHostService) DBExec(ctx context.Context, token string, stmt plugins.DBStatement, opts plugins.DBOptions) (plugins.DBExecResult, error) {
	if err := s.check(ctx); err != nil {
		return plugins.DBExecResult{}, err
	}
	return s.plugins.DB().Exec(ctx, token, stmt, opts)
}

func (s *PluginHostService) DBTransaction(ctx context.Context, token string, statements []plugins.DBStatement, opts plugins.DBOptions) (plugins.DBTransactionResult, error) {
	if err := s.check(ctx); err != nil {
		return plugins.DBTransactionResult{}, err
	}
	return s.plugins.DB().Transaction(ctx, token, statements, opts)
}

func (s *PluginHostService) DBMigrate(ctx context.Context, token string, migrations []plugins.DBMigration, opts plugins.DBOptions) (plugins.DBMigrateResult, error) {
	if err := s.check(ctx); err != nil {
		return plugins.DBMigrateResult{}, err
	}
	return s.plugins.DB().Migrate(ctx, token, migrations, opts)
}

func (s *PluginHostService) DBInfo(ctx context.Context, token string, opts plugins.DBOptions) (plugins.DBInfo, error) {
	if err := s.check(ctx); err != nil {
		return plugins.DBInfo{}, err
	}
	return s.plugins.DB().Info(ctx, token, opts)
}

func (s *PluginHostService) DBClose(ctx context.Context, token string, opts plugins.DBOptions) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.plugins.DB().Close(token, opts)
}

func (s *PluginHostService) RuntimeStatus(ctx context.Context, token string) (plugins.RuntimeStatus, error) {
	if err := s.check(ctx); err != nil {
		return plugins.RuntimeStatus{}, err
	}
	return s.plugins.RuntimeStatus(token, s.workspace.ScriptRuntimes())
}

func (s *PluginHostService) RunScript(ctx context.Context, token, lang string, req plugins.ScriptRequest) (plugins.ScriptResult, error) {
	if err := s.check(ctx); err != nil {
		return plugins.ScriptResult{}, err
	}
	return s.plugins.RunScript(ctx, token, lang, req, s.workspace.ScriptRuntimes())
}
