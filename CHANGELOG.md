## 0.4.0 (Unreleased)

FEATURES:

* **New Resource:** `arch_project` scaffolds the provider's `target_path` as a new project, so code can be generated into an empty directory. Go gets a `go.mod`; TypeScript gets a `package.json` (with optional npm `workspaces`), a `tsconfig.json` and a `node:test` harness under `test/`, and `npm install` runs in staging unless `install = false`. Existing files are never overwritten, the new project's own suite must pass before anything is written, and destroy removes only the files it wrote that are unchanged, plus installed dependencies.
* Version catalog: the Go version and npm dependency versions written into scaffolded projects are pinned in one place and reported in `arch_project.versions`.

ENHANCEMENTS:

* Destroying the last generated file in a directory also removes the directories it leaves empty, so a destroyed project or domain leaves no empty `domain/<domain>/` behind.

NOTES:

* Resources generating into a scaffolded project should `depends_on` its `arch_project`, so the project is created first and removed last.

## 0.3.0 (Unreleased)

FEATURES:

* Import: every resource can be imported by its `id`, the `<relpath>#<Symbol>` of its primary fragment (for example `terraform import arch_entity.user "domain/billing/User.go#User"`). An entity or port import plans no changes. The other resources take their remaining attributes from the configuration, so the first apply after the import updates them in place, regenerating the same code.
* Schema versioning: every resource schema is now version 1, with a state upgrader from version 0 (0.1.0 and 0.2.0 state).

ENHANCEMENTS:

* `arch_adapter`: changing `domain` updates the adapter in place instead of replacing it. The adapter's file doesn't depend on the domain.

NOTES:

* Every acceptance test checks that a plan after apply is empty (`util.AssertEmptyPlan`), and a new import test covers every resource in Go and TypeScript.

## 0.2.0 (Unreleased)

FEATURES:

* Drift detection: every fragment records the SHA-256 of its generated lines (`fragments[*].sha256`). When generated code is edited by hand, `Read` lists the fragment in the new `drift` attribute, the plan shows an update with a warning, and apply regenerates the code.
* Plan-time name validation: `name`, `port` and `method` must be exported identifiers and `domain` must be a lowercase package name, so bad names fail `terraform validate` instead of staging verification.

NOTES:

* State written by 0.1.0 has no fragment digests. The first refresh records the current code as the baseline, so edits made before upgrading are not reported.
* Re-verifying `spec_lock_id` on `arch_use_case` is deferred to M13, where the spec-to-use-case wiring is reworked.

## 0.1.0 (Unreleased)

The first experimental release. Schemas and generated code may change in any 0.x minor release; breaking changes are listed here with upgrade notes.

FEATURES:

* **New Resource:** `arch_entity` generates a domain entity (Go struct or TypeScript interface and factory).
* **New Resource:** `arch_port` generates a port interface in its domain.
* **New Resource:** `arch_use_case` generates the use case, its input type with CEL invariant predicates, and BDD tests for the spec's core and edge scenarios.
* **New Resource:** `arch_adapter` generates an adapter that the compiler checks against its port.
* **New Resource:** `arch_composition_root` generates the wiring that binds use case dependencies to adapters.
* **New Data Source:** `arch_behavior_spec` declares a use case contract, CEL security policy and scenarios, and exports a `spec_lock_id`.
* **New Data Source:** `arch_edge_scenarios` declares edge scenarios for a spec and exports an `edge_lock_id`.
* Go (dave/dst) and TypeScript (embedded ts-morph sidecar) targets.
* Fail-closed shadow staging: code is generated in a copy of the repository and is only committed back when `go test -race` or `npm test` passes.
* The dependency rule is enforced for Go and TypeScript, and generated TypeScript is type-checked.
* Multi-repository support through provider aliases, monorepo build roots and cross-repo ports.
* Fragment tracking: `Read` detects removed code and `Delete` removes exactly the generated code.

BUG FIXES:

* Generated Go BDD tests are deterministic, and scenario values containing quotes or backslashes produce valid Go.

NOTES:

* Releases are published as GitHub releases (zips, SHA256SUMS and manifest). They are not GPG signed and are not on the Terraform Registry yet.
