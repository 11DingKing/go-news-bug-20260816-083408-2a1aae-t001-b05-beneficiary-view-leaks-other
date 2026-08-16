package domain

import (
	"testing"
	"time"
)

func TestOrderConfirmFromPendingSucceeds(t *testing.T) {
	now := time.Now()
	o := &Order{Status: OrderStatusPendingConfirmation, ConfirmationDeadline: now.Add(time.Hour)}
	if err := o.Confirm(now); err != nil {
		t.Fatalf("expected success, got %v", err)
	}
	if o.Status != OrderStatusConfirmed {
		t.Fatalf("expected confirmed, got %s", o.Status)
	}
}

func TestOrderConfirmAfterExpiryFails(t *testing.T) {
	now := time.Now()
	o := &Order{Status: OrderStatusPendingConfirmation, ConfirmationDeadline: now.Add(-time.Minute)}
	if err := o.Confirm(now); err != ErrOrderExpired {
		t.Fatalf("expected ErrOrderExpired, got %v", err)
	}
}

func TestOrderVoidFromPendingSucceeds(t *testing.T) {
	now := time.Now()
	o := &Order{Status: OrderStatusPendingConfirmation, ConfirmationDeadline: now.Add(time.Hour)}
	if err := o.Void(VoidReasonManual, now); err != nil {
		t.Fatalf("expected success, got %v", err)
	}
	if o.Status != OrderStatusVoided {
		t.Fatalf("expected voided, got %s", o.Status)
	}
	if o.VoidReason != VoidReasonManual {
		t.Fatalf("expected manual void reason, got %s", o.VoidReason)
	}
}

func TestOrderConfirmOnVoidedFails(t *testing.T) {
	now := time.Now()
	o := &Order{Status: OrderStatusVoided, ConfirmationDeadline: now.Add(time.Hour)}
	if err := o.Confirm(now); err != ErrOrderNotPending {
		t.Fatalf("expected ErrOrderNotPending, got %v", err)
	}
}

func TestOrderRollbackLeavesPaidUntouched(t *testing.T) {
	now := time.Now()
	o := &Order{Status: OrderStatusPaid}
	if err := o.RollBack(now); err != nil {
		t.Fatalf("expected nil for paid order, got %v", err)
	}
	if o.Status != OrderStatusPaid {
		t.Fatalf("paid order should not be rolled back, got %s", o.Status)
	}
}

func TestOrderRollbackTransitionsInFlight(t *testing.T) {
	now := time.Now()
	for _, status := range []OrderStatus{OrderStatusPendingConfirmation, OrderStatusConfirmed, OrderStatusPaying, OrderStatusPartiallyPaid} {
		o := &Order{Status: status}
		if err := o.RollBack(now); err != nil {
			t.Fatalf("rollback of %s failed: %v", status, err)
		}
		if o.Status != OrderStatusRolledBack {
			t.Fatalf("expected rolled_back for %s, got %s", status, o.Status)
		}
		if o.VoidReason != VoidReasonRollback {
			t.Fatalf("expected rollback void reason, got %s", o.VoidReason)
		}
	}
}
