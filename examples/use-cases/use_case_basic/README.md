# Use Case Basic Use Case

The basic use-case pipeline: a behavior spec, the port the use case depends on, and the use case itself.

- `arch_behavior_spec` declares the contract, the security policy and one core scenario, and produces `spec_lock_id`.
- `arch_port` declares the `PaymentReader` port in the `refunds` domain.
- `arch_use_case` writes `application/IssueRefund.go`, and one test per scenario to `application/IssueRefund_test.go`.
  With `language = "typescript"` it writes `application/IssueRefund.ts`, and a `describe("IssueRefund")` block with one `it` per scenario to `application/IssueRefund.spec.ts`.

Destroying the resources removes the generated fragments, and deletes files left empty.

`arch_port` does not generate code yet, so the target repository must already contain the port (`test/fixtures/go_target` and `test/fixtures/ts_target` hand-supply it).

Tested by `test/use_case/basic` (Go) and `test/use_case/typescript` (TypeScript).
