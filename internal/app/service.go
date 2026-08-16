package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"time"

	"trustdist/internal/domain"
	"trustdist/internal/store"
)

// PaymentGateway abstracts the external disbursement channel.
// Implementations must be idempotent by Reference: calling Pay twice
// with the same reference must not charge twice.
type PaymentGateway interface {
	Pay(ctx context.Context, req PaymentRequest) (PaymentResult, error)
}

// PaymentRequest is the input to the payment gateway.
type PaymentRequest struct {
	OrderID   string
	Amount    float64
	Reference string // idempotency key
}

// PaymentResult is the output of a payment attempt.
type PaymentResult struct {
	Success bool
	Reason  string // non-empty on failure
}

// Config holds tunable parameters for the application layer.
type Config struct {
	ConfirmationTimeout time.Duration
	PaymentMaxRetries   int
}

// Service is the application-layer orchestrator. It wires the store,
// the payment gateway, and the configuration together and exposes
// workflow methods consumed by the HTTP transport and the background
// scheduler.
type Service struct {
	store   store.Store
	gateway PaymentGateway
	cfg     Config
	log     *slog.Logger
	now     func() time.Time
}

func NewService(s store.Store, gw PaymentGateway, cfg Config, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	if cfg.ConfirmationTimeout <= 0 {
		cfg.ConfirmationTimeout = 30 * time.Minute
	}
	if cfg.PaymentMaxRetries <= 0 {
		cfg.PaymentMaxRetries = 3
	}
	return &Service{
		store:   s,
		gateway: gw,
		cfg:     cfg,
		log:     log,
		now:     time.Now,
	}
}

// WithClock replaces the internal clock (used in tests).
func (s *Service) WithClock(f func() time.Time) *Service {
	s.now = f
	return s
}

// ClockNow returns the current time according to the service clock.
func (s *Service) ClockNow() time.Time {
	return s.now()
}

// --- helpers ---

func newID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

// NewID generates a prefixed random ID. Exported so the transport
// layer can create scheme IDs without duplicating the logic.
func NewID(prefix string) string {
	return newID(prefix)
}

func (s *Service) audit(ctx context.Context, schemeID, actor string, action domain.AuditAction, entityType, entityID, detail, proofID string) {
	_ = s.store.AppendAudit(ctx, &domain.AuditEvent{
		ID:         newID("aud"),
		SchemeID:   schemeID,
		Timestamp:  s.now(),
		Actor:      actor,
		Action:     action,
		EntityType: entityType,
		EntityID:   entityID,
		Detail:     detail,
		ProofID:    proofID,
	})
}

// CreateScheme persists a new scheme with its beneficiaries and conditions.
func (s *Service) CreateScheme(ctx context.Context, sch *domain.Scheme, beneficiaries []*domain.Beneficiary, conditions []*domain.Condition) error {
	now := s.now()
	sch.Status = domain.SchemeStatusActive
	sch.CreatedAt = now
	sch.UpdatedAt = now
	if err := sch.Validate(); err != nil {
		return err
	}
	if err := s.store.SaveScheme(ctx, sch); err != nil {
		return err
	}
	for _, b := range beneficiaries {
		b.SchemeID = sch.ID
		_ = s.store.SaveBeneficiary(ctx, b)
	}
	for _, c := range conditions {
		c.SchemeID = sch.ID
		c.Status = domain.ConditionStatusPending
		c.CreatedAt = now
		c.UpdatedAt = now
		if err := c.Validate(); err != nil {
			return err
		}
		_ = s.store.SaveCondition(ctx, c)
	}
	_ = s.store.SaveTrusteeAssignment(ctx, &domain.TrusteeAssignment{
		ID:         newID("asn"),
		SchemeID:   sch.ID,
		TrusteeID:  sch.TrusteeID,
		AssignedAt: now,
		IsCurrent:  true,
	})
	s.audit(ctx, sch.ID, sch.PrincipalID, domain.AuditSchemeCreated, "scheme", sch.ID, "", "")
	return nil
}

// GetScheme retrieves a scheme by ID.
func (s *Service) GetScheme(ctx context.Context, id string) (*domain.Scheme, error) {
	return s.store.GetScheme(ctx, id)
}
