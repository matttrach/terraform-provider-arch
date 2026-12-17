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
      amount     = { type = "int", required = true }
    }
    outputs = {
      status = { type = "string" }
    }
  }
  invariants = {
    amount_positive = "amount > 0"
  }
  scenarios = [
    {
      id    = "core_settled_refund"
      given = { payment_status = "settled" }
      when  = { payment_id = "pay_01", amount = "100" }
      then  = { expect_success = "true" }
    }
  ]
}

# Defensive scenarios that extend the spec. edge_lock_id covers the spec's lock ID and these
# scenarios, so the use case rejects them if either changes without the other.
data "arch_edge_scenarios" "issue_refund" {
  spec_lock_id = data.arch_behavior_spec.issue_refund.spec_lock_id
  scenarios = [
    {
      id    = "edge_unsettled_payment"
      given = { payment_status = "pending" }
      when  = { payment_id = "pay_01", amount = "100" }
      then  = { expect_error = "not_settled" }
    },
    {
      id    = "edge_negative_amount"
      given = { payment_status = "settled" }
      when  = { payment_id = "pay_02", amount = "-5" }
      then  = { expect_error = "amount_positive" }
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
  scenarios       = data.arch_behavior_spec.issue_refund.scenarios
  edge_scenarios  = data.arch_edge_scenarios.issue_refund.scenarios
  edge_lock_id    = data.arch_edge_scenarios.issue_refund.edge_lock_id
  contract        = data.arch_behavior_spec.issue_refund.contract
  invariants      = data.arch_behavior_spec.issue_refund.invariants
  dependencies = {
    payments = { port = "PaymentReader", method = "GetByID" }
  }
  depends_on = [arch_port.payment_reader]
}
