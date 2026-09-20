# Real-Time Payment Processing Engine

A Go payment-processing service with asynchronous payment execution, Redis-backed queueing and caching, idempotent payment creation, rate limiting, and webhook dispatching.

## Project overview

This project models the core workflow of a payment platform: an authenticated user submits a payment, the API records it as `CREATED`, and a background worker performs the wallet transfer asynchronously. The final payment state is observable as `SUCCESS` or `FAILED`, while duplicate API requests are handled through idempotency keys.

### Implemented features

| Area | Delivered capability |
| --- | --- |
| Authentication and access control | User registration, login, refresh tokens, JWT bearer-token authentication, and merchant/admin route authorization. |
| Wallets | A wallet is created for a user during registration; authenticated users can retrieve their balance. Transfers use a PostgreSQL serializable transaction, debit only when sufficient funds exist, and credit the recipient atomically. |
| Payment API | Authenticated users can create payments and query a payment by ID. Payment creation validates positive amounts, rejects self-transfers, requires an `X-Idempotency-Key`, and returns `202 Accepted` for asynchronous processing. |
| Idempotency | The service stores the original payment response by idempotency key and returns that response for a duplicate submission, avoiding duplicate payment records. |
| Asynchronous processing | A newly created payment is pushed to a Redis list. A configurable worker pool uses `BLPOP`, performs the wallet transfer, invalidates both wallet caches, updates the payment status, and triggers receiver webhooks. |
| Caching | Wallet reads use a two-layer cache: local LRU (L1) followed by Redis (L2). Both layers are invalidated after a successful transfer. |
| Abuse protection | A Redis-backed fixed-window rate limiter is applied to payment creation. The HTTP server also has request IDs, panic recovery, request logging, and a 30-second request timeout. |
| Merchant payment requests | Merchant/admin users can create expiring payment requests suitable for a QR-payment flow; payment-request lookup is public. |
| Webhooks | Receivers can register webhooks. Successful payments create delivery records and send signed (`HMAC-SHA256`) callbacks; failed deliveries are scheduled for bounded exponential-backoff retries. |
| Operations | PostgreSQL and Redis are configured at startup, workers are started in the background, structured Zap logging is used, `/health` is available, and shutdown responds to `SIGINT`/`SIGTERM`. |

### Payment lifecycle

```text
Client
  -> POST /api/v1/payments + JWT + X-Idempotency-Key
  -> validate request, rate-limit, check idempotency
  -> persist payment as CREATED in PostgreSQL
  -> enqueue payment ID in Redis (payments_queue)
  -> worker pool BLPOP
  -> serializable wallet debit + credit transaction
  -> invalidate L1/L2 wallet caches
  -> update payment to SUCCESS or FAILED
  -> dispatch signed webhook for SUCCESS
```

### HTTP surface

| Endpoint | Access | Purpose |
| --- | --- | --- |
| `POST /api/v1/register`, `/login`, `/refresh` | Public | Create an account and obtain/refresh credentials. |
| `GET /api/v1/wallet/balance` | Authenticated | Retrieve the caller's wallet balance. |
| `POST /api/v1/payments` | Authenticated | Submit an idempotent, asynchronously processed payment. |
| `GET /api/v1/payments/{id}` | Authenticated | Retrieve a payment and its current status. |
| `POST` / `GET /api/v1/webhooks` | Authenticated | Register and list webhook subscriptions. |
| `POST /api/v1/payment-requests` | Merchant or admin | Create an expiring payment request. |
| `GET /api/v1/payment-requests/{id}` | Public | Retrieve a payment request. |
| `GET /health` | Public | Liveness endpoint. |

## Reviewer notes: what this project demonstrates

As a reviewer, I would look for more than endpoint implementation: clear ownership of domain behavior, failure handling, data consistency, safe concurrency, testability, and candid boundaries. This implementation demonstrates:

- **Separation of concerns:** handlers map HTTP to use cases; services own payment and wallet behavior; repository interfaces isolate PostgreSQL; workers own background execution; cache, rate-limiter, and webhook concerns are independently composed.
- **Consistency where money moves:** the PostgreSQL wallet repository uses a serializable transaction. The conditional debit prevents an overdraft and the credit occurs in the same transaction.
- **Resilience controls:** idempotency prevents ordinary client retries from producing another payment record; the asynchronous queue keeps transfer work off the request path; wallet caches are invalidated after transfer; webhook delivery has signing and retry tracking.
- **Security controls:** authenticated routes require JWTs, merchant-only operations use roles, payment creation is rate-limited, and webhooks use HMAC signatures.
- **Verification mindset:** table-driven tests cover the happy path, validation failures, storage failure, idempotency, queue consumption, caching, worker-pool processing, insufficient funds, and concurrent balance invariants. The complete suite is run with Go's race detector.

### Engineering boundaries and next improvements

For an interview, it is important to distinguish what is implemented from what would be required before handling production money at scale:

- Amounts are currently `float64`; a production payment system should use integer minor units or a decimal money type.
- Unit tests use repository mocks and `miniredis`; integration tests against real PostgreSQL and Redis are the next milestone.
- Queue publication and payment persistence are not an atomic outbox transaction. An outbox pattern plus durable retry/reconciliation would close the gap if Redis enqueue fails after database persistence.
- Production deployment should add secret management, TLS, metrics/tracing, alerting, authorization checks on resource ownership, migration tooling, and load/failure testing.

## Test portfolio

The current automated suite focuses on the payment path: HTTP request validation, payment creation, idempotency, cache behavior, asynchronous worker processing, and concurrent transfers. Tests are table-driven where multiple input cases exercise the same behavior.

### How to run

```bash
# Fast unit-test run
go test ./...

# Detect data races while running the complete suite
go test -race ./...
```

Latest verified race-enabled run:

```text
ok  github.com/biranjay/payment-engine/internal/handler  1.030s
ok  github.com/biranjay/payment-engine/internal/service  1.034s
ok  github.com/biranjay/payment-engine/internal/worker   3.045s
```

Packages outside those areas currently compile successfully but do not yet contain test files.

### Test tooling and isolation

| Tool | Role in the suite |
| --- | --- |
| Go `testing` | Test runner, subtests, cleanup, and concurrency coordination |
| `testify/assert` and `testify/require` | Readable assertions and fail-fast setup checks |
| `miniredis` | In-process Redis substitute for queue and cache behavior; no external Redis server is needed for unit tests |
| `httptest` | In-memory HTTP requests and response recorder for handler tests |
| `sync.Mutex`, `sync.WaitGroup`, and `atomic` | Concurrency-safe test doubles, transfer coordination, and worker-pool completion checks |

Shared test doubles live in [`internal/testutil/mocks.go`](internal/testutil/mocks.go). They provide in-memory payment, idempotency, wallet, and webhook stores. The `MemoryWalletStore` protects reads and balance transfers with a mutex so concurrent transfer assertions are meaningful under `-race`.

### Coverage by layer

| Test file | What it proves |
| --- | --- |
| [`internal/service/payment_service_test.go`](internal/service/payment_service_test.go) | An existing idempotency response is returned, valid payments are created as `CREATED`, persistence failures surface, and a successful creation enqueues exactly one job on `payments_queue`. |
| [`internal/service/wallet_service_test.go`](internal/service/wallet_service_test.go) | A balance is loaded on cache miss, served from cache on hit, returns an error when absent, and refreshes after explicit cache invalidation. It also validates concurrent balance transfer invariants. |
| [`internal/worker/payment_worker_test.go`](internal/worker/payment_worker_test.go) | A queued job is removed via Redis blocking-pop and processed; successful transfers become `SUCCESS`, insufficient funds become `FAILED`, absent payments return errors, and a three-worker pool completes ten jobs. |
| [`internal/handler/payment_handler_test.go`](internal/handler/payment_handler_test.go) | `POST /api/v1/payments` returns the expected HTTP status and error body for validation, authentication, rate-limit, idempotency, and success cases. |

### Payment-service cases

`TestPaymentService_CreatePayment` is table-driven and covers:

- Duplicate idempotency key: returns the previously cached payment, including its original ID and amount.
- Zero and negative amounts: rejected with `amount must be positive`.
- Very large amount (`1e15`): accepted by the current domain validation and persisted.
- Self-transfer: rejected when sender and receiver are identical.
- Normal creation: records the idempotency response and creates a `CREATED` payment.
- Repository persistence failure: returned to the caller with payment-persistence context.
- Queue integration at the unit boundary: a successful request adds one Redis job to `payments_queue`.

### Wallet cache and concurrency cases

`WalletService` tests demonstrate both levels of its cache behavior through the service contract:

- A cache miss loads the wallet from the repository.
- A pre-populated cache returns its value even after the backing repository is mutated.
- A missing wallet returns `wallet not found`.
- `InvalidateCache` removes the stale value, so the following lookup observes the new repository balance.

`TestConcurrentWalletTransfers` launches **50 goroutines**, each transferring **$10** from a **$1,000** sender wallet to an empty receiver wallet. It checks all of the following after completion:

- Sender balance is `$500`.
- Receiver balance is `$500`.
- Total funds remain `$1,000`.
- Any transfer error must be an expected insufficient-funds error.

A companion test begins with `$30` and attempts a `$50` transfer. It verifies insufficient funds leaves the balance unchanged. The same workload runs under Go's race detector as part of `go test -race ./...`.

### Worker and queue cases

The payment worker suite validates the asynchronous state transition:

```text
HTTP/service creates CREATED payment
        -> Redis payments_queue
        -> worker dequeues job
        -> wallet transfer
        -> SUCCESS, or FAILED when funds are insufficient
```

It specifically verifies a successful transfer, the failed-insufficient-balance path, a missing-payment error, and a Redis `BLPOP`-driven single-job flow. The pool test starts **3 workers**, pushes **10 jobs**, waits until all ten `SUCCESS` status updates are counted, then cancels the context and confirms the pool shuts down cleanly.

### HTTP validation and negative testing

The payment-handler table tests intentionally invalid and boundary inputs rather than only happy paths.

| Scenario | Expected result |
| --- | --- |
| Missing `X-Idempotency-Key` | `400 Bad Request` |
| Malformed JSON | `400 Bad Request` |
| Missing `receiver_id` | `400 Bad Request` |
| Non-UUID `receiver_id` | `400 Bad Request` |
| Zero or negative amount | `400 Bad Request` |
| No authenticated user in request context | `401 Unauthorized` |
| Rate limiter denies request | `429 Too Many Requests` |
| Repeated idempotency key | `202 Accepted` with the same payment ID and original amount |
| Valid large amount | `202 Accepted` |
| Valid request | `202 Accepted` |

## Interview talking points

- The tests follow the payment lifecycle across boundaries: request validation, idempotent creation, queue submission, background processing, wallet transfer, cache invalidation, and terminal status.
- External dependencies are controlled in unit tests: Redis is in-process via `miniredis`; repositories and webhook storage are deterministic in-memory mocks.
- Negative cases are first-class: malformed input, missing required fields, invalid IDs, invalid amounts, lack of authentication, rate limiting, duplicate submissions, storage failure, missing records, and insufficient funds are all exercised.
- Concurrency is tested functionally and with the Go race detector. The wallet test checks both balance conservation and final balances after 50 simultaneous transfers; the worker test exercises a multi-worker queue consumer.
- The next testing milestone is integration coverage against real PostgreSQL and Redis (for example, with Testcontainers or Docker Compose). That will validate SQL transactions, Redis semantics, schema migrations, and component wiring beyond the unit-test doubles.

## Current scope and next steps

These are unit and component-level tests: `miniredis` provides Redis-compatible behavior in-process, while repository interactions use mocks. The suite does **not** yet start real PostgreSQL or Redis instances. Planned Day 6 integration testing should add real-service tests for database transactions, migrations, idempotency persistence, Redis queue/cache behavior, and end-to-end payment processing.
