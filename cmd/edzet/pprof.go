package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/pprof"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	envEdzetPprof     = "EDZET_PPROF"
	envEdzetPprofAddr = "EDZET_PPROF_ADDR"
	defaultPprofAddr  = "127.0.0.1:0"
)

// validateLoopbackPprofAddr normalizes and enforces that rawAddr binds strictly
// to a loopback address (127.0.0.1, ::1, or localhost). Empty rawAddr defaults
// to 127.0.0.1:0.
func validateLoopbackPprofAddr(rawAddr string) (string, error) {
	trimmed := strings.TrimSpace(rawAddr)
	if trimmed == "" {
		return defaultPprofAddr, nil
	}
	host, portStr, err := net.SplitHostPort(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid %s %q: %w", envEdzetPprofAddr, rawAddr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 0 || port > 65535 {
		return "", fmt.Errorf("invalid %s port %q", envEdzetPprofAddr, portStr)
	}
	if strings.EqualFold(host, "localhost") {
		return net.JoinHostPort("127.0.0.1", portStr), nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return "", fmt.Errorf("%s host %q is not loopback (only 127.0.0.1, ::1, or localhost allowed)", envEdzetPprofAddr, host)
	}
	return net.JoinHostPort(ip.String(), portStr), nil
}

// startPprofServer starts a dedicated loopback-only pprof HTTP server and shuts
// it down cleanly when ctx is cancelled. The returned wait function blocks
// until shutdown completes.
func startPprofServer(ctx context.Context, rawAddr string) (string, func(), error) {
	addr, err := validateLoopbackPprofAddr(rawAddr)
	if err != nil {
		return "", nil, err
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return "", nil, fmt.Errorf("listen pprof %s: %w", addr, err)
	}
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok || !tcpAddr.IP.IsLoopback() {
		_ = ln.Close()
		return "", nil, errors.New("pprof listener did not bind to loopback")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	boundURL := "http://" + ln.Addr().String() + "/debug/pprof/"
	slog.Info("pprof server listening", "url", boundURL)

	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		if serveErr := srv.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			slog.Warn("pprof server exited with error", "error", serveErr)
		}
	}()

	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		select {
		case <-ctx.Done():
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = srv.Shutdown(shutdownCtx)
			cancel()
			<-serveDone
		case <-serveDone:
		}
	}()

	return boundURL, func() { <-shutdownDone }, nil
}

// startPprofIfEnabled starts the opt-in loopback pprof server only when
// EDZET_PPROF=1 is set in the environment. Never enabled by default.
func startPprofIfEnabled(ctx context.Context) func() {
	if strings.TrimSpace(os.Getenv(envEdzetPprof)) != "1" {
		return func() {}
	}
	_, waitShutdown, err := startPprofServer(ctx, os.Getenv(envEdzetPprofAddr))
	if err != nil {
		slog.Warn("pprof server not started", "error", err)
		return func() {}
	}
	return waitShutdown
}
