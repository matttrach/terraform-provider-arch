data "arch_behavior_spec" "issue_refund" {
  domain   = "refunds"
  use_case = "IssueRefund"
  security_policy = {
    authentication = "jwt_bearer"
    tenant_scoped  = true
    audit_log      = true
    # CEL rules the policy must satisfy; a false rule fails the read.
    rules = ["!tenant_scoped || audit_log"]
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
