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
      id   = "core_valid_refund"
      when = { payment_id = "pay_01", amount = "100" }
      then = { expect_success = "true" }
    }
  ]
}

resource "arch_port" "payment_reader" {
  name   = "PaymentReader"
  domain = "refunds"
}

# Writes application/IssueRefund.go and one test per scenario to
# application/IssueRefund_test.go (.ts and .spec.ts for TypeScript).
# In Go, the ports are imported from <module>/domain/<domain>, with <module>
# read from the target's go.mod.
# The contract and invariants add an IssueRefundInput type with an
# AmountPositive predicate and Validate, and TestIssueRefundInput, which checks
# the predicate against each scenario.
resource "arch_use_case" "issue_refund" {
  name         = "IssueRefund"
  domain       = data.arch_behavior_spec.issue_refund.domain
  spec_lock_id = data.arch_behavior_spec.issue_refund.spec_lock_id
  scenarios    = data.arch_behavior_spec.issue_refund.scenarios
  contract     = data.arch_behavior_spec.issue_refund.contract
  invariants   = data.arch_behavior_spec.issue_refund.invariants
  dependencies = {
    payments = { port = "PaymentReader", method = "GetByID" }
  }
  depends_on = [arch_port.payment_reader]
}
