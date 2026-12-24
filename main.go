// Copyright (C) 2026 Прокофьев Даниил <d@dvprokofiev.ru>
// Лицензировано под GNU Affero General Public License v3.0
// Часть проекта генератора рассадок
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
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

// `Server` holds HTTP handler dependencies and concurrency state
type Server struct {
	allowedOrigin  string
	sem            chan struct{}
	acquireTimeout time.Duration
	solve          func(Request) ([]SeatResponse, float64, int, error)
}

func main() {
	log.SetFlags(log.LstdFlags)
	_ = godotenv.Load(".env")
	port := os.Getenv("PORT")
	if port == "" {
		log.Println("No PORT env found, defaulting to 5000")
		port = "5000"
	} else {
		log.Printf("Using PORT from environment: %s", port)
	}

	budget := defaultSolveBudget
	if ms, err := strconv.Atoi(os.Getenv("ARRANGIO_BUDGET_MS")); err == nil && ms > 0 {
		budget = time.Duration(ms) * time.Millisecond
	}

	srv := &Server{
		allowedOrigin:  os.Getenv("ALLOWED_ORIGIN"),
		sem:            make(chan struct{}, runtime.NumCPU()),
		acquireTimeout: defaultAcquireTimeout,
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
		log.Printf("Server starting on port %s...", port)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		log.Fatalf("Server error: %v", err)
	case <-ctx.Done():
		log.Println("Shutdown signal received, stopping server...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			log.Fatalf("Graceful shutdown failed: %v", err)
		}
		log.Println("Server stopped gracefully")
	}
}

// `routes` registers all HTTP endpoints on a dedicated `http.ServeMux`
func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.healthHandler)
	mux.HandleFunc("/generate-seating", func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		log.Printf("IN: %s %s from %s", r.Method, r.URL.Path, r.RemoteAddr)
		s.generateSeatingHandler(w, r)
		log.Printf("OUT: Completed in %v", time.Since(start))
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
		log.Printf("Health Write Error: %v", err)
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
		log.Printf("JSON Decode Error: %v", err)
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			http.Error(w, "Request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "Invalid JSON request body", http.StatusBadRequest)
		return
	}

	if err := validateRequest(req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		log.Printf("Task: %d - canceled - %v", len(req.Students), err)
		return
	}

	timeout := s.acquireTimeout
	if timeout <= 0 {
		timeout = defaultAcquireTimeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case s.sem <- struct{}{}:
		defer func() { <-s.sem }()
	case <-r.Context().Done():
		log.Printf("Task: %d - canceled - client disconnected while waiting", len(req.Students))
		return
	case <-timer.C:
		http.Error(w, "Server is busy, please try again later", http.StatusServiceUnavailable)
		log.Printf("Task: %d - rejected - queue timeout", len(req.Students))
		return
	}

	log.Printf("Task: %d students, config %dx%d",
		len(req.Students), req.ClassConfig.Rows, req.ClassConfig.Columns)
	seating, fitness, iters, err := s.solve(req)
	if err != nil {
		log.Printf("Solver Error: %v", err)
		http.Error(w, "Failed to generate seating", http.StatusInternalServerError)
		return
	}
	if seating == nil {
		log.Println("Solver returned nil seating")
		http.Error(w, "Invalid input or no solution found", http.StatusBadRequest)
		return
	}
	log.Printf("Solved: Fitness=%f, took %d iterations", fitness, iters)
	response := Response{
		Seating: seating,
		Fitness: fitness,
		Date:    time.Now().Unix(),
		ID:      uuid.New().String(),
	}

	payload, err := json.Marshal(response)
	if err != nil {
		log.Printf("Response Marshal Error: %v", err)
		http.Error(w, "Failed to encode response", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if _, err := w.Write(payload); err != nil {
		log.Printf("Response Write Error: %v", err)
	}
}
