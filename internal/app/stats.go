package app

import (
	"context"
	"time"

	"trustdist/internal/domain"
	"trustdist/internal/store"
)

// BeneficiaryEntitlement is a single condition visible to a beneficiary.
// It deliberately omits the scheme's total assets, source, and any
// information about other beneficiaries.
type BeneficiaryEntitlement struct {
	ConditionID     string                 `json:"condition_id"`
	Description     string                 `json:"description"`
	Amount          float64                `json:"amount"`
	Sequence        int                    `json:"sequence"`
	ConditionStatus domain.ConditionStatus `json:"condition_status"`
	Order           *BeneficiaryOrder      `json:"order,omitempty"`
}

// BeneficiaryOrder is the order/payment progress visible to a beneficiary.
type BeneficiaryOrder struct {
	OrderID              string               `json:"order_id"`
	Status               domain.OrderStatus   `json:"status"`
	ConfirmationDeadline time.Time            `json:"confirmation_deadline,omitempty"`
	PaymentProgress      []BeneficiaryPayment `json:"payment_progress,omitempty"`
}

// BeneficiaryPayment is a single payment's status visible to the beneficiary.
type BeneficiaryPayment struct {
	Status        domain.PaymentStatus `json:"status"`
	Amount        float64              `json:"amount"`
	FailureReason string               `json:"failure_reason,omitempty"`
}

// BeneficiaryView is the complete response for a beneficiary inquiry.
// It contains only the beneficiary's own conditions and payment progress.
type BeneficiaryView struct {
	BeneficiaryID string                   `json:"beneficiary_id"`
	Name          string                   `json:"name"`
	Entitlements  []BeneficiaryEntitlement `json:"entitlements"`
}

// BeneficiaryView builds the confidentiality-filtered view for a
// beneficiary. The beneficiary sees only their own conditions, amounts,
// and payment progress — never the total scheme assets, the source of
// funds, or other beneficiaries' shares.
func (s *Service) BeneficiaryView(ctx context.Context, schemeID, beneficiaryID string) (*BeneficiaryView, error) {
	ben, err := s.store.GetBeneficiary(ctx, beneficiaryID)
	if err != nil {
		return nil, err
	}
	if ben.SchemeID != schemeID {
		return nil, domain.ErrForbidden
	}
	conditions, err := s.store.ListConditionsByBeneficiary(ctx, schemeID, beneficiaryID)
	if err != nil {
		return nil, err
	}
	entitlements := make([]BeneficiaryEntitlement, 0, len(conditions))
	for _, c := range conditions {
		ent := BeneficiaryEntitlement{
			ConditionID:     c.ID,
			Description:     c.Description,
			Amount:          c.Amount,
			Sequence:        c.Sequence,
			ConditionStatus: c.Status,
		}
		orders, _ := s.store.ListOrders(ctx, store.OrderFilter{
			SchemeID:      schemeID,
			BeneficiaryID: beneficiaryID,
			ConditionID:   c.ID,
		})
		if len(orders) > 0 {
			o := orders[0]
			payments, _ := s.store.ListPaymentsByOrder(ctx, o.ID)
			progress := make([]BeneficiaryPayment, 0, len(payments))
			for _, p := range payments {
				progress = append(progress, BeneficiaryPayment{
					Status:        p.Status,
					Amount:        p.Amount,
					FailureReason: p.FailureReason,
				})
			}
			ent.Order = &BeneficiaryOrder{
				OrderID:              o.ID,
				Status:               o.Status,
				ConfirmationDeadline: o.ConfirmationDeadline,
				PaymentProgress:      progress,
			}
		}
		entitlements = append(entitlements, ent)
	}
	return &BeneficiaryView{
		BeneficiaryID: beneficiaryID,
		Name:          ben.Name,
		Entitlements:  entitlements,
	}, nil
}

// Stats aggregates operational metrics for the trustee dashboard.
type Stats struct {
	SchemeID         string         `json:"scheme_id"`
	Backlog          int            `json:"backlog"`           // proofs awaiting verification
	PendingConfirm   int            `json:"pending_confirm"`   // orders awaiting beneficiary confirmation
	ExpiredVoided    int            `json:"expired_voided"`    // orders auto-voided by timeout
	RetryingPayments int            `json:"retrying_payments"` // payments in retry state
	FailedPayments   int            `json:"failed_payments"`   // payments that exhausted retries
	Compensated      int            `json:"compensated"`       // orders compensated
	Paid             int            `json:"paid"`              // orders fully paid
	InFlight         int            `json:"in_flight"`         // orders still progressing
	ByBeneficiary    map[string]int `json:"by_beneficiary"`    // backlog per beneficiary
}

// GetStats computes operational statistics for a scheme, optionally
// narrowed by beneficiary, condition, order, or time range.
func (s *Service) GetStats(ctx context.Context, schemeID string, f store.AuditFilter) (*Stats, error) {
	conditions, err := s.store.ListConditionsByScheme(ctx, schemeID)
	if err != nil {
		return nil, err
	}
	orders, err := s.store.ListOrders(ctx, store.OrderFilter{SchemeID: schemeID})
	if err != nil {
		return nil, err
	}
	stats := &Stats{
		SchemeID:      schemeID,
		ByBeneficiary: make(map[string]int),
	}
	for _, c := range conditions {
		switch c.Status {
		case domain.ConditionStatusSubmitted:
			stats.Backlog++
			stats.ByBeneficiary[c.BeneficiaryID]++
		}
	}
	for _, o := range orders {
		switch o.Status {
		case domain.OrderStatusPendingConfirmation:
			stats.PendingConfirm++
			stats.InFlight++
		case domain.OrderStatusVoided:
			if o.VoidReason == domain.VoidReasonTimeout {
				stats.ExpiredVoided++
			}
		case domain.OrderStatusPaying, domain.OrderStatusConfirmed:
			stats.InFlight++
		case domain.OrderStatusPaid:
			stats.Paid++
		case domain.OrderStatusCompensated:
			stats.Compensated++
		case domain.OrderStatusRolledBack:
			// counted by audit trail
		}
	}
	// Count payments across all orders.
	for _, o := range orders {
		payments, _ := s.store.ListPaymentsByOrder(ctx, o.ID)
		for _, p := range payments {
			switch p.Status {
			case domain.PaymentStatusRetrying:
				stats.RetryingPayments++
			case domain.PaymentStatusFailed:
				stats.FailedPayments++
			}
		}
	}
	return stats, nil
}

// GetAuditTrail returns audit events for a scheme, optionally filtered.
// This allows the trustee to trace from statistics back to the original
// proof materials.
func (s *Service) GetAuditTrail(ctx context.Context, f store.AuditFilter) ([]*domain.AuditEvent, error) {
	return s.store.ListAudit(ctx, f)
}

// GetTrusteeHistory returns the trustee assignment history for a scheme.
func (s *Service) GetTrusteeHistory(ctx context.Context, schemeID string) ([]*domain.TrusteeAssignment, error) {
	return s.store.ListTrusteeAssignments(ctx, schemeID)
}
