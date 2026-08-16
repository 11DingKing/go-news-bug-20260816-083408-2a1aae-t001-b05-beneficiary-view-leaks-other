package background

import (
	"context"
	"testing"
	"time"

	"trustdist/internal/app"
	"trustdist/internal/domain"
	"trustdist/internal/store"
)

type testGateway struct {
	failNext int
	reason   string
}

func (g *testGateway) Pay(_ context.Context, _ app.PaymentRequest) (app.PaymentResult, error) {
	if g.failNext > 0 {
		g.failNext--
		return app.PaymentResult{Success: false, Reason: g.reason}, nil
	}
	return app.PaymentResult{Success: true}, nil
}

func setupSchedulerTest(t *testing.T) (*app.Service, *testGateway, *time.Time, store.Store) {
	t.Helper()
	st := store.NewMemoryStore()
	gw := &testGateway{}
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	svc := app.NewService(st, gw, app.Config{
		ConfirmationTimeout: 1 * time.Hour,
		PaymentMaxRetries:   3,
	}, nil)
	svc.WithClock(func() time.Time { return now })
	return svc, gw, &now, st
}

func createTestScheme(t *testing.T, svc *app.Service) []*domain.Condition {
	t.Helper()
	ctx := context.Background()
	now := svc.ClockNow()
	sch := &domain.Scheme{
		ID:              "sch_bg",
		PrincipalID:     "p1",
		TrusteeID:       "t1",
		IrrevocableDate: now.Add(30 * 24 * time.Hour),
	}
	benefs := []*domain.Beneficiary{{ID: "ben_a", Name: "Alice"}}
	conds := []*domain.Condition{
		{ID: "c1", BeneficiaryID: "ben_a", Description: "c1", Amount: 1000, Sequence: 1},
		{ID: "c2", BeneficiaryID: "ben_a", Description: "c2", Amount: 2000, Sequence: 2},
	}
	if err := svc.CreateScheme(ctx, sch, benefs, conds); err != nil {
		t.Fatal(err)
	}
	return conds
}

// TestSchedulerAutoVoidsExpiredOrders verifies that the background scan
// finds orders past their confirmation deadline and auto-voids them.
func TestSchedulerAutoVoidsExpiredOrders(t *testing.T) {
	svc, _, now, st := setupSchedulerTest(t)
	conds := createTestScheme(t, svc)
	ctx := context.Background()

	proof, _ := svc.SubmitProof(ctx, conds[0].ID, "ben_a", "evidence")
	order, _ := svc.VerifyProof(ctx, proof.ID, "t1")

	// Advance the clock past the confirmation deadline.
	*now = now.Add(2 * time.Hour)

	voided, err := svc.ScanExpiredOrders(ctx, *now)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(voided) != 1 {
		t.Fatalf("expected 1 voided order, got %d", len(voided))
	}

	o, _ := st.GetOrder(ctx, order.ID)
	if o.Status != domain.OrderStatusVoided {
		t.Fatalf("expected voided, got %s", o.Status)
	}
	if o.VoidReason != domain.VoidReasonTimeout {
		t.Fatalf("expected timeout void reason, got %s", o.VoidReason)
	}
}

// TestSchedulerRetriesFailedPayments verifies that the background scan
// picks up retrying payments and retries them.
func TestSchedulerRetriesFailedPayments(t *testing.T) {
	svc, gw, _, st := setupSchedulerTest(t)
	conds := createTestScheme(t, svc)
	ctx := context.Background()

	// First attempt will fail; subsequent attempts succeed.
	gw.failNext = 1
	gw.reason = "transient error"

	proof, _ := svc.SubmitProof(ctx, conds[0].ID, "ben_a", "evidence")
	order, _ := svc.VerifyProof(ctx, proof.ID, "t1")
	_ = svc.ConfirmOrder(ctx, order.ID, "ben_a")

	// Payment should be in retrying state.
	payments, _ := st.ListPaymentsByOrder(ctx, order.ID)
	if payments[0].Status != domain.PaymentStatusRetrying {
		t.Fatalf("expected retrying, got %s", payments[0].Status)
	}

	// Background scan retries the payment — gateway now succeeds.
	retried, err := svc.ScanRetriablePayments(ctx)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(retried) != 1 {
		t.Fatalf("expected 1 retried payment, got %d", len(retried))
	}

	o, _ := st.GetOrder(ctx, order.ID)
	if o.Status != domain.OrderStatusPaid {
		t.Fatalf("expected paid after retry, got %s", o.Status)
	}
}
