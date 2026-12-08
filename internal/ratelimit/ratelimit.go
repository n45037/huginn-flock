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

// Package ratelimit implements a bounded, concurrency-safe, in-memory fixed
// window rate limiter for abuse control. It is not a durable store: limits
// reset on restart and are per process.
package ratelimit

import (
	"sync"
	"time"
)

const defaultMaxEntries = 100_000

// Option customizes a Limiter.
type Option func(*Limiter)

// WithClock injects the time source used by a Limiter.
func WithClock(now func() time.Time) Option {
	return func(l *Limiter) {
		if now != nil {
			l.now = now
		}
	}
}

// WithMaxEntries bounds the number of tracked keys. Expired windows are swept
// when the bound is reached.
func WithMaxEntries(maxEntries int) Option {
	return func(l *Limiter) {
		if maxEntries > 0 {
			l.maxEntries = maxEntries
		}
	}
}

// Limiter allows up to Limit requests per key in one Window.
type Limiter struct {
	mu         sync.Mutex
	limit      int
	window     time.Duration
	maxEntries int
	now        func() time.Time
	entries    map[string]entry
}

type entry struct {
	windowStart time.Time
	count       int
}

// New builds a fixed-window limiter. Invalid limits and windows are clamped to
// safe positive defaults so a misconfigured caller cannot create an always-open
// limiter.
func New(limit int, window time.Duration, opts ...Option) *Limiter {
	if limit < 1 {
		limit = 1
	}
	if window <= 0 {
		window = time.Minute
	}
	l := &Limiter{
		limit:      limit,
		window:     window,
		maxEntries: defaultMaxEntries,
		now:        time.Now,
		entries:    make(map[string]entry),
	}
	for _, opt := range opts {
		opt(l)
	}
	return l
}

// Decision is the result of one limiter check. Reset is the end of the active
// fixed window; Remaining is the number of requests still allowed in it.
type Decision struct {
	Allowed    bool
	Limit      int
	Remaining  int
	Reset      time.Time
	RetryAfter time.Duration
}

// Allow records one request for key. When the key is over the limit it returns
// false and the remaining time until the window resets.
func (l *Limiter) Allow(key string) (bool, time.Duration) {
	decision := l.Take(key)
	return decision.Allowed, decision.RetryAfter
}

// Take records one request for key and returns the full limit decision.
func (l *Limiter) Take(key string) Decision {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	if current, ok := l.entries[key]; ok {
		elapsed := now.Sub(current.windowStart)
		if elapsed < l.window {
			if current.count >= l.limit {
				return Decision{
					Limit:      l.limit,
					Remaining:  0,
					Reset:      current.windowStart.Add(l.window),
					RetryAfter: l.remaining(elapsed),
				}
			}
			current.count++
			l.entries[key] = current
			return Decision{
				Allowed:   true,
				Limit:     l.limit,
				Remaining: l.limit - current.count,
				Reset:     current.windowStart.Add(l.window),
			}
		}
	}

	if len(l.entries) >= l.maxEntries {
		l.sweepLocked(now)
	}
	l.entries[key] = entry{windowStart: now, count: 1}
	return Decision{
		Allowed:   true,
		Limit:     l.limit,
		Remaining: l.limit - 1,
		Reset:     now.Add(l.window),
	}
}

// Len reports the number of tracked keys. It is intended for diagnostics and
// tests.
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.entries)
}

func (l *Limiter) remaining(elapsed time.Duration) time.Duration {
	remaining := l.window - elapsed
	if remaining <= 0 {
		return time.Millisecond
	}
	return remaining
}

func (l *Limiter) sweepLocked(now time.Time) {
	for key, current := range l.entries {
		if now.Sub(current.windowStart) >= l.window {
			delete(l.entries, key)
		}
	}
	for len(l.entries) >= l.maxEntries {
		oldestKey := ""
		var oldest time.Time
		for key, current := range l.entries {
			if oldestKey == "" || current.windowStart.Before(oldest) {
				oldestKey = key
				oldest = current.windowStart
			}
		}
		if oldestKey == "" {
			return
		}
		delete(l.entries, oldestKey)
	}
}
