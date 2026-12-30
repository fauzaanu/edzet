package desktop

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"path"
	"sync/atomic"

	"edzet/internal/model"
)

const (
	// CoreBootstrapPath hands the core capability to Edzet's own frontend, once
	// per native window.
	CoreBootstrapPath = "/edzet-internal/core-bootstrap"
	// CoreCapabilityHeader carries the capability on every core RPC/runtime call.
	CoreCapabilityHeader = "X-Edzet-Core-Cap"
	// CoreRPCCallPath is the HTTP RPC endpoint gated by the core capability header.
	CoreRPCCallPath = "/edzet-rpc/call"
	// CoreRPCEventsPath is the WebSocket event stream authenticated via its first
	// WebSocket auth frame using VerifyToken (never via URL query parameters).
	CoreRPCEventsPath = "/edzet-rpc/events"

	internalPrefix   = "/edzet-internal/"
	wailsRuntimePath = "/wails/runtime"
)

type coreVerifiedKey struct{}

// CoreGate keeps the Wails bridge to Edzet's own frontend. Plugins share the
// webview with that frontend, so an open bridge would let any plugin call
// every bound Go method, including the ones that start AI CLIs with a shell.
// The gate mints one capability per process, gives it to the frontend bundle
// once per native window before any plugin code is fetched, and refuses every
// runtime call that does not carry it.
type CoreGate struct {
	tokenHex string
	// pending counts bootstrap redemptions that native windows are still owed.
	// Only ArmWindow raises it. No HTTP request can.
	pending atomic.Int32
	// rearm lets a developer reload the page. See AllowReloads.
	rearm atomic.Bool
	// bootstrapDisabled permanently closes POST /edzet-internal/core-bootstrap
	// when the Electron launcher injects CoreCapabilityHeader out-of-band.
	bootstrapDisabled atomic.Bool
	// allowTestBypass is set only by NewTestCoreGate, which exists in test
	// binaries alone (capability_test.go).
	allowTestBypass bool
}

// NewCoreGate mints the capability of this process.
func NewCoreGate() (*CoreGate, error) {
	var token [32]byte
	if _, err := rand.Read(token[:]); err != nil {
		return nil, &model.Error{Code: model.ErrUnavailable, Message: "core capability could not be created"}
	}
	return &CoreGate{tokenHex: hex.EncodeToString(token[:])}, nil
}

// ArmWindow allows one bootstrap redemption. The desktop shell calls it just
// before it creates a native webview window.
func (g *CoreGate) ArmWindow() { g.pending.Add(1) }

// AllowReloads lets every page load redeem the capability again. It is for
// development with a reloading dev server and must stay off in normal use: a
// page load is something a plugin can cause.
func (g *CoreGate) AllowReloads() { g.rearm.Store(true) }

// DisableBootstrap permanently disables the unauthenticated HTTP bootstrap
// redemption endpoint (/edzet-internal/core-bootstrap). In Electron mode the
// capability travels exclusively over the private stdout handshake pipe and
// Electron main injects CoreCapabilityHeader via webRequest.onBeforeSendHeaders.
func (g *CoreGate) DisableBootstrap() { g.bootstrapDisabled.Store(true) }

// BootstrapDisabled reports whether HTTP bootstrap redemption has been disabled.
func (g *CoreGate) BootstrapDisabled() bool { return g.bootstrapDisabled.Load() }

// HandshakeToken returns the process capability token exclusively for the
// private stdout handshake pipe between edzet-core and its Electron parent.
// Callers must never log it or place it in CLI args, env vars, URLs, or events.
func (g *CoreGate) HandshakeToken() string {
	if g == nil {
		return ""
	}
	return g.tokenHex
}

// redeem takes one pending redemption, if any is left.
func (g *CoreGate) redeem() bool {
	if g.bootstrapDisabled.Load() {
		return false
	}
	if g.rearm.Load() {
		return true
	}
	for {
		pending := g.pending.Load()
		if pending <= 0 {
			return false
		}
		if g.pending.CompareAndSwap(pending, pending-1) {
			return true
		}
	}
}

// VerifyToken reports whether presented matches this process's core capability
// token using a constant-time comparison. Used by the RPC event hub to verify
// the first WebSocket auth frame without exposing tokenHex directly.
func (g *CoreGate) VerifyToken(presented string) bool {
	if g == nil || g.tokenHex == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(presented), []byte(g.tokenHex)) == 1
}

func refuse(rw http.ResponseWriter, status int, message string) {
	rw.Header().Set("Content-Type", "application/json")
	rw.Header().Set("Cache-Control", "no-store")
	rw.WriteHeader(status)
	_ = json.NewEncoder(rw).Encode(map[string]string{"kind": "Error", "message": message})
}

// Middleware must wrap the asset chain ahead of the Wails runtime transport.
// It serves the one-time bootstrap, hides the scripts that would hand the
// Wails runtime to any page script, and lets a runtime call through only with
// the capability.
func (g *CoreGate) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		clean := path.Clean("/" + r.URL.Path)
		switch {
		case clean == CoreBootstrapPath:
			if r.Method != http.MethodPost {
				rw.Header().Set("Allow", http.MethodPost)
				refuse(rw, http.StatusMethodNotAllowed, "method not allowed")
				return
			}
			if g.bootstrapDisabled.Load() {
				refuse(rw, http.StatusForbidden, "core bootstrap is disabled")
				return
			}
			if !g.redeem() {
				refuse(rw, http.StatusForbidden, "core capability was already redeemed")
				return
			}
			rw.Header().Set("Content-Type", "application/json")
			rw.Header().Set("Cache-Control", "no-store")
			_ = json.NewEncoder(rw).Encode(map[string]string{"token": g.tokenHex})
		case clean+"/" == internalPrefix || len(clean) > len(internalPrefix) && clean[:len(internalPrefix)] == internalPrefix:
			http.NotFound(rw, r)
		case clean == "/wails/runtime.js" || clean == "/wails/transport.js":
			// Edzet bundles the runtime transport. Nothing else may load it.
			http.NotFound(rw, r)
		case clean == wailsRuntimePath || clean == CoreRPCCallPath:
			if !g.VerifyToken(r.Header.Get(CoreCapabilityHeader)) {
				refuse(rw, http.StatusForbidden, "this call needs the Edzet core capability")
				return
			}
			next.ServeHTTP(rw, r.WithContext(context.WithValue(r.Context(), coreVerifiedKey{}, g)))
		case clean == CoreRPCEventsPath:
			// Authenticates via X-Edzet-Core-Cap on the HTTP upgrade request
			// (injected by Electron main) or via the first WebSocket auth frame
			// when HTTP bootstrap is enabled. Never accepts URL query params
			// and never attaches coreVerifiedKey{}.
			if presented := r.Header.Get(CoreCapabilityHeader); presented != "" {
				if !g.VerifyToken(presented) {
					refuse(rw, http.StatusForbidden, "this call needs the Edzet core capability")
					return
				}
				next.ServeHTTP(rw, r)
				return
			}
			if g.bootstrapDisabled.Load() {
				refuse(rw, http.StatusForbidden, "this call needs the Edzet core capability")
				return
			}
			next.ServeHTTP(rw, r)
		default:
			next.ServeHTTP(rw, r)
		}
	})
}

// WithCore marks a context as coming from Edzet's own frontend. Only the
// middleware and tests of the refusal path use it.
func (g *CoreGate) WithCore(ctx context.Context) context.Context {
	return context.WithValue(ctx, coreVerifiedKey{}, g)
}

// RequireCore refuses a call that did not come through the gate. Service
// methods call it first, so they stay closed even if a route around the
// middleware ever appears.
func (g *CoreGate) RequireCore(ctx context.Context) error {
	if g != nil {
		if g.allowTestBypass {
			return nil
		}
		if ctx != nil {
			if verified, _ := ctx.Value(coreVerifiedKey{}).(*CoreGate); verified == g {
				return nil
			}
		}
	}
	return &model.Error{Code: model.ErrUnauthorized, Message: "this action is reserved for Edzet itself"}
}

// core is embedded by every desktop service.
type core struct{ gate *CoreGate }

func (c core) check(ctx context.Context) error { return c.gate.RequireCore(ctx) }
