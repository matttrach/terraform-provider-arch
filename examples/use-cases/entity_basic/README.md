# Entity Basic Use Case

The most basic use case for this provider.
It generates a single `User` entity in the `billing` domain, which is written to `domain/billing/User.go` in the target repository (`domain/billing/User.ts` when `language = "typescript"`).
Destroying the resource removes the entity, and deletes the file if nothing else is left in it.

Only the required fields are set. Set `target_path` to a target repository checkout (see `test/fixtures/go_target` or `test/fixtures/ts_target` for a minimal one).

Tested by `test/entity/basic` (Go) and `test/entity/typescript` (TypeScript).
