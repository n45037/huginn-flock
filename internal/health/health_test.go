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

package health

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huginn/huginn-flock/internal/store"
	"github.com/huginn/huginn-flock/internal/verify"
)

const testNestID = "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV"

type successCall struct {
	NestID string
	Now    time.Time
	Next   time.Time
}

type failureCall struct {
	NestID    string
	Now       time.Time
	Threshold int
	LastError string
	Next      time.Time
}

type fakeStore struct {
	mu sync.Mutex

	due      []store.DueNest
	claimErr error

	nests  map[string]*store.Nest
	getErr error

	successStatus  string
	failureResults []store.HealthResult
	recordErr      error

	successCalls []successCall
	failureCalls []failureCall
}

func (f *fakeStore) ClaimDueNests(_ context.Context, _ time.Time, _ int, _ time.Duration) ([]store.DueNest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.claimErr != nil {
		return nil, f.claimErr
	}
	due := append([]store.DueNest(nil), f.due...)
	return due, nil
}

func (f *fakeStore) RecordHealthSuccess(_ context.Context, nestID string, now, nextCheckAt time.Time) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.recordErr != nil {
		return "", f.recordErr
	}
	f.successCalls = append(f.successCalls, successCall{NestID: nestID, Now: now, Next: nextCheckAt})
	if f.successStatus != "" {
		return f.successStatus, nil
	}
	return store.StatusListed, nil
}

func (f *fakeStore) RecordHealthFailure(_ context.Context, nestID string, now time.Time, threshold int, lastError string, nextCheckAt time.Time) (*store.HealthResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.recordErr != nil {
		return nil, f.recordErr
	}
	f.failureCalls = append(f.failureCalls, failureCall{
		NestID:    nestID,
		Now:       now,
		Threshold: threshold,
		LastError: lastError,
		Next:      nextCheckAt,
	})
	if len(f.failureResults) > 0 {
		result := f.failureResults[0]
		f.failureResults = f.failureResults[1:]
		return &result, nil
	}
	return &store.HealthResult{Status: store.StatusListed, ConsecutiveFailures: len(f.failureCalls)}, nil
}

func (f *fakeStore) GetNest(_ context.Context, nestID string) (*store.Nest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getErr != nil {
		return nil, f.getErr
	}
	nest, ok := f.nests[nestID]
	if !ok {
		return nil, store.ErrNotFound
	}
	return nest, nil
}

type fakeVerifier struct {
	mu    sync.Mutex
	err   error
	calls int
}

func (f *fakeVerifier) Verify(_ context.Context, _ string, _ verify.Expectation) (*verify.Document, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return &verify.Document{}, nil
}

func (f *fakeVerifier) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func testDueNest() store.DueNest {
	return store.DueNest{
		NestID:    testNestID,
		URL:       "https://nest.example.test",
		PublicKey: "11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo",
		Status:    store.StatusListed,
	}
}

func testService(now time.Time, fake *fakeStore, verifier *fakeVerifier) *Service {
	return New(Options{
		Store:    fake,
		Verifier: verifier,
		Logger:   testLogger(),
		Interval: 5 * time.Minute,
		Clock:    func() time.Time { return now },
	})
}

func TestRunOnceSuccessRestoresListed(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	nest := testDueNest()
	nest.Status = store.StatusUnreachable
	nest.ConsecutiveFailures = 2
	fake := &fakeStore{due: []store.DueNest{nest}, successStatus: store.StatusListed}
	verifier := &fakeVerifier{}
	service := testService(now, fake, verifier)

	stats, err := service.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if stats.Claimed != 1 || stats.Checked != 1 || stats.Successes != 1 || stats.Failures != 0 {
		t.Errorf("stats = %+v", stats)
	}
	if len(fake.successCalls) != 1 {
		t.Fatalf("success calls = %+v", fake.successCalls)
	}
	call := fake.successCalls[0]
	if call.NestID != testNestID || !call.Now.Equal(now) || !call.Next.Equal(now.Add(5*time.Minute)) {
		t.Errorf("success call = %+v", call)
	}
	if verifier.callCount() != 1 {
		t.Errorf("verifier calls = %d", verifier.callCount())
	}

	snapshot := service.Stats()
	if snapshot.Checks != 1 || snapshot.Successes != 1 || snapshot.Failures != 0 {
		t.Errorf("metrics = %+v", snapshot)
	}
	if snapshot.RestoredListed != 1 || snapshot.MarkedUnreachable != 0 {
		t.Errorf("transition metrics = %+v", snapshot)
	}
	if snapshot.QueueDepth != 1 || snapshot.Claimed != 1 || snapshot.Cycles != 1 {
		t.Errorf("queue metrics = %+v", snapshot)
	}
}

func TestFailureBackoffAndThreshold(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	fake := &fakeStore{
		due: []store.DueNest{testDueNest()},
		failureResults: []store.HealthResult{
			{Status: store.StatusListed, ConsecutiveFailures: 1},
			{Status: store.StatusListed, ConsecutiveFailures: 2},
			{Status: store.StatusUnreachable, ConsecutiveFailures: 3},
		},
	}
	verifier := &fakeVerifier{err: &verify.Error{Reason: verify.ReasonFetchFailed, Err: errors.New("connection refused")}}
	service := testService(now, fake, verifier)

	for i := 0; i < 3; i++ {
		fake.mu.Lock()
		fake.due[0].ConsecutiveFailures = i
		fake.mu.Unlock()
		if _, err := service.RunOnce(context.Background()); err != nil {
			t.Fatalf("RunOnce %d: %v", i, err)
		}
	}

	if len(fake.failureCalls) != 3 {
		t.Fatalf("failure calls = %+v", fake.failureCalls)
	}
	wantDelays := []time.Duration{10 * time.Minute, 20 * time.Minute, 40 * time.Minute}
	for i, call := range fake.failureCalls {
		if call.NestID != testNestID || !call.Now.Equal(now) {
			t.Errorf("failure call %d = %+v", i, call)
		}
		if call.Threshold != DefaultFailureThreshold {
			t.Errorf("failure call %d threshold = %d", i, call.Threshold)
		}
		if !call.Next.Equal(now.Add(wantDelays[i])) {
			t.Errorf("failure call %d next = %v, want %v", i, call.Next, now.Add(wantDelays[i]))
		}
		if !strings.HasPrefix(call.LastError, "fetch_failed") {
			t.Errorf("failure call %d last error = %q", i, call.LastError)
		}
	}

	snapshot := service.Stats()
	if snapshot.Checks != 3 || snapshot.Failures != 3 || snapshot.Successes != 0 {
		t.Errorf("metrics = %+v", snapshot)
	}
	if snapshot.MarkedUnreachable != 1 || snapshot.RestoredListed != 0 {
		t.Errorf("transition metrics = %+v", snapshot)
	}
}

func TestSuccessfulCheckRecoversUnreachable(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	nest := testDueNest()
	nest.Status = store.StatusUnreachable
	nest.ConsecutiveFailures = 3
	fake := &fakeStore{due: []store.DueNest{nest}, successStatus: store.StatusListed}
	service := testService(now, fake, &fakeVerifier{})

	if _, err := service.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if len(fake.successCalls) != 1 || !fake.successCalls[0].Next.Equal(now.Add(5*time.Minute)) {
		t.Fatalf("success calls = %+v", fake.successCalls)
	}
	snapshot := service.Stats()
	if snapshot.RestoredListed != 1 || snapshot.MarkedUnreachable != 0 {
		t.Errorf("transition metrics = %+v", snapshot)
	}
}

func TestRunOnceClaimError(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	fake := &fakeStore{claimErr: errors.New("database unavailable")}
	service := testService(now, fake, &fakeVerifier{})

	if _, err := service.RunOnce(context.Background()); err == nil {
		t.Fatal("RunOnce succeeded")
	}
	snapshot := service.Stats()
	if snapshot.Cycles != 0 || snapshot.CycleErrors != 1 {
		t.Errorf("metrics = %+v", snapshot)
	}
}

func TestCheckNow(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	fake := &fakeStore{nests: map[string]*store.Nest{
		testNestID: {
			NestID:    testNestID,
			URL:       "https://nest.example.test",
			PublicKey: "11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo",
			Status:    store.StatusListed,
		},
	}}
	verifier := &fakeVerifier{}
	service := testService(now, fake, verifier)

	result, err := service.CheckNow(context.Background(), testNestID)
	if err != nil {
		t.Fatalf("CheckNow: %v", err)
	}
	if !result.Reachable || result.Status != store.StatusListed {
		t.Errorf("result = %+v", result)
	}
	if len(fake.successCalls) != 1 || !fake.successCalls[0].Next.Equal(now.Add(5*time.Minute)) {
		t.Errorf("success calls = %+v", fake.successCalls)
	}

	verifier.err = &verify.Error{Reason: verify.ReasonFetchFailed, Err: errors.New("offline")}
	fake.failureResults = []store.HealthResult{{Status: store.StatusUnreachable, ConsecutiveFailures: 3}}
	result, err = service.CheckNow(context.Background(), testNestID)
	if err != nil {
		t.Fatalf("CheckNow failure: %v", err)
	}
	if result.Reachable || result.Status != store.StatusUnreachable || result.Error == "" {
		t.Errorf("failure result = %+v", result)
	}

	fake.nests["nst_01ARZ3NDEKTSV4RRFFQ69G5FAW"] = &store.Nest{NestID: "nst_01ARZ3NDEKTSV4RRFFQ69G5FAW", Status: store.StatusDelisted}
	if _, err := service.CheckNow(context.Background(), "nst_01ARZ3NDEKTSV4RRFFQ69G5FAW"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("CheckNow delisted = %v, want ErrNotFound", err)
	}
	if _, err := service.CheckNow(context.Background(), "nst_01ARZ3NDEKTSV4RRFFQ69G5FAZ"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("CheckNow unknown = %v, want ErrNotFound", err)
	}
}

func TestFailureDelayCaps(t *testing.T) {
	service := New(Options{Interval: 5 * time.Minute})
	cases := []struct {
		failures int
		want     time.Duration
	}{
		{failures: 0, want: 10 * time.Minute},
		{failures: 1, want: 10 * time.Minute},
		{failures: 2, want: 20 * time.Minute},
		{failures: 3, want: 40 * time.Minute},
		{failures: 10, want: 40 * time.Minute},
	}
	for _, tc := range cases {
		if got := service.failureDelay(tc.failures); got != tc.want {
			t.Errorf("failureDelay(%d) = %v, want %v", tc.failures, got, tc.want)
		}
	}

	capped := New(Options{Interval: 24 * time.Hour})
	if got := capped.failureDelay(3); got != 24*time.Hour {
		t.Errorf("capped failureDelay = %v, want 24h", got)
	}
}

func TestRunStopsOnCancel(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	service := testService(now, &fakeStore{}, &fakeVerifier{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		service.Run(ctx)
	}()

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop after cancellation")
	}
}
