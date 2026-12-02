# Adapter Basic Use Case

The most basic adapter.
It generates the `PaymentReader` port in the `refunds` domain, then the `PaymentReaderSQL` adapter that implements it, written to `adapters/PaymentReaderSQL.go` in the target repository (`adapters/PaymentReaderSQL.ts` when `language = "typescript"`).
In Go the adapter is an empty struct with a compile-time assertion, `var _ refunds.PaymentReader = (*PaymentReaderSQL)(nil)`. In TypeScript it is a class that `implements PaymentReader`.
Either way, the target's own build fails if the adapter stops satisfying its port.
Ports don't declare methods yet, so the adapter has no methods either.
Destroying the resources removes the adapter before the port, and deletes files once nothing else is left in them.

Only the required fields are set. Set `target_path` to a target repository checkout (see `test/fixtures/go_target` or `test/fixtures/ts_target` for a minimal one).

Tested by `test/adapter/basic` (Go) and `test/adapter/typescript` (TypeScript).
