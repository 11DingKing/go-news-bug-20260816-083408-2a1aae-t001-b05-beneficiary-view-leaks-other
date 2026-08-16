package domain

import "fmt"

// ErrorCode identifies a class of domain error.
type ErrorCode string

const (
	CodeNotFound     ErrorCode = "NOT_FOUND"
	CodeInvalidState ErrorCode = "INVALID_STATE"
	CodeValidation   ErrorCode = "VALIDATION"
	CodeConflict     ErrorCode = "CONFLICT"
	CodeForbidden    ErrorCode = "FORBIDDEN"
	CodeInternal     ErrorCode = "INTERNAL"
	CodeAlreadyPaid  ErrorCode = "ALREADY_PAID"
	CodeConditionMet ErrorCode = "CONDITION_MET"
)

// Error is a structured domain error carrying a machine-readable code
// and an optional field name for validation problems.
type Error struct {
	Code    ErrorCode
	Message string
	Field   string
	Cause   error
}

func (e *Error) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *Error) Unwrap() error { return e.Cause }

func NewError(code ErrorCode, msg string) *Error {
	return &Error{Code: code, Message: msg}
}

func NewFieldError(code ErrorCode, field, msg string) *Error {
	return &Error{Code: code, Message: msg, Field: field}
}

// Sentinel errors.
var (
	ErrNotFound              = NewError(CodeNotFound, "entity not found")
	ErrSchemeNotFound        = NewError(CodeNotFound, "scheme not found")
	ErrConditionNotFound     = NewError(CodeNotFound, "condition not found")
	ErrProofNotFound         = NewError(CodeNotFound, "proof not found")
	ErrOrderNotFound         = NewError(CodeNotFound, "order not found")
	ErrPaymentNotFound       = NewError(CodeNotFound, "payment not found")
	ErrBeneficiaryNotFound   = NewError(CodeNotFound, "beneficiary not found")
	ErrAlreadyRevoked        = NewError(CodeConflict, "scheme already revoked")
	ErrSchemeLocked          = NewError(CodeConflict, "scheme is locked past irrevocable date")
	ErrConditionNotReady     = NewError(CodeInvalidState, "condition is not ready for this operation")
	ErrConditionProcessed    = NewError(CodeConflict, "condition already has an active order or payout")
	ErrConditionUnmetDep     = NewError(CodeInvalidState, "condition depends on another unmet condition")
	ErrProofNotSubmittable   = NewError(CodeInvalidState, "proof cannot be submitted in current state")
	ErrProofAlreadyVerified  = NewError(CodeConflict, "proof already verified")
	ErrOrderNotPending       = NewError(CodeInvalidState, "order is not pending confirmation")
	ErrOrderExpired          = NewError(CodeConflict, "order confirmation deadline has passed")
	ErrOrderAlreadyConfirmed = NewError(CodeConflict, "order already confirmed")
	ErrAlreadyPaid           = NewError(CodeAlreadyPaid, "payment already succeeded; will not replay")
	ErrMaxRetriesExceeded    = NewError(CodeConflict, "maximum payment retries exceeded")
	ErrForbidden             = NewError(CodeForbidden, "actor is not authorised for this operation")
	ErrNotCurrentTrustee     = NewError(CodeForbidden, "only the current trustee may perform this action")
)
