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
      amount     = { type = "int", required = true }
    }
    outputs = {
      status = { type = "string" }
    }
  }
  # CEL domain invariants over the contract inputs; arch_use_case compiles them into code.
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
