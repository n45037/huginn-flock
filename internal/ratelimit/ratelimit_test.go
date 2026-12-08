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

package ratelimit

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAllowAndWindowReset(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	limiter := New(2, time.Minute, WithClock(func() time.Time { return now }))

	if allowed, _ := limiter.Allow("source"); !allowed {
		t.Fatal("first request was rejected")
	}
	if allowed, _ := limiter.Allow("source"); !allowed {
		t.Fatal("second request was rejected")
	}
	allowed, retry := limiter.Allow("source")
	if allowed {
		t.Fatal("third request was allowed over the limit")
	}
	if retry != time.Minute {
		t.Errorf("retry = %s, want 1m", retry)
	}

	now = now.Add(30 * time.Second)
	if allowed, retry := limiter.Allow("source"); allowed {
		t.Fatal("request was allowed before the window reset")
	} else if retry != 30*time.Second {
		t.Errorf("retry = %s, want 30s", retry)
	}

	now = now.Add(31 * time.Second)
	if allowed, _ := limiter.Allow("source"); !allowed {
		t.Fatal("request was rejected after the window reset")
	}
}

func TestIndependentKeys(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	limiter := New(1, time.Minute, WithClock(func() time.Time { return now }))

	if allowed, _ := limiter.Allow("a"); !allowed {
		t.Fatal("key a rejected")
	}
	if allowed, _ := limiter.Allow("b"); !allowed {
		t.Fatal("key b was affected by key a")
	}
	if allowed, _ := limiter.Allow("a"); allowed {
		t.Fatal("key a exceeded its limit")
	}
}

func TestBoundedEntries(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	limiter := New(10, time.Minute, WithClock(func() time.Time { return now }), WithMaxEntries(3))

	for _, key := range []string{"a", "b", "c", "d", "e"} {
		if allowed, _ := limiter.Allow(key); !allowed {
			t.Fatalf("key %q rejected", key)
		}
	}
	if limiter.Len() > 3 {
		t.Errorf("tracked keys = %d, want at most 3", limiter.Len())
	}

	// Advancing past the window lets the sweep drop every old key.
	now = now.Add(2 * time.Minute)
	for i := 0; i < 3; i++ {
		if allowed, _ := limiter.Allow("fresh"); !allowed {
			t.Fatalf("fresh key rejected at iteration %d", i)
		}
	}
	if limiter.Len() > 3 {
		t.Errorf("tracked keys after sweep = %d, want at most 3", limiter.Len())
	}
}

func TestConcurrentAllow(t *testing.T) {
	limiter := New(10, time.Minute)
	var allowed atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ok, _ := limiter.Allow("shared"); ok {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	if got := allowed.Load(); got != 10 {
		t.Errorf("allowed = %d, want 10", got)
	}
}

func TestNewClampsInvalidOptions(t *testing.T) {
	limiter := New(0, 0)
	if allowed, _ := limiter.Allow("key"); !allowed {
		t.Fatal("clamped limiter rejected the first request")
	}
	if allowed, _ := limiter.Allow("key"); allowed {
		t.Fatal("clamped limiter allowed more than one request")
	}
}

func TestTakeDecision(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	limiter := New(2, time.Minute, WithClock(func() time.Time { return now }))

	first := limiter.Take("source")
	if !first.Allowed || first.Limit != 2 || first.Remaining != 1 || !first.Reset.Equal(now.Add(time.Minute)) {
		t.Fatalf("first decision = %+v", first)
	}
	second := limiter.Take("source")
	if !second.Allowed || second.Remaining != 0 {
		t.Fatalf("second decision = %+v", second)
	}
	third := limiter.Take("source")
	if third.Allowed || third.Remaining != 0 || third.RetryAfter != time.Minute ||
		!third.Reset.Equal(now.Add(time.Minute)) {
		t.Fatalf("third decision = %+v", third)
	}

	now = now.Add(30 * time.Second)
	blocked := limiter.Take("source")
	if blocked.Allowed || blocked.RetryAfter != 30*time.Second {
		t.Fatalf("blocked decision = %+v", blocked)
	}

	now = now.Add(31 * time.Second)
	reset := limiter.Take("source")
	if !reset.Allowed || reset.Remaining != 1 || !reset.Reset.Equal(now.Add(time.Minute)) {
		t.Fatalf("reset decision = %+v", reset)
	}
}
