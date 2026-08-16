package domain

import "time"

// AuditAction enumerates the events recorded in the audit trail.
type AuditAction string

const (
	AuditSchemeCreated      AuditAction = "scheme_created"
	AuditSchemeRevoked      AuditAction = "scheme_revoked"
	AuditSchemeLocked       AuditAction = "scheme_locked"
	AuditTrusteeRotated     AuditAction = "trustee_rotated"
	AuditProofSubmitted     AuditAction = "proof_submitted"
	AuditProofMerged        AuditAction = "proof_merged"
	AuditProofVerified      AuditAction = "proof_verified"
	AuditProofRejected      AuditAction = "proof_rejected"
	AuditOrderCreated       AuditAction = "order_created"
	AuditOrderConfirmed     AuditAction = "order_confirmed"
	AuditOrderVoided        AuditAction = "order_voided"
	AuditOrderAutoVoided    AuditAction = "order_auto_voided"
	AuditPaymentInitiated   AuditAction = "payment_initiated"
	AuditPaymentSucceeded   AuditAction = "payment_succeeded"
	AuditPaymentFailed      AuditAction = "payment_failed"
	AuditPaymentRetried     AuditAction = "payment_retried"
	AuditPaymentCompensated AuditAction = "payment_compensated"
	AuditPaymentReversed    AuditAction = "payment_reversed"
	AuditOrderRolledBack    AuditAction = "order_rolled_back"
)

// AuditEvent is an immutable record of a significant domain action.
// Every state transition that affects money flow is logged here so
// that the trustee can trace from statistics back to original proofs.
type AuditEvent struct {
	ID         string      `json:"id"`
	SchemeID   string      `json:"scheme_id"`
	Timestamp  time.Time   `json:"timestamp"`
	Actor      string      `json:"actor"`
	Action     AuditAction `json:"action"`
	EntityType string      `json:"entity_type"`
	EntityID   string      `json:"entity_id"`
	Detail     string      `json:"detail,omitempty"`
	ProofID    string      `json:"proof_id,omitempty"`
}

// TrusteeAssignment records the tenure of a trustee on a scheme.
// When a trustee is rotated the previous assignment is closed and a
// new one created. Former trustees retain read-only access to history.
type TrusteeAssignment struct {
	ID         string     `json:"id"`
	SchemeID   string     `json:"scheme_id"`
	TrusteeID  string     `json:"trustee_id"`
	AssignedAt time.Time  `json:"assigned_at"`
	ReleasedAt *time.Time `json:"released_at,omitempty"`
	IsCurrent  bool       `json:"is_current"`
}
