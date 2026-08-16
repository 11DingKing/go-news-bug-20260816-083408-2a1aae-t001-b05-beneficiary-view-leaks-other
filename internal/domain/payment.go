package domain

import "time"

// PaymentStatus tracks the lifecycle of an individual payment attempt.
type PaymentStatus string

const (
	PaymentStatusPending     PaymentStatus = "pending"
	PaymentStatusSuccess     PaymentStatus = "success"
	PaymentStatusFailed      PaymentStatus = "failed"
	PaymentStatusRetrying    PaymentStatus = "retrying"
	PaymentStatusCompensated PaymentStatus = "compensated"
	PaymentStatusReversed    PaymentStatus = "reversed"
)

// Payment represents a single disbursement attempt for an order.
// The Reference field is the idempotency key: the gateway must never
// charge twice for the same reference. Successful payments are never
// replayed; failed ones retain the failure reason for retry.
type Payment struct {
	ID            string        `json:"id"`
	OrderID       string        `json:"order_id"`
	Amount        float64       `json:"amount"`
	Status        PaymentStatus `json:"status"`
	FailureReason string        `json:"failure_reason,omitempty"`
	AttemptCount  int           `json:"attempt_count"`
	MaxRetries    int           `json:"max_retries"`
	Reference     string        `json:"reference"` // idempotency key
	CreatedAt     time.Time     `json:"created_at"`
	CompletedAt   time.Time     `json:"completed_at,omitempty"`
	UpdatedAt     time.Time     `json:"updated_at"`
}

// MarkSuccess records a successful payment. Once successful the payment
// is never replayed.
func (p *Payment) MarkSuccess(now time.Time) error {
	if p.Status == PaymentStatusSuccess {
		return ErrAlreadyPaid
	}
	p.Status = PaymentStatusSuccess
	p.CompletedAt = now
	p.UpdatedAt = now
	return nil
}

// MarkFailed records a failed payment attempt, preserving the reason.
// If retries remain the status becomes retrying; otherwise the caller
// must decide on compensation.
func (p *Payment) MarkFailed(reason string, now time.Time) error {
	if p.Status == PaymentStatusSuccess {
		return ErrAlreadyPaid
	}
	p.FailureReason = reason
	p.AttemptCount++
	if p.AttemptCount >= p.MaxRetries {
		p.Status = PaymentStatusFailed
	} else {
		p.Status = PaymentStatusRetrying
	}
	p.UpdatedAt = now
	return nil
}

// MarkCompensated records that an unrecoverable failure was compensated.
func (p *Payment) MarkCompensated(now time.Time) {
	p.Status = PaymentStatusCompensated
	p.UpdatedAt = now
}

// MarkReversed records that a payment was reversed during rollback.
func (p *Payment) MarkReversed(now time.Time) {
	p.Status = PaymentStatusReversed
	p.UpdatedAt = now
}

// CanRetry reports whether the payment is eligible for another attempt.
func (p *Payment) CanRetry() bool {
	return p.Status == PaymentStatusRetrying || p.Status == PaymentStatusFailed
}

// IsTerminal reports whether the payment has reached a final state.
func (p *Payment) IsTerminal() bool {
	switch p.Status {
	case PaymentStatusSuccess, PaymentStatusCompensated, PaymentStatusReversed:
		return true
	}
	return false
}

// IsRecoverable reports whether the payment can still be retried or
// needs compensation.
func (p *Payment) IsRecoverable() bool {
	return p.Status == PaymentStatusRetrying
}

// NeedsCompensation reports whether the payment has exhausted retries
// without success.
func (p *Payment) NeedsCompensation() bool {
	return p.Status == PaymentStatusFailed
}
