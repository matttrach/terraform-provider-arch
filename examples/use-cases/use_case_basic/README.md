# Use Case Basic Use Case

The basic use-case pipeline: a behavior spec, the port the use case depends on, and the use case itself.

- `arch_behavior_spec` declares the contract, the security policy and one core scenario, and produces `spec_lock_id`.
  The policy's CEL rule, `!tenant_scoped || audit_log`, must hold or the read fails.
- `arch_port` writes the `PaymentReader` port in the `refunds` domain to `domain/refunds/PaymentReader.go` (`.ts` with `language = "typescript"`).
- `arch_use_case` writes `application/IssueRefund.go`, and one test per scenario to `application/IssueRefund_test.go`.
  With `language = "typescript"` it writes `application/IssueRefund.ts`, and a `describe("IssueRefund")` block with one `it` per scenario to `application/IssueRefund.spec.ts`.

Destroying the resources removes the generated fragments, and deletes files left empty.
The use case `depends_on` the port, so it is created after the port and destroyed before it.

Tested by `test/use_case/basic` (Go) and `test/use_case/typescript` (TypeScript).
`test/use_case/dependency_rule` applies it to targets with a hand-written domain file that imports the adapters layer, and expects the apply to fail without changing the target.
