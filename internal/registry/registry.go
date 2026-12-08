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

// Package registry implements the signed nest registration, update, and delete
// flow. It does not depend on Fiber; handlers translate its errors.
package registry

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"sort"
	"time"

	"github.com/huginn/huginn-flock/internal/id"
	"github.com/huginn/huginn-flock/internal/nesturl"
	"github.com/huginn/huginn-flock/internal/store"
	"github.com/huginn/huginn-flock/internal/verify"
)

const (
	// ChallengeTTL is the protocol challenge lifetime.
	ChallengeTTL = 300 * time.Second
	// TimestampWindow is the allowed clock skew for signed actions.
	TimestampWindow = 300 * time.Second
	// DefaultMaxOutstanding bounds live challenges per nest.
	DefaultMaxOutstanding = 10
	// canonicalPrefix starts every canonical signing byte string.
	canonicalPrefix = "huginn-flock-v1"
)

// Kind classifies registry failures for the HTTP layer.
type Kind string

const (
	KindInvalidRequest     Kind = "invalid_request"
	KindInvalidSignature   Kind = "invalid_signature"
	KindChallengeExpired   Kind = "challenge_expired"
	KindNotFound           Kind = "not_found"
	KindConflict           Kind = "conflict"
	KindVerificationFailed Kind = "verification_failed"
	KindRateLimited        Kind = "rate_limited"
	KindInternal           Kind = "internal"
)

// Error is a registry failure with an optional field and verification reason.
type Error struct {
	Kind    Kind
	Message string
	Field   string
	Reason  string
	URL     string
	Err     error
}

func (e *Error) Error() string {
	if e.Err != nil {
		return string(e.Kind) + ": " + e.Message + ": " + e.Err.Error()
	}
	return string(e.Kind) + ": " + e.Message
}

func (e *Error) Unwrap() error {
	return e.Err
}

// KindOf returns the registry error kind, or KindInternal for other errors.
func KindOf(err error) Kind {
	var registryErr *Error
	if errors.As(err, &registryErr) {
		return registryErr.Kind
	}
	return KindInternal
}

func failure(kind Kind, message string, err error) *Error {
	return &Error{Kind: kind, Message: message, Err: err}
}

func invalid(field, message string) *Error {
	return &Error{Kind: KindInvalidRequest, Message: message, Field: field}
}

// Store is the persistence surface the registry needs.
type Store interface {
	CreateChallenge(ctx context.Context, id, nestID, action, url string, hash []byte, expiresAt time.Time) error
	LookupChallenge(ctx context.Context, hash []byte) (*store.Challenge, error)
	ConsumeChallenge(ctx context.Context, id string, now time.Time) (bool, error)
	CountActiveChallenges(ctx context.Context, nestID string, now time.Time) (int, error)
	GetNest(ctx context.Context, nestID string) (*store.Nest, error)
	CreateNest(ctx context.Context, nest *store.Nest) error
	UpdateNest(ctx context.Context, nest *store.Nest) error
	DeleteNest(ctx context.Context, nestID string) error
}

// Verifier is the well-known verification surface the registry needs.
type Verifier interface {
	Verify(ctx context.Context, canonicalURL string, expect verify.Expectation) (*verify.Document, error)
}

// Options configures a Service.
type Options struct {
	Store               Store
	Verifier            Verifier
	AllowLoopbackHTTP   bool
	Clock               func() time.Time
	Random              io.Reader
	IDGenerator         func(prefix string) (string, error)
	ChallengeTTL        time.Duration
	TimestampWindow     time.Duration
	MaxOutstanding      int
	RateLimitRetryAfter time.Duration
}

// Service implements challenge issuance and signed nest actions.
type Service struct {
	store               Store
	verifier            Verifier
	allowLoopbackHTTP   bool
	now                 func() time.Time
	random              io.Reader
	newID               func(string) (string, error)
	challengeTTL        time.Duration
	timestampWindow     time.Duration
	maxOutstanding      int
	rateLimitRetryAfter time.Duration
}

// New builds a registry service.
func New(opts Options) *Service {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	random := opts.Random
	if random == nil {
		random = rand.Reader
	}
	newID := opts.IDGenerator
	if newID == nil {
		newID = id.New
	}
	challengeTTL := opts.ChallengeTTL
	if challengeTTL <= 0 {
		challengeTTL = ChallengeTTL
	}
	window := opts.TimestampWindow
	if window <= 0 {
		window = TimestampWindow
	}
	maxOutstanding := opts.MaxOutstanding
	if maxOutstanding <= 0 {
		maxOutstanding = DefaultMaxOutstanding
	}
	retryAfter := opts.RateLimitRetryAfter
	if retryAfter <= 0 {
		retryAfter = time.Minute
	}

	return &Service{
		store:               opts.Store,
		verifier:            opts.Verifier,
		allowLoopbackHTTP:   opts.AllowLoopbackHTTP,
		now:                 now,
		random:              random,
		newID:               newID,
		challengeTTL:        challengeTTL,
		timestampWindow:     window,
		maxOutstanding:      maxOutstanding,
		rateLimitRetryAfter: retryAfter,
	}
}

// ChallengeRequest asks for one challenge.
type ChallengeRequest struct {
	NestID string
	Action string
	URL    string
}

// ChallengeResponse is the public challenge document.
type ChallengeResponse struct {
	NestID    string
	Action    string
	URL       string
	Challenge string
	ExpiresAt time.Time
}

// SignedAction is a submitted register, update, or delete body.
type SignedAction struct {
	NestID    string
	Action    string
	URL       string
	PublicKey string
	Challenge string
	Timestamp string
	Signature string
}

// CanonicalBytes returns the exact Ed25519-signed byte string.
func CanonicalBytes(action, nestID, url, challenge, timestamp string) []byte {
	return []byte(canonicalPrefix + "\n" + action + "\n" + nestID + "\n" + url + "\n" + challenge + "\n" + timestamp)
}

// IssueChallenge validates the request and stores a single-use challenge.
func (s *Service) IssueChallenge(ctx context.Context, req ChallengeRequest) (*ChallengeResponse, error) {
	if !id.HasPrefix("nst", req.NestID) {
		return nil, invalid("nest_id", "nest_id must be an nst_ ULID")
	}
	if !validAction(req.Action) {
		return nil, invalid("action", "action must be register, update, or delete")
	}
	canonical, err := nesturl.Canonical(req.URL, s.allowLoopbackHTTP)
	if err != nil {
		return nil, invalid("url", err.Error())
	}

	now := s.now().UTC()
	active, err := s.store.CountActiveChallenges(ctx, req.NestID, now)
	if err != nil {
		return nil, failure(KindInternal, "count outstanding challenges", err)
	}
	if active >= s.maxOutstanding {
		return nil, &Error{
			Kind:    KindRateLimited,
			Message: "too many outstanding challenges for this nest",
		}
	}

	raw := make([]byte, 32)
	if _, err := io.ReadFull(s.random, raw); err != nil {
		return nil, failure(KindInternal, "generate challenge", err)
	}
	challenge := base64.RawURLEncoding.EncodeToString(raw)
	hash := sha256.Sum256([]byte(challenge))
	challengeID, err := s.newID("chl")
	if err != nil {
		return nil, failure(KindInternal, "generate challenge id", err)
	}
	expiresAt := now.Add(s.challengeTTL)
	if err := s.store.CreateChallenge(ctx, challengeID, req.NestID, req.Action, canonical, hash[:], expiresAt); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil, failure(KindInternal, "challenge collision", err)
		}
		return nil, failure(KindInternal, "store challenge", err)
	}

	return &ChallengeResponse{
		NestID:    req.NestID,
		Action:    req.Action,
		URL:       canonical,
		Challenge: challenge,
		ExpiresAt: expiresAt,
	}, nil
}

// Register verifies a signed register action and creates the listing.
func (s *Service) Register(ctx context.Context, action SignedAction) (*store.Nest, error) {
	if err := s.validateAction(action, store.ActionRegister, action.NestID); err != nil {
		return nil, err
	}
	if err := s.verifySignedAction(ctx, action); err != nil {
		return nil, err
	}

	now := s.now().UTC()
	existing, err := s.store.GetNest(ctx, action.NestID)
	if err == nil && existing != nil {
		return nil, failure(KindConflict, "nest is already registered", nil)
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, failure(KindInternal, "look up nest", err)
	}

	doc, err := s.verifyWellKnown(ctx, action)
	if err != nil {
		return nil, err
	}

	nest := nestFromDocument(doc, action.URL, now)
	nest.CreatedAt = now
	nest.UpdatedAt = now
	if err := s.store.CreateNest(ctx, nest); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil, failure(KindConflict, "nest id or url is already listed", err)
		}
		return nil, failure(KindInternal, "create nest", err)
	}
	return nest, nil
}

// Update verifies a signed update action and replaces the listing snapshot.
func (s *Service) Update(ctx context.Context, pathNestID string, action SignedAction) (*store.Nest, error) {
	if err := s.validateAction(action, store.ActionUpdate, pathNestID); err != nil {
		return nil, err
	}
	existing, err := s.store.GetNest(ctx, pathNestID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, failure(KindNotFound, "nest is not listed", nil)
	}
	if err != nil {
		return nil, failure(KindInternal, "look up nest", err)
	}
	if existing.Status == store.StatusDelisted {
		return nil, failure(KindNotFound, "nest is not listed", nil)
	}
	// Key rotation is allowed only in place: the new key must be published at
	// the existing URL. Moving a listing to a different URL requires the
	// current key, otherwise anyone could create a document that reuses a
	// victim's nest_id and key and hijack the listing.
	if action.URL != existing.URL && action.PublicKey != existing.PublicKey {
		return nil, failure(KindInvalidSignature, "changing the url requires the current listing key", nil)
	}
	if err := s.verifySignedAction(ctx, action); err != nil {
		return nil, err
	}

	now := s.now().UTC()
	doc, err := s.verifyWellKnown(ctx, action)
	if err != nil {
		return nil, err
	}
	nest := nestFromDocument(doc, action.URL, now)
	nest.CreatedAt = existing.CreatedAt
	nest.UpdatedAt = now
	if err := s.store.UpdateNest(ctx, nest); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, failure(KindNotFound, "nest is not listed", err)
		}
		if errors.Is(err, store.ErrConflict) {
			return nil, failure(KindConflict, "url is already listed by another nest", err)
		}
		return nil, failure(KindInternal, "update nest", err)
	}
	return nest, nil
}

// Delete verifies a signed delete action and removes the listing. A missing
// record is still a successful delete; a delisted record is a conflict.
func (s *Service) Delete(ctx context.Context, pathNestID string, action SignedAction) error {
	if err := s.validateAction(action, store.ActionDelete, pathNestID); err != nil {
		return err
	}
	if err := s.verifySignedAction(ctx, action); err != nil {
		return err
	}

	existing, err := s.store.GetNest(ctx, pathNestID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return failure(KindInternal, "look up nest", err)
	}
	if existing.PublicKey != action.PublicKey {
		return failure(KindInvalidSignature, "public_key does not own this listing", nil)
	}
	if existing.Status == store.StatusDelisted {
		return failure(KindConflict, "a delisted record cannot be owner-deleted", nil)
	}

	if err := s.store.DeleteNest(ctx, pathNestID); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return failure(KindConflict, "a delisted record cannot be owner-deleted", err)
		}
		return failure(KindInternal, "delete nest", err)
	}
	return nil
}

func (s *Service) validateAction(action SignedAction, wantAction, pathNestID string) error {
	if action.Action != wantAction {
		return invalid("action", "action does not match the endpoint")
	}
	if action.NestID != pathNestID {
		return invalid("nest_id", "path nest_id must match the body nest_id")
	}
	if !id.HasPrefix("nst", action.NestID) {
		return invalid("nest_id", "nest_id must be an nst_ ULID")
	}
	if _, err := nesturl.Canonical(action.URL, s.allowLoopbackHTTP); err != nil {
		return invalid("url", err.Error())
	}
	if _, err := decodePublicKey(action.PublicKey); err != nil {
		return invalid("public_key", err.Error())
	}
	if !base64ChallengePattern(action.Challenge) {
		return invalid("challenge", "challenge must be 43 base64url characters")
	}
	if _, err := decodeSignature(action.Signature); err != nil {
		return invalid("signature", err.Error())
	}
	return nil
}

// verifySignedAction validates the challenge binding, timestamp, and Ed25519
// signature, then consumes the challenge. It never writes a listing.
func (s *Service) verifySignedAction(ctx context.Context, action SignedAction) error {
	now := s.now().UTC()
	timestamp, err := time.Parse(time.RFC3339, action.Timestamp)
	if err != nil {
		return failure(KindInvalidSignature, "timestamp is not valid RFC 3339", err)
	}
	if delta := now.Sub(timestamp); delta > s.timestampWindow || delta < -s.timestampWindow {
		return failure(KindInvalidSignature, "timestamp is outside the allowed window", nil)
	}

	hash := sha256.Sum256([]byte(action.Challenge))
	challenge, err := s.store.LookupChallenge(ctx, hash[:])
	if errors.Is(err, store.ErrNotFound) {
		return failure(KindChallengeExpired, "challenge is unknown", nil)
	}
	if err != nil {
		return failure(KindInternal, "look up challenge", err)
	}
	if challenge.UsedAt != nil || !challenge.ExpiresAt.After(now) {
		return failure(KindChallengeExpired, "challenge is expired or used", nil)
	}
	if challenge.Action != action.Action || challenge.NestID != action.NestID || challenge.URL != action.URL {
		return failure(KindChallengeExpired, "challenge does not match the signed fields", nil)
	}

	publicKey, err := decodePublicKey(action.PublicKey)
	if err != nil {
		return failure(KindInvalidSignature, "public_key is invalid", err)
	}
	signature, err := decodeSignature(action.Signature)
	if err != nil {
		return failure(KindInvalidSignature, "signature is invalid", err)
	}
	message := CanonicalBytes(action.Action, action.NestID, action.URL, action.Challenge, action.Timestamp)
	if !ed25519.Verify(publicKey, message, signature) {
		return failure(KindInvalidSignature, "signature does not verify", nil)
	}

	consumed, err := s.store.ConsumeChallenge(ctx, challenge.ID, now)
	if err != nil {
		return failure(KindInternal, "consume challenge", err)
	}
	if !consumed {
		return failure(KindChallengeExpired, "challenge was already used", nil)
	}
	return nil
}

func (s *Service) verifyWellKnown(ctx context.Context, action SignedAction) (*verify.Document, error) {
	doc, err := s.verifier.Verify(ctx, action.URL, verify.Expectation{
		NestID:    action.NestID,
		URL:       action.URL,
		PublicKey: action.PublicKey,
	})
	if err != nil {
		reason := verify.ReasonOf(err)
		if reason == "" {
			reason = verify.ReasonFetchFailed
		}
		return nil, &Error{
			Kind:    KindVerificationFailed,
			Message: "nest well-known verification failed",
			Reason:  reason,
			URL:     action.URL,
			Err:     err,
		}
	}
	return doc, nil
}

func nestFromDocument(doc *verify.Document, url string, now time.Time) *store.Nest {
	tags := append([]string(nil), doc.Tags...)
	sort.Strings(tags)
	features := make(map[string]bool, len(doc.Features))
	for key, value := range doc.Features {
		features[key] = value
	}

	nest := &store.Nest{
		NestID:          doc.Nest.ID,
		URL:             url,
		Name:            doc.Nest.Name,
		Description:     doc.Nest.Description,
		IconURL:         doc.Nest.IconURL,
		SpecVersion:     doc.SpecVersion,
		PublicKey:       doc.PublicKey,
		APIVersions:     append([]string(nil), doc.API.Versions...),
		APIBaseURL:      doc.API.BaseURL,
		GatewayVersions: append([]string(nil), doc.Gateway.Versions...),
		GatewayURL:      doc.Gateway.URL,
		Features:        features,
		Tags:            tags,
		Status:          store.StatusListed,
		VerifiedAt:      now,
		LastSeenAt:      now,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if doc.Limits != nil {
		nest.Limits = &store.Limits{
			MessageLength: doc.Limits.MessageLength,
			AttachmentMB:  doc.Limits.AttachmentMB,
		}
	}
	if doc.Software != nil {
		nest.Software = &store.Software{
			Name:    doc.Software.Name,
			Version: doc.Software.Version,
		}
	}
	return nest
}

func validAction(action string) bool {
	switch action {
	case store.ActionRegister, store.ActionUpdate, store.ActionDelete:
		return true
	default:
		return false
	}
}

func decodePublicKey(value string) (ed25519.PublicKey, error) {
	if len(value) != 43 {
		return nil, errors.New("public_key must be 43 base64url characters")
	}
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, errors.New("public_key must be a raw 32-byte Ed25519 key")
	}
	return ed25519.PublicKey(raw), nil
}

func decodeSignature(value string) ([]byte, error) {
	if len(value) != 86 {
		return nil, errors.New("signature must be 86 base64url characters")
	}
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(raw) != ed25519.SignatureSize {
		return nil, errors.New("signature must be a raw 64-byte Ed25519 signature")
	}
	return raw, nil
}

func base64ChallengePattern(value string) bool {
	if len(value) != 43 {
		return false
	}
	_, err := base64.RawURLEncoding.DecodeString(value)
	return err == nil
}

// RetryAfter returns the rate-limit retry duration for a rate-limited error.
func (s *Service) RetryAfter() time.Duration {
	return s.rateLimitRetryAfter
}
