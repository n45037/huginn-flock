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

// Package health schedules and runs nest well-known health checks. It never
// fetches a nest URL directly; every check goes through internal/verify.
package health

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/huginn/huginn-flock/internal/store"
	"github.com/huginn/huginn-flock/internal/verify"
)

const (
	// DefaultWorkers is the default number of concurrent checks.
	DefaultWorkers = 4
	// DefaultFailureThreshold is the protocol default before a listing becomes
	// unreachable.
	DefaultFailureThreshold = 3
	// DefaultLease covers one fetch plus scheduling overhead. A crashed worker's
	// records become due again after the lease expires.
	DefaultLease = 30 * time.Second
	// DefaultPollInterval bounds how long a due record waits for the next tick.
	DefaultPollInterval = 30 * time.Second
	// DefaultMaxBackoff caps the exponential failure delay.
	DefaultMaxBackoff = 24 * time.Hour
	// maxBackoffShift caps the delay at 2^maxBackoffShift base intervals.
	maxBackoffShift = 3
)

// Store is the persistence surface the health checker needs.
type Store interface {
	ClaimDueNests(ctx context.Context, now time.Time, limit int, lease time.Duration) ([]store.DueNest, error)
	RecordHealthSuccess(ctx context.Context, nestID string, now, nextCheckAt time.Time) (string, error)
	RecordHealthFailure(ctx context.Context, nestID string, now time.Time, threshold int, lastError string, nextCheckAt time.Time) (*store.HealthResult, error)
	GetNest(ctx context.Context, nestID string) (*store.Nest, error)
}

// Verifier is the well-known verification surface the checker needs.
type Verifier interface {
	Verify(ctx context.Context, canonicalURL string, expect verify.Expectation) (*verify.Document, error)
}

// Options configures a Service.
type Options struct {
	Store            Store
	Verifier         Verifier
	Logger           *slog.Logger
	Interval         time.Duration
	FailureThreshold int
	Workers          int
	BatchSize        int
	Lease            time.Duration
	PollInterval     time.Duration
	MaxBackoff       time.Duration
	Clock            func() time.Time
}

// Service runs scheduled well-known checks and records their results.
type Service struct {
	store            Store
	verifier         Verifier
	logger           *slog.Logger
	now              func() time.Time
	interval         time.Duration
	failureThreshold int
	workers          int
	batchSize        int
	lease            time.Duration
	poll             time.Duration
	maxBackoff       time.Duration

	cycles            atomic.Uint64
	cycleErrors       atomic.Uint64
	claimed           atomic.Uint64
	checks            atomic.Uint64
	successes         atomic.Uint64
	failures          atomic.Uint64
	markedUnreachable atomic.Uint64
	restoredListed    atomic.Uint64
	latencyNanos      atomic.Uint64
	maxLatencyNanos   atomic.Uint64
	queueDepth        atomic.Int64
}

// New builds a health checker with safe defaults for unset options.
func New(opts Options) *Service {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	interval := opts.Interval
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	threshold := opts.FailureThreshold
	if threshold <= 0 {
		threshold = DefaultFailureThreshold
	}
	workers := opts.Workers
	if workers <= 0 {
		workers = DefaultWorkers
	}
	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = workers * 8
	}
	lease := opts.Lease
	if lease <= 0 {
		lease = DefaultLease
	}
	poll := opts.PollInterval
	if poll <= 0 {
		poll = DefaultPollInterval
		if interval < poll {
			poll = interval
		}
	}
	maxBackoff := opts.MaxBackoff
	if maxBackoff <= 0 {
		maxBackoff = DefaultMaxBackoff
	}
	if maxBackoff < interval {
		maxBackoff = interval
	}

	return &Service{
		store:            opts.Store,
		verifier:         opts.Verifier,
		logger:           logger,
		now:              now,
		interval:         interval,
		failureThreshold: threshold,
		workers:          workers,
		batchSize:        batchSize,
		lease:            lease,
		poll:             poll,
		maxBackoff:       maxBackoff,
	}
}

// Result is the outcome of one check. A verification failure is a normal
// result with Reachable false, not a service error.
type Result struct {
	NestID              string
	Reachable           bool
	Status              string
	ConsecutiveFailures int
	NextCheckAt         time.Time
	Latency             time.Duration
	Error               string
}

// CycleStats summarizes one claim-and-check cycle.
type CycleStats struct {
	Claimed   int
	Checked   int
	Successes int
	Failures  int
}

// MetricsSnapshot is an immutable view of the in-process counters.
type MetricsSnapshot struct {
	Cycles            uint64  `json:"cycles"`
	CycleErrors       uint64  `json:"cycle_errors"`
	Claimed           uint64  `json:"claimed"`
	Checks            uint64  `json:"checks"`
	Successes         uint64  `json:"successes"`
	Failures          uint64  `json:"failures"`
	MarkedUnreachable uint64  `json:"marked_unreachable"`
	RestoredListed    uint64  `json:"restored_listed"`
	AverageLatencyMS  float64 `json:"average_latency_ms"`
	MaxLatencyMS      float64 `json:"max_latency_ms"`
	QueueDepth        int64   `json:"queue_depth"`
}

// Run checks due listings until ctx is cancelled. It runs one drain pass
// immediately, then polls. A full batch is drained without waiting for the
// next tick so a large backlog is not limited to one batch per interval.
func (s *Service) Run(ctx context.Context) {
	s.logger.Info("health checker started",
		"interval", s.interval.String(),
		"workers", s.workers,
		"failure_threshold", s.failureThreshold,
		"poll_interval", s.poll.String(),
	)
	defer s.logger.Info("health checker stopped")

	ticker := time.NewTicker(s.poll)
	defer ticker.Stop()

	for {
		s.drain(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) drain(ctx context.Context) {
	for ctx.Err() == nil {
		stats, err := s.RunOnce(ctx)
		if err != nil {
			if ctx.Err() == nil {
				s.logger.Error("health cycle failed", "error", err)
			}
			return
		}
		if stats.Claimed < s.batchSize {
			return
		}
	}
}

// RunOnce claims and checks one batch of due listings. It is exported for
// tests and future admin-triggered work.
func (s *Service) RunOnce(ctx context.Context) (CycleStats, error) {
	now := s.now().UTC()
	due, err := s.store.ClaimDueNests(ctx, now, s.batchSize, s.lease)
	if err != nil {
		s.cycleErrors.Add(1)
		return CycleStats{}, err
	}
	s.cycles.Add(1)
	stats := CycleStats{Claimed: len(due)}
	s.claimed.Add(uint64(len(due)))
	s.queueDepth.Store(int64(len(due)))
	if len(due) == 0 {
		return stats, nil
	}

	jobs := make(chan store.DueNest)
	var wg sync.WaitGroup
	var checked, successes, failures atomic.Int64

	for i := 0; i < s.workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for nest := range jobs {
				result, err := s.check(ctx, nest)
				if err != nil {
					if !errors.Is(err, store.ErrNotFound) && ctx.Err() == nil {
						s.logger.Warn("record health result failed",
							"nest_id", nest.NestID,
							"error", err,
						)
					}
					continue
				}
				checked.Add(1)
				if result.Reachable {
					successes.Add(1)
				} else {
					failures.Add(1)
				}
			}
		}()
	}

feed:
	for _, nest := range due {
		select {
		case jobs <- nest:
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()

	stats.Checked = int(checked.Load())
	stats.Successes = int(successes.Load())
	stats.Failures = int(failures.Load())
	if stats.Checked > 0 {
		snapshot := s.Stats()
		s.logger.Info("health cycle complete",
			"claimed", stats.Claimed,
			"checked", stats.Checked,
			"successes", stats.Successes,
			"failures", stats.Failures,
			"average_latency_ms", snapshot.AverageLatencyMS,
		)
	}
	return stats, nil
}

// CheckNow verifies one listing immediately, records the result, and returns it.
// It is the seam for admin relisting in F05; no HTTP route calls it in F03.
// Unknown and delisted listings return store.ErrNotFound without a fetch.
func (s *Service) CheckNow(ctx context.Context, nestID string) (*Result, error) {
	nest, err := s.store.GetNest(ctx, nestID)
	if err != nil {
		return nil, err
	}
	if nest.Status == store.StatusDelisted {
		return nil, store.ErrNotFound
	}
	return s.check(ctx, store.DueNest{
		NestID:              nest.NestID,
		URL:                 nest.URL,
		PublicKey:           nest.PublicKey,
		Status:              nest.Status,
		ConsecutiveFailures: nest.ConsecutiveFailures,
	})
}

func (s *Service) check(ctx context.Context, nest store.DueNest) (*Result, error) {
	started := s.now().UTC()
	_, verifyErr := s.verifier.Verify(ctx, nest.URL, verify.Expectation{
		NestID:    nest.NestID,
		URL:       nest.URL,
		PublicKey: nest.PublicKey,
	})
	finished := s.now().UTC()
	latency := finished.Sub(started)
	if latency < 0 {
		latency = 0
	}
	s.observeLatency(latency)
	s.checks.Add(1)

	if verifyErr != nil {
		failures := nest.ConsecutiveFailures + 1
		nextCheckAt := finished.Add(s.failureDelay(failures))
		result, err := s.store.RecordHealthFailure(ctx, nest.NestID, finished, s.failureThreshold, verifyErr.Error(), nextCheckAt)
		if err != nil {
			return nil, err
		}
		s.failures.Add(1)
		if result.Status == store.StatusUnreachable && nest.Status != store.StatusUnreachable {
			s.markedUnreachable.Add(1)
		}
		s.logger.Warn("health check failed",
			"nest_id", nest.NestID,
			"status", result.Status,
			"consecutive_failures", result.ConsecutiveFailures,
			"next_check_at", nextCheckAt,
			"error", verifyErr.Error(),
		)
		return &Result{
			NestID:              nest.NestID,
			Reachable:           false,
			Status:              result.Status,
			ConsecutiveFailures: result.ConsecutiveFailures,
			NextCheckAt:         nextCheckAt,
			Latency:             latency,
			Error:               verifyErr.Error(),
		}, nil
	}

	nextCheckAt := finished.Add(s.interval)
	status, err := s.store.RecordHealthSuccess(ctx, nest.NestID, finished, nextCheckAt)
	if err != nil {
		return nil, err
	}
	s.successes.Add(1)
	if status == store.StatusListed && nest.Status == store.StatusUnreachable {
		s.restoredListed.Add(1)
	}
	s.logger.Debug("health check succeeded",
		"nest_id", nest.NestID,
		"status", status,
		"next_check_at", nextCheckAt,
	)
	return &Result{
		NestID:      nest.NestID,
		Reachable:   true,
		Status:      status,
		NextCheckAt: nextCheckAt,
		Latency:     latency,
	}, nil
}

func (s *Service) failureDelay(failures int) time.Duration {
	shift := failures
	if shift < 1 {
		shift = 1
	}
	if shift > maxBackoffShift {
		shift = maxBackoffShift
	}
	delay := s.interval << shift
	if delay < s.interval || delay > s.maxBackoff {
		delay = s.maxBackoff
	}
	if delay < s.interval {
		delay = s.interval
	}
	return delay
}

func (s *Service) observeLatency(latency time.Duration) {
	if latency <= 0 {
		return
	}
	nanos := uint64(latency)
	s.latencyNanos.Add(nanos)
	for {
		maximum := s.maxLatencyNanos.Load()
		if nanos <= maximum || s.maxLatencyNanos.CompareAndSwap(maximum, nanos) {
			return
		}
	}
}

// Stats returns a consistent-enough snapshot of the process-local counters.
func (s *Service) Stats() MetricsSnapshot {
	checks := s.checks.Load()
	snapshot := MetricsSnapshot{
		Cycles:            s.cycles.Load(),
		CycleErrors:       s.cycleErrors.Load(),
		Claimed:           s.claimed.Load(),
		Checks:            checks,
		Successes:         s.successes.Load(),
		Failures:          s.failures.Load(),
		MarkedUnreachable: s.markedUnreachable.Load(),
		RestoredListed:    s.restoredListed.Load(),
		MaxLatencyMS:      float64(s.maxLatencyNanos.Load()) / float64(time.Millisecond),
		QueueDepth:        s.queueDepth.Load(),
	}
	if checks > 0 {
		snapshot.AverageLatencyMS = float64(s.latencyNanos.Load()) / float64(checks) / float64(time.Millisecond)
	}
	return snapshot
}
