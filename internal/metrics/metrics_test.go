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

package metrics

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHandlerExposesMetrics(t *testing.T) {
	m := New("test-version")
	m.InFlightInc()
	m.ObserveRequest("GET", "/healthz", 200, 10*time.Millisecond)
	m.SetHealth(HealthSnapshot{
		Cycles:            3,
		CycleErrors:       1,
		Claimed:           5,
		Checks:            4,
		Successes:         3,
		Failures:          1,
		MarkedUnreachable: 1,
		RestoredListed:    2,
		AverageLatencyMS:  12.5,
		MaxLatencyMS:      40,
		QueueDepth:        2,
	})

	recorder := httptest.NewRecorder()
	m.Handler().ServeHTTP(recorder, httptest.NewRequest("GET", "/metrics", nil))
	if recorder.Code != 200 {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	body := recorder.Body.String()
	for _, want := range []string{
		`flock_http_requests_total{method="GET",route="/healthz",status="200"} 1`,
		`flock_http_in_flight_requests 1`,
		`flock_build_info{`,
		`version="test-version"`,
		`flock_health_cycles 3`,
		`flock_health_cycle_errors 1`,
		`flock_health_claimed 5`,
		`flock_health_checks 4`,
		`flock_health_successes 3`,
		`flock_health_failures 1`,
		`flock_health_marked_unreachable 1`,
		`flock_health_restored_listed 2`,
		`flock_health_average_latency_ms 12.5`,
		`flock_health_max_latency_ms 40`,
		`flock_health_queue_depth 2`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics body is missing %q\n%s", want, body)
		}
	}
}

func TestNilMetricsAreSafe(t *testing.T) {
	var m *Metrics
	m.InFlightInc()
	m.InFlightDec()
	m.ObserveRequest("GET", "/healthz", 200, time.Second)
	m.SetHealth(HealthSnapshot{})
}
