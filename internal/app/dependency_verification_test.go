package app

import (
	"context"
	"testing"
)

// TestDependentConditionVerifiesAfterPrerequisiteMet verifies that a
// condition depending on an earlier condition can be verified once the
// prerequisite has itself been verified.
func TestDependentConditionVerifiesAfterPrerequisiteMet(t *testing.T) {
	svc, _, _ := setupTestService(t)
	_, conds := setupScheme(t, svc)
	ctx := context.Background()

	// c3 (conds[2]) depends on c2 (conds[1]).
	proof3, err := svc.SubmitProof(ctx, conds[2].ID, "ben_b", "evidence_c3")
	if err != nil {
		t.Fatal(err)
	}
	proof2, err := svc.SubmitProof(ctx, conds[1].ID, "ben_a", "evidence_c2")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := svc.VerifyProof(ctx, proof2.ID, "trustee_1"); err != nil {
		t.Fatalf("verify prerequisite: %v", err)
	}

	order, err := svc.VerifyProof(ctx, proof3.ID, "trustee_1")
	if err != nil {
		t.Fatalf("verify dependent condition after prerequisite met: %v", err)
	}
	if order == nil {
		t.Fatal("expected non-nil order")
	}
}
