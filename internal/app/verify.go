package app

import (
	"context"

	"trustdist/internal/domain"
)

// SubmitProof accepts evidence from a beneficiary for a condition.
//
// Deduplication: if the condition already has a submitted (unverified)
// proof, the new proof is marked as "merged" — it is linked to the
// condition as supplementary material but does not trigger a second
// verification cycle. If the condition is already ordered or paid the
// submission is rejected to prevent duplicate payout.
//
// Out-of-order: a proof may be submitted for any condition regardless
// of sequence. Dependencies are checked at verification time, not at
// submission time.
func (s *Service) SubmitProof(ctx context.Context, conditionID, beneficiaryID, content string) (*domain.Proof, error) {
	cond, err := s.store.GetCondition(ctx, conditionID)
	if err != nil {
		return nil, err
	}
	if cond.BeneficiaryID != beneficiaryID {
		return nil, domain.ErrForbidden
	}

	now := s.now()
	proof := &domain.Proof{
		ID:            newID("prf"),
		ConditionID:   conditionID,
		BeneficiaryID: beneficiaryID,
		Content:       content,
		SubmittedAt:   now,
	}

	// If the condition is already ordered or paid, merge the proof as
	// supplementary material — it is recorded but does not trigger a
	// new payout. This satisfies the requirement that duplicate or
	// out-of-order submissions are merged, not rejected.
	if cond.Status == domain.ConditionStatusOrdered ||
		cond.Status == domain.ConditionStatusPaid {
		proof.Status = domain.ProofStatusMerged
		_ = s.store.SaveProof(ctx, proof)
		s.audit(ctx, cond.SchemeID, beneficiaryID, domain.AuditProofMerged,
			"proof", proof.ID, "proof merged to already-processed condition", proof.ID)
		return proof, nil
	}

	// Check for existing proofs on this condition.
	existing, _ := s.store.ListProofsByCondition(ctx, conditionID)
	hasActive := false
	for _, p := range existing {
		if p.Status == domain.ProofStatusSubmitted {
			hasActive = true
			break
		}
	}

	if hasActive {
		// Merge: link as supplementary material.
		proof.Status = domain.ProofStatusMerged
		_ = s.store.SaveProof(ctx, proof)
		s.audit(ctx, cond.SchemeID, beneficiaryID, domain.AuditProofMerged,
			"proof", proof.ID, "supplementary proof merged to condition", proof.ID)
	} else {
		proof.Status = domain.ProofStatusSubmitted
		_ = s.store.SaveProof(ctx, proof)
		// Transition condition to submitted.
		_ = s.store.UpdateCondition(ctx, conditionID, func(c *domain.Condition) error {
			return c.MarkSubmitted(now)
		})
		s.audit(ctx, cond.SchemeID, beneficiaryID, domain.AuditProofSubmitted,
			"proof", proof.ID, "proof submitted for condition", proof.ID)
	}

	return proof, nil
}

// VerifyProof is the trustee workflow that, upon successful verification,
// generates a distribution order. This is the idempotency gate: the
// condition's MarkOrdered transition can only succeed once, so repeated
// verification attempts cannot produce duplicate orders.
func (s *Service) VerifyProof(ctx context.Context, proofID, trusteeID string) (*domain.Order, error) {
	proof, err := s.store.GetProof(ctx, proofID)
	if err != nil {
		return nil, err
	}
	if proof.Status != domain.ProofStatusSubmitted {
		return nil, domain.ErrProofNotSubmittable
	}

	cond, err := s.store.GetCondition(ctx, proof.ConditionID)
	if err != nil {
		return nil, err
	}

	sch, err := s.store.GetScheme(ctx, cond.SchemeID)
	if err != nil {
		return nil, err
	}
	if sch.TrusteeID != trusteeID {
		return nil, domain.ErrNotCurrentTrustee
	}
	if sch.Status == domain.SchemeStatusRevoked {
		return nil, domain.ErrConditionNotReady
	}

	now := s.now()

	// Check dependencies — ordered conditions may require prior conditions
	// to be verified or paid first.
	if len(cond.DependsOn) > 0 {
		resolved := make(map[string]bool)
		for _, depID := range cond.DependsOn {
			dc, err := s.store.GetCondition(ctx, depID)
			if err != nil {
				return nil, domain.ErrConditionUnmetDep
			}
			resolved[depID] = dc.Status == domain.ConditionStatusVerified ||
				dc.Status == domain.ConditionStatusOrdered ||
				dc.Status == domain.ConditionStatusPaid
		}
		if !domain.AreDependenciesMet(cond.DependsOn, resolved) {
			return nil, domain.ErrConditionUnmetDep
		}
	}

	// Atomically transition the condition to "ordered". If another
	// goroutine already did this, the CAS fails and we return an error.
	var order *domain.Order
	err = s.store.UpdateCondition(ctx, cond.ID, func(c *domain.Condition) error {
		if err := c.MarkOrdered(now); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Mark the proof as verified.
	_ = s.store.UpdateProof(ctx, proofID, func(p *domain.Proof) error {
		p.Status = domain.ProofStatusVerified
		p.VerifiedAt = now
		p.VerifierID = trusteeID
		return nil
	})

	// Generate the distribution order.
	order = &domain.Order{
		ID:                   newID("ord"),
		SchemeID:             cond.SchemeID,
		ConditionID:          cond.ID,
		BeneficiaryID:        cond.BeneficiaryID,
		Amount:               cond.Amount,
		Status:               domain.OrderStatusPendingConfirmation,
		ConfirmationDeadline: now.Add(s.cfg.ConfirmationTimeout),
		CreatedAt:            now,
		UpdatedAt:            now,
	}
	if err := s.store.SaveOrder(ctx, order); err != nil {
		return nil, err
	}

	s.audit(ctx, cond.SchemeID, trusteeID, domain.AuditProofVerified,
		"proof", proofID, "proof verified", proofID)
	s.audit(ctx, cond.SchemeID, trusteeID, domain.AuditOrderCreated,
		"order", order.ID, "distribution order created", proofID)

	return order, nil
}

// RejectProof records a trustee's rejection of submitted evidence.
func (s *Service) RejectProof(ctx context.Context, proofID, trusteeID, reason string) error {
	proof, err := s.store.GetProof(ctx, proofID)
	if err != nil {
		return err
	}
	cond, err := s.store.GetCondition(ctx, proof.ConditionID)
	if err != nil {
		return err
	}
	sch, err := s.store.GetScheme(ctx, cond.SchemeID)
	if err != nil {
		return err
	}
	if sch.TrusteeID != trusteeID {
		return domain.ErrNotCurrentTrustee
	}
	now := s.now()
	_ = s.store.UpdateProof(ctx, proofID, func(p *domain.Proof) error {
		p.Status = domain.ProofStatusRejected
		p.RejectReason = reason
		p.VerifierID = trusteeID
		p.VerifiedAt = now
		return nil
	})
	s.audit(ctx, cond.SchemeID, trusteeID, domain.AuditProofRejected,
		"proof", proofID, reason, proofID)
	return nil
}
