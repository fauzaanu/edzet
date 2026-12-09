package ai

import "time"

// FakeCodexDir exposes the fake Codex app-server to the external tests.
var FakeCodexDir = fakeCodexDir

// SetIdleTimeout shortens the run silence limit and returns a restore func.
func SetIdleTimeout(d time.Duration) func() {
	previous := idleTimeout
	idleTimeout = d
	return func() { idleTimeout = previous }
}
