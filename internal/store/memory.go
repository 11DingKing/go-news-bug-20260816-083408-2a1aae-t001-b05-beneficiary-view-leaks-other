package store

import (
	"context"
	"sort"
	"sync"

	"trustdist/internal/domain"
)

// MemoryStore is a concurrency-safe in-memory implementation of Store.
// All public read methods acquire a read lock; all writes and the CAS
// Update* methods acquire a write lock so that compare-and-swap
// transitions are atomic.
type MemoryStore struct {
	mu          sync.RWMutex
	schemes     map[string]*domain.Scheme
	benefs      map[string]*domain.Beneficiary
	conditions  map[string]*domain.Condition
	proofs      map[string]*domain.Proof
	orders      map[string]*domain.Order
	payments    map[string]*domain.Payment
	audit       []*domain.AuditEvent
	assignments []*domain.TrusteeAssignment
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		schemes:    make(map[string]*domain.Scheme),
		benefs:     make(map[string]*domain.Beneficiary),
		conditions: make(map[string]*domain.Condition),
		proofs:     make(map[string]*domain.Proof),
		orders:     make(map[string]*domain.Order),
		payments:   make(map[string]*domain.Payment),
	}
}

// --- Scheme ---

func (s *MemoryStore) SaveScheme(_ context.Context, sch *domain.Scheme) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.schemes[sch.ID] = sch
	return nil
}

func (s *MemoryStore) GetScheme(_ context.Context, id string) (*domain.Scheme, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sch, ok := s.schemes[id]
	if !ok {
		return nil, domain.ErrSchemeNotFound
	}
	cp := *sch
	return &cp, nil
}

func (s *MemoryStore) ListSchemes(_ context.Context) ([]*domain.Scheme, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*domain.Scheme, 0, len(s.schemes))
	for _, sch := range s.schemes {
		cp := *sch
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

// --- Beneficiary ---

func (s *MemoryStore) SaveBeneficiary(_ context.Context, b *domain.Beneficiary) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.benefs[b.ID] = b
	return nil
}

func (s *MemoryStore) GetBeneficiary(_ context.Context, id string) (*domain.Beneficiary, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	b, ok := s.benefs[id]
	if !ok {
		return nil, domain.ErrBeneficiaryNotFound
	}
	cp := *b
	return &cp, nil
}

func (s *MemoryStore) ListBeneficiariesByScheme(_ context.Context, schemeID string) ([]*domain.Beneficiary, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*domain.Beneficiary
	for _, b := range s.benefs {
		if b.SchemeID == schemeID {
			cp := *b
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// --- Condition ---

func (s *MemoryStore) SaveCondition(_ context.Context, c *domain.Condition) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conditions[c.ID] = c
	return nil
}

func (s *MemoryStore) GetCondition(_ context.Context, id string) (*domain.Condition, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.conditions[id]
	if !ok {
		return nil, domain.ErrConditionNotFound
	}
	cp := *c
	cp.DependsOn = append([]string(nil), c.DependsOn...)
	return &cp, nil
}

func (s *MemoryStore) ListConditionsByScheme(_ context.Context, schemeID string) ([]*domain.Condition, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*domain.Condition
	for _, c := range s.conditions {
		if c.SchemeID == schemeID {
			cp := *c
			cp.DependsOn = append([]string(nil), c.DependsOn...)
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Sequence < out[j].Sequence })
	return out, nil
}

func (s *MemoryStore) ListConditionsByBeneficiary(_ context.Context, schemeID, beneficiaryID string) ([]*domain.Condition, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*domain.Condition
	for _, c := range s.conditions {
		if c.SchemeID == schemeID && c.BeneficiaryID == beneficiaryID {
			cp := *c
			cp.DependsOn = append([]string(nil), c.DependsOn...)
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Sequence < out[j].Sequence })
	return out, nil
}

func (s *MemoryStore) UpdateCondition(_ context.Context, id string, fn func(*domain.Condition) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.conditions[id]
	if !ok {
		return domain.ErrConditionNotFound
	}
	return fn(c)
}

// --- Proof ---

func (s *MemoryStore) SaveProof(_ context.Context, p *domain.Proof) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.proofs[p.ID] = p
	return nil
}

func (s *MemoryStore) GetProof(_ context.Context, id string) (*domain.Proof, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.proofs[id]
	if !ok {
		return nil, domain.ErrProofNotFound
	}
	cp := *p
	return &cp, nil
}

func (s *MemoryStore) ListProofsByCondition(_ context.Context, conditionID string) ([]*domain.Proof, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*domain.Proof
	for _, p := range s.proofs {
		if p.ConditionID == conditionID {
			cp := *p
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SubmittedAt.Before(out[j].SubmittedAt) })
	return out, nil
}

func (s *MemoryStore) UpdateProof(_ context.Context, id string, fn func(*domain.Proof) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.proofs[id]
	if !ok {
		return domain.ErrProofNotFound
	}
	return fn(p)
}

// --- Order ---

func (s *MemoryStore) SaveOrder(_ context.Context, o *domain.Order) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.orders[o.ID] = o
	return nil
}

func (s *MemoryStore) GetOrder(_ context.Context, id string) (*domain.Order, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	o, ok := s.orders[id]
	if !ok {
		return nil, domain.ErrOrderNotFound
	}
	cp := *o
	return &cp, nil
}

func (s *MemoryStore) ListOrders(_ context.Context, f OrderFilter) ([]*domain.Order, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*domain.Order
	for _, o := range s.orders {
		if f.SchemeID != "" && o.SchemeID != f.SchemeID {
			continue
		}
		if f.BeneficiaryID != "" && o.BeneficiaryID != f.BeneficiaryID {
			continue
		}
		if f.ConditionID != "" && o.ConditionID != f.ConditionID {
			continue
		}
		if f.Status != "" && o.Status != f.Status {
			continue
		}
		if !f.CreatedAfter.IsZero() && o.CreatedAt.Before(f.CreatedAfter) {
			continue
		}
		if !f.CreatedBefore.IsZero() && o.CreatedAt.After(f.CreatedBefore) {
			continue
		}
		cp := *o
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (s *MemoryStore) UpdateOrder(_ context.Context, id string, fn func(*domain.Order) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orders[id]
	if !ok {
		return domain.ErrOrderNotFound
	}
	return fn(o)
}

// --- Payment ---

func (s *MemoryStore) SavePayment(_ context.Context, p *domain.Payment) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.payments[p.ID] = p
	return nil
}

func (s *MemoryStore) GetPayment(_ context.Context, id string) (*domain.Payment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.payments[id]
	if !ok {
		return nil, domain.ErrPaymentNotFound
	}
	cp := *p
	return &cp, nil
}

func (s *MemoryStore) ListPaymentsByOrder(_ context.Context, orderID string) ([]*domain.Payment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*domain.Payment
	for _, p := range s.payments {
		if p.OrderID == orderID {
			cp := *p
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (s *MemoryStore) ListRetriablePayments(_ context.Context) ([]*domain.Payment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*domain.Payment
	for _, p := range s.payments {
		if p.CanRetry() {
			cp := *p
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (s *MemoryStore) UpdatePayment(_ context.Context, id string, fn func(*domain.Payment) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.payments[id]
	if !ok {
		return domain.ErrPaymentNotFound
	}
	return fn(p)
}

// --- Audit ---

func (s *MemoryStore) AppendAudit(_ context.Context, e *domain.AuditEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.audit = append(s.audit, e)
	return nil
}

func (s *MemoryStore) ListAudit(_ context.Context, f AuditFilter) ([]*domain.AuditEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*domain.AuditEvent
	for _, e := range s.audit {
		if f.SchemeID != "" && e.SchemeID != f.SchemeID {
			continue
		}
		if !f.After.IsZero() && e.Timestamp.Before(f.After) {
			continue
		}
		if !f.Before.IsZero() && e.Timestamp.After(f.Before) {
			continue
		}
		cp := *e
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Timestamp.Before(out[j].Timestamp) })
	return out, nil
}

// --- Trustee assignments ---

func (s *MemoryStore) SaveTrusteeAssignment(_ context.Context, a *domain.TrusteeAssignment) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.assignments = append(s.assignments, a)
	return nil
}

func (s *MemoryStore) ListTrusteeAssignments(_ context.Context, schemeID string) ([]*domain.TrusteeAssignment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*domain.TrusteeAssignment
	for _, a := range s.assignments {
		if a.SchemeID == schemeID {
			cp := *a
			if a.ReleasedAt != nil {
				t := *a.ReleasedAt
				cp.ReleasedAt = &t
			}
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AssignedAt.Before(out[j].AssignedAt) })
	return out, nil
}

// --- Scheme CAS ---

func (s *MemoryStore) UpdateScheme(_ context.Context, id string, fn func(*domain.Scheme) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sch, ok := s.schemes[id]
	if !ok {
		return domain.ErrSchemeNotFound
	}
	return fn(sch)
}

// --- Trustee assignment CAS ---

func (s *MemoryStore) UpdateTrusteeAssignment(_ context.Context, id string, fn func(*domain.TrusteeAssignment) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.assignments {
		if a.ID == id {
			return fn(a)
		}
	}
	return domain.ErrNotFound
}
