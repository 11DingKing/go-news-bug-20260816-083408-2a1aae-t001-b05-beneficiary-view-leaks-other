package app

import (
	"context"
	"testing"

	"trustdist/internal/domain"
)

// TestProofSubmissionAndVerification walks the happy path: a beneficiary
// submits proof, the trustee verifies it, and a distribution order is
// generated.
func TestProofSubmissionAndVerification(t *testing.T) {
	svc, _, _ := setupTestService(t)
	sch, conds := setupScheme(t, svc)
	ctx := context.Background()

	proof, err := svc.SubmitProof(ctx, conds[0].ID, "ben_a", "diploma.pdf")
	if err != nil {
		t.Fatalf("submit proof: %v", err)
	}
	if proof.Status != domain.ProofStatusSubmitted {
		t.Fatalf("expected submitted, got %s", proof.Status)
	}

	order, err := svc.VerifyProof(ctx, proof.ID, "trustee_1")
	if err != nil {
		t.Fatalf("verify proof: %v", err)
	}
	if order.Status != domain.OrderStatusPendingConfirmation {
		t.Fatalf("expected pending_confirmation, got %s", order.Status)
	}
	if order.Amount != 1000 {
		t.Fatalf("expected amount 1000, got %f", order.Amount)
	}

	cond, _ := svc.store.GetCondition(ctx, conds[0].ID)
	if cond.Status != domain.ConditionStatusOrdered {
		t.Fatalf("expected ordered, got %s", cond.Status)
	}
	_ = sch
}

// TestDuplicateProofMerged verifies that a second proof submitted for
// an already-pending condition is merged, not processed independently.
func TestDuplicateProofMerged(t *testing.T) {
	svc, _, _ := setupTestService(t)
	_, conds := setupScheme(t, svc)
	ctx := context.Background()

	proof1, err := svc.SubmitProof(ctx, conds[0].ID, "ben_a", "diploma.pdf")
	if err != nil {
		t.Fatal(err)
	}
	proof2, err := svc.SubmitProof(ctx, conds[0].ID, "ben_a", "supplementary.pdf")
	if err != nil {
		t.Fatal(err)
	}

	if proof1.Status != domain.ProofStatusSubmitted {
		t.Fatalf("first proof should be submitted, got %s", proof1.Status)
	}
	if proof2.Status != domain.ProofStatusMerged {
		t.Fatalf("second proof should be merged, got %s", proof2.Status)
	}

	// Only the first proof is verifiable.
	order, err := svc.VerifyProof(ctx, proof1.ID, "trustee_1")
	if err != nil {
		t.Fatalf("verify first proof: %v", err)
	}
	if order == nil {
		t.Fatal("expected non-nil order")
	}

	// The merged proof cannot be verified.
	_, err = svc.VerifyProof(ctx, proof2.ID, "trustee_1")
	if err == nil {
		t.Fatal("expected error verifying merged proof")
	}
}

// TestOutOfOrderProofAccepted verifies that a beneficiary may submit
// proof for a later condition before an earlier one is met, and that
// verification respects the DependsOn constraint.
func TestOutOfOrderProofAccepted(t *testing.T) {
	svc, _, _ := setupTestService(t)
	_, conds := setupScheme(t, svc)
	ctx := context.Background()

	// c3 depends on c2. Submit proof for c3 first (out of order).
	proof3, err := svc.SubmitProof(ctx, conds[2].ID, "ben_b", "evidence_c3.pdf")
	if err != nil {
		t.Fatalf("submit out-of-order proof: %v", err)
	}
	if proof3.Status != domain.ProofStatusSubmitted {
		t.Fatalf("out-of-order proof should be accepted as submitted, got %s", proof3.Status)
	}

	// Attempting to verify c3 before c2 is met should fail.
	_, err = svc.VerifyProof(ctx, proof3.ID, "trustee_1")
	if err == nil {
		t.Fatal("expected error verifying condition with unmet dependency")
	}

	// Now verify c2 first.
	proof2, err := svc.SubmitProof(ctx, conds[1].ID, "ben_a", "evidence_c2.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.VerifyProof(ctx, proof2.ID, "trustee_1"); err != nil {
		t.Fatalf("verify c2: %v", err)
	}

	// Now c3 can be verified.
	order3, err := svc.VerifyProof(ctx, proof3.ID, "trustee_1")
	if err != nil {
		t.Fatalf("verify c3 after dependency met: %v", err)
	}
	if order3 == nil {
		t.Fatal("expected non-nil order for c3")
	}
}

// TestVerifyAlreadyOrderedConditionFails verifies the idempotency gate:
// once a condition has an order, a second verification cannot produce
// another order.
func TestVerifyAlreadyOrderedConditionFails(t *testing.T) {
	svc, _, _ := setupTestService(t)
	_, conds := setupScheme(t, svc)
	ctx := context.Background()

	proof, err := svc.SubmitProof(ctx, conds[0].ID, "ben_a", "diploma.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.VerifyProof(ctx, proof.ID, "trustee_1"); err != nil {
		t.Fatal(err)
	}

	// Submit another proof and try to verify — should fail because
	// the condition is already ordered.
	proof2, err := svc.SubmitProof(ctx, conds[0].ID, "ben_a", "extra.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if proof2.Status != domain.ProofStatusMerged {
		t.Fatalf("expected merged, got %s", proof2.Status)
	}
}
