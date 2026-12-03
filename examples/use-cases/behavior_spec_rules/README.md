# Behavior Spec Rules Use Case

A behavior spec whose security policy carries CEL rules.

- `arch_behavior_spec` declares a security policy with `rules`, CEL expressions the policy must satisfy.
  Each rule can use `authentication`, `required_roles`, `tenant_scoped`, `rate_limit_rps` (0 when unset) and `audit_log`, and must return a bool.
- The default `rules` variable holds rules that the policy satisfies, so the read succeeds and `spec_lock_id` is output.
- A rule that doesn't type-check, such as one that names an undeclared variable, fails validation with "Invalid security policy rule".
- A rule that is false for the policy, such as `authentication == "none"`, fails the read with "Security policy rule not satisfied".

Rules are part of `spec_lock_id`; their order doesn't change it.

Tested by `test/behavior_spec/rules`.
