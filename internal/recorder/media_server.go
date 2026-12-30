package recorder

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// MediaServer serves immutable raw.mov files over an ephemeral 127.0.0.1 HTTP
// listener with Range support and a 256-bit capability token.
type MediaServer struct {
	store *Store

	mu       sync.RWMutex
	listener net.Listener
	server   *http.Server
	port     int
	baseURL  string
	capToken string
}

// NewMediaServer creates an unstarted MediaServer backed by store.
func NewMediaServer(store *Store) *MediaServer {
	return &MediaServer{store: store}
}

// Start binds strictly to 127.0.0.1:0 and begins serving media requests.
func (s *MediaServer) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listener != nil {
		return nil
	}
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return fmt.Errorf("generate media cap token: %w", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listen media server: %w", err)
	}
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		ln.Close()
		return errors.New("unexpected listener address type")
	}

	s.capToken = hex.EncodeToString(tokenBytes)
	s.port = tcpAddr.Port
	s.baseURL = fmt.Sprintf("http://localhost:%d", tcpAddr.Port)
	s.listener = ln
	srv := &http.Server{
		Handler:           http.HandlerFunc(s.serveHTTP),
		ReadHeaderTimeout: 10 * time.Second,
	}
	s.server = srv

	go func() {
		_ = srv.Serve(ln)
	}()
	return nil
}

// Close shuts down the ephemeral media server.
func (s *MediaServer) Close() error {
	s.mu.Lock()
	srv := s.server
	s.server = nil
	s.listener = nil
	s.port = 0
	s.baseURL = ""
	s.capToken = ""
	s.mu.Unlock()

	if srv == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		_ = srv.Close()
		return err
	}
	return nil
}

// BaseURL returns the server base URL (e.g. "http://localhost:54321"), or "" if stopped.
func (s *MediaServer) BaseURL() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.baseURL
}

// URLForTake returns a capability-authorized preview URL for raw.mov.
func (s *MediaServer) URLForTake(takeID string) (string, error) {
	if err := ValidateTakeID(takeID); err != nil {
		return "", err
	}
	s.mu.RLock()
	base := s.baseURL
	token := s.capToken
	s.mu.RUnlock()
	if base == "" || token == "" {
		return "", errors.New("media server is not running")
	}
	return fmt.Sprintf("%s/media/%s/%s?cap=%s", base, takeID, rawMovFileName, token), nil
}

func (s *MediaServer) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	s.mu.RLock()
	expected := s.capToken
	port := s.port
	s.mu.RUnlock()

	if port <= 0 || (r.Host != fmt.Sprintf("127.0.0.1:%d", port) && r.Host != fmt.Sprintf("localhost:%d", port)) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	provided := r.URL.Query().Get("cap")
	if expected == "" || len(provided) != len(expected) ||
		subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	// Expected path: /media/<takeId>/raw.mov
	const prefix = "/media/"
	if !strings.HasPrefix(r.URL.Path, prefix) {
		http.NotFound(w, r)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, prefix)
	parts := strings.Split(rest, "/")
	if len(parts) != 2 || parts[1] != rawMovFileName {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	takeID := parts[0]
	if err := ValidateTakeID(takeID); err != nil {
		http.Error(w, "invalid take id", http.StatusBadRequest)
		return
	}

	f, err := s.store.OpenRawMov(takeID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "unavailable", http.StatusInternalServerError)
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		http.Error(w, "unavailable", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "video/quicktime")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.ServeContent(w, r, rawMovFileName, info.ModTime(), f)
}
