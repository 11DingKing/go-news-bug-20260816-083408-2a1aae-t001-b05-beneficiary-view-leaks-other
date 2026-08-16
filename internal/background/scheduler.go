package background

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"trustdist/internal/app"
)

// Scheduler runs periodic background tasks: scanning for expired
// orders to auto-void, and retrying failed payments. It supports
// graceful shutdown via Stop.
type Scheduler struct {
	svc      *app.Service
	interval time.Duration
	log      *slog.Logger
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	mu       sync.Mutex
	stopped  bool
}

func NewScheduler(svc *app.Service, interval time.Duration, log *slog.Logger) *Scheduler {
	if log == nil {
		log = slog.Default()
	}
	if interval <= 0 {
		interval = 10 * time.Second
	}
	return &Scheduler{svc: svc, interval: interval, log: log}
}

// Start launches the background scan loop. It returns immediately;
// use Stop to shut down.
func (s *Scheduler) Start(ctx context.Context) {
	ctx, s.cancel = context.WithCancel(ctx)

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(s.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.tick(ctx)
			}
		}
	}()
	s.log.Info("background scheduler started", "interval", s.interval.String())
}

// Stop signals the scheduler to shut down and waits for the current
// scan to complete.
func (s *Scheduler) Stop() {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.stopped = true
	s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
	s.wg.Wait()
	s.log.Info("background scheduler stopped")
}

func (s *Scheduler) tick(ctx context.Context) {
	now := time.Now()

	voided, err := s.svc.ScanExpiredOrders(ctx, now)
	if err != nil {
		s.log.Error("scan expired orders failed", "err", err)
	} else if len(voided) > 0 {
		s.log.Info("auto-voided expired orders", "count", len(voided))
	}

	retried, err := s.svc.ScanRetriablePayments(ctx)
	if err != nil {
		s.log.Error("scan retriable payments failed", "err", err)
	} else if len(retried) > 0 {
		s.log.Info("retried payments", "count", len(retried))
	}
}
