---
page_title: "lambda_http entry kind"
subcategory: "Entry kinds"
description: |-
  The lambda_http entry kind runs one use case as an AWS Lambda handler behind a function URL: a JSON request in, a JSON response with an HTTP status out.
---

# lambda_http entry kind

A `lambda_http` entry runs one use case as an AWS Lambda handler for a function URL (or an API Gateway HTTP API, which sends the same event). It adds an exported `handler(event)` to `app/<Name>.ts`.

## Request and response

- The handler reads the input as JSON, with the contract's snake_case keys, from the request body, base64 decoded when the event says so. Without a body, it reads the query string.
- On success it responds 200 with the output as JSON, with snake_case keys, or 204 when the use case has no output.
- A failure of the use case's error responds with `{"kind": …, "message": …}` and the status of its kind: `invalid_input` 400, `unauthorized` 401, `forbidden` 403, `not_found` 404 and `conflict` 409. A body that isn't JSON is `invalid_input`.
- Any other error is logged to stderr, so to CloudWatch Logs, and responds 500 with kind `internal`, hiding its message.

## Authentication

`auth` names an adapter that verifies bearer tokens, such as one of the [`aws_cognito_auth`](adapter-kind-aws_cognito_auth.md) kind, whose port declares `Verify(token string)` returning an optional `map(string)`. A request whose `Authorization` header isn't `Bearer <token>`, with a token the adapter verifies, responds 401 with kind `unauthorized` before the use case runs.

## Deploying it

1. Run `bundle.command` in the target, after `npm install`. It writes `dist/<Name>/index.mjs`, and installs the composition root's `dependencies` into `dist/<Name>/node_modules` for Linux arm64.
2. Zip `dist/<Name>`.
3. Deploy the zip with the runtime `nodejs24.x`, the handler `bundle.handler` (`index.handler`) and, with `dependencies`, `architectures = ["arm64"]`.
4. Set the adapters' variables in the function's environment, from their `environment` attributes.

## Example

```terraform
resource "arch_composition_root" "api" {
  name = "Api"
  use_cases = [
    {
      name     = arch_use_case.get_photo.name
      bindings = { photos = arch_adapter.photo_records.name }
    },
  ]
  entry = { kind = "lambda_http", use_case = arch_use_case.get_photo.name }
}

resource "terraform_data" "api_bundle" {
  input = {
    command     = arch_composition_root.api.bundle.command
    target_path = var.target_path
  }
  triggers_replace = [for fragment in arch_composition_root.api.fragments : fragment.sha256]

  provisioner "local-exec" {
    command     = self.input.command
    working_dir = self.input.target_path
  }
}

data "archive_file" "api" {
  type        = "zip"
  source_dir  = "${terraform_data.api_bundle.output.target_path}/dist/Api"
  output_path = "${terraform_data.api_bundle.output.target_path}/dist/Api.zip"
}

resource "aws_lambda_function" "api" {
  function_name    = "photo-api"
  role             = aws_iam_role.api.arn
  runtime          = "nodejs24.x"
  architectures    = ["arm64"]
  handler          = arch_composition_root.api.bundle.handler
  filename         = data.archive_file.api.output_path
  source_code_hash = data.archive_file.api.output_base64sha256
  environment {
    variables = {
      (arch_adapter.photo_records.environment.table) = aws_dynamodb_table.photos.name
    }
  }
}

resource "aws_lambda_function_url" "api" {
  function_name      = aws_lambda_function.api.function_name
  authorization_type = "NONE"
}
```

A public function URL also needs `aws_lambda_permission` resources for `lambda:InvokeFunctionUrl` and `lambda:InvokeFunction`. The [bird_photography](https://github.com/matttrach/terraform-provider-arch/tree/main/examples/use-cases/bird_photography) example deploys two `lambda_http` entries this way, one of them with `auth`.

The tested example is [composition_root_lambda_http](https://github.com/matttrach/terraform-provider-arch/tree/main/examples/use-cases/composition_root_lambda_http).
