package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"trustdist/internal/app"
	"trustdist/internal/config"
	"trustdist/internal/domain"
	"trustdist/internal/store"
)

type alwaysSucceedGateway struct{}

func (alwaysSucceedGateway) Pay(_ context.Context, _ app.PaymentRequest) (app.PaymentResult, error) {
	return app.PaymentResult{Success: true}, nil
}

func setupHandlerTest(t *testing.T) (*Handler, store.Store) {
	t.Helper()
	st := store.NewMemoryStore()
	svc := app.NewService(st, alwaysSucceedGateway{}, app.Config{
		ConfirmationTimeout: 1 * time.Hour,
		PaymentMaxRetries:   3,
	}, nil)
	cfg := config.Default()
	h := NewHandler(svc, cfg, nil)
	return h, st
}

func makeRequest(method, path string, body any, headers map[string]string) *http.Request {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return req
}

// TestHTTPCreateScheme verifies that a scheme can be created via the
// HTTP API and returns a 201 with the scheme ID.
func TestHTTPCreateScheme(t *testing.T) {
	h, st := setupHandlerTest(t)

	req := makeRequest("POST", "/api/schemes", CreateSchemeRequest{
		PrincipalID:     "p1",
		TrusteeID:       "t1",
		IrrevocableDate: time.Now().Add(30 * 24 * time.Hour).Format(time.RFC3339),
		Source:          "real_estate",
		Beneficiaries: []CreateBeneficiaryReq{
			{ID: "ben_a", Name: "Alice"},
		},
		Conditions: []CreateConditionReq{
			{ID: "c1", BeneficiaryID: "ben_a", Description: "graduation", Amount: 1000, Sequence: 1},
		},
	}, nil)

	w := httptest.NewRecorder()
	h.Routes().ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}

	var resp map[string]string
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	schID := resp["scheme_id"]
	if schID == "" {
		t.Fatal("expected non-empty scheme_id")
	}

	sch, _ := st.GetScheme(context.Background(), schID)
	if sch == nil {
		t.Fatal("scheme not found in store")
	}
	if sch.Source != "real_estate" {
		t.Fatalf("expected source real_estate, got %s", sch.Source)
	}
}

// TestHTTPSubmitProofAndVerify verifies the proof submission and
// verification flow through the HTTP API.
func TestHTTPSubmitProofAndVerify(t *testing.T) {
	h, _ := setupHandlerTest(t)

	// Create scheme.
	createReq := makeRequest("POST", "/api/schemes", CreateSchemeRequest{
		PrincipalID:     "p1",
		TrusteeID:       "t1",
		IrrevocableDate: time.Now().Add(30 * 24 * time.Hour).Format(time.RFC3339),
		Beneficiaries:   []CreateBeneficiaryReq{{ID: "ben_a", Name: "Alice"}},
		Conditions:      []CreateConditionReq{{ID: "c1", BeneficiaryID: "ben_a", Description: "graduation", Amount: 500, Sequence: 1}},
	}, nil)
	w := httptest.NewRecorder()
	h.Routes().ServeHTTP(w, createReq)
	var createResp map[string]string
	_ = json.Unmarshal(w.Body.Bytes(), &createResp)
	schID := createResp["scheme_id"]

	// Submit proof.
	proofReq := makeRequest("POST", "/api/conditions/c1/proofs", SubmitProofRequest{
		BeneficiaryID: "ben_a",
		Content:       "diploma.pdf",
	}, nil)
	w = httptest.NewRecorder()
	h.Routes().ServeHTTP(w, proofReq)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 for proof submission, got %d: %s", w.Code, w.Body.String())
	}
	var proofResp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &proofResp)
	proofID := proofResp["id"].(string)

	// Verify proof.
	verifyReq := makeRequest("POST", "/api/proofs/"+proofID+"/verify", nil, map[string]string{
		"X-Trustee-ID": "t1",
	})
	w = httptest.NewRecorder()
	h.Routes().ServeHTTP(w, verifyReq)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for verify, got %d: %s", w.Code, w.Body.String())
	}
	var orderResp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &orderResp)
	if orderResp["status"] != string(domain.OrderStatusPendingConfirmation) {
		t.Fatalf("expected pending_confirmation, got %v", orderResp["status"])
	}
	_ = schID
}

// TestHTTPBeneficiaryViewOnlyOwnData verifies that a beneficiary's
// view contains only their own conditions and does not leak the
// scheme's total assets, source, or other beneficiaries.
func TestHTTPBeneficiaryViewOnlyOwnData(t *testing.T) {
	h, _ := setupHandlerTest(t)

	// Create scheme with two beneficiaries.
	createReq := makeRequest("POST", "/api/schemes", CreateSchemeRequest{
		PrincipalID:     "p1",
		TrusteeID:       "t1",
		IrrevocableDate: time.Now().Add(30 * 24 * time.Hour).Format(time.RFC3339),
		Source:          "confidential_trust",
		Beneficiaries: []CreateBeneficiaryReq{
			{ID: "ben_a", Name: "Alice"},
			{ID: "ben_b", Name: "Bob"},
		},
		Conditions: []CreateConditionReq{
			{ID: "c1", BeneficiaryID: "ben_a", Description: "cond_a", Amount: 1000, Sequence: 1},
			{ID: "c2", BeneficiaryID: "ben_b", Description: "cond_b", Amount: 5000, Sequence: 2},
		},
	}, nil)
	w := httptest.NewRecorder()
	h.Routes().ServeHTTP(w, createReq)
	var createResp map[string]string
	_ = json.Unmarshal(w.Body.Bytes(), &createResp)
	schID := createResp["scheme_id"]

	// Get beneficiary view for ben_a.
	viewReq := makeRequest("GET", "/api/schemes/"+schID+"/beneficiaries/ben_a/view", nil, nil)
	w = httptest.NewRecorder()
	h.Routes().ServeHTTP(w, viewReq)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	body := w.Body.String()
	// Should see own condition.
	if !strings.Contains(body, "cond_a") {
		t.Fatal("beneficiary view should contain own condition")
	}
	// Should NOT see other beneficiary's condition.
	if strings.Contains(body, "cond_b") {
		t.Fatal("beneficiary view must not contain other beneficiaries' conditions")
	}
	// Should NOT see the source.
	if strings.Contains(body, "confidential_trust") {
		t.Fatal("beneficiary view must not contain the asset source")
	}
}

// TestHTTPValidationError verifies that invalid input returns a 400
// with a structured error response.
func TestHTTPValidationError(t *testing.T) {
	h, _ := setupHandlerTest(t)

	// Missing required fields.
	req := makeRequest("POST", "/api/schemes", CreateSchemeRequest{
		PrincipalID: "p1",
		// TrusteeID missing.
		IrrevocableDate: time.Now().Add(30 * 24 * time.Hour).Format(time.RFC3339),
		Beneficiaries:   []CreateBeneficiaryReq{{ID: "ben_a", Name: "Alice"}},
		Conditions:      []CreateConditionReq{{ID: "c1", BeneficiaryID: "ben_a", Description: "c", Amount: 100, Sequence: 1}},
	}, nil)

	w := httptest.NewRecorder()
	h.Routes().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}

	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	errObj, ok := resp["error"].(map[string]any)
	if !ok {
		t.Fatal("expected error object in response")
	}
	if errObj["code"] != string(domain.CodeValidation) {
		t.Fatalf("expected VALIDATION code, got %v", errObj["code"])
	}
}
