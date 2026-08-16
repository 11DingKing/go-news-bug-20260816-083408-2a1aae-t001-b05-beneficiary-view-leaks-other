package app

import (
	"context"
	"testing"

	"trustdist/internal/domain"
)

// TestRevocationRollsBackPendingConfirmationOrder verifies that when a
// scheme is revoked, an order still awaiting beneficiary confirmation is
// rolled back to a stable state rather than left pending on a revoked scheme.
func TestRevocationRollsBackPendingConfirmationOrder(t *testing.T) {
	svc, _, _ := setupTestService(t)
	_, conds := setupScheme(t, svc)
	ctx := context.Background()

	proof, err := svc.SubmitProof(ctx, conds[0].ID, "ben_a", "evidence")
	if err != nil {
		t.Fatal(err)
	}
	order, err := svc.VerifyProof(ctx, proof.ID, "trustee_1")
	if err != nil {
		t.Fatal(err)
	}
	if order.Status != domain.OrderStatusPendingConfirmation {
		t.Fatalf("expected pending_confirmation, got %s", order.Status)
	}

	if err := svc.RevokeScheme(ctx, "sch_test", "principal_1"); err != nil {
		t.Fatal(err)
	}

	got, err := svc.store.GetOrder(ctx, order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.OrderStatusRolledBack {
		t.Fatalf("expected rolled_back, got %s", got.Status)
	}

	cond, err := svc.store.GetCondition(ctx, conds[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if cond.Status != domain.ConditionStatusVoided {
		t.Fatalf("expected condition voided, got %s", cond.Status)
	}
}
