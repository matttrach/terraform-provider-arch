provider "arch" {
  target_path = var.target_path
  language    = var.language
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
    inputs = {
      payment_id = { type = "uuid", required = true }
    }
    outputs = {
      status = { type = "string" }
    }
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

resource "arch_adapter" "payment_reader_sql" {
  name   = "PaymentReaderSQL"
  domain = arch_port.payment_reader.domain
  port   = arch_port.payment_reader.name
  type   = "sql"
}

resource "arch_use_case" "issue_refund" {
  name            = "IssueRefund"
  domain          = arch_port.payment_reader.domain
  spec_lock_id    = data.arch_behavior_spec.issue_refund.spec_lock_id
  security_policy = data.arch_behavior_spec.issue_refund.security_policy
  contract        = data.arch_behavior_spec.issue_refund.contract
  scenarios       = data.arch_behavior_spec.issue_refund.scenarios
  dependencies = {
    payments = { port = arch_port.payment_reader.name, method = "GetByID" }
  }
}

# Referencing the use case and the adapter orders the apply (composition root last)
# and the destroy (composition root first).
resource "arch_composition_root" "refunds_api" {
  name = "RefundsAPI"
  use_cases = [
    {
      name     = arch_use_case.issue_refund.name
      bindings = { payments = arch_adapter.payment_reader_sql.name }
    }
  ]
}
