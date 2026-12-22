// Package metrics exposes Prometheus metrics (NFR-09).
package metrics

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/Morraban-Grid/gorest-grid/internal/domain"
)

// PoolStats is a snapshot of the database connection pool.
type PoolStats struct {
	Idle, Acquired, Constructing, Max int
}

// Metrics holds the collectors of one instance.
type Metrics struct {
	registry *prometheus.Registry
	requests *prometheus.CounterVec
	duration *prometheus.HistogramVec
	holds    *prometheus.CounterVec
	expired  prometheus.Counter
}

// New creates a registry with the service metrics.
func New() *Metrics {
	m := &Metrics{
		registry: prometheus.NewRegistry(),
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "http_requests_total", Help: "HTTP requests served.",
		}, []string{"method", "route", "status"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "http_request_duration_seconds", Help: "HTTP request latency.",
			// Buckets sit on the latency targets of NFR-02 and NFR-03.
			Buckets: []float64{.005, .01, .025, .05, .1, .15, .25, .5, 1, 2.5, 5},
		}, []string{"method", "route"}),
		holds: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "holds_total", Help: "Hold creation attempts by outcome.",
		}, []string{"outcome"}),
		expired: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "holds_expired_total", Help: "Holds marked expired by this instance.",
		}),
	}
	m.registry.MustRegister(m.requests, m.duration, m.holds, m.expired,
		collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	return m
}

// Handler serves the metrics.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}

var knownMethods = []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPatch,
	http.MethodPut, http.MethodDelete, http.MethodOptions}

// ObserveRequest records one request. route must be a route pattern, never a
// raw path, to keep the number of series bounded.
func (m *Metrics) ObserveRequest(method, route string, status int, took time.Duration) {
	if !slices.Contains(knownMethods, method) {
		method = "other"
	}
	if route == "" {
		route = "unmatched"
	}
	m.requests.WithLabelValues(method, route, strconv.Itoa(status)).Inc()
	m.duration.WithLabelValues(method, route).Observe(took.Seconds())
}

// HoldsExpired counts expirations.
func (m *Metrics) HoldsExpired(n int) { m.expired.Add(float64(n)) }

// WatchPool publishes the state of the connection pool on every scrape.
func (m *Metrics) WatchPool(stats func() PoolStats) {
	for state, value := range map[string]func(PoolStats) int{
		"idle":         func(s PoolStats) int { return s.Idle },
		"acquired":     func(s PoolStats) int { return s.Acquired },
		"constructing": func(s PoolStats) int { return s.Constructing },
		"max":          func(s PoolStats) int { return s.Max },
	} {
		m.registry.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Name: "db_pool_connections", Help: "Database pool connections by state.",
			ConstLabels: prometheus.Labels{"state": state},
		}, func() float64 { return float64(value(stats())) }))
	}
}

// CountCreation records the outcome of a hold creation.
func (m *Metrics) CountCreation(replayed bool, err error) {
	outcome := "created"
	var known *domain.Error
	switch {
	case errors.As(err, &known):
		outcome = string(known.Code)
	case err != nil:
		outcome = "error"
	case replayed:
		outcome = "replayed"
	}
	m.holds.WithLabelValues(outcome).Inc()
}
