# Changelog

## [0.22.0](https://github.com/matttrach/terraform-provider-arch/compare/v0.21.0...v0.22.0) (2026-12-18)


### ⚠ BREAKING CHANGES

* require security_policy on arch_use_case ([#110](https://github.com/matttrach/terraform-provider-arch/issues/110))

### Features

* require security_policy on arch_use_case ([#110](https://github.com/matttrach/terraform-provider-arch/issues/110)) ([82180dd](https://github.com/matttrach/terraform-provider-arch/commit/82180ddc5d9b334b9c5fd766d5277103210eae8a))

## [0.21.0](https://github.com/matttrach/terraform-provider-arch/compare/v0.20.0...v0.21.0) (2026-12-17)


### Features

* log how long each step takes at DEBUG level ([#108](https://github.com/matttrach/terraform-provider-arch/issues/108)) ([aae525d](https://github.com/matttrach/terraform-provider-arch/commit/aae525df9ec95d1abe0634709d782377dd2582f5))


### Bug Fixes

* make diagnostic summaries specific and consistent ([#106](https://github.com/matttrach/terraform-provider-arch/issues/106)) ([bce1e14](https://github.com/matttrach/terraform-provider-arch/commit/bce1e14eb64ddc80cf2cc796454c04708bb7251b))
* validate the provider's target_path and language ([#104](https://github.com/matttrach/terraform-provider-arch/issues/104)) ([0cf1a3b](https://github.com/matttrach/terraform-provider-arch/commit/0cf1a3b0524334e55dbe0976db70f71065526b9d))

## [0.20.0](https://github.com/matttrach/terraform-provider-arch/compare/v0.19.2...v0.20.0) (2026-12-17)


### Features

* let arch_use_case verify spec_lock_id ([#102](https://github.com/matttrach/terraform-provider-arch/issues/102)) ([2e108ae](https://github.com/matttrach/terraform-provider-arch/commit/2e108ae79f5a5e414b8ffa1bab24f172f4ceaec1))
* let aws_codebuild_trigger wait for a build to read the data ([#96](https://github.com/matttrach/terraform-provider-arch/issues/96)) ([dbb6fd1](https://github.com/matttrach/terraform-provider-arch/commit/dbb6fd19adcd2dd66784d9df28d525ccc33c6f8f))

## [0.19.2](https://github.com/matttrach/terraform-provider-arch/compare/v0.19.1...v0.19.2) (2026-12-17)


### Bug Fixes

* read the DynamoDB table consistently when listing ([#94](https://github.com/matttrach/terraform-provider-arch/issues/94)) ([1edaed8](https://github.com/matttrach/terraform-provider-arch/commit/1edaed81e5d623ded226052c870432cc4de21281))

## [0.19.1](https://github.com/matttrach/terraform-provider-arch/compare/v0.19.0...v0.19.1) (2026-12-17)


### Bug Fixes

* call fetch unbound in the browser adapters ([#84](https://github.com/matttrach/terraform-provider-arch/issues/84)) ([a54cc36](https://github.com/matttrach/terraform-provider-arch/commit/a54cc3650aac393b34c162f4502ef8aea17d5c7d))

## [0.19.0](https://github.com/matttrach/terraform-provider-arch/compare/v0.18.0...v0.19.0) (2026-12-16)


### Features

* add the aws_s3_presigned_upload adapter kind (M27d) ([#81](https://github.com/matttrach/terraform-provider-arch/issues/81)) ([067b3b3](https://github.com/matttrach/terraform-provider-arch/commit/067b3b379398e6df3c1d1b6e3809e3094c58db44))

## [0.18.0](https://github.com/matttrach/terraform-provider-arch/compare/v0.17.0...v0.18.0) (2026-12-16)


### Features

* add a browser entry to composition roots (M27b) ([#77](https://github.com/matttrach/terraform-provider-arch/issues/77)) ([1a09f35](https://github.com/matttrach/terraform-provider-arch/commit/1a09f353495e171db8c5fd59b91f82ba44ee2873))
* add the aws_cognito_srp adapter kind (M27c) ([#80](https://github.com/matttrach/terraform-provider-arch/issues/80)) ([727489c](https://github.com/matttrach/terraform-provider-arch/commit/727489c017e3d6c1aaa74b94aa60a8ca4f9fed86))

## [0.17.0](https://github.com/matttrach/terraform-provider-arch/compare/v0.16.0...v0.17.0) (2026-12-16)


### Features

* add the arch_presenter resource (M26c) ([#66](https://github.com/matttrach/terraform-provider-arch/issues/66)) ([e24b4cb](https://github.com/matttrach/terraform-provider-arch/commit/e24b4cbb43895af939c202a1c90d277e7b2a08c2))
* record checks (M26d) ([#69](https://github.com/matttrach/terraform-provider-arch/issues/69)) ([9631ce3](https://github.com/matttrach/terraform-provider-arch/commit/9631ce35e5bdd0850fe22b8dba29003922a43ec2))

## [0.16.0](https://github.com/matttrach/terraform-provider-arch/compare/v0.15.0...v0.16.0) (2026-12-05)


### Features

* add the CodeBuild trigger kind (M23) ([#49](https://github.com/matttrach/terraform-provider-arch/issues/49)) ([5b848d3](https://github.com/matttrach/terraform-provider-arch/commit/5b848d3334e036c2fe81614859596c4dea485956))
* bundle cli composition roots for the site data (M24) ([#50](https://github.com/matttrach/terraform-provider-arch/issues/50)) ([df85b34](https://github.com/matttrach/terraform-provider-arch/commit/df85b34cda5b8e12a7c924a99c7d989945857b34))
* read container credentials in the AWS adapter kinds ([#56](https://github.com/matttrach/terraform-provider-arch/issues/56)) ([36a7e31](https://github.com/matttrach/terraform-provider-arch/commit/36a7e31d04a108e1de4c3b978f7b27d845b1b44e))

## [0.15.0](https://github.com/matttrach/terraform-provider-arch/compare/v0.14.0...v0.15.0) (2026-12-05)


### Features

* add S3 event entries and the DynamoDB repository kind (M20) ([#40](https://github.com/matttrach/terraform-provider-arch/issues/40)) ([2c8f116](https://github.com/matttrach/terraform-provider-arch/commit/2c8f11670952c5a0fd0e9bd07a0e13245844b46b))
* add the S3 image metadata kind (M21) ([#43](https://github.com/matttrach/terraform-provider-arch/issues/43)) ([fd79304](https://github.com/matttrach/terraform-provider-arch/commit/fd7930421e5b1c7f25d18aefd8c2f09bc96d0de5))
* add the S3 image transform kind (M22) ([#45](https://github.com/matttrach/terraform-provider-arch/issues/45)) ([27127cb](https://github.com/matttrach/terraform-provider-arch/commit/27127cbebc3612e03f891143cfc1b668188a9f2b))

## 0.14.0

FEATURES:

* `arch_adapter`: new kind `aws_cognito_auth` verifies the JSON Web Tokens of an Amazon Cognito user pool. It implements `Verify(token)`, which returns the token's claims as strings (other values as JSON), or nothing when the token isn't valid. A valid token is signed with RS256 by one of the user pool's public keys, which it fetches from the pool's JWKS URL and caches, refetching at most once a minute for an unknown key ID. Its issuer is the user pool, its `token_use` is the configured one, its audience (`aud` for ID tokens, `client_id` for access tokens) is the client, and it hasn't expired. It verifies with `node:crypto`, with no AWS SDK or JWT library. The user pool and client come from `<NAME>_USER_POOL_ID` and `<NAME>_CLIENT_ID` (`environment` is `{ user_pool_id = "<NAME>_USER_POOL_ID", client_id = "<NAME>_CLIENT_ID" }`). The config key `token_use` is `id` (the default) or `access`. Missing variables, or keys that can't be fetched, reject. The generated spec runs offline against keys it generates.
* `arch_composition_root`: new optional `entry.auth` attribute names an adapter that guards a `lambda_http` entry. Before reading the input, the handler takes the bearer token from the `Authorization` header and calls the adapter's `verify(token)`. A missing token, or one it doesn't verify, responds 401 with the kind `unauthorized`. The adapter must implement a `Verify(token) -> optional map(string)` method, as the `aws_cognito_auth` kind does. Other entry kinds reject `auth`.

## 0.13.0

FEATURES:

* `arch_adapter`: new kind `aws_s3_presign` signs browser uploads to an S3 bucket. It implements `PostUrl()`, which returns the bucket's URL, and `PresignPost(file_name, content_type)`, which returns the fields of an S3 presigned POST form. The form uploads one file to the key `<key_prefix><timestamp>-<file name>`, and its policy allows only the given content type and sizes up to `max_bytes`. It signs with AWS Signature Version 4 using `node:crypto`, with no AWS SDK. The credentials and region come from `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_SESSION_TOKEN` and `AWS_REGION`, which AWS Lambda sets, and the bucket from `<NAME>_BUCKET` (`environment` is `{ bucket = "<NAME>_BUCKET" }`). The config keys are `content_types` (a comma separated list of MIME types, default `image/jpeg`), `max_bytes` (1 to 5368709120, default 26214400), `expires_seconds` (1 to 604800, default 900) and `key_prefix` (default `uploads/`). A content type that isn't allowed rejects. The generated spec runs offline and includes a known-answer test of the signature.

BUG FIXES:

* `arch_composition_root`: the JSON keys of `cli` and `lambda_http` entries are only converted when they look like identifiers: lower snake_case keys of the input become camelCase, and lower camelCase keys of the output become snake_case. Other keys, such as the `Content-Type` and `X-Amz-Signature` fields of a presigned POST form in a `map(string)` output, are kept as they are. Before, every key was converted, which mangled them.

## 0.12.0

FEATURES:

* `arch_adapter`: new `kind` and `config` attributes give a TypeScript adapter behavior. A kind implements a fixed set of methods, and the port must declare each of them with the kind's signature, as the generated methods are `override`s of `Unimplemented<Port>`. The port's other methods stay unimplemented. An unknown kind, or a config key or value the kind doesn't accept, fails at plan time.
* `arch_adapter`: new kind `http_json` calls a JSON HTTP API with `fetch`. It implements `Get(path)`, which returns the body, or nothing on a 404, and `Post(path, body)`, which sends the body as JSON and returns the response body. Any other non-2xx status rejects. The base URL comes from the `<NAME>_BASE_URL` environment variable, read when a request is made. The config key `timeout_ms` (1 to 900000, default 10000) aborts slower requests.
* `arch_adapter`: an adapter with a kind gets a generated spec, `adapters/<Name>.spec.ts`, which tests it against a fake `fetch`, so the provider's TDD verification runs it. Removing the kind removes the spec.
* `arch_adapter`: new computed `environment` attribute maps each environment variable the kind reads, by key, to its name (for `http_json`, `{ base_url = "<NAME>_BASE_URL" }`). It is null without a kind, and can be passed to a Lambda function's environment.

NOTES:

* Adapter kinds are TypeScript only: a Go provider rejects `kind`. More kinds (AWS SDK clients, image processing) are planned.
* Kind adapters use Node's types, so the project's dependencies must be installed (`arch_project`'s `install = true`).

## 0.11.0

FEATURES:

* `arch_composition_root`: new entry kind `lambda_http` makes a TypeScript composition root an AWS Lambda function URL handler for one of the use cases it wires. `app/<Name>.ts` gets an exported `handler(event)`. It reads the input as JSON from the request body (base64 decoded when `isBase64Encoded` is set) or, without a body, from the query string, with the contract's snake_case keys. It responds 200 with the output as JSON, or 204 when the use case has no output. A `<UseCase>Error` responds `{"kind", "message"}` with the status of its kind: `invalid_input` 400, `unauthorized` 401, `forbidden` 403, `not_found` 404 and `conflict` 409. Any other error is logged and responds 500 with the kind `internal` and a generic message. Changing the kind replaces `handler` with `main`, or the reverse.
* `arch_composition_root`: new computed `bundle` attribute, set for a `lambda_http` entry and null otherwise. It holds `entry_point`, `out_file` (`dist/<Name>/index.mjs`), the Lambda `handler` setting (`index.handler`) and the esbuild `command` that writes the bundle, run in the target.
* `arch_project`: scaffolded TypeScript projects have esbuild (0.28.2) as a development dependency, and it is listed in `versions`.

NOTES:

* The bundle is an ES module targeting Node.js 24, for the `nodejs24.x` runtime. The `dist/` directory isn't managed by Terraform.

## 0.10.0

FEATURES:

* `arch_composition_root`: new `entry` attribute, `{ kind = "cli", use_case = "<UseCase>" }`, makes a TypeScript composition root a program that runs one of the use cases it wires. `app/<Name>.ts` gets an exported `main(args)`, which runs only when the file is the program (`import.meta.main`), so importing the file doesn't run it. `main` reads the input as JSON from its first argument, or from stdin, with the contract's snake_case keys. It prints the output as JSON and exits with 0, or prints `{"kind", "message"}` to stderr and exits with 1. Errors other than the use case's `<UseCase>Error` have the kind `internal`, and input that isn't JSON has the kind `invalid_input`. Removing the entry removes `main`.
* `arch_composition_root`: the entry's use case must be wired in `use_cases` and have a generated `execute` (steps or a result), which is checked at plan and apply time.

BUG FIXES:

* `arch_project`: TypeScript 6 and later load no `@types` packages unless `tsconfig.json` lists them, so Node's types were missing from scaffolded TypeScript projects. Their `tsconfig.json` now has `"types": ["node"]`. The provider's type check ignores a listed types package that isn't installed yet.

NOTES:

* Entries are TypeScript only: a Go provider rejects `entry`. Other entry kinds (such as `lambda_http`) are planned.
* The cli entry uses Node's types, so the project's dependencies must be installed (`arch_project`'s `install = true`).
* Input and output keys, including map keys, are converted between snake_case and camelCase. Time inputs arrive in the use case as the strings given in the JSON.

## 0.9.0

FEATURES:

* `arch_use_case`: with steps, the scenarios are executable. Each one becomes a test that runs the generated `Execute` (`execute` in TypeScript) against the generated `Fake<Port>` of each dependency a step calls, so the provider's TDD verification fails the apply when a scenario isn't met. No test is written by hand.
* `arch_use_case`: with steps, `when` holds the input, and its keys must be contract inputs. `given` says what each call step's dependency returns, by step name: `present`, `absent` (for an optional result), `error`, or a literal of the result's type, such as `"41"`. Steps that call the same dependency get their results in order.
* `arch_use_case`: with steps, `then` holds `expect_success = "true"`; or `expect_error`, which is a failure kind, an invariant the input breaks (failing with `invalid_input`), or a step given `error` (whose error Execute returns as is); or the value of each string, int, double or bool output on success. A scenario whose input breaks an invariant must expect it. Scenarios are checked at plan time.

NOTES:

* A TypeScript use case whose ports come from another package (`module`) keeps the scenario tests that only record each scenario, as Node can't import the `.ts` fakes of a dependency.
* Re-checking `spec_lock_id` against the scenarios when they change is planned for a later release.

## 0.8.0

FEATURES:

* `arch_use_case`: new `steps` and `result` attributes generate `Execute` (Go) or `execute` (TypeScript). It validates the input, runs the steps in order and returns the contract outputs. A call step calls the method of a dependency, passes `args` (one CEL expression per parameter, of the parameter's type) and binds the result to the step name. A fail step fails when its `when` condition holds. `result` maps each contract output to an expression.
* `arch_use_case`: new `ports` attribute takes the methods of each port the steps call, as `arch_port.<name>.methods`, so every call, argument and result is checked at plan time.
* `arch_use_case`: failures are a generated `<Name>Error` with a `kind` (`invalid_input`, `unauthorized`, `forbidden`, `not_found` or `conflict`) and a message. An invalid input fails with `invalid_input`, a call to a method whose result is optional must set `if_missing`, and errors of the dependencies are returned as they are. A contract with outputs gets a `<Name>Output` holding them.

BUG FIXES:

* `arch_project`: TypeScript projects declared the `describe`/`it` globals in `test/globals.d.ts`, which TypeScript skips beside `test/globals.ts`, so generated use case specs failed the type check. The declarations are now in `test/describe.d.ts`.

## 0.7.0

NOTES:

* 0.7.0 is the first tagged release. Versions 0.1.0 to 0.6.0 were never tagged on their own. Their changes, listed below, all ship in 0.7.0.

FEATURES:

* `arch_port`: new `methods` attribute. Each method has a `name` (an exported identifier such as `FindByID`), `params` (each a lower `snake_case` `name` and a `type` in the entity field syntax, including entities of the same domain), an optional `returns` type and `returns_optional`. Methods are validated at plan time, and changing them regenerates the port in place. Go methods take a `context.Context` first and return an `error` last (an optional result is a pointer). TypeScript methods are `async` and lower camelCase (an optional result is `T | undefined`).
* `arch_port`: every port gets an `Unimplemented<Port>` beside it, whose methods fail with `<Port>.<Method> is not implemented`.
* `arch_port`: a port with methods gets an in-memory `Fake<Port>` test double in `domain/<domain>/<domain>test/`. It records each call (`<Method>Calls` in Go, `calls.<method>` in TypeScript) and runs the handler a test sets (`<Method>Func`, `<method>Func`). Without a handler, a method with an optional result or no result returns empty, and other methods fail as not stubbed. The fake is removed when the port's methods are.
* `arch_adapter`: Go adapters embed `Unimplemented<Port>` and TypeScript adapters extend it, so they keep compiling when the port gains or loses methods.

BREAKING CHANGES:

* Ports and adapters generated by 0.6.0 don't have `Unimplemented<Port>`. After upgrading, the first refresh doesn't find it, so Terraform plans to create each port and adapter again. Applying regenerates them in place.
* TypeScript adapters now `extend` `Unimplemented<Port>` (a value import from the port's file) instead of `implements` the port.

## 0.6.0 (not released separately; included in 0.7.0)

FEATURES:

* `arch_entity`: new `constraints` attribute. Each constraint has a `name` (lower `snake_case`), a CEL `rule` over the entity's `id` and required `string`, `int`, `double` and `bool` fields, and an optional `message`. Rules are type-checked at plan time. Go entities get `Validate() error` and TypeScript entities get `validate(): void`. Both report the first rule that does not hold as a `<Name>ValidationError`, which names the constraint and is tracked as an extra fragment.
* `arch_entity`: new `kind` attribute, `entity` (the default) or `value_object`. A value object has no `id` and compares by value. Its constructor validates its constraints. In Go, `New<Name>` returns `(<Name>, error)` and the type has an `Equal` method. In TypeScript, the class has readonly properties, freezes each instance and has an `equals` method.

NOTES:

* Fields can no longer be named `validate`, `equal`, `equals` or `constructor`, as these would clash with generated methods.
* State written by 0.5.0 has no `kind`. The first refresh records `entity`, so upgrading plans no changes.

## 0.5.0 (not released separately; included in 0.7.0)

FEATURES:

* `arch_entity`: new `fields` attribute. Each field has a `name` (lower `snake_case`, also its JSON key), a `type` (`string`, `int`, `double`, `bool`, `time`, `list(<type>)`, `map(<type>)` or another entity of the same domain) and `optional`. Field names and types are validated at plan time, and changing the fields regenerates the entity in place.
* Go entities get one struct field per field with a `json` tag (optional scalars and references are pointers with `omitempty`) and a `New<Name>(id, required fields...)` constructor.
* TypeScript entities are now classes with a constructor taking the id, the required fields and then the optional ones, plus `toJSON()` and `static fromJSON()`, which round-trip through `JSON.stringify`, including dates, nested entities, lists and maps. They pass `exactOptionalPropertyTypes` and `noUncheckedIndexedAccess`.

BREAKING CHANGES:

* Go entities now have a doc comment and a `New<Name>` constructor, tracked as a second fragment. After upgrading, the first refresh doesn't find the constructor in code generated by 0.4.0, so Terraform plans to create each Go entity again. Applying regenerates it in place.
* TypeScript entities are generated as classes instead of the previous interface and factory.

## 0.4.0 (not released separately; included in 0.7.0)

FEATURES:

* **New Resource:** `arch_project` scaffolds the provider's `target_path` as a new project, so code can be generated into an empty directory. Go gets a `go.mod`; TypeScript gets a `package.json` (with optional npm `workspaces`), a `tsconfig.json` and a `node:test` harness under `test/`, and `npm install` runs in staging unless `install = false`. Existing files are never overwritten, the new project's own suite must pass before anything is written, and destroy removes only the files it wrote that are unchanged, plus installed dependencies.
* Version catalog: the Go version and npm dependency versions written into scaffolded projects are pinned in one place and reported in `arch_project.versions`.

ENHANCEMENTS:

* Destroying the last generated file in a directory also removes the directories it leaves empty, so a destroyed project or domain leaves no empty `domain/<domain>/` behind.

NOTES:

* Resources generating into a scaffolded project should `depends_on` its `arch_project`, so the project is created first and removed last.

## 0.3.0 (not released separately; included in 0.7.0)

FEATURES:

* Import: every resource can be imported by its `id`, the `<relpath>#<Symbol>` of its primary fragment (for example `terraform import arch_entity.user "domain/billing/User.go#User"`). An entity or port import plans no changes. The other resources take their remaining attributes from the configuration, so the first apply after the import updates them in place, regenerating the same code.
* Schema versioning: every resource schema is now version 1, with a state upgrader from version 0 (0.1.0 and 0.2.0 state).

ENHANCEMENTS:

* `arch_adapter`: changing `domain` updates the adapter in place instead of replacing it. The adapter's file doesn't depend on the domain.

NOTES:

* Every acceptance test checks that a plan after apply is empty (`util.AssertEmptyPlan`), and a new import test covers every resource in Go and TypeScript.

## 0.2.0 (not released separately; included in 0.7.0)

FEATURES:

* Drift detection: every fragment records the SHA-256 of its generated lines (`fragments[*].sha256`). When generated code is edited by hand, `Read` lists the fragment in the new `drift` attribute, the plan shows an update with a warning, and apply regenerates the code.
* Plan-time name validation: `name`, `port` and `method` must be exported identifiers and `domain` must be a lowercase package name, so bad names fail `terraform validate` instead of staging verification.

NOTES:

* State written by 0.1.0 has no fragment digests. The first refresh records the current code as the baseline, so edits made before upgrading are not reported.
* Re-verifying `spec_lock_id` on `arch_use_case` is deferred to M13, where the spec-to-use-case wiring is reworked.

## 0.1.0 (not released separately; included in 0.7.0)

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
