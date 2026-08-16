package domain

import "time"

// ConditionStatus tracks the lifecycle of a single distribution condition.
type ConditionStatus string

const (
	ConditionStatusPending    ConditionStatus = "pending"
	ConditionStatusSubmitted  ConditionStatus = "submitted"
	ConditionStatusVerified   ConditionStatus = "verified"
	ConditionStatusOrdered    ConditionStatus = "ordered"
	ConditionStatusPaid       ConditionStatus = "paid"
	ConditionStatusVoided     ConditionStatus = "voided"
	ConditionStatusRolledBack ConditionStatus = "rolled_back"
)

// Condition defines a criterion a beneficiary must meet to receive a
// distribution. Sequence and DependsOn allow ordered conditions.
type Condition struct {
	ID            string          `json:"id"`
	SchemeID      string          `json:"scheme_id"`
	BeneficiaryID string          `json:"beneficiary_id"`
	Description   string          `json:"description"`
	Amount        float64         `json:"amount"`
	Sequence      int             `json:"sequence"`
	DependsOn     []string        `json:"depends_on,omitempty"`
	Status        ConditionStatus `json:"status"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
}

// ProofStatus tracks the verification state of submitted evidence.
type ProofStatus string

const (
	ProofStatusSubmitted ProofStatus = "submitted"
	ProofStatusVerified  ProofStatus = "verified"
	ProofStatusRejected  ProofStatus = "rejected"
	ProofStatusMerged    ProofStatus = "merged"
)

// Proof is evidence material submitted by a beneficiary for a condition.
// When a duplicate or supplementary proof is submitted for an already-
// pending condition, it is marked as merged rather than processed again.
type Proof struct {
	ID            string      `json:"id"`
	ConditionID   string      `json:"condition_id"`
	BeneficiaryID string      `json:"beneficiary_id"`
	Content       string      `json:"content"`
	Status        ProofStatus `json:"status"`
	MergedInto    string      `json:"merged_into,omitempty"`
	SubmittedAt   time.Time   `json:"submitted_at"`
	VerifiedAt    time.Time   `json:"verified_at,omitempty"`
	VerifierID    string      `json:"verifier_id,omitempty"`
	RejectReason  string      `json:"reject_reason,omitempty"`
}

// MarkSubmitted transitions a pending condition to submitted.
func (c *Condition) MarkSubmitted(now time.Time) error {
	if c.Status == ConditionStatusOrdered || c.Status == ConditionStatusPaid {
		return ErrConditionProcessed
	}
	if c.Status == ConditionStatusVoided || c.Status == ConditionStatusRolledBack {
		return ErrConditionNotReady
	}
	if c.Status == ConditionStatusPending {
		c.Status = ConditionStatusSubmitted
		c.UpdatedAt = now
	}
	return nil
}

// MarkOrdered transitions a submitted/verified condition to ordered,
// indicating a distribution order has been generated. This is the
// idempotency gate: once ordered, the condition cannot produce another order.
func (c *Condition) MarkOrdered(now time.Time) error {
	switch c.Status {
	case ConditionStatusSubmitted, ConditionStatusVerified:
		c.Status = ConditionStatusOrdered
		c.UpdatedAt = now
		return nil
	case ConditionStatusOrdered, ConditionStatusPaid:
		return ErrConditionProcessed
	default:
		return ErrConditionNotReady
	}
}

// MarkPaid transitions an ordered condition to paid.
func (c *Condition) MarkPaid(now time.Time) error {
	if c.Status != ConditionStatusOrdered {
		return ErrConditionNotReady
	}
	c.Status = ConditionStatusPaid
	c.UpdatedAt = now
	return nil
}

// MarkVoided transitions a condition to voided (e.g. on revocation rollback
// when no payment has been committed).
func (c *Condition) MarkVoided(now time.Time) error {
	if c.Status == ConditionStatusPaid {
		return ErrConditionProcessed
	}
	c.Status = ConditionStatusVoided
	c.UpdatedAt = now
	return nil
}

// MarkRolledBack transitions a condition to rolled_back during revocation
// when an in-progress payment is reversed.
func (c *Condition) MarkRolledBack(now time.Time) error {
	c.Status = ConditionStatusRolledBack
	c.UpdatedAt = now
	return nil
}

// IsTerminal reports whether the condition has reached a final state.
func (c *Condition) IsTerminal() bool {
	return c.Status == ConditionStatusPaid ||
		c.Status == ConditionStatusVoided ||
		c.Status == ConditionStatusRolledBack
}

// Validate checks structural integrity.
func (c *Condition) Validate() error {
	if c.ID == "" {
		return NewFieldError(CodeValidation, "id", "condition id is required")
	}
	if c.BeneficiaryID == "" {
		return NewFieldError(CodeValidation, "beneficiary_id", "beneficiary id is required")
	}
	if c.Amount <= 0 {
		return NewFieldError(CodeValidation, "amount", "amount must be positive")
	}
	return nil
}

// AreDependenciesMet checks whether every condition in deps has reached
// at least the verified state.
func AreDependenciesMet(deps []string, resolved map[string]bool) bool {
	for _, d := range deps {
		if !resolved[d] {
			return false
		}
	}
	return true
}
