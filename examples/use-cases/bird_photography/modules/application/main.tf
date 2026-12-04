resource "arch_project" "this" {
  module = "birds"
  # The lambda_http entry needs Node's types, and the bundle needs esbuild.
  install = true
}

data "arch_behavior_spec" "health" {
  domain   = "health"
  use_case = "Health"
  security_policy = {
    authentication = "none"
    tenant_scoped  = false
    audit_log      = false
  }
  contract = {
    inputs = {}
    outputs = {
      status = { type = "string" }
    }
  }
  scenarios = [
    {
      id   = "core_healthy"
      when = {}
      then = { expect_success = "true" }
    },
  ]
}

# Health answers that the application is running. The API's function URL serves it for any
# path, so the e2e test calls <url>/health.
resource "arch_use_case" "health" {
  name         = data.arch_behavior_spec.health.use_case
  domain       = data.arch_behavior_spec.health.domain
  spec_lock_id = data.arch_behavior_spec.health.spec_lock_id
  scenarios    = data.arch_behavior_spec.health.scenarios
  contract     = data.arch_behavior_spec.health.contract
  result = {
    status = "'ok'"
  }
  depends_on = [arch_project.this]
}

# Api wires the use cases, and its lambda_http entry exports the handler Lambda runs.
resource "arch_composition_root" "api" {
  name      = "Api"
  use_cases = [{ name = arch_use_case.health.name }]
  entry     = { kind = "lambda_http", use_case = arch_use_case.health.name }
}

# Builds the bundle with the command the composition root gives, whenever the generated code
# changes. Removing it removes dist/, which arch doesn't manage, so destroy leaves no build output.
resource "terraform_data" "api_bundle" {
  input = {
    target_path = var.target_path
    command     = arch_composition_root.api.bundle.command
  }
  triggers_replace = [
    for fragment in concat(arch_use_case.health.fragments, arch_composition_root.api.fragments) : fragment.sha256
  ]

  provisioner "local-exec" {
    command     = self.input.command
    working_dir = self.input.target_path
  }

  provisioner "local-exec" {
    when        = destroy
    command     = "rm -rf dist"
    working_dir = self.input.target_path
  }
}

# Reads the bundle once it is built: at apply on the first run, and at plan afterwards.
data "archive_file" "api" {
  type        = "zip"
  source_file = "${terraform_data.api_bundle.output.target_path}/${arch_composition_root.api.bundle.out_file}"
  output_path = "${terraform_data.api_bundle.output.target_path}/dist/${arch_composition_root.api.name}.zip"
}
