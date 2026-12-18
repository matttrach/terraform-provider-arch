provider "arch" {
  target_path = var.target_path
  language    = "typescript"
}

resource "arch_project" "this" {
  module  = "hello"
  install = var.install
}

data "arch_behavior_spec" "greet" {
  domain   = "greetings"
  use_case = "Greet"
  security_policy = {
    authentication = "none"
    tenant_scoped  = false
    audit_log      = false
  }
  contract = {
    inputs = {
      name = { type = "string", required = true }
    }
    outputs = {
      message = { type = "string" }
    }
  }
  invariants = {
    name_given = "size(name) > 0"
  }
  scenarios = [
    {
      id   = "core_greeted"
      when = { name = "Ann" }
      then = { expect_success = "true" }
    },
    {
      id   = "core_nobody"
      when = { name = "nobody" }
      then = { expect_error = "forbidden" }
    },
  ]
}

# Greet fails for nobody, and otherwise greets the name. Its steps and result generate execute,
# which the entry runs.
resource "arch_use_case" "greet" {
  name            = data.arch_behavior_spec.greet.use_case
  domain          = data.arch_behavior_spec.greet.domain
  spec_lock_id    = data.arch_behavior_spec.greet.spec_lock_id
  security_policy = data.arch_behavior_spec.greet.security_policy
  scenarios       = data.arch_behavior_spec.greet.scenarios
  contract        = data.arch_behavior_spec.greet.contract
  invariants      = data.arch_behavior_spec.greet.invariants
  steps = [
    {
      name = "nobody"
      when = "name == 'nobody'"
      fail = { kind = "forbidden", message = "there is nobody to greet" }
    },
  ]
  result = {
    message = "'Hello, ' + name"
  }
  depends_on = [arch_project.this]
}

# Hello wires Greet, and its lambda_http entry adds an exported handler to app/Hello.ts that serves
# a Lambda function URL request with Greet. Its bundle attribute says how to build the file Lambda
# runs. Setting entry_kind = "cli" replaces handler with main.
resource "arch_composition_root" "hello" {
  name      = "Hello"
  use_cases = [{ name = arch_use_case.greet.name }]
  entry     = { kind = var.entry_kind, use_case = arch_use_case.greet.name }
}
