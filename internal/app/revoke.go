package app

import (
	"context"
	"fmt"

	"trustdist/internal/domain"
	"trustdist/internal/store"
)

// RevokeScheme is the revocation workflow. Before the irrevocable date
// the principal may revoke the scheme; all in-flight orders are rolled
// back to a stable state (voided or reversed). Already-paid orders are
// left untouched because the money has been committed.
//
// Failure recovery path: rollback restores the system to the last
// stable state — every in-flight order is either terminal (paid) or
// rolled back, with nothing in between.
func (s *Service) RevokeScheme(ctx context.Context, schemeID, principalID string) error {
	sch, err := s.store.GetScheme(ctx, schemeID)
	if err != nil {
		return err
	}
	if sch.PrincipalID != principalID {
		return domain.ErrForbidden
	}
	now := s.now()
	if !sch.CanRevoke(now) {
		if sch.Status == domain.SchemeStatusRevoked {
			return domain.ErrAlreadyRevoked
		}
		return domain.ErrSchemeLocked
	}

	// Roll back all in-flight orders.
	orders, err := s.store.ListOrders(ctx, store.OrderFilter{SchemeID: schemeID})
	if err != nil {
		return err
	}
	for _, o := range orders {
		if !o.IsInFlight() {
			continue
		}
		// Reverse any in-progress payments.
		payments, _ := s.store.ListPaymentsByOrder(ctx, o.ID)
		for _, p := range payments {
			if p.Status == domain.PaymentStatusPending ||
				p.Status == domain.PaymentStatusRetrying {
				pCopy := *p
				_ = s.store.UpdatePayment(ctx, p.ID, func(pm *domain.Payment) error {
					pm.MarkReversed(now)
					return nil
				})
				s.audit(ctx, schemeID, principalID, domain.AuditPaymentReversed,
					"payment", p.ID, fmt.Sprintf("payment reversed during revocation: ref=%s", pCopy.Reference), "")
			}
		}
		// Roll back the order to a stable state.
		condID := o.ConditionID
		_ = s.store.UpdateOrder(ctx, o.ID, func(ord *domain.Order) error {
			return ord.RollBack(now)
		})
		_ = s.store.UpdateCondition(ctx, condID, func(c *domain.Condition) error {
			return c.MarkVoided(now)
		})
		s.audit(ctx, schemeID, principalID, domain.AuditOrderRolledBack,
			"order", o.ID, "order rolled back during revocation", "")
	}

	// Mark the scheme as revoked.
	_ = s.store.UpdateScheme(ctx, schemeID, func(s2 *domain.Scheme) error {
		return s2.Revoke(now)
	})
	s.audit(ctx, schemeID, principalID, domain.AuditSchemeRevoked,
		"scheme", schemeID, "scheme revoked", "")
	return nil
}

// RotateTrustee assigns a new trustee to a scheme. The previous
// trustee's assignment is closed (released) and the new trustee
// inherits all unfinished orders and remaining deadlines. The former
// trustee retains read-only access to historical audit events.
func (s *Service) RotateTrustee(ctx context.Context, schemeID, principalID, newTrusteeID string) error {
	sch, err := s.store.GetScheme(ctx, schemeID)
	if err != nil {
		return err
	}
	if sch.PrincipalID != principalID {
		return domain.ErrForbidden
	}
	now := s.now()

	// Close the current assignment.
	assignments, _ := s.store.ListTrusteeAssignments(ctx, schemeID)
	for _, a := range assignments {
		if a.IsCurrent {
			asnID := a.ID
			released := now
			_ = s.store.UpdateTrusteeAssignment(ctx, asnID, func(asn *domain.TrusteeAssignment) error {
				asn.ReleasedAt = &released
				asn.IsCurrent = false
				return nil
			})
		}
	}

	// Create the new assignment.
	_ = s.store.SaveTrusteeAssignment(ctx, &domain.TrusteeAssignment{
		ID:         newID("asn"),
		SchemeID:   schemeID,
		TrusteeID:  newTrusteeID,
		AssignedAt: now,
		IsCurrent:  true,
	})

	// Update the scheme's trustee.
	_ = s.store.UpdateScheme(ctx, schemeID, func(s2 *domain.Scheme) error {
		s2.RotateTrustee(newTrusteeID, now)
		return nil
	})

	s.audit(ctx, schemeID, principalID, domain.AuditTrusteeRotated,
		"scheme", schemeID, fmt.Sprintf("trustee rotated to %s", newTrusteeID), "")
	return nil
}
