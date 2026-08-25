# Code Review: `Reserve`

## Summary

The function is not safe for a reservation service. It performs a check and a decrement as two independent database operations, so concurrent requests can both observe the same stock and oversell it. It also does not model a reservation, warehouse, expiration, idempotency, or multi-item atomicity.

## Problems

| Issue | Classification | Consequence |
|---|---|---|
| No transaction | Implementation | The read and update are not one atomic operation |
| No row lock or atomic conditional update | Implementation/business | Concurrent requests can oversell |
| No non-positive quantity validation | Business rule | Zero is meaningless and negative values can increase stock |
| No warehouse identifier | Business rule | Stock can be taken from the wrong warehouse or mixed across warehouses |
| Reads `quantity` without defining its meaning | Maintainability | It is unclear whether this means physical, reserved, or available stock |
| No reservation and reservation-item records | Business rule | There is no confirm, cancel, expiration, or audit trail |
| No idempotency key | Business rule | A client retry can create a second hold |
| Does not check affected rows | Implementation | Missing stock rows or failed conditional updates may be reported incorrectly |
| Raw database errors are returned | Implementation | API clients cannot distinguish not-found, conflict, and infrastructure failures |
| Only one product is supported | Business rule | Required multi-item all-or-nothing reservation is impossible |
| No explicit invariant constraint | Implementation | Database itself does not protect against negative or inconsistent quantities |

## Correction

The corrected design should accept a warehouse, reservation identifier, idempotency key, and a list of items. It should validate all quantities before opening the transaction. Within one transaction it should lock affected stock rows in deterministic product-ID order, verify available stock for every item, update all rows, insert the reservation and its items, and commit only after every operation succeeds.

An alternative safe single-item update is:

```sql
UPDATE stock
SET reserved_qty = reserved_qty + $1
WHERE warehouse_id = $2
  AND product_id = $3
  AND physical_qty - reserved_qty >= $1;
```

The caller must verify `RowsAffected() == 1`. For multiple items, all conditional updates must be in one transaction and a failure must roll the transaction back. A database uniqueness constraint on the idempotency key makes retries safe across multiple application instances.

## Tests proving the correction

The test suite should include a valid multi-item reservation, rollback when one item is short, invalid quantities, repeated creation with the same idempotency key, a conflicting reuse of the same key, confirm, cancel, expiration, invalid terminal transitions, and two concurrent requests competing for insufficient stock against real PostgreSQL.

The concurrency test should assert that the total reserved quantity never exceeds physical quantity. The rollback test should assert that every item has its original available stock after the failed request. Idempotency tests should assert that the database contains one reservation, not merely that two HTTP responses look similar.

## Product-owner questions

Before production implementation I would confirm whether confirmation consumes physical stock, whether a confirmed reservation can be cancelled, whether idempotency keys are scoped globally or per customer/session, how long idempotency records are retained, whether duplicate product items are merged, and whether stock addition is an increment or replacement operation.
