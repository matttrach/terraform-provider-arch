# Port Basic Use Case

The most basic port.
It generates the `PaymentReader` port in the `refunds` domain, an empty interface written to `domain/refunds/PaymentReader.go` in the target repository (`domain/refunds/PaymentReader.ts` when `language = "typescript"`).
Ports don't declare methods yet, so the interface is always empty.
Destroying the resource removes the interface, and deletes the file if nothing else is left in it.

Only the required fields are set. Set `target_path` to a target repository checkout (see `test/fixtures/go_target` or `test/fixtures/ts_target` for a minimal one).

Tested by `test/port/basic` (Go) and `test/port/typescript` (TypeScript).
