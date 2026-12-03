# Use Case Invariants Use Case

Domain invariants written in CEL, compiled into the generated use case and checked against the behavior spec's scenarios.

- `arch_behavior_spec` declares five contract inputs, one of each supported type (`uuid`, `int`, `string`, `number` and `bool`), and five `invariants` over them.
  It type-checks each invariant, and evaluates it on each scenario's `when` values; an input a scenario doesn't set gets its zero value.
  Three scenarios break at least one invariant on purpose: a false invariant doesn't fail the read.
- `arch_port` writes the `PaymentReader` port the use case depends on.
- `arch_use_case` gets the spec's `contract`, `invariants` and `scenarios`, and writes `application/IssueRefund.go` with an `IssueRefundInput` struct:
  one field per input, one predicate method per invariant (such as `AmountPositive() bool`) and `Validate() error`, which returns an error for the first invariant, in name order, that is false.
  `application/IssueRefund_test.go` gets `TestIssueRefundInput`, which builds an `IssueRefundInput` from each scenario's `when` values, and checks that each predicate returns what the provider computed with CEL and that `Validate` fails exactly when one is false.
  With `language = "typescript"` it writes an `IssueRefundInput` class with camelCase predicates (such as `amountPositive()`) and a `validate()` that throws,
  and a `describe("IssueRefundInput")` block to `application/IssueRefund.spec.ts`.

The generated target's own suite runs these tests, so the generated predicates must agree with CEL on every scenario.
Destroying the resources removes the generated fragments, and deletes files left empty.

Tested by `test/use_case/invariants` (Go and TypeScript).
