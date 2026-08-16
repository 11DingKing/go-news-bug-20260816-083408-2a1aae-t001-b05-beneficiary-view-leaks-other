package store

import (
	"context"
	"time"

	"trustdist/internal/domain"
)

// OrderFilter narrows the set of orders returned by ListOrders.
type OrderFilter struct {
	SchemeID      string
	BeneficiaryID string
	ConditionID   string
	Status        domain.OrderStatus
	CreatedAfter  time.Time
	CreatedBefore time.Time
}

// AuditFilter narrows the set of audit events.
type AuditFilter struct {
	SchemeID      string
	BeneficiaryID string
	ConditionID   string
	OrderID       string
	After         time.Time
	Before        time.Time
}

// Store is the persistence abstraction. The in-memory implementation
// satisfies this interface; a SQL or KV backend could be substituted
// without changing the application layer.
type Store interface {
	// --- Scheme ---
	SaveScheme(ctx context.Context, s *domain.Scheme) error
	GetScheme(ctx context.Context, id string) (*domain.Scheme, error)
	ListSchemes(ctx context.Context) ([]*domain.Scheme, error)
	UpdateScheme(ctx context.Context, id string, fn func(*domain.Scheme) error) error

	// --- Beneficiary ---
	SaveBeneficiary(ctx context.Context, b *domain.Beneficiary) error
	GetBeneficiary(ctx context.Context, id string) (*domain.Beneficiary, error)
	ListBeneficiariesByScheme(ctx context.Context, schemeID string) ([]*domain.Beneficiary, error)

	// --- Condition ---
	SaveCondition(ctx context.Context, c *domain.Condition) error
	GetCondition(ctx context.Context, id string) (*domain.Condition, error)
	ListConditionsByScheme(ctx context.Context, schemeID string) ([]*domain.Condition, error)
	ListConditionsByBeneficiary(ctx context.Context, schemeID, beneficiaryID string) ([]*domain.Condition, error)
	UpdateCondition(ctx context.Context, id string, fn func(*domain.Condition) error) error

	// --- Proof ---
	SaveProof(ctx context.Context, p *domain.Proof) error
	GetProof(ctx context.Context, id string) (*domain.Proof, error)
	ListProofsByCondition(ctx context.Context, conditionID string) ([]*domain.Proof, error)
	UpdateProof(ctx context.Context, id string, fn func(*domain.Proof) error) error

	// --- Order ---
	SaveOrder(ctx context.Context, o *domain.Order) error
	GetOrder(ctx context.Context, id string) (*domain.Order, error)
	ListOrders(ctx context.Context, f OrderFilter) ([]*domain.Order, error)
	UpdateOrder(ctx context.Context, id string, fn func(*domain.Order) error) error

	// --- Payment ---
	SavePayment(ctx context.Context, p *domain.Payment) error
	GetPayment(ctx context.Context, id string) (*domain.Payment, error)
	ListPaymentsByOrder(ctx context.Context, orderID string) ([]*domain.Payment, error)
	ListRetriablePayments(ctx context.Context) ([]*domain.Payment, error)
	UpdatePayment(ctx context.Context, id string, fn func(*domain.Payment) error) error

	// --- Audit ---
	AppendAudit(ctx context.Context, e *domain.AuditEvent) error
	ListAudit(ctx context.Context, f AuditFilter) ([]*domain.AuditEvent, error)

	// --- Trustee assignments ---
	SaveTrusteeAssignment(ctx context.Context, a *domain.TrusteeAssignment) error
	ListTrusteeAssignments(ctx context.Context, schemeID string) ([]*domain.TrusteeAssignment, error)
	UpdateTrusteeAssignment(ctx context.Context, id string, fn func(*domain.TrusteeAssignment) error) error
}
