package app

import (
	"context"
	"testing"
)

// TestBeneficiaryViewExcludesOtherBeneficiaries verifies that a
// beneficiary's view only contains their own entitlements and never
// exposes another beneficiary's conditions.
func TestBeneficiaryViewExcludesOtherBeneficiaries(t *testing.T) {
	svc, _, _ := setupTestService(t)
	_, _ = setupScheme(t, svc)
	ctx := context.Background()

	view, err := svc.BeneficiaryView(ctx, "sch_test", "ben_a")
	if err != nil {
		t.Fatal(err)
	}
	for _, ent := range view.Entitlements {
		if ent.ConditionID == "c3" {
			t.Fatal("beneficiary view leaked another beneficiary's condition")
		}
	}
}
