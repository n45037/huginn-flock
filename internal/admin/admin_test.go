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

package admin

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/huginn/huginn-flock/internal/store"
)

type fakeStore struct {
	syncSpecs     []store.AdminTokenSpec
	syncErr       error
	tokens        []store.AdminToken
	listErr       error
	createParams  store.CreateReportParams
	createdReport *store.Report
	createErr     error

	nestListQuery store.AdminNestQuery
	nests         []store.Nest
	nestListErr   error
	moderation    store.NestModeration
	moderatedNest *store.Nest
	moderateErr   error

	reportListQuery store.ReportQuery
	reports         []store.Report
	reportListErr   error
	reportUpdate    store.ReportStatusUpdate
	updatedReport   *store.Report
	reportUpdateErr error
}

func (f *fakeStore) SyncAdminTokens(_ context.Context, specs []store.AdminTokenSpec, _ time.Time) error {
	f.syncSpecs = specs
	return f.syncErr
}

func (f *fakeStore) ListActiveAdminTokens(context.Context) ([]store.AdminToken, error) {
	return f.tokens, f.listErr
}

func (f *fakeStore) CreateReport(_ context.Context, params store.CreateReportParams) (*store.Report, error) {
	f.createParams = params
	return f.createdReport, f.createErr
}

func (f *fakeStore) ListReports(_ context.Context, query store.ReportQuery) ([]store.Report, error) {
	f.reportListQuery = query
	return f.reports, f.reportListErr
}

func (f *fakeStore) UpdateReportStatus(_ context.Context, update store.ReportStatusUpdate) (*store.Report, error) {
	f.reportUpdate = update
	return f.updatedReport, f.reportUpdateErr
}

func (f *fakeStore) ListAdminNests(_ context.Context, query store.AdminNestQuery) ([]store.Nest, error) {
	f.nestListQuery = query
	return f.nests, f.nestListErr
}

func (f *fakeStore) ModerateNest(_ context.Context, moderation store.NestModeration) (*store.Nest, error) {
	f.moderation = moderation
	return f.moderatedNest, f.moderateErr
}

func TestHashToken(t *testing.T) {
	first := HashToken("operator-token-0123456789abcdef")
	second := HashToken("operator-token-0123456789abcdef")
	other := HashToken("operator-token-0123456789abcdee")

	if len(first) != 32 {
		t.Fatalf("hash length = %d, want 32", len(first))
	}
	if !bytes.Equal(first, second) {
		t.Error("hash is not deterministic")
	}
	if bytes.Equal(first, other) {
		t.Error("different tokens produced the same hash")
	}
}

func TestProvisionDefaultsToAdminCapability(t *testing.T) {
	fake := &fakeStore{}
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	service, err := New(Options{Store: fake, Now: func() time.Time { return now }, ReportHashSalt: []byte("test-report-salt")})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if err := service.Provision(context.Background(), []TokenConfig{{
		Token: "operator-token-0123456789abcdef",
		Label: "primary",
	}}); err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if len(fake.syncSpecs) != 1 {
		t.Fatalf("specs = %d, want 1", len(fake.syncSpecs))
	}
	spec := fake.syncSpecs[0]
	if !bytes.Equal(spec.Hash, HashToken("operator-token-0123456789abcdef")) {
		t.Error("provisioned hash does not match the token digest")
	}
	if spec.Label != "primary" {
		t.Errorf("label = %q, want primary", spec.Label)
	}
	if len(spec.Capabilities) != 1 || spec.Capabilities[0] != CapabilityAdmin {
		t.Errorf("capabilities = %v, want [admin]", spec.Capabilities)
	}
	if spec.ID == "" {
		t.Error("provisioned token has no ID")
	}
}

func TestProvisionRejectsEmptyToken(t *testing.T) {
	service, err := New(Options{Store: &fakeStore{}, ReportHashSalt: []byte("test-report-salt")})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := service.Provision(context.Background(), []TokenConfig{{Token: ""}}); err == nil {
		t.Fatal("expected error for an empty token")
	}
}

func TestAuthenticate(t *testing.T) {
	fullToken := "full-operator-token-0123456789"
	readToken := "read-only-token-0123456789abc"
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	fake := &fakeStore{tokens: []store.AdminToken{
		{
			ID:           "adt_01ARZ3NDEKTSV4RRFFQ69G5FAV",
			Hash:         HashToken(fullToken),
			Label:        "primary",
			Capabilities: []string{CapabilityAdmin},
			CreatedAt:    now,
		},
		{
			ID:           "adt_01ARZ3NDEKTSV4RRFFQ69G5FAW",
			Hash:         HashToken(readToken),
			Label:        "dashboards",
			Capabilities: []string{CapabilityReadOnly},
			CreatedAt:    now,
		},
	}}
	service, err := New(Options{Store: fake, Now: func() time.Time { return now }, ReportHashSalt: []byte("test-report-salt")})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	tests := []struct {
		name     string
		token    string
		wantID   string
		wantErr  error
		wantRead bool
		wantFull bool
	}{
		{
			name:     "full token",
			token:    fullToken,
			wantID:   "adt_01ARZ3NDEKTSV4RRFFQ69G5FAV",
			wantRead: true,
			wantFull: true,
		},
		{
			name:     "read-only token",
			token:    readToken,
			wantID:   "adt_01ARZ3NDEKTSV4RRFFQ69G5FAW",
			wantRead: true,
			wantFull: false,
		},
		{name: "unknown token", token: "not-a-configured-token-012345", wantErr: ErrUnauthorized},
		{name: "empty token", token: "", wantErr: ErrUnauthorized},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			principal, err := service.Authenticate(context.Background(), tt.token)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("error = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Authenticate: %v", err)
			}
			if principal.TokenID != tt.wantID {
				t.Errorf("token id = %q, want %q", principal.TokenID, tt.wantID)
			}
			if got := principal.Has(PermissionRead); got != tt.wantRead {
				t.Errorf("Has(read) = %v, want %v", got, tt.wantRead)
			}
			if got := principal.Has(PermissionAdmin); got != tt.wantFull {
				t.Errorf("Has(admin) = %v, want %v", got, tt.wantFull)
			}
		})
	}
}

func TestAuthenticateStoreFailure(t *testing.T) {
	fake := &fakeStore{listErr: errors.New("database down")}
	service, err := New(Options{Store: fake, ReportHashSalt: []byte("test-report-salt")})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := service.Authenticate(context.Background(), "some-token-0123456789abcdef"); err == nil ||
		errors.Is(err, ErrUnauthorized) {
		t.Fatalf("error = %v, want an internal failure", err)
	}
}

func TestPrincipalHas(t *testing.T) {
	var nilPrincipal *Principal
	if nilPrincipal.Has(PermissionRead) {
		t.Error("nil principal must not authorize")
	}
	unknown := &Principal{Capabilities: []string{"something_else"}}
	if unknown.Has(PermissionRead) || unknown.Has(PermissionAdmin) {
		t.Error("unknown capability must not authorize")
	}
}
