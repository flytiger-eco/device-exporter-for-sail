/*
 * Copyright 2026 Zhejiang Runhe Cloud Intelligence Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 */

package server

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"
)

const (
	// defaultShutdownTimeout bounds graceful shutdown: handler work is canceled
	// and in-flight scrapes are drained, but Run never blocks past this deadline.
	defaultShutdownTimeout = 5 * time.Second
	// defaultMaxScrapeSlots bounds concurrent scrape handlers (active + queued)
	// so a scrape storm cannot pile up unbounded goroutines/connections.
	defaultMaxScrapeSlots = 4
)

// Server serves the Prometheus exposition and health probes over HTTP.
type Server struct {
	cfg      Config
	registry *Registry
	http     *http.Server
	// inflight tracks running scrape handlers so Run can wait for them before
	// returning, ensuring the caller's cleanup (which unloads the native
	// library) never runs under an in-flight scrape.
	inflight sync.WaitGroup
	// workCtx is canceled when shutdown begins, bounding handler work with the
	// shutdown context so an active scrape stops promptly.
	workCtx    context.Context
	workCancel context.CancelFunc
	// shutdownTimeout bounds the graceful-shutdown drain.
	shutdownTimeout time.Duration
	// drained reports whether all in-flight scrapes finished before Run
	// returned. The caller must only free/unload native resources when true;
	// otherwise a still-active native scrape could use freed state.
	drained bool
	// scrapeSlots bounds concurrent scrape handlers.
	scrapeSlots chan struct{}
	lnMu        sync.Mutex
	ln          net.Listener
}

// New builds a Server serving the registry on the configured address.
func New(cfg Config, registry *Registry) *Server {
	workCtx, workCancel := context.WithCancel(context.Background())
	s := &Server{
		cfg:             cfg,
		registry:        registry,
		workCtx:         workCtx,
		workCancel:      workCancel,
		shutdownTimeout: defaultShutdownTimeout,
		scrapeSlots:     make(chan struct{}, defaultMaxScrapeSlots),
	}
	mux := http.NewServeMux()
	mux.HandleFunc(cfg.TelemetryPath, s.handleMetrics)
	mux.HandleFunc("/healthz", s.handleLive)
	mux.HandleFunc("/readyz", s.handleReady)
	s.http = &http.Server{
		Addr:              cfg.Address,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	return s
}

// Handler returns the HTTP handler (for tests and embedding).
func (s *Server) Handler() http.Handler { return s.http.Handler }

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	s.inflight.Add(1)
	defer s.inflight.Done()
	// Reject new work once shutdown has begun.
	if s.workCtx.Err() != nil {
		http.Error(w, "server is shutting down", http.StatusServiceUnavailable)
		return
	}
	// Bound concurrent scrapes/queue: shed load instead of piling up waiters.
	select {
	case s.scrapeSlots <- struct{}{}:
		defer func() { <-s.scrapeSlots }()
	default:
		http.Error(w, "too many concurrent scrapes", http.StatusServiceUnavailable)
		return
	}

	// Bound handler work with the shutdown context as well as the request ctx.
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(s.workCtx, cancel)
	defer stop()

	metrics, err := s.registry.Scrape(ctx)
	if err != nil {
		slog.Error("scrape failed", slog.String("err", err.Error()))
		http.Error(w, "scrape failed: "+err.Error(), http.StatusInternalServerError)
		return
	}
	body, err := Render(metrics)
	if err != nil {
		slog.Error("render failed", slog.String("err", err.Error()))
		http.Error(w, "render failed: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	if _, err := w.Write(body); err != nil {
		slog.Warn("write metrics response failed", slog.String("err", err.Error()))
	}
}

// handleLive is a lightweight liveness probe: the process is serving.
func (s *Server) handleLive(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

// handleReady reflects registry/native readiness, not just process liveness.
func (s *Server) handleReady(w http.ResponseWriter, _ *http.Request) {
	if s.registry == nil || !s.registry.Ready() {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("not ready"))
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

// Run serves until the context is cancelled (or the listener fails), then
// shuts down gracefully. Every exit path cancels handler work and drains
// in-flight scrapes within the shutdown deadline before returning.
func (s *Server) Run(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.cfg.Address)
	if err != nil {
		return err
	}
	s.setListener(ln)
	errCh := make(chan error, 1)
	go func() { errCh <- s.http.Serve(ln) }()

	var serveErr error
	select {
	case <-ctx.Done():
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			serveErr = err
		}
	}

	// Stop handler work and drain in-flight scrapes on EVERY exit path so the
	// caller's cleanup (native library unload) never runs under an active
	// scrape. The drain is deadline-aware: a stuck handler cannot block Run
	// past the shutdown deadline.
	s.workCancel()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), s.shutdownTimeout)
	defer cancel()
	shutdownErr := s.http.Shutdown(shutdownCtx)
	s.drained = s.waitInflight(shutdownCtx)

	if serveErr != nil {
		return serveErr
	}
	return shutdownErr
}

// waitInflight waits for in-flight handlers, but no longer than ctx allows.
func (s *Server) waitInflight(ctx context.Context) bool {
	done := make(chan struct{})
	go func() {
		s.inflight.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-ctx.Done():
		// Deadline expired with a scrape still active: report not drained so
		// the caller skips native cleanup rather than free state under it.
		return false
	}
}

// Drained reports whether Run waited for all in-flight scrapes to finish. The
// caller must gate native resource cleanup on this: if false, a scrape may
// still be inside native code and freeing/unloading would be unsafe.
func (s *Server) Drained() bool { return s.drained }

func (s *Server) setListener(ln net.Listener) {
	s.lnMu.Lock()
	s.ln = ln
	s.lnMu.Unlock()
}

// listener returns the active listener (used by tests to drive shutdown paths).
func (s *Server) listener() net.Listener {
	s.lnMu.Lock()
	defer s.lnMu.Unlock()
	return s.ln
}
