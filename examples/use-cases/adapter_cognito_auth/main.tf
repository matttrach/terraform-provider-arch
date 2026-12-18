provider "arch" {
  target_path = var.target_path
  language    = "typescript"
}

resource "arch_project" "this" {
  module  = "members"
  install = var.install
}

# Verifies the tokens of an Amazon Cognito user pool. The aws_cognito_auth kind implements Verify,
# so the port declares it with the kind's signature.
resource "arch_port" "token_verifier" {
  name   = "TokenVerifier"
  domain = "members"
  methods = [
    {
      name             = "Verify"
      params           = [{ name = "token", type = "string" }]
      returns          = "map(string)"
      returns_optional = true
    },
  ]
  depends_on = [arch_project.this]
}

# The adapter verifies ID tokens with node:crypto against the user pool's public keys, and
# adapters/MemberAuth.spec.ts tests it offline.
resource "arch_adapter" "member_auth" {
  name   = "MemberAuth"
  domain = arch_port.token_verifier.domain
  port   = arch_port.token_verifier.name
  type   = "cognito"
  kind   = "aws_cognito_auth"
  config = { token_use = "id" }
}

data "arch_behavior_spec" "greet" {
  domain   = "members"
  use_case = "Greet"
  security_policy = {
    authentication = "jwt_bearer"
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
  ]
}

resource "arch_use_case" "greet" {
  name            = data.arch_behavior_spec.greet.use_case
  domain          = data.arch_behavior_spec.greet.domain
  spec_lock_id    = data.arch_behavior_spec.greet.spec_lock_id
  security_policy = data.arch_behavior_spec.greet.security_policy
  scenarios       = data.arch_behavior_spec.greet.scenarios
  contract        = data.arch_behavior_spec.greet.contract
  invariants      = data.arch_behavior_spec.greet.invariants
  result = {
    message = "'Hello, ' + name"
  }
  depends_on = [arch_project.this]
}

# Members serves Greet to a Lambda function URL. With auth, a request needs an Authorization
# header with a bearer token MemberAuth verifies; otherwise it responds 401. Setting
# with_auth = false serves Greet to anyone.
resource "arch_composition_root" "members" {
  name      = "Members"
  use_cases = [{ name = arch_use_case.greet.name }]
  entry = {
    kind     = "lambda_http"
    use_case = arch_use_case.greet.name
    auth     = var.with_auth ? arch_adapter.member_auth.name : null
  }
}
