package app

import (
	"context"
	"sync"
	"testing"
	"time"

	"trustdist/internal/domain"
	"trustdist/internal/store"
)

// TestConfirmOrderTriggersPayment verifies the happy path: confirming
// an order initiates payment, which succeeds and marks the order paid.
func TestConfirmOrderTriggersPayment(t *testing.T) {
	svc, _, _ := setupTestService(t)
	_, conds := setupScheme(t, svc)
	ctx := context.Background()

	proof, _ := svc.SubmitProof(ctx, conds[0].ID, "ben_a", "diploma")
	order, _ := svc.VerifyProof(ctx, proof.ID, "trustee_1")

	if err := svc.ConfirmOrder(ctx, order.ID, "ben_a"); err != nil {
		t.Fatalf("confirm order: %v", err)
	}

	finalOrder, _ := svc.store.GetOrder(ctx, order.ID)
	if finalOrder.Status != domain.OrderStatusPaid {
		t.Fatalf("expected paid, got %s", finalOrder.Status)
	}

	cond, _ := svc.store.GetCondition(ctx, conds[0].ID)
	if cond.Status != domain.ConditionStatusPaid {
		t.Fatalf("expected condition paid, got %s", cond.Status)
	}
}

// TestConcurrentConfirmAndVoidOneWins tests the concurrency boundary:
// when a beneficiary confirms and a trustee voids the same order
// simultaneously, only one transition succeeds and the final state
// is consistent (never both confirmed and voided).
func TestConcurrentConfirmAndVoidOneWins(t *testing.T) {
	svc, _, _ := setupTestService(t)
	_, conds := setupScheme(t, svc)
	ctx := context.Background()

	proof, _ := svc.SubmitProof(ctx, conds[0].ID, "ben_a", "diploma")
	order, _ := svc.VerifyProof(ctx, proof.ID, "trustee_1")

	var wg sync.WaitGroup
	var confirmErr, voidErr error
	start := make(chan struct{})

	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		confirmErr = svc.ConfirmOrder(ctx, order.ID, "ben_a")
	}()
	go func() {
		defer wg.Done()
		<-start
		voidErr = svc.VoidOrder(ctx, order.ID, "trustee_1")
	}()
	close(start)
	wg.Wait()

	if confirmErr == nil && voidErr == nil {
		t.Fatal("both confirm and void succeeded; expected exactly one")
	}
	if confirmErr != nil && voidErr != nil {
		t.Fatal("both confirm and void failed; expected exactly one to succeed")
	}

	finalOrder, _ := svc.store.GetOrder(ctx, order.ID)
	if finalOrder.Status == domain.OrderStatusPendingConfirmation {
		t.Fatal("order should not still be pending")
	}
}

// TestPaymentPartialFailureRetries verifies that a payment which fails
// on the first attempt retains its failure reason and succeeds on retry.
func TestPaymentPartialFailureRetries(t *testing.T) {
	svc, gw, _ := setupTestService(t)
	_, conds := setupScheme(t, svc)
	ctx := context.Background()

	// Configure the gateway to fail once, then succeed.
	gw.setFailures(1, "transient gateway error")

	proof, _ := svc.SubmitProof(ctx, conds[0].ID, "ben_a", "diploma")
	order, _ := svc.VerifyProof(ctx, proof.ID, "trustee_1")

	if err := svc.ConfirmOrder(ctx, order.ID, "ben_a"); err != nil {
		t.Fatalf("confirm order: %v", err)
	}

	// After the failed attempt, the order should be in paying state
	// with the payment in retrying state.
	payments, _ := svc.store.ListPaymentsByOrder(ctx, order.ID)
	if len(payments) != 1 {
		t.Fatalf("expected 1 payment, got %d", len(payments))
	}
	if payments[0].Status != domain.PaymentStatusRetrying {
		t.Fatalf("expected retrying, got %s", payments[0].Status)
	}
	if payments[0].FailureReason != "transient gateway error" {
		t.Fatalf("expected failure reason retained, got %s", payments[0].FailureReason)
	}

	// Retry should now succeed.
	if err := svc.RetryPayment(ctx, payments[0].ID); err != nil {
		t.Fatalf("retry payment: %v", err)
	}

	finalOrder, _ := svc.store.GetOrder(ctx, order.ID)
	if finalOrder.Status != domain.OrderStatusPaid {
		t.Fatalf("expected paid after retry, got %s", finalOrder.Status)
	}
}

// TestPaymentIdempotencyNoReplay verifies that a successful payment is
// never processed again — calling retry on an already-paid payment
// returns an error instead of replaying the charge.
func TestPaymentIdempotencyNoReplay(t *testing.T) {
	svc, gw, _ := setupTestService(t)
	_, conds := setupScheme(t, svc)
	ctx := context.Background()

	proof, _ := svc.SubmitProof(ctx, conds[0].ID, "ben_a", "diploma")
	order, _ := svc.VerifyProof(ctx, proof.ID, "trustee_1")
	_ = svc.ConfirmOrder(ctx, order.ID, "ben_a")

	payments, _ := svc.store.ListPaymentsByOrder(ctx, order.ID)
	if len(payments) != 1 {
		t.Fatalf("expected 1 payment, got %d", len(payments))
	}
	if payments[0].Status != domain.PaymentStatusSuccess {
		t.Fatalf("expected success, got %s", payments[0].Status)
	}

	// The gateway should have been called exactly once.
	if gw.callCount != 1 {
		t.Fatalf("expected 1 gateway call, got %d", gw.callCount)
	}

	// Attempting to retry an already-successful payment must fail.
	err := svc.RetryPayment(ctx, payments[0].ID)
	if err != domain.ErrAlreadyPaid {
		t.Fatalf("expected ErrAlreadyPaid, got %v", err)
	}

	// The gateway was NOT called again.
	if gw.callCount != 1 {
		t.Fatalf("gateway was called again after success; call count = %d", gw.callCount)
	}
}

// TestPaymentCompensationAfterMaxRetries verifies that when a payment
// exhausts all retry attempts, it is compensated and the order marked
// as compensated.
func TestPaymentCompensationAfterMaxRetries(t *testing.T) {
	st := store.NewMemoryStore()
	gw := newMockGateway()
	gw.setFailures(100, "permanent gateway failure") // never succeeds
	clk := newFixedClock()
	svc := NewService(st, gw, Config{
		ConfirmationTimeout: 1 * time.Hour,
		PaymentMaxRetries:   1, // fail immediately after first attempt
	}, nil)
	svc.WithClock(clk.now)

	ctx := context.Background()
	sch := &domain.Scheme{
		ID:              "sch_comp",
		PrincipalID:     "principal_1",
		TrusteeID:       "trustee_1",
		IrrevocableDate: clk.now().Add(30 * 24 * time.Hour),
		Source:          "confidential",
	}
	benefs := []*domain.Beneficiary{{ID: "ben_a", Name: "Alice"}}
	conds := []*domain.Condition{{ID: "c1", BeneficiaryID: "ben_a", Description: "c1", Amount: 500, Sequence: 1}}
	_ = svc.CreateScheme(ctx, sch, benefs, conds)

	proof, _ := svc.SubmitProof(ctx, "c1", "ben_a", "evidence")
	order, _ := svc.VerifyProof(ctx, proof.ID, "trustee_1")
	_ = svc.ConfirmOrder(ctx, order.ID, "ben_a")

	payments, _ := svc.store.ListPaymentsByOrder(ctx, order.ID)
	if len(payments) != 1 {
		t.Fatalf("expected 1 payment, got %d", len(payments))
	}
	if payments[0].Status != domain.PaymentStatusCompensated {
		t.Fatalf("expected compensated, got %s", payments[0].Status)
	}

	finalOrder, _ := svc.store.GetOrder(ctx, order.ID)
	if finalOrder.Status != domain.OrderStatusCompensated {
		t.Fatalf("expected order compensated, got %s", finalOrder.Status)
	}
}
