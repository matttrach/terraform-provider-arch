# terraform-provider-arch

**A deterministic Clean Architecture and BDD/TDD compiler for AI agents, built as a Terraform provider.**

`terraform-provider-arch` uses HCL as a **declarative control plane for software architecture and behavior**. You describe _what_ a system should do and _how it is shaped_: domains, entities, ports, use cases, security policies, and given/when/then scenarios. When you run `terraform apply`, the provider writes idiomatic Go source code and tests straight into your local repository checkouts.

The provider does **not** call an LLM. The same HCL always produces the same code, and nothing reaches your repository until its test suite passes in an isolated sandbox.

> [!WARNING]
> This project is **early-stage and experimental** (pre-`0.1.0`). The core pipeline works end to end for every resource, but the generated code is still skeletal (for example, use cases don't call their ports yet). See [Project Status](#project-status) for details.

---

## Table of Contents

- [Why does this exist?](#why-does-this-exist)
- [Core Concepts](#core-concepts)
- [How It Works](#how-it-works)
- [Quick Start](#quick-start)
- [Resource and Data Source Reference](#resource-and-data-source-reference)
- [Project Status](#project-status)
- [Repository Layout](#repository-layout)
- [Development](#development)
- [Testing](#testing)
- [License](#license)

---

## Why does this exist?

Autonomous coding agents spend much of their token budget on low-value work:

- reading existing source files to work out the repository's conventions,
- writing the same boilerplate over and over across layers and services,
- re-deriving architectural rules they could simply be told.

Template-based generators are the usual alternative, and they bring their own problems. They produce rigid code covered in `// DO NOT EDIT` banners, which makes human and Copilot pull-request reviews harder, and they still can't express domain rules cleanly.

`terraform-provider-arch` takes a different approach:

| Instead of…                                   | The agent…                                                               |
| --------------------------------------------- | ------------------------------------------------------------------------ |
| Reading and editing dozens of source files    | Writes a short HCL module that describes the architecture and behavior   |
| Hoping generated code follows the conventions | Relies on a compiler that applies Clean Architecture and SOLID rules     |
| Shipping code and then checking it            | Gets code that has already passed its tests in a shadow workspace        |
| Leaving generator markers in the code         | Gets code that reads as if a person wrote it, with no banners or markers |

Agents (and people) **reason in architecture**. The provider **takes care of syntax**.

### Guiding principles

- **Deterministic synthesis.** Code is built by editing syntax trees directly, not by calling an LLM or filling templates. The same input always gives the same output.
- **No code fingerprints.** Generated files have no generator banners, magic comment fences, or non-idiomatic wrappers.
- **Fail-closed verification.** Every change is tested in an isolated copy of the target repository before it touches the real checkout.
- **Total ownership.** The provider owns the files it generates. Configuration changes go through HCL, not hand edits.

---

## Core Concepts

### HCL as an architectural control plane

Terraform is normally used to manage infrastructure. Here, the "infrastructure" being managed is **your codebase's architecture**. Every Clean Architecture building block is a Terraform resource, and every behavioral specification is a Terraform data source. Terraform already provides what this needs:

- a **dependency graph** (a use case depends on its ports, and a port lives in a domain),
- **plan and apply** semantics (preview the change, then make it),
- **state** (a record of what was generated and from which spec),
- **providers and aliases** (one provider instance per target repository).

### Clean Architecture building blocks

The provider models the standard Clean Architecture layers. Dependencies always point **inward**:

```mermaid
flowchart LR
    subgraph outer["Outer layers"]
        CR["arch_composition_root<br/>cmd/"]
        AD["arch_adapter<br/>adapters/"]
        PR["arch_presenter<br/>presenters/"]
    end
    subgraph app["Application layer"]
        UC["arch_use_case<br/>application/"]
        PO["arch_port<br/>ports (interfaces)"]
    end
    subgraph core["Domain layer"]
        EN["arch_entity<br/>domain/"]
    end

    CR -- wires --> AD
    CR -- wires --> UC
    AD -- implements --> PO
    UC -- depends on --> PO
    UC -- uses --> EN
    PO -- uses --> EN
    PR -- reads output of --> UC
    PR -- decodes into --> EN
```

| Concept              | Resource                | Layer           | Purpose                                                                                                         |
| -------------------- | ----------------------- | --------------- | --------------------------------------------------------------------------------------------------------------- |
| **Entity**           | `arch_entity`           | `domain/`       | Domain aggregates and value objects with no dependencies.                                                       |
| **Port**             | `arch_port`             | `domain/`       | Narrow interfaces written for one consumer each (Interface Segregation).                                        |
| **Use Case**         | `arch_use_case`         | `application/`  | Application logic. Binds a locked behavior spec to its port dependencies and generates its tests.               |
| **Adapter**          | `arch_adapter`          | `adapters/`     | Concrete implementations of ports, such as HTTP/RPC handlers and SQL repositories.                              |
| **Composition Root** | `arch_composition_root` | `cmd/` (`app/`) | Wires adapters into use cases. _(Planned)_ wraps use cases in decorators for auth, telemetry, audit, and so on. |
| **Presenter**        | `arch_presenter`        | `presenters/`   | Turns a use case's output into the view models a page prints, declared in CEL (TypeScript only).                |

### Behavior specifications (BDD)

A use case's behavior is defined **before** its code, as a specification data source:

- **`arch_behavior_spec`** declares the use case's **input/output contract**, a **mandatory security policy** (authentication, tenant scoping, audit logging, rate limits), and its core **given/when/then scenarios**. It produces a `spec_lock_id`.
- **`arch_edge_scenarios`** adds defensive edge-case scenarios on top of an existing spec. It rejects duplicate IDs and scenarios that duplicate or contradict each other, and produces an `edge_lock_id`. A use case takes the edge scenarios through `edge_scenarios` and `edge_lock_id`, and generates their tests next to the core scenarios.

### Lock IDs

A **lock ID** is a SHA-256 fingerprint of a specification. A use case references the `spec_lock_id` of the spec it implements, which:

1. ties every generated use case to the exact behavior it must satisfy,
2. lets Terraform notice when the spec changes and regenerate the implementation and tests, and
3. creates an audit trail in Terraform state from code back to its specification.

`spec_lock_id` covers the whole spec: the domain, use case, security policy, contract and scenarios. Changing any of them changes the lock ID, so the use case plans an update and regenerates its code and tests. Specs that mean the same thing share a lock ID: an unset optional attribute hashes like its default, and the order of `required_roles` doesn't matter. Scenario order does matter, because it sets the order of the generated tests. `edge_lock_id` covers the `spec_lock_id` it extends plus every edge scenario. `arch_use_case` recomputes the `edge_lock_id` from its `spec_lock_id` and `edge_scenarios` and rejects a mismatch, so the edge scenarios it tests are exactly the ones that were locked. Given the spec's `security_policy`, it does the same for `spec_lock_id`, from its `name`, `domain`, `security_policy`, `contract`, `scenarios` and `invariants`. It also rejects an edge scenario that reuses a core scenario ID, or that duplicates or contradicts a core scenario.

### Shadow staging (the fail-closed gate)

The provider never edits your repository directly. Every apply works on a **throwaway copy** of the target repository. Changes are copied back only if the full test suite passes there. If anything fails, the copy is deleted and your checkout is left exactly as it was.

---

## How It Works

### The pipeline

Here is what happens for each resource during `terraform apply`:

```mermaid
flowchart TD
    A["HCL configuration"] --> B["Terraform Plugin Framework<br/>(gRPC)"]
    B --> C["Intermediate Representation<br/>internal/ir"]
    C --> D{"Validation<br/>SOLID / CEL"}
    D -- invalid --> X["Diagnostic error<br/>(nothing written)"]
    D -- valid --> E["Acquire per-path lock<br/>internal/coordinator"]
    E --> F["Create shadow workspace<br/>$TMPDIR/arch-tx-&lt;uuid&gt;"]
    F --> G["Parse and edit Go syntax trees<br/>internal/ast/go_ast (dave/dst)"]
    G --> H["Write code + BDD tests<br/>into the shadow workspace"]
    H --> I{"go test -race ./..."}
    I -- fail --> Y["Discard workspace<br/>report test output"]
    I -- pass --> J["Copy changes back to<br/>target_path"]
    J --> K["Record in Terraform state"]
```

### Stage by stage

1. **HCL → Intermediate Representation (IR).** Each resource's configuration becomes a plain, language-neutral Go struct ([`internal/ir/ir.go`](internal/ir/ir.go)). Validation and code generation both work on this IR, so neither depends on Terraform types.

2. **Architectural validation.** The IR is checked against architectural rules before any file is touched ([`internal/validator`](internal/validator)). For example, every use case dependency must name a port. The optional `security_policy.rules` on `arch_behavior_spec` are [Google CEL](https://github.com/google/cel-go) expressions over the policy's own fields (for example `!tenant_scoped || audit_log`). Each rule is type-checked when the configuration is validated and evaluated when the data source is read, so a rule that is invalid or false stops the plan. Domain `invariants` are CEL expressions over the contract inputs (for example `amount > 0`). They are type-checked, translated into a language-neutral expression tree in the IR, and evaluated on each scenario's `when` values, so the generated code can be tested against what CEL computes.

3. **Concurrency coordination.** Terraform runs independent graph nodes in parallel, so two resources could try to write to the same repository at once. The [`FileCoordinator`](internal/coordinator/coordinator.go) keeps an in-memory mutex for each canonical (symlink-resolved) path, so changes to a given target run one after another. It also caches parsed scenarios by `spec_lock_id`, which lets data sources hand them to resources.

4. **Shadow staging.** A [`StagingWorkspace`](internal/coordinator/staging.go) copies the target repository into `$TMPDIR/arch-tx-<uuid>`. All generated code goes into this copy. Before anything is compiled or tested, the staged tree is checked against the dependency rule: `domain/` must not import `application/`, `adapters/` or the composition root (`cmd/` or `app/`), `application/` must not import `adapters/` or the composition root, and `adapters/` must not import the composition root. The check reads the imports of every non-test Go or TypeScript file in those layers, including hand-written ones, and a violation fails the apply without touching the target.

5. **Syntax tree synthesis.** Code is generated with [`dave/dst`](https://github.com/dave/dst) (Decorated Syntax Tree). Unlike text templates, this approach:
   - **parses existing files** and edits them in place, so earlier output and comments are kept,
   - adds imports only when they are missing,
   - writes out code formatted with `gofmt`, with normal spacing.

   The [`Editor`](internal/ast/go_ast/editor.go) handles file-level operations (adding structs, interfaces, functions, and imports). The [generators](internal/ast/go_ast/generator_structs.go) turn IR nodes into Go declarations.

6. **BDD test generation.** The scenarios from a behavior spec become a table of Go subtests, one `t.Run(...)` per scenario. Each `when`/`then` map becomes a typed anonymous struct.

7. **Verification.** `go test -race ./...` runs inside the shadow workspace. If it fails, the full test output is returned as a Terraform diagnostic and the target repository is untouched.

8. **Commit and cleanup.** On success, the staged tree is copied back to `target_path` and the temporary workspace is deleted. A safety check refuses to delete anything outside the system temp directory.

### Example: from spec to code

This HCL (adapted from [`examples/use-cases/use_case_basic`](examples/use-cases/use_case_basic)):

```hcl
provider "arch" {
  target_path = "/path/to/target-repo"
}

data "arch_behavior_spec" "issue_refund" {
  domain   = "refunds"
  use_case = "IssueRefund"

  security_policy = {
    authentication = "jwt_bearer"
    tenant_scoped  = true
    audit_log      = true
  }

  contract = {
    inputs  = { payment_id = { type = "uuid", required = true } }
    outputs = { status = { type = "string" } }
  }

  scenarios = [
    {
      id   = "core_valid_refund"
      when = { payment_id = "pay_01" }
      then = { expect_success = "true" }
    }
  ]
}

resource "arch_port" "payment_reader" {
  name   = "PaymentReader"
  domain = "refunds"
}

resource "arch_use_case" "issue_refund" {
  name            = "IssueRefund"
  domain          = data.arch_behavior_spec.issue_refund.domain
  spec_lock_id    = data.arch_behavior_spec.issue_refund.spec_lock_id
  security_policy = data.arch_behavior_spec.issue_refund.security_policy
  contract        = data.arch_behavior_spec.issue_refund.contract
  scenarios       = data.arch_behavior_spec.issue_refund.scenarios
  dependencies = {
    payments = { port = "PaymentReader", method = "GetByID" }
  }
  depends_on = [arch_port.payment_reader]
}
```

…produces the port in the target repository (`domain/refunds/PaymentReader.go`). This port declares no methods, so the interface is empty. Beside it is an `UnimplementedPaymentReader`, which adapters embed so they keep compiling as the port gains methods. A port with `methods` also gets an in-memory `FakePaymentReader` test double in `domain/refunds/refundstest/` (see [`port_methods`](examples/use-cases/port_methods)):

```go
package refunds

// PaymentReader is a port of the refunds domain.
type PaymentReader interface{}

// UnimplementedPaymentReader implements PaymentReader with methods that fail as not implemented. Adapters embed it,
// so they only define the methods they implement.
type UnimplementedPaymentReader struct{}

var _ PaymentReader = UnimplementedPaymentReader{}
```

…the use case (`application/IssueRefund.go`). The import path is the module declared in the target's `go.mod` (here `example.com/mytarget`) followed by `domain/<domain>`. The dependency fields are unexported, so a `New<Name>` constructor lets the composition root inject them:

```go
package application

import refunds "example.com/mytarget/domain/refunds"

type IssueRefund struct {
	payments refunds.PaymentReader
}

// NewIssueRefund builds IssueRefund from its dependencies.
func NewIssueRefund(payments refunds.PaymentReader) *IssueRefund {
	return &IssueRefund{
		payments: payments,
	}
}
```

…and its BDD test suite (`application/IssueRefund_test.go`):

```go
package application_test

import "testing"

func TestIssueRefund(t *testing.T) {
	t.Run("core_valid_refund", func(t *testing.T) {
		when := struct {
			PaymentId string
		}{PaymentId: "pay_01"}
		_ = when
		then := struct {
			ExpectSuccess string
		}{ExpectSuccess: "true"}
		_ = then
		if then.ExpectSuccess != "" {
			t.Logf("Asserting %s", then.ExpectSuccess)
		}
	})
}
```

Both files are added to the real checkout only after `go test -race ./...` passes in the shadow workspace. With `language = "typescript"` the same configuration writes `application/IssueRefund.ts` and `application/IssueRefund.spec.ts`, verified with `npm test`. The acceptance tests apply this configuration to copies of [`test/fixtures/go_target`](test/fixtures/go_target) and [`test/fixtures/ts_target`](test/fixtures/ts_target).

Adding an adapter and a composition root wires the use case into a runnable program ([`composition_root_basic`](examples/use-cases/composition_root_basic)):

```hcl
resource "arch_adapter" "payment_reader_sql" {
  name   = "PaymentReaderSQL"
  domain = arch_port.payment_reader.domain
  port   = arch_port.payment_reader.name
  type   = "sql"
}

resource "arch_composition_root" "refunds_api" {
  name = "RefundsAPI"
  use_cases = [
    {
      name     = arch_use_case.issue_refund.name
      bindings = { payments = arch_adapter.payment_reader_sql.name }
    }
  ]
}
```

…generates `cmd/refundsapi/main.go`. Each binding maps a use case dependency to an adapter, and the arguments are passed in dependency-name order. A wrong or missing binding fails `go test` in the shadow workspace, so nothing is written:

```go
package main

import (
	"example.com/mytarget/adapters"
	"example.com/mytarget/application"
)

// RefundsAPI holds the wired use cases.
type RefundsAPI struct {
	IssueRefund *application.IssueRefund
}

// NewRefundsAPI wires concrete adapters into the use cases.
func NewRefundsAPI() *RefundsAPI {
	return &RefundsAPI{
		IssueRefund: application.NewIssueRefund(&adapters.PaymentReaderSQL{}),
	}
}

func main() { _ = NewRefundsAPI() }
```

With `language = "typescript"` it writes `app/RefundsAPI.ts`, which exports a `RefundsAPI` interface and a `createRefundsAPI()` factory returning `{ issueRefund: new IssueRefund(new PaymentReaderSQL()) }`.

---

## Quick Start

### Requirements

- [Terraform](https://developer.hashicorp.com/terraform/downloads) >= 1.16
- [Go](https://go.dev/doc/install) >= 1.26 (to build the provider, and on `PATH` at apply time so it can run the target repository's tests)
- [Node.js](https://nodejs.org/) >= 24 (to build the embedded TypeScript sidecar, and at apply time for TypeScript targets)
- A target repository: Go with a `go.mod`, or TypeScript with a `package.json` whose `npm test` runs its specs

### 1. Build the provider

```shell
git clone https://github.com/matttrach/terraform-provider-arch.git
cd terraform-provider-arch
make build
```

`make build` bundles the TypeScript sidecar and writes the provider binary to `./bin`.

### 2. Point Terraform at your local build

Create a [development override](https://developer.hashicorp.com/terraform/cli/config/config-file#development-overrides-for-provider-developers) that points at `./bin`. A sample is in [`.dev/terraformrc`](.dev/terraformrc). Rather than editing `~/.terraformrc`, select the file for one shell with `TF_CLI_CONFIG_FILE`:

```hcl
provider_installation {
  dev_overrides {
    "matttrach/arch" = "/path/to/terraform-provider-arch/bin"
  }
  direct {}
}
```

```shell
export TF_CLI_CONFIG_FILE=/path/to/terraformrc
```

### 3. Apply an example

The [use-case examples](examples/use-cases) are complete root modules. Copy a fixture repository and apply one against it:

```shell
cp -R test/fixtures/go_target /tmp/target-repo
cd examples/use-cases/use_case_basic
terraform plan -var target_path=/tmp/target-repo
terraform apply -var target_path=/tmp/target-repo
```

Inspect the generated files in `/tmp/target-repo`, then run `terraform destroy -var target_path=/tmp/target-repo` to remove them again. Add `-var language=typescript` and copy `test/fixtures/ts_target` instead to try the TypeScript target.

---

## Resource and Data Source Reference

Full generated documentation is in [`docs/`](docs), with a guide for each [adapter kind](docs/guides/adapter-kinds.md) and [entry kind](docs/guides/entry-kinds.md), and the [compatibility policy](docs/guides/compatibility.md) says what a release promises about configuration, state and generated code. Summary:

### Provider

| Argument      | Required | Description                                                  |
| ------------- | -------- | ------------------------------------------------------------ |
| `target_path` | yes      | Absolute or relative path to the target repository checkout. |
| `language`    | no       | Target language: `go` (default) or `typescript`.             |

Use [provider aliases](https://developer.hashicorp.com/terraform/language/providers/configuration#alias-multiple-provider-configurations) to manage several repositories from one configuration (for example, `arch.billing_go` and `arch.portal_ts`).

### Data sources

| Data source                                                  | Key inputs                                                       | Output         |
| ------------------------------------------------------------ | ---------------------------------------------------------------- | -------------- |
| [`arch_behavior_spec`](docs/data-sources/behavior_spec.md)   | `domain`, `use_case`, `security_policy`, `contract`, `scenarios` | `spec_lock_id` |
| [`arch_edge_scenarios`](docs/data-sources/edge_scenarios.md) | `spec_lock_id`, `scenarios`                                      | `edge_lock_id` |

### Resources

| Resource                                                      | Key inputs                                                                                                                                                                               | Generates                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| ------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| [`arch_entity`](docs/resources/entity.md)                     | `name`, `domain`, `kind`, `fields`, `constraints`                                                                                                                                        | `domain/<domain>/<Name>.go` struct with JSON tags, `New<Name>` and a `<Name>FromRecord` decoder (`.ts` class with `toJSON`/`fromJSON`/`fromRecord`)                                                                                                                                                                                                                                                                                                                   |
| [`arch_port`](docs/resources/port.md)                         | `name`, `domain`, optional `methods`                                                                                                                                                     | `domain/<domain>/<Name>.go` interface plus `Unimplemented<Name>` (`.ts` for TypeScript), and `Fake<Name>` in `domain/<domain>/<domain>test/` when it has methods; _(planned)_ contract tests                                                                                                                                                                                                                                                                          |
| [`arch_use_case`](docs/resources/use_case.md)                 | `name`, `spec_lock_id`, `scenarios`, `dependencies`, optional `edge_lock_id` + `edge_scenarios`, `contract` + `invariants` + `security_policy`, `ports` + `steps` + `result`, `entities` | `application/<Name>.go` + `_test.go` (`.ts` + `.spec.ts` for TypeScript), with a generated `Execute` when it has steps                                                                                                                                                                                                                                                                                                                                                |
| [`arch_adapter`](docs/resources/adapter.md)                   | `name`, `domain`, `port`, `type`, optional `kind`, `config`                                                                                                                              | `adapters/<Name>.go` struct embedding `Unimplemented<Port>` and asserting it implements the port (`.ts` class extending it for TypeScript); a TypeScript `kind` (`http_json`, `aws_s3_presign`, `aws_cognito_auth`, `aws_cognito_srp`, `aws_s3_presigned_upload`, `aws_dynamodb_repository`, `aws_s3_image_metadata`, `aws_s3_image_transform`, `aws_codebuild_trigger`) implements the kind's methods and adds `adapters/<Name>.spec.ts`; _(planned)_ more AWS kinds |
| [`arch_composition_root`](docs/resources/composition_root.md) | `name`, `use_cases` (`name`, `bindings`), optional `entry`                                                                                                                               | `cmd/<name>/main.go` wiring adapters into use case constructors (`app/<Name>.ts` for TypeScript, with a `main` for a `cli` entry or a Lambda `handler` for a `lambda_http` entry, and a computed `bundle` for both, optionally guarded by an `auth` adapter, or a `lambda_s3_event` entry, or a web page for a `browser` entry, optionally with a `sign_in` adapter); _(planned)_ decorators                                                                          |
| [`arch_presenter`](docs/resources/presenter.md)               | `name`, `use_case`, `output`, `entity`, `views`, optional `sort_by`, `source`                                                                                                            | `presenters/<Name>.ts`, a class that decodes a use case's records into an entity and returns view models declared in CEL (`getStaticPaths` pages, `sitemap_xml`, `robots_txt`, schema.org JSON-LD), plus `presenters/<Name>.spec.ts`; TypeScript only                                                                                                                                                                                                                 |

Every resource exports an `id`, a `fragments` list and a `drift` list. Each fragment records the file, symbol, line range and SHA-256 of a piece of generated code. `Read` uses the fragments to detect removed or hand-edited code, and `Delete` uses them to remove exactly that code. Edited fragments are listed in `drift`; the next plan updates the resource (with a warning) and apply regenerates them.

---

## Project Status

The project is **experimental** (0.x). The goal for v1.0.0 is to generate and deploy the [bird photography website](plans/use-cases/bird-photography.md) from an empty directory, with all application code generated by `arch_*` resources. Progress is tracked milestone by milestone in the [roadmap](plans/roadmap.md).

### What works today

- ✅ Provider schema for all 7 resources and 2 data sources
- ✅ HCL → IR translation for every resource
- ✅ `arch_entity` generates domain structs through the full shadow staging pipeline, with typed fields (scalars, time, lists, maps and references to other entities), a constructor, JSON round-tripping in TypeScript, value objects, and CEL constraints checked by a generated `Validate`. A generated decoder, `<Name>FromRecord` (Go) or `<Name>.fromRecord` (TypeScript), turns a record of strings, such as a table row, into the entity: it parses each field strictly, reports every missing and invalid field in a typed `<Name>RecordError`, then applies the constraints
- ✅ `arch_port` generates a port interface in its domain, which use cases reference, with typed `methods` (Go methods take a `context.Context` and return an `error`; TypeScript methods are `async`). Beside it is an `Unimplemented<Port>` whose methods fail as not implemented, and a port with methods gets an in-memory `Fake<Port>` in `domain/<domain>/<domain>test/` that records calls and runs the handlers a test sets
- ✅ `arch_use_case` generates the use case struct and BDD tests, verified with `go test -race` or `npm test`. Go port imports use the module path from the target's `go.mod`. TypeScript port imports are type-only imports from `../domain/<domain>/<Port>`.
- ✅ `arch_adapter` generates an adapter in `adapters/` that the compiler checks against its port: a Go struct embedding `Unimplemented<Port>` with a `var _ Port = (*Adapter)(nil)` assertion, or a TypeScript class that extends `Unimplemented<Port>`. Adapters keep compiling as the port's methods change
- ✅ `arch_composition_root` generates the wiring: `cmd/<name>/main.go` builds each use case with `application.New<UseCase>(&adapters.<Adapter>{}, ...)`, and for TypeScript `app/<Name>.ts` exports a `create<Name>()` factory. Each binding maps a use case dependency to an adapter, and the compiler rejects wrong or missing bindings.
- ✅ Generated TypeScript is type-checked before `npm test` runs. The check uses the target's `tsconfig.json` if it has one and strict defaults if not, and it reports errors only in `domain/`, `application/`, `adapters/`, `presenters/` and `app/`.
- ✅ Per-path concurrency locking
- ✅ Syntax-tree editing that preserves comments, using `dave/dst`
- ✅ Fail-closed shadow workspace: copy → generate → test → commit or discard
- ✅ TypeScript target sidecar using ts-morph embedded via esbuild, including locating and removing generated code
- ✅ Fragment tracking: `Read` detects removed and hand-edited code (by SHA-256), the plan shows the drift, and apply restores it. `Delete` removes the generated code, prunes imports that only that code used, and deletes files left empty
- ✅ Names and domains are validated at plan time
- ✅ Every resource can be imported by its `id` (`<relpath>#<Symbol>`), and schemas are versioned with state upgraders
- ✅ `arch_project` scaffolds an empty directory as a Go or TypeScript project, with dependency versions pinned in a version catalog, so a whole application can be built from nothing
- ✅ Lock IDs cover the whole spec: `spec_lock_id` hashes the contract, security policy and scenarios, and `edge_lock_id` hashes its edge scenarios (see [Lock IDs](#lock-ids))
- ✅ The dependency rule is enforced in shadow staging for Go and TypeScript: inner layers can't import outer ones
- ✅ `security_policy.rules` on `arch_behavior_spec` are CEL expressions that are type-checked and evaluated against the policy before anything is generated
- ✅ Domain invariants written in CEL are compiled into generated code: `arch_use_case` turns the spec's contract inputs and `invariants` into a `<Name>Input` type with one predicate per invariant and a validate method, plus a test that checks each predicate against each scenario, using the results CEL gives in the provider
- ✅ Edge scenarios reach the generated code: `arch_use_case` checks `edge_lock_id` against its `edge_scenarios` and generates their tests in the same test function (`describe` block for TypeScript) as the core scenarios. Duplicate IDs and duplicate or contradictory scenarios are rejected before anything is generated.
- ✅ Use cases have behavior: `steps` and `result` generate `Execute` (Go) or `execute` (TypeScript), which validates the input, calls the ports' methods, fails with a typed `<Name>Error` (`invalid_input`, `unauthorized`, `forbidden`, `not_found`, `conflict`) and returns a `<Name>Output`. Each call is checked at plan time against the methods passed in `ports`
- ✅ Executable BDD: with steps, each core and edge scenario is a generated test that runs `Execute` against the generated fakes. `given` stubs what each call step's dependency returns, and `then` expects success and output values, a failure kind, a broken invariant or a dependency's error. The apply fails when a scenario isn't met, with no test written by hand
- ✅ Record checks: a `check` step, `{ name, check = "<record>", entity = "<Entity>" }`, decodes a `map(string)` with the entity's generated decoder before the use case goes on, and fails `Execute` with `invalid_input` and the decoder's message, such as `metadata is not a valid Photo: missing title`. The use case's `entities` passes each checked `arch_entity`'s fields and constraints, so the provider checks the records the scenarios give (as JSON) at plan time, and the generated scenario tests assert the failure message ([`use_case_checks`](examples/use-cases/use_case_checks)). `arch_presenter` decodes its records with the same decoder
- ✅ Runnable programs: a TypeScript composition root with `entry = { kind = "cli", use_case = ... }` gets a `main` that reads the input as JSON (from its argument or stdin), runs the use case and prints the output as JSON, or the error's kind and message with exit code 1. Its computed `bundle` gives the esbuild command that bundles it into one file that runs with plain node, without the project's `node_modules` ([`composition_root_cli`](examples/use-cases/composition_root_cli))
- ✅ Lambda handlers: with `kind = "lambda_http"`, the composition root exports a `handler` for an AWS Lambda function URL that reads the input from the body or the query string and maps the use case's failure kinds to HTTP statuses. The computed `bundle` attribute gives the esbuild command that bundles it for the `nodejs24.x` runtime ([`composition_root_lambda_http`](examples/use-cases/composition_root_lambda_http)). With `entry.auth`, it verifies the request's bearer token with an adapter first and responds 401 without a valid one
- ✅ Web pages: with `kind = "browser"`, the composition root exports `attributes(env)`, which a page's build (such as an Astro frontmatter) prints on an element to pass the adapters' environment to the browser, and `mount()`, which renders a sign-in form (with `entry.sign_in`), a drop zone and the list of files, and runs the use case once for each file with its `token`, `file_name`, `content_type`, `size` and `file_url`. The page's state machine has a generated spec, and the computed `bundle` gives the esbuild command that bundles it into a browser ES module ([`composition_root_browser`](examples/use-cases/composition_root_browser))
- ✅ Adapter kinds: a TypeScript adapter with `kind = "http_json"` implements its port's `Get` and `Post` with `fetch`, reads its base URL from the environment variable named in the computed `environment` attribute, and gets a generated spec that tests it against a fake `fetch` ([`adapter_http_json`](examples/use-cases/adapter_http_json)). With `kind = "aws_s3_presign"`, it signs S3 presigned POST forms for browser uploads with `node:crypto` and no AWS SDK ([`adapter_s3_presign`](examples/use-cases/adapter_s3_presign)). With `kind = "aws_cognito_auth"`, it verifies Amazon Cognito ID or access tokens against the user pool's public keys ([`adapter_cognito_auth`](examples/use-cases/adapter_cognito_auth)). With `kind = "aws_cognito_srp"`, it signs users in to a Cognito user pool by SRP with `fetch`, `BigInt` and WebCrypto, so a `browser` entry can use it as its `sign_in` adapter ([`adapter_cognito_srp`](examples/use-cases/adapter_cognito_srp)). With `kind = "aws_s3_presigned_upload"`, it uploads a photo from a browser: it asks a signer for a presigned POST with the uploader's token, then posts the file to S3 with `fetch` and `FormData` ([`adapter_s3_presigned_upload`](examples/use-cases/adapter_s3_presigned_upload)). With `kind = "aws_s3_image_transform"`, it writes WebP variants of a photo to S3 with `sharp` ([`adapter_s3_image_transform`](examples/use-cases/adapter_s3_image_transform)); the adapter's computed `dependencies` lists the npm packages its kind needs at run time, and a composition root's `dependencies` installs them, built for Lambda's `linux-arm64`, into the bundle
- ✅ Testing harness: memory-client unit tests and Terraform-driven acceptance tests (see [Testing](#testing))
- ✅ Presenters: `arch_presenter` generates `presenters/<Name>.ts`, a class that takes a use case's output (a `list(map(string))`), decodes each record into an entity and returns the view models a static site's pages print, each declared as CEL over the entity, with `sort_by` and `group_by`. List views with `params` return Astro's `getStaticPaths` shape, the `sitemap_xml` and `robots_txt` kinds return a `Response`, and a view can add schema.org `ImageObject` JSON-LD. It decodes each record with the entity's `fromRecord`, so a record missing a required value, with one that doesn't parse, or breaking a constraint throws and fails the site's build. The generated `presenters/<Name>.spec.ts` checks every view against what CEL returns in the provider. The bird example bundles its presenter into the site with esbuild, so its Astro pages hold no logic ([`presenter_site`](examples/use-cases/presenter_site))

### Known limitations

- `arch_composition_root` doesn't generate decorators yet, and the Go `main` only builds the use cases.
- Entries are TypeScript only, and their kinds are `cli`, `lambda_http`, `lambda_s3_event` and `browser`. A `browser` entry's adapters must run in browsers (a kind such as `http_json`, `aws_cognito_srp` or `aws_s3_presigned_upload`, or a hand-written adapter that imports nothing from `node:`), and its use case's inputs must be among `token`, `file_name`, `content_type`, `size` and `file_url`; only it takes `sign_in`. Its DOM layer (`mount`) has no generated test: the spec covers the state machine. The provider doesn't check that a `lambda_s3_event` use case's inputs are among the record's `bucket`, `key`, `size`, `etag` and `event_time`. An entry needs the project's dependencies installed, for Node's types (and esbuild, to bundle it). A `cli` bundle has no `handler` and ignores `dependencies`. Only a `lambda_http` entry takes `auth`. Its JSON keys are snake_case and are converted to camelCase; keys that aren't lower snake_case or camelCase identifiers, such as `Content-Type`, are kept as they are. Time inputs reach the use case as strings. A composition root runs one use case, so a Lambda function serves one use case.
- Adapter kinds are TypeScript only, and the kinds are `http_json`, `aws_s3_presign`, `aws_cognito_auth`, `aws_cognito_srp`, `aws_s3_presigned_upload`, `aws_dynamodb_repository`, `aws_s3_image_metadata`, `aws_s3_image_transform` and `aws_codebuild_trigger`. Without a kind, every adapter method fails as not implemented, and `type` only affects the Go adapter's doc comment. A kind's methods must be declared on the port with the kind's signatures. A kind's npm `dependencies` aren't installed in the target project, so its generated spec checks the kind without them, and they are only installed into a Lambda bundle when the composition root lists them.
- Steps run in order and can't be conditional or loop. Expressions can pass any value whole, but can't select the fields of an entity, and only string, int, double and bool values can be used in CEL. The one composite value an expression can build is a map literal with string literal keys and string values, of type `map(string)`.
- Scenarios can only give a call step's result as `present` (an empty value), `absent`, `error`, a scalar literal or, for a `map(string)`, the JSON of a record, and can only expect scalar outputs. A TypeScript use case whose ports come from another package (`module`) keeps scenario tests that only record each scenario, as Node can't import a dependency's `.ts` fakes.
- Invariants support a subset of CEL (literals, inputs, logical and comparison operators, arithmetic, `size`, `startsWith`, `endsWith`, `contains`, and `in` over a list literal), and only over `string`, `uuid`, `int`, `number` and `bool` inputs. A generated `Execute` calls the validate method first.
- Edge scenario tests are generated in the same test symbol as the core scenarios, so they can't yet be run or removed on their own. Separating them is planned.
- The dependency rule only follows relative TypeScript imports; `tsconfig.json` path aliases aren't resolved.
- Record checks only decode: the use case goes on with the `map(string)`, not the entity. The provider simulates them at plan time only for records that are a step's result or a map literal of literals and inputs, and not after a `fail` step that might stop `Execute` first; elsewhere the generated tests still run the decoder. The decoder parses times as strict RFC 3339, and checks that a reference to a value object is a JSON object, but not its fields (a TypeScript value object's constructor may still throw for them). Entities written by an older provider don't have the decoder, so the first apply regenerates them.
- Presenters are TypeScript only, and their use case must be in the same target. A use case's records stay `list(map(string))`; a check step can decode a record before it is written, and the presenter decodes each again at read time, so a bad record that was written fails the site's build. Expressions read `string`, `int`, `double`, `bool` and `list(string)` fields. Strings sort by UTF-16 code units, not by locale. The sitemap lists its sources' URLs in the order of `sources`. JSON-LD leaves empty values out. The provider doesn't check the spec's fixture records against the entity's own constraints, which the presenter applies. The only JSON-LD kind is `schema_org_image_object`.
- Staging copies the repository in with `cp -R`, which is slow on very large repositories. (Committing back is a pure-Go mirror.)

### Roadmap

See [plans/roadmap.md](plans/roadmap.md). The milestones are small vertical slices toward the bird photography website:

```mermaid
flowchart LR
    A["Foundation<br/>releases, drift, import,<br/>project scaffolding"] --> B["Behavioral core<br/>fields, port methods,<br/>use case steps, real BDD"]
    B --> C["Cloud skeleton<br/>Lambda entry points,<br/>e2e harness, adapter kinds"]
    C --> D["Upload<br/>S3 presign, Cognito"]
    D --> E["Processing<br/>S3 events, DynamoDB,<br/>image metadata/transforms"]
    E --> F["Frontend<br/>Astro, Pagefind,<br/>CloudFront, upload page"]
    F --> G["1.0<br/>hardening, RCs"]

    style A fill:#2563eb,color:#fff
```

---

## Repository Layout

```text
.
├── main.go                     # Provider entrypoint
├── internal/
│   ├── provider/               # Terraform resources and data sources (schema + CRUD),
│   │                           # plus the code, workspace and fragment clients they share
│   ├── ir/                     # Language-neutral Intermediate Representation
│   ├── validator/              # Layer dependency rule and Google CEL policy rules
│   ├── coordinator/            # Workspace locks, shadow staging workspace
│   └── ast/
│       ├── go_ast/             # dave/dst-based Go syntax tree editor and code generators
│       └── ts_ast/             # Go client for the embedded ts-morph sidecar (sidecar/)
├── examples/                   # HCL examples (also used for docs generation)
│   └── use-cases/              # Complete root modules, applied by the acceptance tests
├── test/                       # Acceptance tests (separate Go module), see test/README.md
│   └── fixtures/               # Seed Go and TypeScript target repositories
├── docs/                       # Generated provider documentation (tfplugindocs)
│   └── boilerplate/            # Annotated template for a new resource and its tests
├── plans/                      # Roadmap and the reference use case (bird photography)
├── .dev/                       # Hermetic Nix + container development environment
└── .gemini/                    # AI agent orchestration, skills, and guardrail hooks
```

---

## Development

The repository includes a reproducible development environment based on Nix flakes and a container that matches CI. See [`.dev/README.md`](.dev/README.md). With [direnv](https://direnv.net/) installed, `cd`-ing into the repository activates it automatically. CI uses its own flake, [`.github/workflows/flake.nix`](.github/workflows/flake.nix), with one shell per job (`lint`, `test`, `acc-tf-1-16`, `acc-tf-1-17`); `nix develop ./.github/workflows#test` reproduces a CI job's tools. `make lint` checks that both flake locks pin the same nixpkgs.

| Command            | Description                                                                                          |
| ------------------ | ---------------------------------------------------------------------------------------------------- |
| `make sidecar`     | Bundle the TypeScript sidecar (`go:embed`ed, so needed before any Go build)                          |
| `make build`       | Compile the provider into `./bin`                                                                    |
| `make install`     | Build and install into `$GOPATH/bin`                                                                 |
| `make test`        | Run unit tests                                                                                       |
| `make dt t=<pkg>`  | Run specific unit tests, for example `make dt t=./internal/provider/...`                             |
| `make testacc`     | Run acceptance tests (real `terraform` against `./bin`)                                              |
| `make et t=<Test>` | Run one acceptance test, for example `make et t=TestEntityBasic`                                     |
| `make lint`        | Run every lint suite, as CI does (`make lint-<suite>` runs one, for example `lint-cspell`)           |
| `make fmt`         | Format everything `make lint` checks for formatting (Go, shell, Terraform, Markdown, JS, JSON, YAML) |
| `make generate`    | Regenerate `docs/` from schemas and examples                                                         |

Each resource in `internal/provider/` follows the same pattern: **schema → IR → validate → lock → stage → generate → verify → commit**. To add a new kind of generated code, start from the annotated template in [`docs/boilerplate`](docs/boilerplate): add an IR type in `internal/ir`, a method on the code client, and wire it into the resource's `Create`/`Update`.

---

## Testing

Tests come in two tiers:

| Tier       | Command        | What it covers                                                                                           |
| ---------- | -------------- | -------------------------------------------------------------------------------------------------------- |
| Unit       | `make test`    | Resource logic against in-memory code and workspace clients, plus the AST editors, sidecar and staging.  |
| Acceptance | `make testacc` | Real `terraform init/apply/plan/destroy` of each [use-case example](examples/use-cases) against `./bin`. |

Unit tests live next to the code and need no Terraform. Acceptance tests live in the separate [`test/`](test) module. Each test copies a [fixture repository](test/fixtures) to a temporary directory, applies a use-case example to it, and checks the generated files, the target's own test suite, an empty follow-up plan, and a clean destroy. They need Terraform >= 1.16 and load the provider from `./bin` through a dev override, so no global Terraform configuration is changed.

See [`test/README.md`](test/README.md) for the test catalogue and how to add a test, and [`docs/boilerplate`](docs/boilerplate) for the unit test pattern every resource follows.

---

## License

Proprietary. Copyright (c) 2026 matttrach. All rights reserved. See [LICENSE](LICENSE).
