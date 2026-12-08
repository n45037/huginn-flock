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

package verify

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"
)

type staticResolver map[string][]netip.Addr

func (r staticResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	addrs, ok := r[host]
	if !ok {
		return nil, fmt.Errorf("no address for %q", host)
	}
	return addrs, nil
}

func testTLSClient(srv *httptest.Server, opts Options) *Client {
	opts.AllowLoopbackAddresses = true
	opts.TLSConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	return New(opts)
}

func testDocument(t *testing.T, publicURL string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile("../../spec/fixtures/golden/nest/well-known.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	nest, ok := doc["nest"].(map[string]any)
	if !ok {
		t.Fatal("fixture nest is not an object")
	}
	nest["public_url"] = publicURL
	return doc
}

func fixtureExpectation(t *testing.T) Expectation {
	t.Helper()
	return Expectation{
		NestID:    "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		PublicKey: "11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo",
	}
}

func TestFetchValidDocument(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/huginn" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("accept = %q", got)
		}
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("authorization header leaked: %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(testDocument(t, srv.URL)); err != nil {
			t.Errorf("encode: %v", err)
		}
	}))
	defer srv.Close()

	client := testTLSClient(srv, Options{})
	doc, err := client.Verify(context.Background(), srv.URL, fixtureExpectation(t))
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if doc.Nest.ID != "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV" {
		t.Errorf("nest.id = %q", doc.Nest.ID)
	}
	if doc.API.BaseURL != "https://nest.example.test/api/v1" {
		t.Errorf("api.base_url = %q", doc.API.BaseURL)
	}
	if len(doc.Tags) != 2 {
		t.Errorf("tags = %v", doc.Tags)
	}
}

func TestVerifyIdentityMismatch(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(testDocument(t, srv.URL)); err != nil {
			t.Errorf("encode: %v", err)
		}
	}))
	defer srv.Close()

	client := testTLSClient(srv, Options{})
	valid := fixtureExpectation(t)
	valid.URL = srv.URL

	tests := []struct {
		name   string
		mutate func(*Expectation)
	}{
		{name: "nest id", mutate: func(e *Expectation) { e.NestID = "nst_01ARZ3NDEKTSV4RRFFQ69G5FAW" }},
		{name: "public key", mutate: func(e *Expectation) {
			e.PublicKey = "21qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo"
		}},
		{name: "url", mutate: func(e *Expectation) { e.URL = "https://other.example.test" }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			expect := valid
			tt.mutate(&expect)
			_, err := client.Verify(context.Background(), srv.URL, expect)
			if ReasonOf(err) != ReasonIdentityMismatch {
				t.Fatalf("err = %v, want identity_mismatch", err)
			}
		})
	}
}

func TestFetchRejectsLoopbackByDefault(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	client := New(Options{TLSConfig: srv.Client().Transport.(*http.Transport).TLSClientConfig})
	_, err := client.Fetch(context.Background(), srv.URL)
	if ReasonOf(err) != ReasonFetchFailed {
		t.Fatalf("err = %v, want fetch_failed", err)
	}
}

func TestFetchRejectsPrivateResolution(t *testing.T) {
	client := New(Options{
		Resolver: staticResolver{"nest.example.test": {netip.MustParseAddr("10.0.0.5")}},
	})
	_, err := client.Fetch(context.Background(), "https://nest.example.test")
	if ReasonOf(err) != ReasonFetchFailed {
		t.Fatalf("err = %v, want fetch_failed", err)
	}
	if !strings.Contains(err.Error(), "non-public") {
		t.Errorf("error = %v, want non-public address rejection", err)
	}
}

func TestFetchRejectsRedirectToPrivate(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://private.example.test/.well-known/huginn", http.StatusFound)
	}))
	defer srv.Close()

	client := testTLSClient(srv, Options{
		Resolver: staticResolver{"private.example.test": {netip.MustParseAddr("192.168.0.10")}},
	})
	_, err := client.Fetch(context.Background(), srv.URL)
	if ReasonOf(err) != ReasonFetchFailed {
		t.Fatalf("err = %v, want fetch_failed", err)
	}
}

func TestFetchRedirectLimit(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/r1":
			http.Redirect(w, r, "/r2", http.StatusFound)
		case "/r2":
			http.Redirect(w, r, "/r3", http.StatusFound)
		default:
			http.Redirect(w, r, "/r1", http.StatusFound)
		}
	}))
	defer srv.Close()

	client := testTLSClient(srv, Options{})
	_, err := client.Fetch(context.Background(), srv.URL)
	if ReasonOf(err) != ReasonFetchFailed {
		t.Fatalf("err = %v, want fetch_failed", err)
	}
	if !strings.Contains(err.Error(), "redirects") {
		t.Errorf("error = %v, want redirect limit", err)
	}
}

func TestFetchTimeout(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(100 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	client := testTLSClient(srv, Options{Timeout: 10 * time.Millisecond})
	_, err := client.Fetch(context.Background(), srv.URL)
	if ReasonOf(err) != ReasonFetchFailed {
		t.Fatalf("err = %v, want fetch_failed", err)
	}
}

func TestFetchRejectsOversizeDocument(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`"` + strings.Repeat("a", MaxDocumentBytes) + `"`))
	}))
	defer srv.Close()

	client := testTLSClient(srv, Options{})
	_, err := client.Fetch(context.Background(), srv.URL)
	if ReasonOf(err) != ReasonSchemaInvalid {
		t.Fatalf("err = %v, want schema_invalid", err)
	}
}

func TestFetchRejectsNonJSONContentType(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	client := testTLSClient(srv, Options{})
	_, err := client.Fetch(context.Background(), srv.URL)
	if ReasonOf(err) != ReasonSchemaInvalid {
		t.Fatalf("err = %v, want schema_invalid", err)
	}
}

func TestFetchRejectsNon200Status(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	client := testTLSClient(srv, Options{})
	_, err := client.Fetch(context.Background(), srv.URL)
	if ReasonOf(err) != ReasonFetchFailed {
		t.Fatalf("err = %v, want fetch_failed", err)
	}
}

func TestFetchRejectsMalformedJSON(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{`))
	}))
	defer srv.Close()

	client := testTLSClient(srv, Options{})
	_, err := client.Fetch(context.Background(), srv.URL)
	if ReasonOf(err) != ReasonSchemaInvalid {
		t.Fatalf("err = %v, want schema_invalid", err)
	}
}

func TestFetchRejectsSchemaMismatch(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(map[string]any)
	}{
		{name: "missing public key", mutate: func(doc map[string]any) { delete(doc, "public_key") }},
		{name: "bad public key", mutate: func(doc map[string]any) { doc["public_key"] = "short" }},
		{name: "empty api versions", mutate: func(doc map[string]any) {
			doc["api"].(map[string]any)["versions"] = []any{}
		}},
		{name: "bad tag", mutate: func(doc map[string]any) { doc["tags"] = []any{"Not A Tag"} }},
		{name: "missing features", mutate: func(doc map[string]any) { delete(doc, "features") }},
		{name: "bad limits", mutate: func(doc map[string]any) {
			doc["limits"].(map[string]any)["message_length"] = 0
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var srv *httptest.Server
			srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				doc := testDocument(t, srv.URL)
				tt.mutate(doc)
				w.Header().Set("Content-Type", "application/json")
				if err := json.NewEncoder(w).Encode(doc); err != nil {
					t.Errorf("encode: %v", err)
				}
			}))
			defer srv.Close()

			client := testTLSClient(srv, Options{})
			_, err := client.Fetch(context.Background(), srv.URL)
			if ReasonOf(err) != ReasonSchemaInvalid {
				t.Fatalf("err = %v, want schema_invalid", err)
			}
		})
	}
}

func TestFetchPlainHTTPNeedsExplicitPolicy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	blocked := New(Options{AllowLoopbackAddresses: true})
	if _, err := blocked.Fetch(context.Background(), srv.URL); ReasonOf(err) != ReasonFetchFailed {
		t.Fatalf("err = %v, want fetch_failed", err)
	}

	// The empty document is still schema-invalid, but the request must now
	// reach the server.
	allowed := New(Options{AllowLoopbackHTTP: true, AllowLoopbackAddresses: true})
	if _, err := allowed.Fetch(context.Background(), srv.URL); ReasonOf(err) != ReasonSchemaInvalid {
		t.Fatalf("err = %v, want schema_invalid", err)
	}
}

func TestNewDefaultsTLSMinimum(t *testing.T) {
	client := New(Options{})
	transport, ok := client.http.Transport.(*http.Transport)
	if !ok {
		t.Fatal("transport is not *http.Transport")
	}
	if transport.TLSClientConfig.MinVersion != tls.VersionTLS12 {
		t.Errorf("min TLS version = %d, want TLS 1.2", transport.TLSClientConfig.MinVersion)
	}
	if transport.Proxy != nil {
		t.Error("proxy must be disabled")
	}
}
