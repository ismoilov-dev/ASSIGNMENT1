# Inventory Reservation Service

A small Go and PostgreSQL HTTP service for temporarily reserving warehouse stock during checkout.

## Requirements

Go 1.23+, Docker and Docker Compose, PostgreSQL 16, and a migration runner such as `psql` are required for local development.

## Run locally

Start PostgreSQL:

```bash
docker compose up -d postgres
```

Apply migrations:

```bash
psql "$DATABASE_URL" -f migrations/001_init.up.sql
```

The default connection string is:

```text
postgres://inventory:inventory@localhost:5432/inventory?sslmode=disable
```

Create sample records before trying the API:

```sql
INSERT INTO warehouses(name) VALUES ('Main warehouse');
INSERT INTO products(name) VALUES ('Product A'), ('Product B');
```

Run the service:

```bash
go run ./cmd/server
```

The service listens on `:8080`. Set `DATABASE_URL` and `HTTP_ADDR` to override defaults.

## Swagger UI and OpenAPI

After starting the server, open the interactive API documentation at:

```text
http://localhost:8080/swagger/
```

The raw OpenAPI 3 specification is available at:

```text
http://localhost:8080/swagger/openapi.yaml
```

Swagger UI is served by the Go application and loads its interface assets from the public `swagger-ui-dist` CDN. The API operations can be expanded and tested directly from the Swagger page.

## API

### Add stock

```http
POST /warehouses/1/stock
Content-Type: application/json

{"product_id":1,"quantity":20}
```

The operation increments physical stock. Quantities must be positive and no greater than 1,000,000,000.

### Get stock

```http
GET /warehouses/1/products/1/stock
```

Response:

```json
{"warehouse_id":1,"product_id":1,"physical_quantity":20,"reserved_quantity":0,"available_quantity":20}
```

### Create reservation

An `Idempotency-Key` header is mandatory.

```http
POST /reservations
Idempotency-Key: checkout-123
Content-Type: application/json

{"warehouse_id":1,"items":[{"product_id":1,"quantity":2},{"product_id":2,"quantity":1}]}
```

All items belong to one warehouse. The operation is atomic: if any item lacks available stock, no item is reserved. A new reservation expires fifteen minutes after creation.

### Read, confirm, or cancel

```http
GET  /reservations/{id}
POST /reservations/{id}/confirm
POST /reservations/{id}/cancel
```

The lifecycle is `pending -> confirmed`, `pending -> cancelled`, or `pending -> expired`. Repeating the same confirm or cancel operation is safe. Invalid terminal-state transitions return `409 Conflict`.

Errors use a consistent shape:

```json
{"error":{"code":"INSUFFICIENT_STOCK","message":"one or more products have insufficient stock"}}
```

## Database and transaction design

`stock` stores both `physical_qty` and `reserved_qty`; available stock is `physical_qty - reserved_qty`. Reservation creation locks all affected stock rows with `SELECT ... FOR UPDATE`, checks every item, then updates stock and inserts the reservation in the same transaction. This prevents two service instances from overselling the same row.

The database is the time source. Reservation expiry is handled lazily during reservation reads and transitions. Expired pending reservations release their stock inside a transaction and are changed to `expired` exactly once.

The idempotency key has a database uniqueness constraint. A repeated key with the same request hash returns the original reservation. Reusing the key with a different payload returns `409 Conflict`. Keys are retained indefinitely in this small assignment; production systems would normally define a retention policy.

## Tests

Unit and integration tests can be run with:

```bash
go test ./...
```

PostgreSQL integration tests require a real database:

```bash
export TEST_DATABASE_URL='postgres://inventory:inventory@localhost:5432/inventory?sslmode=disable'
psql "$TEST_DATABASE_URL" -f migrations/001_init.up.sql
go test ./tests -v
```

The concurrency test uses row-level database locking and verifies the invariant `reserved_qty <= physical_qty`. A production CI pipeline should create a clean database per test run and seed deterministic warehouse, product, and stock records.

## Assumptions and tradeoffs

This implementation assumes that confirming an order consumes physical stock, while cancellation and expiration release only the reservation hold. Stock creation increments existing physical stock. Authentication, authorization, customer ownership, product creation endpoints, pagination, and cloud deployment are intentionally outside the assignment scope.

The standard library HTTP server and `database/sql` keep the project small and easy to review. `lib/pq` is the only runtime dependency. A larger production service could add structured logging, tracing, request IDs, a migration CLI, and a dedicated repository layer, but those additions are not needed to demonstrate the requested business rules.

## Known limitations and future improvements

The sample integration test expects seeded IDs and should be isolated in a disposable database in CI. Expiration is lazy rather than worker-driven, so expired rows are cleaned when relevant operations occur. In production, a periodic cleanup job, idempotency-key retention policy, authentication, metrics, and stronger request validation would be appropriate.

## Repository deliverables

The repository includes SQL migrations, Go application source, PostgreSQL-gated integration tests, embedded Swagger/OpenAPI documentation, `REVIEW.md`, and `AI_USAGE.md`.
