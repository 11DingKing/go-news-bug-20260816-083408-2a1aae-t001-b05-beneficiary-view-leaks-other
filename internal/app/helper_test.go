package app

import (
	"context"
	"sync"
	"testing"
	"time"

	"trustdist/internal/domain"
	"trustdist/internal/store"
)

// mockGateway is a configurable payment gateway for tests. It can be
// set to fail a specific number of attempts before succeeding, and it
// tracks processed references for idempotency.
type mockGateway struct {
	mu           sync.Mutex
	processed    map[string]bool
	failCount    int // remaining forced failures
	failReason   string
	succeedAfter int // after this many failures, succeed
	callCount    int
}

func newMockGateway() *mockGateway {
	return &mockGateway{
		processed: make(map[string]bool),
	}
}

// setFailures configures the gateway to fail the next n attempts with
// the given reason, then succeed.
func (m *mockGateway) setFailures(n int, reason string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failCount = n
	m.failReason = reason
}

func (m *mockGateway) Pay(_ context.Context, req PaymentRequest) (PaymentResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.callCount++

	// Idempotency: if already processed and succeeded, return success.
	if m.processed[req.Reference] {
		return PaymentResult{Success: true}, nil
	}

	if m.failCount > 0 {
		m.failCount--
		m.processed[req.Reference] = false
		return PaymentResult{Success: false, Reason: m.failReason}, nil
	}

	m.processed[req.Reference] = true
	return PaymentResult{Success: true}, nil
}

// fixedClock returns a controllable time for deterministic tests.
type fixedClock struct {
	t time.Time
}

func newFixedClock() *fixedClock {
	return &fixedClock{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
}

func (c *fixedClock) now() time.Time          { return c.t }
func (c *fixedClock) advance(d time.Duration) { c.t = c.t.Add(d) }

// setupTestService creates a service backed by an in-memory store and
// mock gateway, with a short confirmation timeout for fast tests.
func setupTestService(t *testing.T) (*Service, *mockGateway, *fixedClock) {
	t.Helper()
	st := store.NewMemoryStore()
	gw := newMockGateway()
	clk := newFixedClock()
	svc := NewService(st, gw, Config{
		ConfirmationTimeout: 1 * time.Hour,
		PaymentMaxRetries:   3,
	}, nil)
	svc.WithClock(clk.now)
	return svc, gw, clk
}

// setupScheme creates a scheme with two beneficiaries and three
// conditions. Condition c3 depends on c2 (to test ordering).
func setupScheme(t *testing.T, svc *Service) (*domain.Scheme, []*domain.Condition) {
	t.Helper()
	ctx := context.Background()
	now := svc.now()
	sch := &domain.Scheme{
		ID:              "sch_test",
		PrincipalID:     "principal_1",
		TrusteeID:       "trustee_1",
		IrrevocableDate: now.Add(30 * 24 * time.Hour),
		Source:          "confidential_source",
	}
	benefs := []*domain.Beneficiary{
		{ID: "ben_a", Name: "Alice"},
		{ID: "ben_b", Name: "Bob"},
	}
	conds := []*domain.Condition{
		{ID: "c1", BeneficiaryID: "ben_a", Description: "condition 1", Amount: 1000, Sequence: 1},
		{ID: "c2", BeneficiaryID: "ben_a", Description: "condition 2", Amount: 2000, Sequence: 2},
		{ID: "c3", BeneficiaryID: "ben_b", Description: "condition 3", Amount: 3000, Sequence: 3, DependsOn: []string{"c2"}},
	}
	if err := svc.CreateScheme(ctx, sch, benefs, conds); err != nil {
		t.Fatal(err)
	}
	return sch, conds
}
