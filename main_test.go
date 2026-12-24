// Copyright (C) 2026 Прокофьев Даниил <d@dvprokofiev.ru>
// Лицензировано под GNU Affero General Public License v3.0
// Часть проекта генератора рассадок
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newTestServer(allowedOrigin string, maxConcurrent int, solve func(Request) ([]SeatResponse, float64, int, error)) *Server {
	if solve == nil {
		solve = func(_ Request) ([]SeatResponse, float64, int, error) {
			return []SeatResponse{{SeatID: 0, Row: 0, Column: 0, Student: "A", StudentID: 1}}, 1.0, 1, nil
		}
	}
	return &Server{
		allowedOrigin:  allowedOrigin,
		sem:            make(chan struct{}, maxConcurrent),
		acquireTimeout: 50 * time.Millisecond,
		logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		metrics:        newServerMetrics(),
		solve:          solve,
	}
}

func validJSONBody() []byte {
	return []byte(`{"ClassConfig":{"Rows":2,"Columns":2},"Students":[{"ID":1,"Name":"A"}]}`)
}

func TestHealthHandler(t *testing.T) {
	handler := newTestServer("", 1, nil).routes()

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"status":"ok"}` {
		t.Fatalf("expected {\"status\":\"ok\"}, got %q", got)
	}

	reqPost := httptest.NewRequest(http.MethodPost, "/health", nil)
	recPost := httptest.NewRecorder()
	handler.ServeHTTP(recPost, reqPost)

	if recPost.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status 405, got %d", recPost.Code)
	}
}

func TestGenerateSeatingCORS(t *testing.T) {
	t.Run("non-empty allowed origin", func(t *testing.T) {
		handler := newTestServer("https://example.com", 1, nil).routes()
		req := httptest.NewRequest(http.MethodOptions, "/generate-seating", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", rec.Code)
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://example.com" {
			t.Fatalf("expected Access-Control-Allow-Origin %q, got %q", "https://example.com", got)
		}
		if got := rec.Header().Get("Vary"); got != "Origin" {
			t.Fatalf("expected Vary %q, got %q", "Origin", got)
		}
	})

	t.Run("empty allowed origin", func(t *testing.T) {
		handler := newTestServer("", 1, nil).routes()
		req := httptest.NewRequest(http.MethodOptions, "/generate-seating", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", rec.Code)
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("expected empty Access-Control-Allow-Origin, got %q", got)
		}
	})
}

func TestGenerateSeatingMethodNotAllowed(t *testing.T) {
	handler := newTestServer("", 1, nil).routes()
	req := httptest.NewRequest(http.MethodGet, "/generate-seating", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status 405, got %d", rec.Code)
	}
}

func TestGenerateSeatingBodyTooLarge(t *testing.T) {
	handler := newTestServer("", 1, nil).routes()
	padding := bytes.Repeat([]byte("a"), maxBodyBytes+1)
	oversized := append(append([]byte(`{"Students":[{"Name":"`), padding...), []byte(`"}]}`)...)
	req := httptest.NewRequest(http.MethodPost, "/generate-seating", bytes.NewReader(oversized))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected status 413, got %d", rec.Code)
	}
}

func TestGenerateSeatingInvalidJSONDoesNotLeakErrors(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{name: "malformed json", body: `{`},
		{name: "wrong field type", body: `{"ClassConfig":{"Rows":"abc","Columns":2}}`},
	}

	handler := newTestServer("", 1, nil).routes()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/generate-seating", strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected status 400, got %d", rec.Code)
			}
			body := rec.Body.String()
			if strings.Contains(body, "json:") || strings.Contains(body, "cannot unmarshal") {
				t.Fatalf("response leaked internal json error: %q", body)
			}
		})
	}
}

func TestGenerateSeatingConcurrencyLimit(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	srv := newTestServer("", 1, func(_ Request) ([]SeatResponse, float64, int, error) {
		select {
		case <-entered:
		default:
			close(entered)
		}
		<-release
		return []SeatResponse{{SeatID: 0, Row: 0, Column: 0, Student: "A", StudentID: 1}}, 0.9, 5, nil
	})
	handler := srv.routes()

	rec1 := httptest.NewRecorder()
	done1 := make(chan struct{})
	go func() {
		defer close(done1)
		req1 := httptest.NewRequest(http.MethodPost, "/generate-seating", bytes.NewReader(validJSONBody()))
		handler.ServeHTTP(rec1, req1)
	}()

	<-entered

	req2 := httptest.NewRequest(http.MethodPost, "/generate-seating", bytes.NewReader(validJSONBody()))
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusServiceUnavailable {
		close(release)
		<-done1
		t.Fatalf("expected status 503 for concurrent request, got %d", rec2.Code)
	}

	close(release)
	<-done1

	if rec1.Code != http.StatusOK {
		t.Fatalf("expected status 200 for first request, got %d", rec1.Code)
	}
	var resp Response
	if err := json.Unmarshal(rec1.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response JSON: %v", err)
	}
	if len(resp.Seating) != 1 || resp.ID == "" {
		t.Fatalf("unexpected response payload: %+v", resp)
	}

	req3 := httptest.NewRequest(http.MethodPost, "/generate-seating", bytes.NewReader(validJSONBody()))
	rec3 := httptest.NewRecorder()
	handler.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK {
		t.Fatalf("expected status 200 after semaphore release, got %d", rec3.Code)
	}
}

func TestGenerateSeatingQueueWaitsAndSucceeds(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	srv := newTestServer("", 1, func(_ Request) ([]SeatResponse, float64, int, error) {
		select {
		case <-entered:
		default:
			close(entered)
		}
		<-release
		return []SeatResponse{{SeatID: 0, Row: 0, Column: 0, Student: "A", StudentID: 1}}, 0.9, 5, nil
	})
	srv.acquireTimeout = time.Second
	handler := srv.routes()

	rec1 := httptest.NewRecorder()
	done1 := make(chan struct{})
	go func() {
		defer close(done1)
		req1 := httptest.NewRequest(http.MethodPost, "/generate-seating", bytes.NewReader(validJSONBody()))
		handler.ServeHTTP(rec1, req1)
	}()

	<-entered

	rec2 := httptest.NewRecorder()
	done2 := make(chan struct{})
	go func() {
		defer close(done2)
		req2 := httptest.NewRequest(http.MethodPost, "/generate-seating", bytes.NewReader(validJSONBody()))
		handler.ServeHTTP(rec2, req2)
	}()

	time.Sleep(30 * time.Millisecond)
	close(release)
	<-done1
	<-done2

	if rec1.Code != http.StatusOK {
		t.Fatalf("expected status 200 for first request, got %d", rec1.Code)
	}
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected status 200 for queued second request, got %d", rec2.Code)
	}
}

func TestGenerateSeatingSolverError(t *testing.T) {
	handler := newTestServer("", 1, func(_ Request) ([]SeatResponse, float64, int, error) {
		return nil, 0, 0, errors.New("boom")
	}).routes()

	req := httptest.NewRequest(http.MethodPost, "/generate-seating", bytes.NewReader(validJSONBody()))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected status 500, got %d", rec.Code)
	}
}

func TestMetricsEndpoint(t *testing.T) {
	handler := newTestServer("", 1, nil).routes()

	postReq := httptest.NewRequest(http.MethodPost, "/generate-seating", bytes.NewReader(validJSONBody()))
	postRec := httptest.NewRecorder()
	handler.ServeHTTP(postRec, postReq)
	if postRec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", postRec.Code)
	}

	metricsReq := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	metricsRec := httptest.NewRecorder()
	handler.ServeHTTP(metricsRec, metricsReq)
	if metricsRec.Code != http.StatusOK {
		t.Fatalf("expected metrics status 200, got %d", metricsRec.Code)
	}

	body := metricsRec.Body.String()
	want := []string{
		`seating_requests_total{status="200"} 1`,
		`seating_solve_duration_seconds_count 1`,
		`seating_queue_wait_seconds_count 1`,
		`seating_inflight_requests 0`,
	}
	for _, needle := range want {
		if !strings.Contains(body, needle) {
			t.Fatalf("expected metrics output to contain %q", needle)
		}
	}
}

func TestGenerateSeatingNilResult(t *testing.T) {
	handler := newTestServer("", 1, func(_ Request) ([]SeatResponse, float64, int, error) {
		return nil, 0, 0, nil
	}).routes()

	req := httptest.NewRequest(http.MethodPost, "/generate-seating", bytes.NewReader(validJSONBody()))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d", rec.Code)
	}
}
