// Copyright (C) 2026 Прокофьев Даниил <d@dvprokofiev.ru>
// Лицензировано под GNU Affero General Public License v3.0
// Часть проекта генератора рассадок
package main

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// `serverMetrics` holds an isolated Prometheus registry and engine metrics
type serverMetrics struct {
	registry      *prometheus.Registry
	requestsTotal *prometheus.CounterVec
	solveDuration prometheus.Histogram
	queueWait     prometheus.Histogram
	inflight      prometheus.Gauge
}

func newServerMetrics() *serverMetrics {
	reg := prometheus.NewRegistry()
	m := &serverMetrics{
		registry: reg,
		requestsTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "seating_requests_total",
				Help: "Total number of /generate-seating HTTP requests by status code",
			},
			[]string{"status"},
		),
		solveDuration: prometheus.NewHistogram(
			prometheus.HistogramOpts{
				Name:    "seating_solve_duration_seconds",
				Help:    "Duration of seating solver execution in seconds",
				Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5},
			},
		),
		queueWait: prometheus.NewHistogram(
			prometheus.HistogramOpts{
				Name:    "seating_queue_wait_seconds",
				Help:    "Time spent waiting for a solver semaphore slot in seconds",
				Buckets: []float64{0.001, 0.005, 0.01, 0.05, 0.1, 0.5, 1, 5, 15},
			},
		),
		inflight: prometheus.NewGauge(
			prometheus.GaugeOpts{
				Name: "seating_inflight_requests",
				Help: "Number of seating solves currently in progress",
			},
		),
	}

	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		m.requestsTotal,
		m.solveDuration,
		m.queueWait,
		m.inflight,
	)
	return m
}

func (m *serverMetrics) handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}
