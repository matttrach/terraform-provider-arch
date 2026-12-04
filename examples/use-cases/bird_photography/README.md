# Bird Photography Use Case

The end-to-end use case: it generates a TypeScript application from an empty directory and deploys it to AWS, with no hand-written application code. The full requirements are in `plans/use-cases/bird-photography.md`. It grows with each milestone. At the moment it serves one `Health` use case from a Lambda function URL.

It has two inner modules:

- `modules/application` uses only the arch provider, plus `terraform_data` and `archive_file` to build:
  - `arch_project` scaffolds the project and installs its dependencies.
  - The `Health` use case has no inputs and returns `{ status = "ok" }`.
  - The `Api` composition root wires the use cases, and its `lambda_http` entry exports the handler.
  - `terraform_data` runs the composition root's `bundle.command` in the target whenever the SHA-256 of a generated fragment changes. Destroying it removes `dist/`, so destroy leaves the target empty.
  - `archive_file` zips the bundle into `dist/Api.zip`.
- `modules/infrastructure` deploys the zip:
  - An IAM role under `iam_path`, with `permissions_boundary`, that can write to its log group.
  - The log group `/aws/lambda/<name>-api`, created by Terraform so destroy removes it.
  - A `nodejs24.x` arm64 Lambda function.
  - A public function URL (`authorization_type = "NONE"`), with the two permissions it needs: `lambda:InvokeFunctionUrl`, and `lambda:InvokeFunction` with `invoked_via_function_url`. The latter needs the AWS provider 6.28.0 or later.

The handler serves the same use case for every path, so `GET <function_url>/health` answers `{"status":"ok"}`.

Every AWS provider gets `tags` as `default_tags`, including the `us_east_1` alias that CloudFront's certificate will need. The e2e permissions boundary denies creating resources without the tag `arch-e2e=true`, and only allows names starting with `arch-e2e-`.

Building needs Node 24 and npm, and network access for `npm install`. Deploying needs AWS credentials.

Tested end to end by `test/e2e` (`make teste2e`, or the E2E workflow), which deploys it to the AWS test account. See `docs/e2e-bootstrap.md`.
