package transport

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"time"

	"trustdist/internal/app"
	"trustdist/internal/config"
	"trustdist/internal/domain"
	"trustdist/internal/store"
)

// Handler wires the application service to HTTP endpoints.
type Handler struct {
	svc *app.Service
	cfg config.Config
	log *slog.Logger
}

func NewHandler(svc *app.Service, cfg config.Config, log *slog.Logger) *Handler {
	if log == nil {
		log = slog.Default()
	}
	return &Handler{svc: svc, cfg: cfg, log: log}
}

// Routes builds the HTTP multiplexer for the service.
func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", h.healthz)

	// Scheme management (principal).
	mux.HandleFunc("POST /api/schemes", h.createScheme)
	mux.HandleFunc("GET /api/schemes/{id}", h.getScheme)
	mux.HandleFunc("POST /api/schemes/{id}/revoke", h.revokeScheme)
	mux.HandleFunc("POST /api/schemes/{id}/trustee/rotate", h.rotateTrustee)

	// Trustee operations.
	mux.HandleFunc("GET /api/schemes/{id}/stats", h.getStats)
	mux.HandleFunc("GET /api/schemes/{id}/audit", h.getAuditTrail)
	mux.HandleFunc("GET /api/schemes/{id}/trustees", h.getTrusteeHistory)

	// Proof workflow.
	mux.HandleFunc("POST /api/conditions/{id}/proofs", h.submitProof)
	mux.HandleFunc("POST /api/proofs/{id}/verify", h.verifyProof)
	mux.HandleFunc("POST /api/proofs/{id}/reject", h.rejectProof)

	// Order workflow.
	mux.HandleFunc("POST /api/orders/{id}/confirm", h.confirmOrder)
	mux.HandleFunc("POST /api/orders/{id}/void", h.voidOrder)
	mux.HandleFunc("POST /api/payments/{id}/retry", h.retryPayment)

	// Beneficiary confidential view.
	mux.HandleFunc("GET /api/schemes/{id}/beneficiaries/{bid}/view", h.beneficiaryView)

	return h.withMiddleware(mux)
}

// --- middleware ---

func (h *Handler) withMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(ww, r)
		h.log.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", ww.status,
			"duration", time.Since(start).String(),
		)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

// --- handlers ---

func (h *Handler) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "port": h.cfg.Port})
}

func (h *Handler) createScheme(w http.ResponseWriter, r *http.Request) {
	var req CreateSchemeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := req.validate(); err != nil {
		writeError(w, err)
		return
	}
	irrev, err := time.Parse(time.RFC3339, req.IrrevocableDate)
	if err != nil {
		writeError(w, domain.NewFieldError(domain.CodeValidation, "irrevocable_date", err.Error()))
		return
	}
	sch := &domain.Scheme{
		ID:              newSchemeID(),
		PrincipalID:     req.PrincipalID,
		TrusteeID:       req.TrusteeID,
		IrrevocableDate: irrev,
		Source:          req.Source,
	}
	var benefs []*domain.Beneficiary
	for _, b := range req.Beneficiaries {
		benefs = append(benefs, &domain.Beneficiary{ID: b.ID, Name: b.Name})
	}
	var conds []*domain.Condition
	for _, c := range req.Conditions {
		conds = append(conds, &domain.Condition{
			ID:            c.ID,
			BeneficiaryID: c.BeneficiaryID,
			Description:   c.Description,
			Amount:        c.Amount,
			Sequence:      c.Sequence,
			DependsOn:     c.DependsOn,
		})
	}
	if err := h.svc.CreateScheme(r.Context(), sch, benefs, conds); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"scheme_id": sch.ID})
}

func (h *Handler) getScheme(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sch, err := h.svc.GetScheme(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sch)
}

func (h *Handler) revokeScheme(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	principalID := r.Header.Get("X-Principal-ID")
	if principalID == "" {
		writeError(w, domain.NewFieldError(domain.CodeValidation, "X-Principal-ID", "X-Principal-ID header is required"))
		return
	}
	if err := h.svc.RevokeScheme(r.Context(), id, principalID); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

func (h *Handler) rotateTrustee(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req RotateTrusteeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := req.validate(); err != nil {
		writeError(w, err)
		return
	}
	principalID := r.Header.Get("X-Principal-ID")
	if principalID == "" {
		writeError(w, domain.NewFieldError(domain.CodeValidation, "X-Principal-ID", "X-Principal-ID header is required"))
		return
	}
	if err := h.svc.RotateTrustee(r.Context(), id, principalID, req.NewTrusteeID); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "rotated", "trustee_id": req.NewTrusteeID})
}

func (h *Handler) getStats(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	f := store.AuditFilter{SchemeID: id}
	if v := r.URL.Query().Get("after"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			f.After = t
		}
	}
	if v := r.URL.Query().Get("before"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			f.Before = t
		}
	}
	stats, err := h.svc.GetStats(r.Context(), id, f)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (h *Handler) getAuditTrail(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	f := store.AuditFilter{SchemeID: id}
	if v := r.URL.Query().Get("after"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			f.After = t
		}
	}
	if v := r.URL.Query().Get("before"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			f.Before = t
		}
	}
	events, err := h.svc.GetAuditTrail(r.Context(), f)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

func (h *Handler) getTrusteeHistory(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	assignments, err := h.svc.GetTrusteeHistory(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"assignments": assignments})
}

func (h *Handler) submitProof(w http.ResponseWriter, r *http.Request) {
	conditionID := r.PathValue("id")
	var req SubmitProofRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	req.ConditionID = conditionID
	if err := req.validate(); err != nil {
		writeError(w, err)
		return
	}
	proof, err := h.svc.SubmitProof(r.Context(), req.ConditionID, req.BeneficiaryID, req.Content)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, proof)
}

func (h *Handler) verifyProof(w http.ResponseWriter, r *http.Request) {
	proofID := r.PathValue("id")
	trusteeID := r.Header.Get("X-Trustee-ID")
	if trusteeID == "" {
		writeError(w, domain.NewFieldError(domain.CodeValidation, "X-Trustee-ID", "X-Trustee-ID header is required"))
		return
	}
	order, err := h.svc.VerifyProof(r.Context(), proofID, trusteeID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, order)
}

func (h *Handler) rejectProof(w http.ResponseWriter, r *http.Request) {
	proofID := r.PathValue("id")
	trusteeID := r.Header.Get("X-Trustee-ID")
	if trusteeID == "" {
		writeError(w, domain.NewFieldError(domain.CodeValidation, "X-Trustee-ID", "X-Trustee-ID header is required"))
		return
	}
	var req RejectProofRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := h.svc.RejectProof(r.Context(), proofID, trusteeID, req.Reason); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "rejected"})
}

func (h *Handler) confirmOrder(w http.ResponseWriter, r *http.Request) {
	orderID := r.PathValue("id")
	beneficiaryID := r.Header.Get("X-Beneficiary-ID")
	if beneficiaryID == "" {
		writeError(w, domain.NewFieldError(domain.CodeValidation, "X-Beneficiary-ID", "X-Beneficiary-ID header is required"))
		return
	}
	if err := h.svc.ConfirmOrder(r.Context(), orderID, beneficiaryID); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "confirmed"})
}

func (h *Handler) voidOrder(w http.ResponseWriter, r *http.Request) {
	orderID := r.PathValue("id")
	trusteeID := r.Header.Get("X-Trustee-ID")
	if trusteeID == "" {
		writeError(w, domain.NewFieldError(domain.CodeValidation, "X-Trustee-ID", "X-Trustee-ID header is required"))
		return
	}
	if err := h.svc.VoidOrder(r.Context(), orderID, trusteeID); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "voided"})
}

func (h *Handler) retryPayment(w http.ResponseWriter, r *http.Request) {
	paymentID := r.PathValue("id")
	if err := h.svc.RetryPayment(r.Context(), paymentID); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "retried"})
}

func (h *Handler) beneficiaryView(w http.ResponseWriter, r *http.Request) {
	schemeID := r.PathValue("id")
	beneficiaryID := r.PathValue("bid")
	view, err := h.svc.BeneficiaryView(r.Context(), schemeID, beneficiaryID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// --- helpers ---

func decodeJSON(r *http.Request, dst any) error {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return domain.NewError(domain.CodeValidation, "failed to read request body")
	}
	defer r.Body.Close()
	if len(body) == 0 {
		return domain.NewError(domain.CodeValidation, "request body is empty")
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return domain.NewFieldError(domain.CodeValidation, "body", "invalid JSON: "+err.Error())
	}
	return nil
}

func newSchemeID() string {
	return app.NewID("sch")
}
