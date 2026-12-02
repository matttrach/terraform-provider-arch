# Composition Root Basic Use Case

The most basic composition root.
It generates the `PaymentReader` port in the `refunds` domain, the `PaymentReaderSQL` adapter that implements it, and the `IssueRefund` use case that depends on it, then wires them together in the `RefundsAPI` composition root.

In Go the composition root is the main package `cmd/refundsapi/main.go`. It holds a `RefundsAPI` struct with an `IssueRefund *application.IssueRefund` field, a `NewRefundsAPI()` constructor that calls `application.NewIssueRefund(&adapters.PaymentReaderSQL{})`, and a `main` function.
In TypeScript it is `app/RefundsAPI.ts`, with a `RefundsAPI` interface and a `createRefundsAPI()` factory that returns `{ issueRefund: new IssueRefund(new PaymentReaderSQL()) }`.

Each binding maps a use case dependency (`payments`) to an adapter. The target's own build checks the wiring: a missing binding, or an adapter that does not implement the dependency's port, fails verification and nothing is written.
Destroying the resources removes the composition root first, and deletes files once nothing else is left in them.

Set `target_path` to a target repository checkout (see `test/fixtures/go_target` or `test/fixtures/ts_target` for a minimal one).

Tested by `test/composition_root/basic` (Go) and `test/composition_root/typescript` (TypeScript).
