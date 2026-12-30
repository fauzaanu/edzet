package plugins

import (
	"errors"
	"testing"
	"time"

	"edzet/internal/model"
)

func TestSessionIssueResolveAndRevoke(t *testing.T) {
	t.Parallel()
	registered := map[string]Plugin{
		"alpha": {ID: "alpha", Enabled: true, Revision: 3, Permissions: []string{"storage", "workspace:read"}},
		"beta":  {ID: "beta", Enabled: true, Revision: 1},
	}
	sessions := NewSessionManager(func(id string) (Plugin, bool) {
		plugin, ok := registered[id]
		return plugin, ok && plugin.Enabled
	})
	now := time.Unix(1_700_000_000, 0)
	sessions.now = func() time.Time { return now }

	alpha, err := sessions.Issue(registered["alpha"], "/vault")
	if err != nil {
		t.Fatal(err)
	}
	beta, err := sessions.Issue(registered["beta"], "")
	if err != nil {
		t.Fatal(err)
	}
	if len(alpha.Token) != 64 || alpha.Token == beta.Token || alpha.PluginID != "alpha" || alpha.VaultPath != "/vault" {
		t.Fatalf("issued session: %+v", alpha)
	}
	if _, err := sessions.Issue(Plugin{ID: "gamma"}, ""); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("a disabled plugin got a session: %v", err)
	}
	if _, err := sessions.Issue(Plugin{ID: "../x", Enabled: true}, ""); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("an invalid id got a session: %v", err)
	}

	// The plugin id comes from the token alone.
	if got, err := sessions.Resolve(alpha.Token); err != nil || got.PluginID != "alpha" {
		t.Fatalf("resolve: %+v, %v", got, err)
	}
	for _, forged := range []string{"", "alpha", beta.Token[:63], alpha.Token[:63] + "x", alpha.Token + "00"} {
		if _, err := sessions.Resolve(forged); !errors.Is(err, model.ErrUnauthorized) {
			t.Fatalf("forged token %q resolved: %v", forged, err)
		}
	}
	if _, err := sessions.RequirePermission(alpha.Token, "storage"); err != nil {
		t.Fatal(err)
	}
	if _, err := sessions.RequirePermission(alpha.Token, "network"); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("an undeclared permission passed: %v", err)
	}
	if _, err := sessions.RequirePermission(beta.Token, "storage"); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("beta used alpha's permission: %v", err)
	}

	// Revoking one plugin ends its sessions at once and leaves the others.
	sessions.RevokePlugin("alpha")
	if _, err := sessions.Resolve(alpha.Token); !errors.Is(err, model.ErrUnauthorized) || alpha.Ctx.Err() == nil {
		t.Fatalf("revoked session: %v, ctx %v", err, alpha.Ctx.Err())
	}
	if _, err := sessions.Resolve(beta.Token); err != nil || beta.Ctx.Err() != nil {
		t.Fatalf("another plugin's session was revoked: %v", err)
	}
	// Its own settings stay writable for a moment, so deactivate() can save state.
	if got, err := sessions.ResolveDraining(alpha.Token); err != nil || got.PluginID != "alpha" {
		t.Fatalf("draining session: %v", err)
	}
	now = now.Add(sessionDrain + time.Second)
	if _, err := sessions.ResolveDraining(alpha.Token); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("the drain time never ends: %v", err)
	}

	// A reload bumps the revision, which ends the session of the old code.
	reloaded := registered["beta"]
	reloaded.Revision++
	registered["beta"] = reloaded
	if _, err := sessions.Resolve(beta.Token); !errors.Is(err, model.ErrUnauthorized) || beta.Ctx.Err() == nil {
		t.Fatalf("session of reloaded code: %v", err)
	}
	fresh, err := sessions.Issue(reloaded, "")
	if err != nil {
		t.Fatal(err)
	}
	// So does disabling the plugin, even before anyone revokes.
	reloaded.Enabled = false
	registered["beta"] = reloaded
	if _, err := sessions.Resolve(fresh.Token); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("session of a disabled plugin: %v", err)
	}

	gamma, _ := sessions.Issue(Plugin{ID: "gamma", Enabled: true, Revision: 1}, "")
	sessions.RevokeAll()
	if gamma.Ctx.Err() == nil {
		t.Fatal("RevokeAll left a session running")
	}
	sessions.RevokeToken("unknown")
}

func TestManagerRevokesSessionsWithThePlugin(t *testing.T) {
	t.Parallel()
	manager, _ := newManager(t)
	if _, err := manager.AddLocal(writePlugin(t, validManifest, nil)); err != nil {
		t.Fatal(err)
	}
	issue := func() *PluginSession {
		t.Helper()
		session, err := manager.IssueSession("hello-world")
		if err != nil {
			t.Fatal(err)
		}
		return session
	}
	gone := func(what string, session *PluginSession) {
		t.Helper()
		if _, err := manager.Sessions().Resolve(session.Token); !errors.Is(err, model.ErrUnauthorized) || session.Ctx.Err() == nil {
			t.Fatalf("%s kept the session alive: %v", what, err)
		}
	}
	if _, err := manager.IssueSession("missing"); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("session for an unknown plugin: %v", err)
	}

	session := issue()
	if err := manager.Reload("hello-world"); err != nil {
		t.Fatal(err)
	}
	gone("reload", session)

	session = issue()
	if _, err := manager.SetEnabled("hello-world", false); err != nil {
		t.Fatal(err)
	}
	gone("disable", session)
	if _, err := manager.IssueSession("hello-world"); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("session for a disabled plugin: %v", err)
	}

	if _, err := manager.SetEnabled("hello-world", true); err != nil {
		t.Fatal(err)
	}
	session = issue()
	if err := manager.Remove("hello-world"); err != nil {
		t.Fatal(err)
	}
	gone("remove", session)
}
