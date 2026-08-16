# Trust Distribution Service

A backend service that manages confidential trust-asset distribution from a
principal (委托人) to family beneficiaries through a trustee (受托人). The
trustee verifies beneficiary-submitted proof, generates distribution orders,
and executes payments — all while preserving strict confidentiality:
beneficiaries see only their own due amounts and payment progress.

## Business Overview

- **Principal** creates a trust scheme with conditions, beneficiaries, and an
  irrevocable date. Before that date the principal may revoke or adjust the
  scheme; afterwards it is locked.
- **Beneficiary** submits proof when a condition is met, confirms distribution
  orders, and views only their own entitlements and payment progress.
- **Trustee** verifies proofs, generates orders, voids expired orders, retries
  failed payments, and views operational statistics with full audit
  traceability back to original proof materials.
- **Confidentiality**: beneficiaries never see the total scheme assets, the
  asset source, or other beneficiaries' shares.
- **Idempotency**: each condition can only be paid once; duplicate or
  out-of-order proof submissions are merged, not re-processed.
- **Timeout**: distribution orders have a confirmation deadline; unconfirmed
  orders are auto-voided with an audit trail.
- **Partial failure**: successful payments are never replayed; failed ones
  retain their reason for retry, and unrecoverable failures are compensated.
- **Revocation**: revoking rolls back in-flight orders to the last stable
  state; already-paid orders remain committed.
- **Trustee rotation**: a new trustee inherits unfinished work and remaining
  deadlines; the former trustee retains read-only access to history.

## Running the Service

### From source

```bash
go run ./cmd/server
```

The server listens on port **45932**.

### With Docker

```bash
docker build -t trustdist .

docker run -p 45932:45932 trustdist
```

## Configuration

All settings have sensible defaults and can be overridden via environment
variables:

| Variable | Default | Description |
|---|---|---|
| `TRUSTDIST_PORT` | `45932` | HTTP listen port |
| `TRUSTDIST_CONFIRMATION_TIMEOUT` | `30m` | Order confirmation deadline |
| `TRUSTDIST_PAYMENT_MAX_RETRIES` | `3` | Max payment retry attempts |
| `TRUSTDIST_SCAN_INTERVAL` | `10s` | Background scan interval |
| `TRUSTDIST_SHUTDOWN_TIMEOUT` | `15s` | Graceful shutdown timeout |

## API Endpoints

| Method | Path | Actor | Description |
|---|---|---|---|
| `POST` | `/api/schemes` | Principal | Create a trust scheme |
| `GET` | `/api/schemes/{id}` | Trustee | Get scheme details |
| `POST` | `/api/schemes/{id}/revoke` | Principal | Revoke scheme (before irrevocable date) |
| `POST` | `/api/schemes/{id}/trustee/rotate` | Principal | Rotate trustee |
| `GET` | `/api/schemes/{id}/stats` | Trustee | Operational statistics |
| `GET` | `/api/schemes/{id}/audit` | Trustee | Audit trail |
| `GET` | `/api/schemes/{id}/trustees` | Trustee | Trustee assignment history |
| `POST` | `/api/conditions/{id}/proofs` | Beneficiary | Submit proof |
| `POST` | `/api/proofs/{id}/verify` | Trustee | Verify proof → generate order |
| `POST` | `/api/proofs/{id}/reject` | Trustee | Reject proof |
| `POST` | `/api/orders/{id}/confirm` | Beneficiary | Confirm distribution order |
| `POST` | `/api/orders/{id}/void` | Trustee | Manually void order |
| `POST` | `/api/payments/{id}/retry` | Trustee | Retry failed payment |
| `GET` | `/api/schemes/{id}/beneficiaries/{bid}/view` | Beneficiary | Confidential entitlement view |
| `GET` | `/healthz` | — | Health check |

Actor identification headers:
- `X-Principal-ID` — principal operations
- `X-Trustee-ID` — trustee operations
- `X-Beneficiary-ID` — beneficiary operations

## Testing

```bash
go test -timeout=120s -count=1 ./...
```

Tests cover normal paths, failure paths, state transitions, concurrent
confirmation vs. auto-void, partial payment failure, idempotent replay
prevention, and revocation rollback — all without external services.

## Project Structure

```
cmd/server/          Entry point with graceful shutdown
internal/config/     Configuration from environment
internal/domain/     Domain model, state machines, structured errors
internal/store/      Persistence interface + in-memory implementation
internal/app/        Application workflows (verify, distribute, revoke, stats)
internal/transport/  HTTP handlers, routing, input validation
internal/background/ Background scheduler (timeout scan, payment retry)
```
