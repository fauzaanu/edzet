package rpc

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"
)

// CoreGate is the security gate wrapping the HTTP server.
// *desktop.CoreGate satisfies this interface.
type CoreGate interface {
	TokenVerifier
	Middleware(next http.Handler) http.Handler
}

// Handshake is the single JSON line printed by cmd/edzet on startup so the
// Electron launcher learns the bound loopback HTTP URL, Shell WS URL, and secret.
type Handshake struct {
	URL        string `json:"url"`
	ShellWS    string `json:"shellWs"`
	ShellToken string `json:"shellToken"`
}

// Config configures an Edzet desktop RPC/HTTP server.
type Config struct {
	// Addr is the TCP listen address. Defaults to "127.0.0.1:0".
	Addr string
	// CoreGate enforces capability tokens on /edzet-rpc/call and /edzet-rpc/events.
	CoreGate CoreGate
	// AssetHandler serves static frontend files (e.g. SPAFileServer).
	AssetHandler http.Handler
	// AssetMiddleware wraps AssetHandler (e.g. vault media, design media, plugin IO)
	// inside CoreGate.Middleware without intercepting /edzet-rpc/* or /edzet-shell/ws.
	AssetMiddleware func(http.Handler) http.Handler
	// MarshalError optionally serializes Go errors returned by RPC service methods.
	MarshalError func(error) []byte
	// Dispatcher, Events, and Shell optionally supply pre-built components.
	Dispatcher *Dispatcher
	Events     *EventHub
	Shell      *ShellBridge
}

// Server serves Edzet's static frontend assets, capability-gated HTTP RPC,
// authenticated WebSocket events, and the Electron Shell Control Bridge on loopback.
type Server struct {
	listener   net.Listener
	httpServer *http.Server
	handler    http.Handler
	dispatcher *Dispatcher
	events     *EventHub
	shell      *ShellBridge
	url        string
	shellWS    string

	serveErrCh   chan error
	shutdownOnce sync.Once
}

// NewServer binds the loopback TCP listener, wires CoreGate, RPC, EventHub,
// ShellBridge, and static assets, and starts serving immediately.
func NewServer(cfg Config) (*Server, error) {
	addr := strings.TrimSpace(cfg.Addr)
	if addr == "" {
		addr = "127.0.0.1:0"
	}

	dispatcher := cfg.Dispatcher
	if dispatcher == nil {
		dispatcher = NewDispatcher(cfg.MarshalError)
	}
	events := cfg.Events
	if events == nil {
		events = NewEventHub(cfg.CoreGate)
	}
	shell := cfg.Shell
	if shell == nil {
		var err error
		shell, err = NewShellBridge()
		if err != nil {
			return nil, err
		}
	}

	assets := cfg.AssetHandler
	if assets == nil {
		assets = http.NotFoundHandler()
	}
	if cfg.AssetMiddleware != nil {
		assets = cfg.AssetMiddleware(assets)
	}

	mux := http.NewServeMux()
	mux.Handle(RPCCallPath, dispatcher)
	mux.Handle(RPCEventsPath, events)
	mux.Handle(ShellWSPath, shell)
	mux.Handle("/", assets)

	var root http.Handler = mux
	if cfg.CoreGate != nil {
		root = cfg.CoreGate.Middleware(root)
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		_ = events.Close()
		_ = shell.Close()
		return nil, fmt.Errorf("rpc: listen %s: %w", addr, err)
	}

	boundAddr := ln.Addr().String()
	baseURL := "http://" + boundAddr
	shellWS := "ws://" + boundAddr + ShellWSPath

	httpSrv := &http.Server{
		Handler:           root,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	s := &Server{
		listener:   ln,
		httpServer: httpSrv,
		handler:    root,
		dispatcher: dispatcher,
		events:     events,
		shell:      shell,
		url:        baseURL,
		shellWS:    shellWS,
		serveErrCh: make(chan error, 1),
	}

	go func() {
		err := httpSrv.Serve(ln)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.serveErrCh <- err
		}
		close(s.serveErrCh)
	}()

	return s, nil
}

// RegisterService registers a Go service with the server's RPC dispatcher.
func (s *Server) RegisterService(svc any) error {
	return s.dispatcher.RegisterService(svc)
}

// Dispatcher returns the server's RPC method dispatcher.
func (s *Server) Dispatcher() *Dispatcher { return s.dispatcher }

// Events returns the server's bidirectional EventHub.
func (s *Server) Events() *EventHub { return s.events }

// Shell returns the server's Electron ShellBridge.
func (s *Server) Shell() *ShellBridge { return s.shell }

// Handler returns the root HTTP handler (useful for in-memory testing).
func (s *Server) Handler() http.Handler { return s.handler }

// URL returns the bound base HTTP URL (e.g. "http://127.0.0.1:54321").
func (s *Server) URL() string { return s.url }

// Handshake returns the startup handshake payload for the Electron launcher.
func (s *Server) Handshake() Handshake {
	return Handshake{
		URL:        s.url,
		ShellWS:    s.shellWS,
		ShellToken: s.shell.Token(),
	}
}

// Shutdown closes active WebSocket connections and gracefully shuts down the HTTP server.
func (s *Server) Shutdown(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	var shutdownErr error
	s.shutdownOnce.Do(func() {
		_ = s.events.Close()
		_ = s.shell.Close()
		shutdownErr = s.httpServer.Shutdown(ctx)
	})
	return shutdownErr
}

// SPAFileServer serves static assets from fsys and falls back to index.html
// for client-side routes that do not match an existing file.
func SPAFileServer(fsys fs.FS) http.Handler {
	fileServer := http.FileServerFS(fsys)
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		clean := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if clean == "" {
			fileServer.ServeHTTP(rw, r)
			return
		}
		if f, err := fsys.Open(clean); err == nil {
			_ = f.Close()
			fileServer.ServeHTTP(rw, r)
			return
		}
		// Only fall back to index.html when there is no file extension (SPA route).
		if path.Ext(clean) == "" {
			if f, err := fsys.Open("index.html"); err == nil {
				_ = f.Close()
				cloned := r.Clone(r.Context())
				cloned.URL.Path = "/"
				fileServer.ServeHTTP(rw, cloned)
				return
			}
		}
		http.NotFound(rw, r)
	})
}
