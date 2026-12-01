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

# Writes application/IssueRefund.go and one test per scenario to
# application/IssueRefund_test.go (.ts and .spec.ts for TypeScript).
# In Go, the ports are imported from <module>/domain/<domain>, with <module>
# read from the target's go.mod.
resource "arch_use_case" "issue_refund" {
  name         = "IssueRefund"
  domain       = data.arch_behavior_spec.issue_refund.domain
  spec_lock_id = data.arch_behavior_spec.issue_refund.spec_lock_id
  scenarios    = data.arch_behavior_spec.issue_refund.scenarios
  dependencies = {
    payments = { port = "PaymentReader", method = "GetByID" }
  }
  depends_on = [arch_port.payment_reader]
}
