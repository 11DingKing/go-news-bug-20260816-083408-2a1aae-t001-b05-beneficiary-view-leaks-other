package app

import (
	"context"
	"testing"

	"trustdist/internal/domain"
)

// TestProofResubmissionAfterRejection verifies that after a proof is
// rejected, the beneficiary can submit fresh evidence for the same
// condition and have it accepted for verification.
func TestProofResubmissionAfterRejection(t *testing.T) {
	svc, _, _ := setupTestService(t)
	_, conds := setupScheme(t, svc)
	ctx := context.Background()

	first, err := svc.SubmitProof(ctx, conds[0].ID, "ben_a", "first.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RejectProof(ctx, first.ID, "trustee_1", "insufficient evidence"); err != nil {
		t.Fatal(err)
	}

	second, err := svc.SubmitProof(ctx, conds[0].ID, "ben_a", "second.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if second.Status != domain.ProofStatusSubmitted {
		t.Fatalf("expected resubmitted proof to be submitted, got %s", second.Status)
	}

	order, err := svc.VerifyProof(ctx, second.ID, "trustee_1")
	if err != nil {
		t.Fatalf("verify resubmitted proof: %v", err)
	}
	if order == nil {
		t.Fatal("expected non-nil order")
	}
}
