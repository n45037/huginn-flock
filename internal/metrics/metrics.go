// Huginn Flock — a replaceable public discovery service for self-hosted Huginn nests.
// Copyright (C) 2026 Artemii Fedotov (n45037)
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published
// by the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

// Package metrics exposes Prometheus instrumentation for the flock. Metrics
// are operational only: they are served on a separate, operator-configured
// listener and are not part of the public protocol.
package metrics

import (
	"net/http"
	"runtime"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Metrics owns the flock Prometheus registry and collectors.
type Metrics struct {
	registry *prometheus.Registry

	requests    *prometheus.CounterVec
	requestTime *prometheus.HistogramVec
	inFlight    prometheus.Gauge

	healthCycles            prometheus.Gauge
	healthCycleErrors       prometheus.Gauge
	healthClaimed           prometheus.Gauge
	healthChecks            prometheus.Gauge
	healthSuccesses         prometheus.Gauge
	healthFailures          prometheus.Gauge
	healthMarkedUnreachable prometheus.Gauge
	healthRestoredListed    prometheus.Gauge
	healthAverageLatencyMS  prometheus.Gauge
	healthMaxLatencyMS      prometheus.Gauge
	healthQueueDepth        prometheus.Gauge
}

// HealthSnapshot is the metrics view of the health checker counters.
type HealthSnapshot struct {
	Cycles            uint64
	CycleErrors       uint64
	Claimed           uint64
	Checks            uint64
	Successes         uint64
	Failures          uint64
	MarkedUnreachable uint64
	RestoredListed    uint64
	AverageLatencyMS  float64
	MaxLatencyMS      float64
	QueueDepth        int64
}

// New builds the registry and collectors for one flock process.
func New(version string) *Metrics {
	registry := prometheus.NewRegistry()
	m := &Metrics{
		registry: registry,
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "flock_http_requests_total",
			Help: "HTTP requests handled by the flock.",
		}, []string{"method", "route", "status"}),
		requestTime: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "flock_http_request_duration_seconds",
			Help:    "HTTP request latency in seconds.",
			Buckets: prometheus.DefBuckets,
		}, []string{"method", "route"}),
		inFlight: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "flock_http_in_flight_requests",
			Help: "HTTP requests currently being handled.",
		}),
		healthCycles: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "flock_health_cycles",
			Help: "Health checker cycles completed.",
		}),
		healthCycleErrors: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "flock_health_cycle_errors",
			Help: "Health checker cycles that failed.",
		}),
		healthClaimed: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "flock_health_claimed",
			Help: "Listings claimed by health checks.",
		}),
		healthChecks: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "flock_health_checks",
			Help: "Health checks performed.",
		}),
		healthSuccesses: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "flock_health_successes",
			Help: "Successful health checks.",
		}),
		healthFailures: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "flock_health_failures",
			Help: "Failed health checks.",
		}),
		healthMarkedUnreachable: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "flock_health_marked_unreachable",
			Help: "Listings moved to unreachable by health checks.",
		}),
		healthRestoredListed: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "flock_health_restored_listed",
			Help: "Listings restored to listed by health checks.",
		}),
		healthAverageLatencyMS: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "flock_health_average_latency_ms",
			Help: "Average health-check latency in milliseconds.",
		}),
		healthMaxLatencyMS: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "flock_health_max_latency_ms",
			Help: "Maximum observed health-check latency in milliseconds.",
		}),
		healthQueueDepth: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "flock_health_queue_depth",
			Help: "Listings claimed in the latest health-check batch.",
		}),
	}

	buildInfo := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "flock_build_info",
		Help: "Flock build information.",
	}, []string{"version", "go_version"})
	buildInfo.WithLabelValues(version, runtime.Version()).Set(1)

	registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		buildInfo,
		m.requests,
		m.requestTime,
		m.inFlight,
		m.healthCycles,
		m.healthCycleErrors,
		m.healthClaimed,
		m.healthChecks,
		m.healthSuccesses,
		m.healthFailures,
		m.healthMarkedUnreachable,
		m.healthRestoredListed,
		m.healthAverageLatencyMS,
		m.healthMaxLatencyMS,
		m.healthQueueDepth,
	)
	return m
}

// Handler returns the Prometheus exposition handler for the private listener.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{
		EnableOpenMetrics: true,
	})
}

// InFlightInc records a request that started.
func (m *Metrics) InFlightInc() {
	if m != nil {
		m.inFlight.Inc()
	}
}

// InFlightDec records a request that finished.
func (m *Metrics) InFlightDec() {
	if m != nil {
		m.inFlight.Dec()
	}
}

// ObserveRequest records one completed HTTP request. route must be a fixed
// route pattern or "unmatched", never a raw path or query string.
func (m *Metrics) ObserveRequest(method, route string, status int, duration time.Duration) {
	if m == nil {
		return
	}
	m.requests.WithLabelValues(method, route, strconv.Itoa(status)).Inc()
	m.requestTime.WithLabelValues(method, route).Observe(duration.Seconds())
}

// SetHealth updates the health gauges from the checker snapshot.
func (m *Metrics) SetHealth(snapshot HealthSnapshot) {
	if m == nil {
		return
	}
	m.healthCycles.Set(float64(snapshot.Cycles))
	m.healthCycleErrors.Set(float64(snapshot.CycleErrors))
	m.healthClaimed.Set(float64(snapshot.Claimed))
	m.healthChecks.Set(float64(snapshot.Checks))
	m.healthSuccesses.Set(float64(snapshot.Successes))
	m.healthFailures.Set(float64(snapshot.Failures))
	m.healthMarkedUnreachable.Set(float64(snapshot.MarkedUnreachable))
	m.healthRestoredListed.Set(float64(snapshot.RestoredListed))
	m.healthAverageLatencyMS.Set(snapshot.AverageLatencyMS)
	m.healthMaxLatencyMS.Set(snapshot.MaxLatencyMS)
	m.healthQueueDepth.Set(float64(snapshot.QueueDepth))
}
