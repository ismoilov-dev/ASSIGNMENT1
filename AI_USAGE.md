# AI Usage

## Which AI tools were used?

An AI coding assistant was used during implementation and review of this take-home assignment.

## What tasks were requested?

The assistant was asked to analyze the assignment, propose a PostgreSQL transaction and state-transition design, implement the Go HTTP API, create SQL migrations, suggest integration and concurrency tests, and draft the README and code-review documentation.

## One suggestion that was rejected

A purely in-process mutex was rejected because the assignment explicitly allows multiple service instances. A process-local lock cannot protect rows when requests are handled by different instances; PostgreSQL row-level locking is the correct coordination mechanism.

## What generated code was substantially changed or simplified?

The implementation was kept deliberately small and uses the standard library HTTP server, `database/sql`, explicit transactions, and one PostgreSQL driver dependency. Generated architectural suggestions involving unnecessary layers, a background worker, or additional infrastructure were simplified to keep the business logic visible and appropriate for the expected six-to-eight-hour scope.

## How was the code verified?

The code was formatted and compiled with the Go toolchain. SQL migrations were reviewed for foreign keys, unique constraints, and stock invariants. PostgreSQL-gated tests cover schema presence and the row-locking invariant; the README documents how to run the tests against a real PostgreSQL database. Before submission, the full test suite should be run in a clean Docker PostgreSQL instance with deterministic seed data.
