package app

import (
	"context"
	"fmt"
	"time"

	"trustdist/internal/domain"
	"trustdist/internal/store"
)

// ConfirmOrder lets a beneficiary confirm a pending distribution order.
//
// Concurrency boundary: this competes with the background auto-void
// scanner. Both call UpdateOrder under the store's write lock, so
// only one transition can succeed. If the order was already voided
// (by timeout or manual action) Confirm returns ErrOrderNotPending.
func (s *Service) ConfirmOrder(ctx context.Context, orderID, beneficiaryID string) error {
	order, err := s.store.GetOrder(ctx, orderID)
	if err != nil {
		return err
	}
	if order.BeneficiaryID != beneficiaryID {
		return domain.ErrForbidden
	}
	now := s.now()
	var confirmed bool
	err = s.store.UpdateOrder(ctx, orderID, func(o *domain.Order) error {
		if err := o.Confirm(now); err != nil {
			return err
		}
		confirmed = true
		return nil
	})
	if err != nil {
		return err
	}
	if confirmed {
		s.audit(ctx, order.SchemeID, beneficiaryID, domain.AuditOrderConfirmed,
			"order", orderID, "beneficiary confirmed order", "")
		// Kick off payment immediately.
		if pErr := s.processOrderPayment(ctx, orderID); pErr != nil {
			s.log.Error("payment initiation failed", "order", orderID, "err", pErr)
		}
	}
	return nil
}

// VoidOrder lets the trustee manually void a pending order.
func (s *Service) VoidOrder(ctx context.Context, orderID, trusteeID string) error {
	order, err := s.store.GetOrder(ctx, orderID)
	if err != nil {
		return err
	}
	sch, err := s.store.GetScheme(ctx, order.SchemeID)
	if err != nil {
		return err
	}
	if sch.TrusteeID != trusteeID {
		return domain.ErrNotCurrentTrustee
	}
	now := s.now()
	err = s.store.UpdateOrder(ctx, orderID, func(o *domain.Order) error {
		return o.Void(domain.VoidReasonManual, now)
	})
	if err != nil {
		return err
	}
	s.audit(ctx, order.SchemeID, trusteeID, domain.AuditOrderVoided,
		"order", orderID, "manual void", "")
	return nil
}

// AutoVoidOrder is called by the background scheduler when an order's
// confirmation deadline has passed. It competes with ConfirmOrder
// for the same order; only one can win.
func (s *Service) AutoVoidOrder(ctx context.Context, orderID string) error {
	now := s.now()
	var voided bool
	err := s.store.UpdateOrder(ctx, orderID, func(o *domain.Order) error {
		if o.Status != domain.OrderStatusPendingConfirmation {
			return domain.ErrOrderNotPending
		}
		if !o.IsExpired(now) {
			return domain.ErrOrderExpired // not yet expired; skip
		}
		if err := o.Void(domain.VoidReasonTimeout, now); err != nil {
			return err
		}
		voided = true
		return nil
	})
	if err != nil && err != domain.ErrOrderExpired {
		return err
	}
	if voided {
		o, _ := s.store.GetOrder(ctx, orderID)
		schemeID := ""
		if o != nil {
			schemeID = o.SchemeID
		}
		s.audit(ctx, schemeID, "system", domain.AuditOrderAutoVoided,
			"order", orderID, "auto-voided after confirmation timeout", "")
	}
	return nil
}

// processOrderPayment initiates payment for a confirmed order.
func (s *Service) processOrderPayment(ctx context.Context, orderID string) error {
	order, err := s.store.GetOrder(ctx, orderID)
	if err != nil {
		return err
	}
	now := s.now()

	// Transition to paying.
	if err := s.store.UpdateOrder(ctx, orderID, func(o *domain.Order) error {
		return o.StartPaying(now)
	}); err != nil {
		return err
	}

	payment := &domain.Payment{
		ID:         newID("pay"),
		OrderID:    orderID,
		Amount:     order.Amount,
		Status:     domain.PaymentStatusPending,
		MaxRetries: s.cfg.PaymentMaxRetries,
		Reference:  newID("ref"),
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := s.store.SavePayment(ctx, payment); err != nil {
		return err
	}
	s.audit(ctx, order.SchemeID, "system", domain.AuditPaymentInitiated,
		"payment", payment.ID, fmt.Sprintf("payment initiated for order %s", orderID), "")

	return s.executePayment(ctx, payment.ID, order.SchemeID)
}

// executePayment calls the gateway and updates the payment status.
// Idempotency: if the payment is already successful the gateway is
// not called again.
func (s *Service) executePayment(ctx context.Context, paymentID, schemeID string) error {
	// Read current state.
	p, err := s.store.GetPayment(ctx, paymentID)
	if err != nil {
		return err
	}
	if p.Status == domain.PaymentStatusSuccess {
		return domain.ErrAlreadyPaid
	}

	// Call the gateway (outside the store lock).
	result, gErr := s.gateway.Pay(ctx, PaymentRequest{
		OrderID:   p.OrderID,
		Amount:    p.Amount,
		Reference: p.Reference,
	})

	now := s.now()
	var finalStatus domain.PaymentStatus
	if gErr != nil {
		result = PaymentResult{Success: false, Reason: gErr.Error()}
	}

	// CAS update under the store lock.
	err = s.store.UpdatePayment(ctx, paymentID, func(pm *domain.Payment) error {
		if pm.Status == domain.PaymentStatusSuccess {
			return domain.ErrAlreadyPaid // another goroutine already paid
		}
		if result.Success {
			if err := pm.MarkSuccess(now); err != nil {
				return err
			}
			finalStatus = domain.PaymentStatusSuccess
			return nil
		}
		_ = pm.MarkFailed(result.Reason, now)
		if pm.Status == domain.PaymentStatusFailed {
			finalStatus = domain.PaymentStatusFailed
		} else {
			finalStatus = domain.PaymentStatusRetrying
		}
		return nil
	})
	if err != nil {
		return err
	}

	switch finalStatus {
	case domain.PaymentStatusSuccess:
		s.handlePaymentSuccess(ctx, p.OrderID, schemeID, paymentID)
	case domain.PaymentStatusRetrying:
		s.audit(ctx, schemeID, "system", domain.AuditPaymentFailed,
			"payment", paymentID, fmt.Sprintf("payment failed, will retry: %s", result.Reason), "")
	case domain.PaymentStatusFailed:
		s.audit(ctx, schemeID, "system", domain.AuditPaymentFailed,
			"payment", paymentID, fmt.Sprintf("payment failed permanently: %s", result.Reason), "")
		_ = s.CompensatePayment(ctx, paymentID)
	}
	return nil
}

// handlePaymentSuccess updates the order and condition to paid.
func (s *Service) handlePaymentSuccess(ctx context.Context, orderID, schemeID, paymentID string) {
	now := s.now()
	s.audit(ctx, schemeID, "system", domain.AuditPaymentSucceeded,
		"payment", paymentID, "payment succeeded", "")

	order, err := s.store.GetOrder(ctx, orderID)
	if err != nil {
		return
	}
	_ = s.store.UpdateOrder(ctx, orderID, func(o *domain.Order) error {
		return o.MarkPaid(now)
	})
	_ = s.store.UpdateCondition(ctx, order.ConditionID, func(c *domain.Condition) error {
		return c.MarkPaid(now)
	})
}

// RetryPayment retries a failed or retrying payment. Idempotent: if
// the payment has already succeeded it returns ErrAlreadyPaid.
func (s *Service) RetryPayment(ctx context.Context, paymentID string) error {
	p, err := s.store.GetPayment(ctx, paymentID)
	if err != nil {
		return err
	}
	if !p.CanRetry() {
		if p.Status == domain.PaymentStatusSuccess {
			return domain.ErrAlreadyPaid
		}
		return domain.ErrConditionNotReady
	}
	order, err := s.store.GetOrder(ctx, p.OrderID)
	if err != nil {
		return err
	}
	s.audit(ctx, order.SchemeID, "system", domain.AuditPaymentRetried,
		"payment", paymentID, fmt.Sprintf("retry attempt %d", p.AttemptCount+1), "")
	return s.executePayment(ctx, paymentID, order.SchemeID)
}

// CompensatePayment handles an unrecoverable payment failure by marking
// the payment and order as compensated.
func (s *Service) CompensatePayment(ctx context.Context, paymentID string) error {
	p, err := s.store.GetPayment(ctx, paymentID)
	if err != nil {
		return err
	}
	if p.Status == domain.PaymentStatusSuccess {
		return domain.ErrAlreadyPaid
	}
	now := s.now()
	_ = s.store.UpdatePayment(ctx, paymentID, func(pm *domain.Payment) error {
		pm.MarkCompensated(now)
		return nil
	})
	order, err := s.store.GetOrder(ctx, p.OrderID)
	if err != nil {
		return err
	}
	_ = s.store.UpdateOrder(ctx, p.OrderID, func(o *domain.Order) error {
		return o.MarkCompensated(now)
	})
	s.audit(ctx, order.SchemeID, "system", domain.AuditPaymentCompensated,
		"payment", paymentID, "payment compensated after unrecoverable failure", "")
	return nil
}

// ScanExpiredOrders is called by the background scheduler to find and
// auto-void orders whose confirmation deadline has passed.
func (s *Service) ScanExpiredOrders(ctx context.Context, before time.Time) ([]string, error) {
	orders, err := s.store.ListOrders(ctx, store.OrderFilter{
		Status: domain.OrderStatusPendingConfirmation,
	})
	if err != nil {
		return nil, err
	}
	var voided []string
	for _, o := range orders {
		if !o.IsExpired(before) {
			continue
		}
		if err := s.AutoVoidOrder(ctx, o.ID); err != nil {
			s.log.Error("auto-void failed", "order", o.ID, "err", err)
			continue
		}
		voided = append(voided, o.ID)
	}
	return voided, nil
}

// ScanRetriablePayments is called by the background scheduler to retry
// payments that are in the retrying state.
func (s *Service) ScanRetriablePayments(ctx context.Context) ([]string, error) {
	payments, err := s.store.ListRetriablePayments(ctx)
	if err != nil {
		return nil, err
	}
	var retried []string
	for _, p := range payments {
		if err := s.RetryPayment(ctx, p.ID); err != nil {
			if err == domain.ErrAlreadyPaid {
				continue
			}
			s.log.Error("payment retry failed", "payment", p.ID, "err", err)
			continue
		}
		retried = append(retried, p.ID)
	}
	return retried, nil
}
