# Use Case Edge Use Case

Defensive edge scenarios that extend a behavior spec, bound to it by a lock ID and tested with its core scenarios.

- `arch_behavior_spec` declares the contract, an `amount_positive` invariant and one core scenario, and produces `spec_lock_id`.
- `arch_edge_scenarios` adds two defensive scenarios to that spec: a refund of a payment that has not settled, and a negative amount.
  It rejects scenarios that share an id or have the same `given` and `when`, and produces `edge_lock_id`, the lock ID of `spec_lock_id` and its scenarios.
- `arch_port` writes the `PaymentReader` port the use case depends on.
- `arch_use_case` gets the core `scenarios`, the `edge_scenarios` and the `edge_lock_id`.
  It recomputes the lock ID of `spec_lock_id` and `edge_scenarios`, and fails if it is not `edge_lock_id`, so edge scenarios that were changed, or that extend a different spec, are rejected.
  It also fails if an edge scenario has the id of a core scenario, or the same `given` and `when` as one.
  `application/IssueRefund_test.go` gets one `t.Run` case per scenario in `TestIssueRefund`: the core scenario, then the edge scenarios.
  `TestIssueRefundInput` checks the `amount_positive` invariant against every scenario, so it covers the negative amount too.
  With `language = "typescript"` the cases are `it` blocks in `describe("IssueRefund")` and `describe("IssueRefundInput")` in `application/IssueRefund.spec.ts`.

The generated target's own suite runs these tests.
Destroying the resources removes the generated fragments, and deletes files left empty.

Tested by `test/use_case/edge` (Go and TypeScript).
