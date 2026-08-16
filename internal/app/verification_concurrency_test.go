package app

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"trustdist/internal/domain"
)

// TestConcurrentProofVerification exercises simultaneous verification of
// many independent proofs and confirms each proof reaches a verified state
// and each condition leaves the pending/submitted state.
func TestConcurrentProofVerification(t *testing.T) {
	svc, _, _ := setupTestService(t)
	ctx := context.Background()
	now := svc.ClockNow()

	sch := &domain.Scheme{
		ID:              "sch_conc",
		PrincipalID:     "principal_1",
		TrusteeID:       "trustee_1",
		IrrevocableDate: now.Add(30 * 24 * time.Hour),
	}
	benefs := []*domain.Beneficiary{{ID: "ben_a", Name: "Alice"}}

	const n = 30
	conds := make([]*domain.Condition, 0, n)
	for i := 0; i < n; i++ {
		conds = append(conds, &domain.Condition{
			ID:            fmt.Sprintf("c%d", i),
			BeneficiaryID: "ben_a",
			Description:   "condition",
			Amount:        float64(100 + i),
			Sequence:      i + 1,
		})
	}
	if err := svc.CreateScheme(ctx, sch, benefs, conds); err != nil {
		t.Fatal(err)
	}

	proofIDs := make([]string, 0, n)
	for i := 0; i < n; i++ {
		p, err := svc.SubmitProof(ctx, fmt.Sprintf("c%d", i), "ben_a", "evidence")
		if err != nil {
			t.Fatal(err)
		}
		proofIDs = append(proofIDs, p.ID)
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, pid := range proofIDs {
		wg.Add(2)
		go func(id string) { defer wg.Done(); <-start; _, _ = svc.VerifyProof(ctx, id, "trustee_1") }(pid)
		go func(id string) { defer wg.Done(); <-start; _, _ = svc.VerifyProof(ctx, id, "trustee_1") }(pid)
	}
	close(start)
	wg.Wait()

	for i := 0; i < n; i++ {
		p, err := svc.store.GetProof(ctx, proofIDs[i])
		if err != nil {
			t.Fatalf("proof %d: %v", i, err)
		}
		if p.Status != domain.ProofStatusVerified {
			t.Fatalf("proof %d should be verified, got %s", i, p.Status)
		}
		c, err := svc.store.GetCondition(ctx, fmt.Sprintf("c%d", i))
		if err != nil {
			t.Fatalf("condition %d: %v", i, err)
		}
		if c.Status != domain.ConditionStatusOrdered {
			t.Fatalf("condition %d should be ordered, got %s", i, c.Status)
		}
	}
}
