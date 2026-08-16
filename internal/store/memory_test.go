package store

import (
	"context"
	"errors"
	"sync"
	"testing"

	"trustdist/internal/domain"
)

func TestMemoryStoreSaveAndGetScheme(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()
	sch := &domain.Scheme{ID: "sch_1", PrincipalID: "p1", TrusteeID: "t1", Status: domain.SchemeStatusActive}
	if err := s.SaveScheme(ctx, sch); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetScheme(ctx, "sch_1")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "sch_1" {
		t.Fatalf("expected sch_1, got %s", got.ID)
	}
}

func TestMemoryStoreUpdateOrderCAS(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()
	o := &domain.Order{ID: "ord_1", Status: domain.OrderStatusPendingConfirmation}
	_ = s.SaveOrder(ctx, o)

	// First update succeeds.
	err := s.UpdateOrder(ctx, "ord_1", func(ord *domain.Order) error {
		if ord.Status != domain.OrderStatusPendingConfirmation {
			return errors.New("unexpected status")
		}
		ord.Status = domain.OrderStatusConfirmed
		return nil
	})
	if err != nil {
		t.Fatalf("first update failed: %v", err)
	}

	// Second update with the same precondition fails because status changed.
	err = s.UpdateOrder(ctx, "ord_1", func(ord *domain.Order) error {
		if ord.Status != domain.OrderStatusPendingConfirmation {
			return domain.ErrOrderNotPending
		}
		ord.Status = domain.OrderStatusVoided
		return nil
	})
	if err == nil {
		t.Fatal("expected second update to fail, but it succeeded")
	}
}

func TestMemoryStoreConcurrentUpdateOnlyOneSucceeds(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()
	o := &domain.Order{ID: "ord_concurrent", Status: domain.OrderStatusPendingConfirmation}
	_ = s.SaveOrder(ctx, o)

	var wg sync.WaitGroup
	var confirmOK, voidOK int
	var mu sync.Mutex

	wg.Add(2)
	go func() {
		defer wg.Done()
		err := s.UpdateOrder(ctx, "ord_concurrent", func(ord *domain.Order) error {
			if ord.Status != domain.OrderStatusPendingConfirmation {
				return domain.ErrOrderNotPending
			}
			ord.Status = domain.OrderStatusConfirmed
			return nil
		})
		mu.Lock()
		if err == nil {
			confirmOK++
		}
		mu.Unlock()
	}()
	go func() {
		defer wg.Done()
		err := s.UpdateOrder(ctx, "ord_concurrent", func(ord *domain.Order) error {
			if ord.Status != domain.OrderStatusPendingConfirmation {
				return domain.ErrOrderNotPending
			}
			ord.Status = domain.OrderStatusVoided
			return nil
		})
		mu.Lock()
		if err == nil {
			voidOK++
		}
		mu.Unlock()
	}()
	wg.Wait()

	if confirmOK+voidOK != 1 {
		t.Fatalf("expected exactly one concurrent update to succeed, got confirm=%d void=%d", confirmOK, voidOK)
	}
}
