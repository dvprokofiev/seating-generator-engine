// Copyright (C) 2026 Прокофьев Даниил <d@dvprokofiev.ru>
// Лицензировано под GNU Affero General Public License v3.0
// Часть проекта генератора рассадок
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/joho/godotenv"
)

const (
	maxBodyBytes          = 1 << 20
	shutdownTimeout       = 10 * time.Second
	defaultAcquireTimeout = 15 * time.Second
)

// `statusRecorder` wraps `http.ResponseWriter` to capture the written HTTP status code
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// `Server` holds HTTP handler dependencies and concurrency state
type Server struct {
	allowedOrigin  string
	sem            chan struct{}
	acquireTimeout time.Duration
	logger         *slog.Logger
	metrics        *serverMetrics
	solve          func(Request) ([]SeatResponse, float64, int, error)
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	_ = godotenv.Load(".env")
	port := os.Getenv("PORT")
	if port == "" {
		port = "5000"
		logger.Info("using default port", "port", port)
	} else {
		logger.Info("using port from environment", "port", port)
	}

	budget := defaultSolveBudget
	if ms, err := strconv.Atoi(os.Getenv("ARRANGIO_BUDGET_MS")); err == nil && ms > 0 {
		budget = time.Duration(ms) * time.Millisecond
	}

	srv := &Server{
		allowedOrigin:  os.Getenv("ALLOWED_ORIGIN"),
		sem:            make(chan struct{}, runtime.NumCPU()),
		acquireTimeout: defaultAcquireTimeout,
		logger:         logger,
		metrics:        newServerMetrics(),
		solve: func(req Request) ([]SeatResponse, float64, int, error) {
			return solveSeating(req, solveConfig{
				Budget: budget,
				Seed:   time.Now().UnixNano(),
			})
		},
	}

	httpSrv := &http.Server{
		Addr:         ":" + port,
		Handler:      srv.routes(),
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("server starting", "port", port, "budget_ms", budget.Milliseconds())
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		logger.Error("server error", "err", err)
		os.Exit(1)
	case <-ctx.Done():
		logger.Info("shutdown signal received")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			logger.Error("graceful shutdown failed", "err", err)
			os.Exit(1)
		}
		logger.Info("server stopped gracefully")
	}
}

// `routes` registers all HTTP endpoints on a dedicated `http.ServeMux`
func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.healthHandler)
	mux.Handle("/metrics", s.metrics.handler())
	mux.HandleFunc("/generate-seating", func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		s.generateSeatingHandler(rec, r)
		s.metrics.requestsTotal.WithLabelValues(strconv.Itoa(rec.status)).Inc()
		s.logger.Info("http request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
			"remote_addr", r.RemoteAddr,
		)
	})
	return mux
}

func (s *Server) healthHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write([]byte("{\"status\":\"ok\"}\n")); err != nil {
		s.logger.Error("health write failed", "err", err)
	}
}

func (s *Server) generateSeatingHandler(w http.ResponseWriter, r *http.Request) {
	if s.allowedOrigin != "" {
		w.Header().Set("Access-Control-Allow-Origin", s.allowedOrigin)
		w.Header().Add("Vary", "Origin")
	}
	w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var req Request
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&req); err != nil {
		s.logger.Warn("json decode error", "err", err)
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			http.Error(w, "Request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "Invalid JSON request body", http.StatusBadRequest)
		return
	}

	if err := validateRequest(req); err != nil {
		s.logger.Warn("request validation failed", "students", len(req.Students), "err", err)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	timeout := s.acquireTimeout
	if timeout <= 0 {
		timeout = defaultAcquireTimeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	waitStart := time.Now()
	select {
	case s.sem <- struct{}{}:
		s.metrics.queueWait.Observe(time.Since(waitStart).Seconds())
		s.metrics.inflight.Inc()
		defer func() {
			s.metrics.inflight.Dec()
			<-s.sem
		}()
	case <-r.Context().Done():
		s.logger.Info("client disconnected while waiting in queue", "students", len(req.Students))
		return
	case <-timer.C:
		s.logger.Warn("queue wait timeout", "students", len(req.Students), "timeout", timeout)
		http.Error(w, "Server is busy, please try again later", http.StatusServiceUnavailable)
		return
	}

	solveStart := time.Now()
	seating, fitness, iters, err := s.solve(req)
	s.metrics.solveDuration.Observe(time.Since(solveStart).Seconds())
	if err != nil {
		s.logger.Error("solver failed", "students", len(req.Students), "err", err)
		http.Error(w, "Failed to generate seating", http.StatusInternalServerError)
		return
	}
	if seating == nil {
		s.logger.Warn("solver returned nil seating", "students", len(req.Students))
		http.Error(w, "Invalid input or no solution found", http.StatusBadRequest)
		return
	}

	s.logger.Info("seating generated",
		"students", len(req.Students),
		"rows", req.ClassConfig.Rows,
		"cols", req.ClassConfig.Columns,
		"desk_type", req.ClassConfig.normalizedDeskType(),
		"fitness", fitness,
		"iterations", iters,
	)

	response := Response{
		Seating: seating,
		Fitness: fitness,
		Date:    time.Now().Unix(),
		ID:      uuid.New().String(),
	}

	payload, err := json.Marshal(response)
	if err != nil {
		s.logger.Error("response marshal failed", "err", err)
		http.Error(w, "Failed to encode response", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if _, err := w.Write(payload); err != nil {
		s.logger.Error("response write failed", "err", err)
	}
}
