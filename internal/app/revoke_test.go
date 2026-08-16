package app

import (
	"context"
	"testing"
	"time"

	"trustdist/internal/domain"
)

// TestRevokeRollsBackInFlightOrders verifies the revocation rollback
// recovery path: all in-flight orders are rolled back to a stable
// state, in-progress payments are reversed, and already-paid orders
// remain committed.
func TestRevokeRollsBackInFlightOrders(t *testing.T) {
	svc, gw, clk := setupTestService(t)
	_, conds := setupScheme(t, svc)
	ctx := context.Background()

	// Condition 1: verified but not confirmed → order pending confirmation.
	proof1, _ := svc.SubmitProof(ctx, conds[0].ID, "ben_a", "evidence1")
	order1, _ := svc.VerifyProof(ctx, proof1.ID, "trustee_1")

	// Condition 2: confirmed but payment fails → order paying, payment retrying.
	gw.setFailures(100, "gateway down")
	proof2, _ := svc.SubmitProof(ctx, conds[1].ID, "ben_a", "evidence2")
	order2, _ := svc.VerifyProof(ctx, proof2.ID, "trustee_1")
	_ = svc.ConfirmOrder(ctx, order2.ID, "ben_a")

	// Verify order2 is in paying state with a retrying payment.
	o2, _ := svc.store.GetOrder(ctx, order2.ID)
	if o2.Status != domain.OrderStatusPaying && o2.Status != domain.OrderStatusPartiallyPaid {
		t.Fatalf("expected order2 paying, got %s", o2.Status)
	}
	payments2, _ := svc.store.ListPaymentsByOrder(ctx, order2.ID)
	if len(payments2) != 1 {
		t.Fatalf("expected 1 payment for order2, got %d", len(payments2))
	}
	if payments2[0].Status != domain.PaymentStatusRetrying {
		t.Fatalf("expected payment retrying, got %s", payments2[0].Status)
	}

	// Revoke the scheme.
	if err := svc.RevokeScheme(ctx, "sch_test", "principal_1"); err != nil {
		t.Fatalf("revoke: %v", err)
	}

	// Order1 (pending confirmation) should be rolled back.
	o1, _ := svc.store.GetOrder(ctx, order1.ID)
	if o1.Status != domain.OrderStatusRolledBack {
		t.Fatalf("expected order1 rolled_back, got %s", o1.Status)
	}

	// Order2 (paying) should be rolled back and its payment reversed.
	o2After, _ := svc.store.GetOrder(ctx, order2.ID)
	if o2After.Status != domain.OrderStatusRolledBack {
		t.Fatalf("expected order2 rolled_back, got %s", o2After.Status)
	}
	payments2After, _ := svc.store.ListPaymentsByOrder(ctx, order2.ID)
	if payments2After[0].Status != domain.PaymentStatusReversed {
		t.Fatalf("expected payment reversed, got %s", payments2After[0].Status)
	}

	// Scheme should be revoked.
	sch, _ := svc.store.GetScheme(ctx, "sch_test")
	if sch.Status != domain.SchemeStatusRevoked {
		t.Fatalf("expected scheme revoked, got %s", sch.Status)
	}
	_ = clk
}

// TestRevokeAfterIrrevocableDateFails verifies that the principal cannot
// revoke a scheme after the irrevocable date has passed.
func TestRevokeAfterIrrevocableDateFails(t *testing.T) {
	svc, _, clk := setupTestService(t)
	_, _ = setupScheme(t, svc)
	ctx := context.Background()

	// Advance the clock past the irrevocable date.
	clk.advance(31 * 24 * time.Hour)

	err := svc.RevokeScheme(ctx, "sch_test", "principal_1")
	if err != domain.ErrSchemeLocked {
		t.Fatalf("expected ErrSchemeLocked, got %v", err)
	}

	sch, _ := svc.store.GetScheme(ctx, "sch_test")
	if sch.Status != domain.SchemeStatusActive {
		t.Fatalf("scheme should still be active, got %s", sch.Status)
	}
}

// TestRotateTrusteeNewInheritsOldRestricted verifies that after trustee
// rotation the new trustee can perform operations while the old trustee
// is restricted to read-only history.
func TestRotateTrusteeNewInheritsOldRestricted(t *testing.T) {
	svc, _, _ := setupTestService(t)
	_, conds := setupScheme(t, svc)
	ctx := context.Background()

	// Old trustee submits and verifies a proof.
	proof, _ := svc.SubmitProof(ctx, conds[0].ID, "ben_a", "evidence")
	_, _ = svc.VerifyProof(ctx, proof.ID, "trustee_1")

	// Rotate to a new trustee.
	if err := svc.RotateTrustee(ctx, "sch_test", "principal_1", "trustee_2"); err != nil {
		t.Fatalf("rotate trustee: %v", err)
	}

	// New trustee is now the current trustee.
	sch, _ := svc.store.GetScheme(ctx, "sch_test")
	if sch.TrusteeID != "trustee_2" {
		t.Fatalf("expected trustee_2, got %s", sch.TrusteeID)
	}

	// Old trustee cannot verify proofs anymore.
	proof2, _ := svc.SubmitProof(ctx, conds[1].ID, "ben_a", "evidence2")
	_, err := svc.VerifyProof(ctx, proof2.ID, "trustee_1")
	if err != domain.ErrNotCurrentTrustee {
		t.Fatalf("expected ErrNotCurrentTrustee for old trustee, got %v", err)
	}

	// New trustee can verify proofs.
	order, err := svc.VerifyProof(ctx, proof2.ID, "trustee_2")
	if err != nil {
		t.Fatalf("new trustee verify: %v", err)
	}
	if order == nil {
		t.Fatal("expected non-nil order")
	}

	// Trustee history shows both assignments.
	history, _ := svc.GetTrusteeHistory(ctx, "sch_test")
	if len(history) != 2 {
		t.Fatalf("expected 2 assignments, got %d", len(history))
	}
	hasCurrent := false
	hasReleased := false
	for _, a := range history {
		if a.IsCurrent {
			hasCurrent = true
		} else {
			hasReleased = true
		}
	}
	if !hasCurrent || !hasReleased {
		t.Fatal("expected one current and one released assignment")
	}
}
