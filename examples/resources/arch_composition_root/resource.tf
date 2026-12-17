resource "arch_composition_root" "refunds_api" {
  name = "RefundsAPI"
  use_cases = [
    {
      name     = arch_use_case.issue_refund.name
      bindings = { payments = arch_adapter.payment_reader_sql.name }
    }
  ]
}

# TypeScript only: an entry runs one of the wired use cases. A lambda_http entry adds a handler for
# an AWS Lambda function URL to app/Hello.ts; the use case needs a generated execute (steps or a
# result). The kinds are cli, lambda_http, lambda_s3_event and browser.
resource "arch_composition_root" "hello" {
  name      = "Hello"
  use_cases = [{ name = arch_use_case.greet.name }]
  entry     = { kind = "lambda_http", use_case = arch_use_case.greet.name }
}

# bundle says how to build the file Lambda runs: run command in the target whenever the generated
# code changes, then zip dist/Hello and set the function's handler to handler (index.handler).
resource "terraform_data" "hello_bundle" {
  input            = arch_composition_root.hello.bundle
  triggers_replace = [for fragment in arch_composition_root.hello.fragments : fragment.sha256]

  provisioner "local-exec" {
    command     = self.input.command
    working_dir = "/path/to/ts-repo"
  }
}
