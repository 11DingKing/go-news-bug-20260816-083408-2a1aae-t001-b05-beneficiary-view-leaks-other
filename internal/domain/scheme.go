package domain

import "time"

// SchemeStatus represents the lifecycle state of a trust scheme.
type SchemeStatus string

const (
	SchemeStatusActive  SchemeStatus = "active"
	SchemeStatusLocked  SchemeStatus = "locked"
	SchemeStatusRevoked SchemeStatus = "revoked"
)

// Scheme is the top-level trust arrangement between a principal and a trustee.
// The Source field records the origin of the assets and is never exposed
// to beneficiaries.
type Scheme struct {
	ID              string       `json:"id"`
	PrincipalID     string       `json:"principal_id"`
	TrusteeID       string       `json:"trustee_id"`
	Status          SchemeStatus `json:"status"`
	IrrevocableDate time.Time    `json:"irrevocable_date"`
	Source          string       `json:"-"` // hidden from beneficiary views
	TotalAmount     float64      `json:"-"` // hidden from beneficiary views
	CreatedAt       time.Time    `json:"created_at"`
	UpdatedAt       time.Time    `json:"updated_at"`
}

// Beneficiary is a family member entitled to receive distributions.
// The beneficiary never sees TotalAmount, Source, or other beneficiaries.
type Beneficiary struct {
	ID       string `json:"id"`
	SchemeID string `json:"scheme_id"`
	Name     string `json:"name"`
}

// CanRevoke reports whether the principal may still revoke the scheme.
func (s *Scheme) CanRevoke(now time.Time) bool {
	if s.Status == SchemeStatusRevoked {
		return false
	}
	return now.Before(s.IrrevocableDate)
}

// IsLocked reports whether the irrevocable date has passed.
func (s *Scheme) IsLocked(now time.Time) bool {
	return !now.Before(s.IrrevocableDate)
}

// Revoke transitions the scheme to the revoked state. It must only be
// called before the irrevocable date.
func (s *Scheme) Revoke(now time.Time) error {
	if s.Status == SchemeStatusRevoked {
		return ErrAlreadyRevoked
	}
	if !now.Before(s.IrrevocableDate) {
		return ErrSchemeLocked
	}
	s.Status = SchemeStatusRevoked
	s.UpdatedAt = now
	return nil
}

// LockIfNeeded transitions an active scheme to locked when the
// irrevocable date has passed. Returns true if the transition occurred.
func (s *Scheme) LockIfNeeded(now time.Time) bool {
	if s.Status == SchemeStatusActive && !now.Before(s.IrrevocableDate) {
		s.Status = SchemeStatusLocked
		s.UpdatedAt = now
		return true
	}
	return false
}

// RotateTrustee assigns a new trustee to the scheme.
func (s *Scheme) RotateTrustee(newTrusteeID string, now time.Time) {
	s.TrusteeID = newTrusteeID
	s.UpdatedAt = now
}

// IsActive reports whether the scheme accepts new proofs and orders.
func (s *Scheme) IsActive(now time.Time) bool {
	return s.Status == SchemeStatusActive && now.Before(s.IrrevocableDate)
}

// Validate performs basic structural validation on a scheme.
func (s *Scheme) Validate() error {
	if s.ID == "" {
		return NewFieldError(CodeValidation, "id", "scheme id is required")
	}
	if s.PrincipalID == "" {
		return NewFieldError(CodeValidation, "principal_id", "principal id is required")
	}
	if s.TrusteeID == "" {
		return NewFieldError(CodeValidation, "trustee_id", "trustee id is required")
	}
	if s.IrrevocableDate.IsZero() {
		return NewFieldError(CodeValidation, "irrevocable_date", "irrevocable date is required")
	}
	return nil
}
