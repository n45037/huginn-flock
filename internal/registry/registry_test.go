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

package registry

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/huginn/huginn-flock/internal/store"
	"github.com/huginn/huginn-flock/internal/verify"
)

const (
	fixtureNestID = "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	otherNestID   = "nst_01ARZ3NDEKTSV4RRFFQ69G5FAW"
	nestURL       = "https://nest.example.test"
	newNestURL    = "https://nest.example.test/community"
)

var fixedNow = time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

func timestamp(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

type fakeStore struct {
	challenges map[string]*store.Challenge
	hashes     map[string]string
	nests      map[string]*store.Nest
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		challenges: map[string]*store.Challenge{},
		hashes:     map[string]string{},
		nests:      map[string]*store.Nest{},
	}
}

func cloneNest(nest *store.Nest) *store.Nest {
	clone := *nest
	clone.APIVersions = append([]string(nil), nest.APIVersions...)
	clone.GatewayVersions = append([]string(nil), nest.GatewayVersions...)
	clone.Tags = append([]string(nil), nest.Tags...)
	clone.Features = make(map[string]bool, len(nest.Features))
	for key, value := range nest.Features {
		clone.Features[key] = value
	}
	if nest.Limits != nil {
		value := *nest.Limits
		clone.Limits = &value
	}
	if nest.Software != nil {
		value := *nest.Software
		clone.Software = &value
	}
	if nest.Description != nil {
		value := *nest.Description
		clone.Description = &value
	}
	if nest.IconURL != nil {
		value := *nest.IconURL
		clone.IconURL = &value
	}
	return &clone
}

func (f *fakeStore) CreateChallenge(_ context.Context, id, nestID, action, url string, hash []byte, expiresAt time.Time) error {
	key := string(hash)
	if _, ok := f.hashes[key]; ok {
		return store.ErrConflict
	}
	f.challenges[id] = &store.Challenge{
		ID:        id,
		NestID:    nestID,
		Action:    action,
		URL:       url,
		ExpiresAt: expiresAt,
	}
	f.hashes[key] = id
	return nil
}

func (f *fakeStore) LookupChallenge(_ context.Context, hash []byte) (*store.Challenge, error) {
	id, ok := f.hashes[string(hash)]
	if !ok {
		return nil, store.ErrNotFound
	}
	challenge := *f.challenges[id]
	return &challenge, nil
}

func (f *fakeStore) ConsumeChallenge(_ context.Context, id string, now time.Time) (bool, error) {
	challenge, ok := f.challenges[id]
	if !ok || challenge.UsedAt != nil || !challenge.ExpiresAt.After(now) {
		return false, nil
	}
	used := now
	challenge.UsedAt = &used
	return true, nil
}

func (f *fakeStore) CountActiveChallenges(_ context.Context, nestID string, now time.Time) (int, error) {
	count := 0
	for _, challenge := range f.challenges {
		if challenge.NestID == nestID && challenge.UsedAt == nil && challenge.ExpiresAt.After(now) {
			count++
		}
	}
	return count, nil
}

func (f *fakeStore) GetNest(_ context.Context, nestID string) (*store.Nest, error) {
	nest, ok := f.nests[nestID]
	if !ok {
		return nil, store.ErrNotFound
	}
	return cloneNest(nest), nil
}

func (f *fakeStore) CreateNest(_ context.Context, nest *store.Nest) error {
	if _, ok := f.nests[nest.NestID]; ok {
		return store.ErrConflict
	}
	for _, existing := range f.nests {
		if existing.URL == nest.URL && existing.Status != store.StatusDelisted {
			return store.ErrConflict
		}
	}
	f.nests[nest.NestID] = cloneNest(nest)
	return nil
}

func (f *fakeStore) UpdateNest(_ context.Context, nest *store.Nest) error {
	existing, ok := f.nests[nest.NestID]
	if !ok || existing.Status == store.StatusDelisted {
		return store.ErrNotFound
	}
	for id, other := range f.nests {
		if id != nest.NestID && other.URL == nest.URL && other.Status != store.StatusDelisted {
			return store.ErrConflict
		}
	}
	f.nests[nest.NestID] = cloneNest(nest)
	return nil
}

func (f *fakeStore) DeleteNest(_ context.Context, nestID string) error {
	nest, ok := f.nests[nestID]
	if !ok {
		return nil
	}
	if nest.Status == store.StatusDelisted {
		return store.ErrConflict
	}
	delete(f.nests, nestID)
	return nil
}

type fakeVerifier struct {
	doc    *verify.Document
	err    error
	calls  int
	expect verify.Expectation
}

func (f *fakeVerifier) Verify(_ context.Context, _ string, expect verify.Expectation) (*verify.Document, error) {
	f.calls++
	f.expect = expect
	if f.err != nil {
		return nil, f.err
	}
	return f.doc, nil
}

type signer struct {
	private ed25519.PrivateKey
	public  string
}

func newSigner(t *testing.T) *signer {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	return &signer{
		private: private,
		public:  base64.RawURLEncoding.EncodeToString(public),
	}
}

func (s *signer) sign(action SignedAction, challenge string) SignedAction {
	action.PublicKey = s.public
	action.Challenge = challenge
	if action.Timestamp == "" {
		action.Timestamp = timestamp(fixedNow)
	}
	message := CanonicalBytes(action.Action, action.NestID, action.URL, action.Challenge, action.Timestamp)
	action.Signature = base64.RawURLEncoding.EncodeToString(ed25519.Sign(s.private, message))
	return action
}

type sequenceReader struct {
	next byte
}

func (r *sequenceReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = r.next
		r.next++
	}
	return len(p), nil
}

func newTestService(t *testing.T, fake *fakeStore, verifier *fakeVerifier, opts ...func(*Options)) *Service {
	t.Helper()
	options := Options{
		Store:    fake,
		Verifier: verifier,
		Clock:    func() time.Time { return fixedNow },
		Random:   &sequenceReader{},
	}
	for _, apply := range opts {
		apply(&options)
	}
	return New(options)
}

func testDocument(url, publicKey string) *verify.Document {
	description := "A test-only nest."
	return &verify.Document{
		SpecVersion: "1.0.0-rc.1",
		Nest: verify.Nest{
			ID:          fixtureNestID,
			Name:        "Example Nest",
			Description: &description,
			PublicURL:   url,
		},
		PublicKey: publicKey,
		Tags:      []string{"gaming", "community"},
		Software:  &verify.Software{Name: "huginn-nest", Version: "0.1.0"},
		API:       verify.API{Versions: []string{"v1"}, BaseURL: url + "/api/v1"},
		Gateway:   verify.Gateway{Versions: []string{"1"}, URL: "wss://nest.example.test/gateway/v1"},
		Features:  map[string]bool{"flock_registration": true},
		Limits:    &verify.Limits{MessageLength: 4000, AttachmentMB: 25},
	}
}

func issue(t *testing.T, service *Service, action, nestID, url string) *ChallengeResponse {
	t.Helper()
	challenge, err := service.IssueChallenge(context.Background(), ChallengeRequest{
		NestID: nestID,
		Action: action,
		URL:    url,
	})
	if err != nil {
		t.Fatalf("IssueChallenge: %v", err)
	}
	return challenge
}

func mustKind(t *testing.T, err error, want Kind) *Error {
	t.Helper()
	if err == nil {
		t.Fatalf("error is nil, want %s", want)
	}
	if got := KindOf(err); got != want {
		t.Fatalf("kind = %s, want %s (err: %v)", got, want, err)
	}
	var registryErr *Error
	if !errors.As(err, &registryErr) {
		t.Fatalf("error %T is not *registry.Error", err)
	}
	return registryErr
}

func TestCanonicalBytes(t *testing.T) {
	got := string(CanonicalBytes("register", fixtureNestID, nestURL, "challenge", "2026-12-08T12:00:00.000Z"))
	want := "huginn-flock-v1\nregister\n" + fixtureNestID + "\n" + nestURL + "\nchallenge\n2026-12-08T12:00:00.000Z"
	if got != want {
		t.Errorf("CanonicalBytes = %q, want %q", got, want)
	}
	if strings.HasSuffix(got, "\n") {
		t.Error("canonical bytes must not end with a newline")
	}
}

func TestIssueChallenge(t *testing.T) {
	fake := newFakeStore()
	service := newTestService(t, fake, &fakeVerifier{})

	challenge := issue(t, service, store.ActionRegister, fixtureNestID, nestURL)
	if len(challenge.Challenge) != 43 {
		t.Errorf("challenge length = %d, want 43", len(challenge.Challenge))
	}
	raw, err := base64.RawURLEncoding.DecodeString(challenge.Challenge)
	if err != nil || len(raw) != 32 {
		t.Errorf("challenge is not 32 base64url bytes: %v", err)
	}
	if !challenge.ExpiresAt.Equal(fixedNow.Add(ChallengeTTL)) {
		t.Errorf("expires_at = %v", challenge.ExpiresAt)
	}
	if challenge.NestID != fixtureNestID || challenge.Action != store.ActionRegister || challenge.URL != nestURL {
		t.Errorf("challenge binding = %+v", challenge)
	}
	if len(fake.challenges) != 1 {
		t.Fatalf("stored challenges = %d", len(fake.challenges))
	}
	for _, stored := range fake.challenges {
		hash := sha256.Sum256([]byte(challenge.Challenge))
		if string(hash[:]) != string(hashFor(fake, stored.ID)) {
			t.Error("stored hash does not match the challenge")
		}
	}
}

func hashFor(fake *fakeStore, id string) []byte {
	for hash, storedID := range fake.hashes {
		if storedID == id {
			return []byte(hash)
		}
	}
	return nil
}

func TestIssueChallengeValidation(t *testing.T) {
	service := newTestService(t, newFakeStore(), &fakeVerifier{})
	tests := []struct {
		name    string
		request ChallengeRequest
		field   string
	}{
		{name: "bad nest id", request: ChallengeRequest{NestID: "nst_bad", Action: store.ActionRegister, URL: nestURL}, field: "nest_id"},
		{name: "bad action", request: ChallengeRequest{NestID: fixtureNestID, Action: "frobnicate", URL: nestURL}, field: "action"},
		{name: "bad url", request: ChallengeRequest{NestID: fixtureNestID, Action: store.ActionRegister, URL: "https://nest.example.test/"}, field: "url"},
		{name: "plain http", request: ChallengeRequest{NestID: fixtureNestID, Action: store.ActionRegister, URL: "http://nest.example.test"}, field: "url"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := service.IssueChallenge(context.Background(), tt.request)
			registryErr := mustKind(t, err, KindInvalidRequest)
			if registryErr.Field != tt.field {
				t.Errorf("field = %q, want %q", registryErr.Field, tt.field)
			}
		})
	}
}

func TestIssueChallengeBoundsOutstanding(t *testing.T) {
	service := newTestService(t, newFakeStore(), &fakeVerifier{}, func(opts *Options) {
		opts.MaxOutstanding = 1
	})
	issue(t, service, store.ActionRegister, fixtureNestID, nestURL)
	_, err := service.IssueChallenge(context.Background(), ChallengeRequest{
		NestID: fixtureNestID,
		Action: store.ActionRegister,
		URL:    nestURL,
	})
	_ = mustKind(t, err, KindRateLimited)
}

func TestRegisterSuccess(t *testing.T) {
	s := newSigner(t)
	fake := newFakeStore()
	verifier := &fakeVerifier{doc: testDocument(nestURL, s.public)}
	service := newTestService(t, fake, verifier)

	challenge := issue(t, service, store.ActionRegister, fixtureNestID, nestURL)
	action := s.sign(SignedAction{
		NestID: fixtureNestID,
		Action: store.ActionRegister,
		URL:    nestURL,
	}, challenge.Challenge)

	nest, err := service.Register(context.Background(), action)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if nest.NestID != fixtureNestID || nest.URL != nestURL || nest.Status != store.StatusListed {
		t.Errorf("nest = %+v", nest)
	}
	if !reflect.DeepEqual(nest.Tags, []string{"community", "gaming"}) {
		t.Errorf("tags = %v", nest.Tags)
	}
	if verifier.calls != 1 {
		t.Errorf("verifier calls = %d", verifier.calls)
	}
	if verifier.expect.NestID != fixtureNestID || verifier.expect.URL != nestURL || verifier.expect.PublicKey != s.public {
		t.Errorf("verifier expectation = %+v", verifier.expect)
	}
	if len(fake.nests) != 1 {
		t.Errorf("stored nests = %d", len(fake.nests))
	}
	if !nest.VerifiedAt.Equal(fixedNow) || !nest.LastSeenAt.Equal(fixedNow) {
		t.Errorf("timestamps = %v %v", nest.VerifiedAt, nest.LastSeenAt)
	}
}

func TestRegisterReplay(t *testing.T) {
	s := newSigner(t)
	fake := newFakeStore()
	service := newTestService(t, fake, &fakeVerifier{doc: testDocument(nestURL, s.public)})
	challenge := issue(t, service, store.ActionRegister, fixtureNestID, nestURL)
	action := s.sign(SignedAction{NestID: fixtureNestID, Action: store.ActionRegister, URL: nestURL}, challenge.Challenge)

	if _, err := service.Register(context.Background(), action); err != nil {
		t.Fatalf("Register: %v", err)
	}
	_, err := service.Register(context.Background(), action)
	_ = mustKind(t, err, KindChallengeExpired)
}

func TestRegisterBadSignatureDoesNotConsume(t *testing.T) {
	s := newSigner(t)
	fake := newFakeStore()
	verifier := &fakeVerifier{doc: testDocument(nestURL, s.public)}
	service := newTestService(t, fake, verifier)
	challenge := issue(t, service, store.ActionRegister, fixtureNestID, nestURL)
	action := s.sign(SignedAction{NestID: fixtureNestID, Action: store.ActionRegister, URL: nestURL}, challenge.Challenge)

	action.Signature = base64.RawURLEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))
	_, err := service.Register(context.Background(), action)
	_ = mustKind(t, err, KindInvalidSignature)

	active, _ := fake.CountActiveChallenges(context.Background(), fixtureNestID, fixedNow)
	if active != 1 {
		t.Errorf("active challenges = %d, want 1", active)
	}
	if len(fake.nests) != 0 {
		t.Error("a failed signature created a listing")
	}
}

func TestRegisterChallengeBindingMismatch(t *testing.T) {
	s := newSigner(t)
	fake := newFakeStore()
	service := newTestService(t, fake, &fakeVerifier{doc: testDocument(newNestURL, s.public)})
	challenge := issue(t, service, store.ActionRegister, fixtureNestID, nestURL)
	action := s.sign(SignedAction{NestID: fixtureNestID, Action: store.ActionRegister, URL: newNestURL}, challenge.Challenge)

	_, err := service.Register(context.Background(), action)
	_ = mustKind(t, err, KindChallengeExpired)
}

func TestRegisterTimestampWindow(t *testing.T) {
	s := newSigner(t)
	fake := newFakeStore()
	service := newTestService(t, fake, &fakeVerifier{doc: testDocument(nestURL, s.public)})
	challenge := issue(t, service, store.ActionRegister, fixtureNestID, nestURL)
	action := s.sign(SignedAction{
		NestID:    fixtureNestID,
		Action:    store.ActionRegister,
		URL:       nestURL,
		Timestamp: timestamp(fixedNow.Add(-301 * time.Second)),
	}, challenge.Challenge)

	_, err := service.Register(context.Background(), action)
	_ = mustKind(t, err, KindInvalidSignature)
	active, _ := fake.CountActiveChallenges(context.Background(), fixtureNestID, fixedNow)
	if active != 1 {
		t.Errorf("active challenges = %d, want 1", active)
	}
}

func TestRegisterExistingConflict(t *testing.T) {
	s := newSigner(t)
	fake := newFakeStore()
	fake.nests[fixtureNestID] = &store.Nest{NestID: fixtureNestID, URL: nestURL, Status: store.StatusListed, PublicKey: s.public}
	verifier := &fakeVerifier{doc: testDocument(nestURL, s.public)}
	service := newTestService(t, fake, verifier)
	challenge := issue(t, service, store.ActionRegister, fixtureNestID, nestURL)
	action := s.sign(SignedAction{NestID: fixtureNestID, Action: store.ActionRegister, URL: nestURL}, challenge.Challenge)

	_, err := service.Register(context.Background(), action)
	_ = mustKind(t, err, KindConflict)
	if verifier.calls != 0 {
		t.Errorf("verifier calls = %d, want 0", verifier.calls)
	}
}

func TestRegisterVerificationFailure(t *testing.T) {
	s := newSigner(t)
	fake := newFakeStore()
	verifier := &fakeVerifier{err: &verify.Error{Reason: verify.ReasonSchemaInvalid}}
	service := newTestService(t, fake, verifier)
	challenge := issue(t, service, store.ActionRegister, fixtureNestID, nestURL)
	action := s.sign(SignedAction{NestID: fixtureNestID, Action: store.ActionRegister, URL: nestURL}, challenge.Challenge)

	_, err := service.Register(context.Background(), action)
	registryErr := mustKind(t, err, KindVerificationFailed)
	if registryErr.Reason != verify.ReasonSchemaInvalid || registryErr.URL != nestURL {
		t.Errorf("verification error = %+v", registryErr)
	}
	if len(fake.nests) != 0 {
		t.Error("verification failure created a listing")
	}
}

func seedNest(fake *fakeStore, signer *signer, status string) {
	fake.nests[fixtureNestID] = &store.Nest{
		NestID:    fixtureNestID,
		URL:       nestURL,
		Name:      "Old Name",
		PublicKey: signer.public,
		Status:    status,
		CreatedAt: fixedNow.Add(-time.Hour),
		Tags:      []string{"old"},
		Features:  map[string]bool{},
	}
}

func TestUpdateSuccess(t *testing.T) {
	s := newSigner(t)
	fake := newFakeStore()
	seedNest(fake, s, store.StatusListed)
	verifier := &fakeVerifier{doc: testDocument(newNestURL, s.public)}
	service := newTestService(t, fake, verifier)

	challenge := issue(t, service, store.ActionUpdate, fixtureNestID, newNestURL)
	action := s.sign(SignedAction{NestID: fixtureNestID, Action: store.ActionUpdate, URL: newNestURL}, challenge.Challenge)
	nest, err := service.Update(context.Background(), fixtureNestID, action)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if nest.URL != newNestURL || nest.Name != "Example Nest" {
		t.Errorf("nest = %+v", nest)
	}
	if !nest.CreatedAt.Equal(fixedNow.Add(-time.Hour)) {
		t.Errorf("created_at = %v", nest.CreatedAt)
	}
	if !nest.UpdatedAt.Equal(fixedNow) {
		t.Errorf("updated_at = %v", nest.UpdatedAt)
	}
	stored := fake.nests[fixtureNestID]
	if stored.URL != newNestURL || !reflect.DeepEqual(stored.Tags, []string{"community", "gaming"}) {
		t.Errorf("stored nest = %+v", stored)
	}
}

func TestUpdateCannotHijackByChangingURLAndKey(t *testing.T) {
	owner := newSigner(t)
	attacker := newSigner(t)
	fake := newFakeStore()
	seedNest(fake, owner, store.StatusListed)
	verifier := &fakeVerifier{doc: testDocument(newNestURL, attacker.public)}
	service := newTestService(t, fake, verifier)

	challenge := issue(t, service, store.ActionUpdate, fixtureNestID, newNestURL)
	action := attacker.sign(SignedAction{NestID: fixtureNestID, Action: store.ActionUpdate, URL: newNestURL}, challenge.Challenge)

	_, err := service.Update(context.Background(), fixtureNestID, action)
	_ = mustKind(t, err, KindInvalidSignature)
	if verifier.calls != 0 {
		t.Errorf("verifier calls = %d, want 0", verifier.calls)
	}
	stored := fake.nests[fixtureNestID]
	if stored.URL != nestURL || stored.PublicKey != owner.public {
		t.Errorf("listing was hijacked: %+v", stored)
	}
}

func TestUpdateKeyRotationInPlace(t *testing.T) {
	owner := newSigner(t)
	next := newSigner(t)
	fake := newFakeStore()
	seedNest(fake, owner, store.StatusListed)
	verifier := &fakeVerifier{doc: testDocument(nestURL, next.public)}
	service := newTestService(t, fake, verifier)

	challenge := issue(t, service, store.ActionUpdate, fixtureNestID, nestURL)
	action := next.sign(SignedAction{NestID: fixtureNestID, Action: store.ActionUpdate, URL: nestURL}, challenge.Challenge)
	nest, err := service.Update(context.Background(), fixtureNestID, action)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if nest.PublicKey != next.public {
		t.Errorf("public_key = %q, want rotated key", nest.PublicKey)
	}
	if verifier.expect.PublicKey != next.public {
		t.Errorf("verifier public key = %q", verifier.expect.PublicKey)
	}

	oldChallenge := issue(t, service, store.ActionDelete, fixtureNestID, nestURL)
	oldAction := owner.sign(SignedAction{NestID: fixtureNestID, Action: store.ActionDelete, URL: nestURL}, oldChallenge.Challenge)
	if err := service.Delete(context.Background(), fixtureNestID, oldAction); KindOf(err) != KindInvalidSignature {
		t.Fatalf("old key delete = %v, want invalid_signature", err)
	}

	newChallenge := issue(t, service, store.ActionDelete, fixtureNestID, nestURL)
	newAction := next.sign(SignedAction{NestID: fixtureNestID, Action: store.ActionDelete, URL: nestURL}, newChallenge.Challenge)
	if err := service.Delete(context.Background(), fixtureNestID, newAction); err != nil {
		t.Fatalf("new key delete: %v", err)
	}
}

func TestUpdateUnknownAndDelisted(t *testing.T) {
	s := newSigner(t)
	for _, status := range []string{"", store.StatusDelisted} {
		name := "unknown"
		if status != "" {
			name = "delisted"
		}
		t.Run(name, func(t *testing.T) {
			fake := newFakeStore()
			if status != "" {
				seedNest(fake, s, status)
			}
			verifier := &fakeVerifier{doc: testDocument(newNestURL, s.public)}
			service := newTestService(t, fake, verifier)
			challenge := issue(t, service, store.ActionUpdate, fixtureNestID, newNestURL)
			action := s.sign(SignedAction{NestID: fixtureNestID, Action: store.ActionUpdate, URL: newNestURL}, challenge.Challenge)

			_, err := service.Update(context.Background(), fixtureNestID, action)
			_ = mustKind(t, err, KindNotFound)
			if verifier.calls != 0 {
				t.Errorf("verifier calls = %d, want 0", verifier.calls)
			}
		})
	}
}

func TestUpdateVerificationFailureLeavesPrevious(t *testing.T) {
	s := newSigner(t)
	fake := newFakeStore()
	seedNest(fake, s, store.StatusListed)
	verifier := &fakeVerifier{err: &verify.Error{Reason: verify.ReasonIdentityMismatch}}
	service := newTestService(t, fake, verifier)
	challenge := issue(t, service, store.ActionUpdate, fixtureNestID, newNestURL)
	action := s.sign(SignedAction{NestID: fixtureNestID, Action: store.ActionUpdate, URL: newNestURL}, challenge.Challenge)

	_, err := service.Update(context.Background(), fixtureNestID, action)
	_ = mustKind(t, err, KindVerificationFailed)
	stored := fake.nests[fixtureNestID]
	if stored.URL != nestURL || stored.Name != "Old Name" || !reflect.DeepEqual(stored.Tags, []string{"old"}) {
		t.Errorf("previous listing changed: %+v", stored)
	}
}

func TestUpdatePathMismatch(t *testing.T) {
	s := newSigner(t)
	service := newTestService(t, newFakeStore(), &fakeVerifier{})
	action := s.sign(SignedAction{NestID: otherNestID, Action: store.ActionUpdate, URL: newNestURL}, "challenge")
	_, err := service.Update(context.Background(), fixtureNestID, action)
	registryErr := mustKind(t, err, KindInvalidRequest)
	if registryErr.Field != "nest_id" {
		t.Errorf("field = %q", registryErr.Field)
	}
}

func TestDeleteSuccess(t *testing.T) {
	s := newSigner(t)
	fake := newFakeStore()
	seedNest(fake, s, store.StatusListed)
	service := newTestService(t, fake, &fakeVerifier{})
	challenge := issue(t, service, store.ActionDelete, fixtureNestID, nestURL)
	action := s.sign(SignedAction{NestID: fixtureNestID, Action: store.ActionDelete, URL: nestURL}, challenge.Challenge)

	if err := service.Delete(context.Background(), fixtureNestID, action); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, ok := fake.nests[fixtureNestID]; ok {
		t.Error("listing was not deleted")
	}
}

func TestDeleteUnknownIsIdempotent(t *testing.T) {
	s := newSigner(t)
	fake := newFakeStore()
	service := newTestService(t, fake, &fakeVerifier{})
	challenge := issue(t, service, store.ActionDelete, fixtureNestID, nestURL)
	action := s.sign(SignedAction{NestID: fixtureNestID, Action: store.ActionDelete, URL: nestURL}, challenge.Challenge)

	if err := service.Delete(context.Background(), fixtureNestID, action); err != nil {
		t.Fatalf("Delete: %v", err)
	}
}

func TestDeleteWrongKey(t *testing.T) {
	owner := newSigner(t)
	attacker := newSigner(t)
	fake := newFakeStore()
	seedNest(fake, owner, store.StatusListed)
	service := newTestService(t, fake, &fakeVerifier{})
	challenge := issue(t, service, store.ActionDelete, fixtureNestID, nestURL)
	action := attacker.sign(SignedAction{NestID: fixtureNestID, Action: store.ActionDelete, URL: nestURL}, challenge.Challenge)

	err := service.Delete(context.Background(), fixtureNestID, action)
	_ = mustKind(t, err, KindInvalidSignature)
	if _, ok := fake.nests[fixtureNestID]; !ok {
		t.Error("listing was deleted by the wrong key")
	}
}

func TestDeleteDelisted(t *testing.T) {
	s := newSigner(t)
	fake := newFakeStore()
	seedNest(fake, s, store.StatusDelisted)
	service := newTestService(t, fake, &fakeVerifier{})
	challenge := issue(t, service, store.ActionDelete, fixtureNestID, nestURL)
	action := s.sign(SignedAction{NestID: fixtureNestID, Action: store.ActionDelete, URL: nestURL}, challenge.Challenge)

	err := service.Delete(context.Background(), fixtureNestID, action)
	_ = mustKind(t, err, KindConflict)
	if _, ok := fake.nests[fixtureNestID]; !ok {
		t.Error("delisted listing was owner-deleted")
	}
}

func TestActionMismatch(t *testing.T) {
	s := newSigner(t)
	service := newTestService(t, newFakeStore(), &fakeVerifier{})
	action := s.sign(SignedAction{NestID: fixtureNestID, Action: store.ActionUpdate, URL: nestURL}, "challenge")
	if err := service.Delete(context.Background(), fixtureNestID, action); KindOf(err) != KindInvalidRequest {
		t.Fatalf("kind = %s, want invalid_request", KindOf(err))
	}
}

func TestVerifyWellKnownReasonFallback(t *testing.T) {
	s := newSigner(t)
	fake := newFakeStore()
	service := newTestService(t, fake, &fakeVerifier{err: errors.New("boom")})
	challenge := issue(t, service, store.ActionRegister, fixtureNestID, nestURL)
	action := s.sign(SignedAction{NestID: fixtureNestID, Action: store.ActionRegister, URL: nestURL}, challenge.Challenge)

	_, err := service.Register(context.Background(), action)
	registryErr := mustKind(t, err, KindVerificationFailed)
	if registryErr.Reason != verify.ReasonFetchFailed {
		t.Errorf("reason = %q", registryErr.Reason)
	}
}
