package domain

import "time"

// OrderStatus tracks the lifecycle of a distribution order.
type OrderStatus string

const (
	OrderStatusCreated             OrderStatus = "created"
	OrderStatusPendingConfirmation OrderStatus = "pending_confirmation"
	OrderStatusConfirmed           OrderStatus = "confirmed"
	OrderStatusVoided              OrderStatus = "voided"
	OrderStatusPaying              OrderStatus = "paying"
	OrderStatusPaid                OrderStatus = "paid"
	OrderStatusPartiallyPaid       OrderStatus = "partially_paid"
	OrderStatusCompensated         OrderStatus = "compensated"
	OrderStatusRolledBack          OrderStatus = "rolled_back"
)

// VoidReason explains why an order was voided.
type VoidReason string

const (
	VoidReasonTimeout  VoidReason = "confirmation_timeout"
	VoidReasonManual   VoidReason = "manual_void"
	VoidReasonRollback VoidReason = "revocation_rollback"
)

// Order is a distribution order generated after proof verification.
// It carries a confirmation deadline; if the beneficiary does not
// confirm in time the order is auto-voided.
type Order struct {
	ID                   string      `json:"id"`
	SchemeID             string      `json:"scheme_id"`
	ConditionID          string      `json:"condition_id"`
	BeneficiaryID        string      `json:"beneficiary_id"`
	Amount               float64     `json:"amount"`
	Status               OrderStatus `json:"status"`
	ConfirmationDeadline time.Time   `json:"confirmation_deadline"`
	ConfirmedAt          time.Time   `json:"confirmed_at,omitempty"`
	VoidReason           VoidReason  `json:"void_reason,omitempty"`
	CreatedAt            time.Time   `json:"created_at"`
	UpdatedAt            time.Time   `json:"updated_at"`
}

// IsExpired reports whether the confirmation deadline has passed.
func (o *Order) IsExpired(now time.Time) bool {
	return now.After(o.ConfirmationDeadline) || now.Equal(o.ConfirmationDeadline)
}

// Confirm transitions a pending order to confirmed. This is the
// concurrency boundary with auto-void: only one of the two can succeed.
func (o *Order) Confirm(now time.Time) error {
	if o.Status != OrderStatusPendingConfirmation {
		return ErrOrderNotPending
	}
	if o.IsExpired(now) {
		return ErrOrderExpired
	}
	o.Status = OrderStatusConfirmed
	o.ConfirmedAt = now
	o.UpdatedAt = now
	return nil
}

// Void transitions a pending order to voided. When called by the
// background timeout scanner it competes with manual confirmation;
// only one wins because both operate under the store's mutex.
func (o *Order) Void(reason VoidReason, now time.Time) error {
	if o.Status != OrderStatusPendingConfirmation {
		return ErrOrderNotPending
	}
	o.Status = OrderStatusVoided
	o.VoidReason = reason
	o.UpdatedAt = now
	return nil
}

// StartPaying transitions a confirmed order to paying.
func (o *Order) StartPaying(now time.Time) error {
	if o.Status != OrderStatusConfirmed {
		return ErrOrderNotPending
	}
	o.Status = OrderStatusPaying
	o.UpdatedAt = now
	return nil
}

// MarkPaid transitions a paying order to fully paid.
func (o *Order) MarkPaid(now time.Time) error {
	if o.Status != OrderStatusPaying && o.Status != OrderStatusPartiallyPaid {
		return ErrOrderNotPending
	}
	o.Status = OrderStatusPaid
	o.UpdatedAt = now
	return nil
}

// MarkPartiallyPaid records that some payment items succeeded but
// others remain outstanding.
func (o *Order) MarkPartiallyPaid(now time.Time) error {
	if o.Status != OrderStatusPaying && o.Status != OrderStatusPartiallyPaid {
		return ErrOrderNotPending
	}
	o.Status = OrderStatusPartiallyPaid
	o.UpdatedAt = now
	return nil
}

// MarkCompensated records that an unrecoverable failure was compensated.
func (o *Order) MarkCompensated(now time.Time) error {
	o.Status = OrderStatusCompensated
	o.UpdatedAt = now
	return nil
}

// RollBack transitions an in-progress order back to a stable voided
// state during revocation. Already-paid orders are left untouched.
func (o *Order) RollBack(now time.Time) error {
	switch o.Status {
	case OrderStatusPaid:
		return nil // committed; cannot roll back
	case OrderStatusPendingConfirmation, OrderStatusConfirmed, OrderStatusPaying,
		OrderStatusPartiallyPaid:
		o.Status = OrderStatusRolledBack
		o.VoidReason = VoidReasonRollback
		o.UpdatedAt = now
		return nil
	default:
		return nil
	}
}

// IsTerminal reports whether the order has reached a final state.
func (o *Order) IsTerminal() bool {
	switch o.Status {
	case OrderStatusPaid, OrderStatusVoided, OrderStatusCompensated, OrderStatusRolledBack:
		return true
	}
	return false
}

// IsInFlight reports whether the order is still progressing toward
// a payment outcome.
func (o *Order) IsInFlight() bool {
	switch o.Status {
	case OrderStatusPendingConfirmation, OrderStatusConfirmed,
		OrderStatusPaying, OrderStatusPartiallyPaid:
		return true
	}
	return false
}
