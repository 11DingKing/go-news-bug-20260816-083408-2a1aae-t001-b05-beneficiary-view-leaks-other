package transport

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"trustdist/internal/domain"
)

// CreateSchemeRequest is the payload for creating a new trust scheme.
type CreateSchemeRequest struct {
	PrincipalID     string                 `json:"principal_id"`
	TrusteeID       string                 `json:"trustee_id"`
	IrrevocableDate string                 `json:"irrevocable_date"` // RFC3339
	Source          string                 `json:"source"`
	Beneficiaries   []CreateBeneficiaryReq `json:"beneficiaries"`
	Conditions      []CreateConditionReq   `json:"conditions"`
}

type CreateBeneficiaryReq struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type CreateConditionReq struct {
	ID            string   `json:"id"`
	BeneficiaryID string   `json:"beneficiary_id"`
	Description   string   `json:"description"`
	Amount        float64  `json:"amount"`
	Sequence      int      `json:"sequence"`
	DependsOn     []string `json:"depends_on,omitempty"`
}

type SubmitProofRequest struct {
	ConditionID   string `json:"condition_id"`
	BeneficiaryID string `json:"beneficiary_id"`
	Content       string `json:"content"`
}

type RotateTrusteeRequest struct {
	NewTrusteeID string `json:"new_trustee_id"`
}

type RejectProofRequest struct {
	Reason string `json:"reason"`
}

// validate checks the create-scheme payload and returns a domain.Error
// with a Field set if a specific field is invalid.
func (r *CreateSchemeRequest) validate() error {
	if strings.TrimSpace(r.PrincipalID) == "" {
		return domain.NewFieldError(domain.CodeValidation, "principal_id", "principal_id is required")
	}
	if strings.TrimSpace(r.TrusteeID) == "" {
		return domain.NewFieldError(domain.CodeValidation, "trustee_id", "trustee_id is required")
	}
	if r.IrrevocableDate == "" {
		return domain.NewFieldError(domain.CodeValidation, "irrevocable_date", "irrevocable_date is required")
	}
	if _, err := time.Parse(time.RFC3339, r.IrrevocableDate); err != nil {
		return domain.NewFieldError(domain.CodeValidation, "irrevocable_date", "irrevocable_date must be RFC3339")
	}
	if len(r.Beneficiaries) == 0 {
		return domain.NewFieldError(domain.CodeValidation, "beneficiaries", "at least one beneficiary is required")
	}
	if len(r.Conditions) == 0 {
		return domain.NewFieldError(domain.CodeValidation, "conditions", "at least one condition is required")
	}
	for _, b := range r.Beneficiaries {
		if strings.TrimSpace(b.ID) == "" {
			return domain.NewFieldError(domain.CodeValidation, "beneficiaries", "beneficiary id is required")
		}
		if strings.TrimSpace(b.Name) == "" {
			return domain.NewFieldError(domain.CodeValidation, "beneficiaries", "beneficiary name is required")
		}
	}
	for _, c := range r.Conditions {
		if strings.TrimSpace(c.ID) == "" {
			return domain.NewFieldError(domain.CodeValidation, "conditions", "condition id is required")
		}
		if c.Amount <= 0 {
			return domain.NewFieldError(domain.CodeValidation, "conditions", "condition amount must be positive")
		}
	}
	return nil
}

func (r *SubmitProofRequest) validate() error {
	if strings.TrimSpace(r.ConditionID) == "" {
		return domain.NewFieldError(domain.CodeValidation, "condition_id", "condition_id is required")
	}
	if strings.TrimSpace(r.BeneficiaryID) == "" {
		return domain.NewFieldError(domain.CodeValidation, "beneficiary_id", "beneficiary_id is required")
	}
	if strings.TrimSpace(r.Content) == "" {
		return domain.NewFieldError(domain.CodeValidation, "content", "content is required")
	}
	return nil
}

func (r *RotateTrusteeRequest) validate() error {
	if strings.TrimSpace(r.NewTrusteeID) == "" {
		return domain.NewFieldError(domain.CodeValidation, "new_trustee_id", "new_trustee_id is required")
	}
	return nil
}

// writeJSON encodes v as JSON and writes it with the given status code.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError maps a domain error to an HTTP status and JSON body.
func writeError(w http.ResponseWriter, err error) {
	if err == nil {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	var de *domain.Error
	if errors.As(err, &de) {
		status := http.StatusInternalServerError
		switch de.Code {
		case domain.CodeNotFound:
			status = http.StatusNotFound
		case domain.CodeValidation:
			status = http.StatusBadRequest
		case domain.CodeConflict:
			status = http.StatusConflict
		case domain.CodeForbidden:
			status = http.StatusForbidden
		case domain.CodeAlreadyPaid, domain.CodeConditionMet:
			status = http.StatusConflict
		case domain.CodeInvalidState:
			status = http.StatusUnprocessableEntity
		}
		body := map[string]any{"error": map[string]any{"code": de.Code, "message": de.Message}}
		if de.Field != "" {
			body["error"].(map[string]any)["field"] = de.Field
		}
		writeJSON(w, status, body)
		return
	}
	writeJSON(w, http.StatusInternalServerError, map[string]any{
		"error": map[string]any{"code": "INTERNAL", "message": err.Error()},
	})
}
