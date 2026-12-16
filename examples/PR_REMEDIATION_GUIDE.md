# Agent & Contributor Guide: PR Remediation with Clean Architecture

When using the `terraform-provider-arch` to synthesize Clean Architecture code, resolving Pull Request review comments and CI failures requires a specific workflow. Because the HCL files act as the single source of truth for your domain's behavior, you must remediate issues by updating the architectural declarations, not by manually editing the generated target code.

## The Remediation Workflow

When a PR review bot (like GitHub Copilot) or a human reviewer suggests a change, or when a synthesized BDD test fails in CI, follow these guidelines:

### 1. Core Specifications (`*.spec.tf`) are STRICTLY READ-ONLY

Core behavior specs (e.g., `data.arch_behavior_spec`) define the absolute invariants of the domain.

- **Do not** relax domain invariants, alter security policies, or change locked BDD scenarios simply to make a test pass or appease a PR comment.
- **How to Handle**: If a PR review suggests an architectural violation or weakening of an invariant, **refute the comment**. Cite the target repository's generated test case and its line number to explain why the suggestion violates the locked behavioral contract.

### 2. Edge Cases (`*.edge.spec.tf`) are APPEND-ONLY

If a PR review brings up a valid, unforeseen defensive edge case (e.g., handling a specific null boundary or invalid input state):

- **Do not** modify the original core scenarios.
- **How to Handle**: Append a new non-contradictory scenario to the `data.arch_edge_scenarios` block. The provider will synthesize new tests for this edge case, forcing the implementation to handle it.

### 3. Adapters & Use Cases (`*.impl.tf` or Resource blocks) are READ/WRITE

If the implementation logic is flawed or adapters are failing contract tests:

- **How to Handle**: You may modify the resource blocks (e.g., `arch_use_case`, `arch_adapter`, `arch_composition_root`) to wire dependencies differently or fix the synthesized implementation, provided that the changes continue to pass all BDD tests defined in the specs.

## Example: Refuting a Bad PR Suggestion

**Review Comment:** "We should allow `amount_cents` to be negative for refunds here."

**Agent Response Strategy:**
Instead of modifying the Terraform HCL to allow negative amounts, the agent should check `issue_refund.spec.tf`. If the CEL invariant enforces `amount_cents > 0`, the agent replies:

> _"I cannot implement this suggestion. The domain invariant strictly requires `amount_cents > 0` as defined in the core behavior specification. See the enforced contract test in `domain/refunds/issue_refund_test.go:42`."_
