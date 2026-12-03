provider "arch" {
  target_path = var.target_path
  language    = var.language
}

data "arch_behavior_spec" "issue_refund" {
  domain   = "refunds"
  use_case = "IssueRefund"
  security_policy = {
    authentication = "jwt_bearer"
    required_roles = ["refund_agent"]
    tenant_scoped  = true
    rate_limit_rps = 50
    audit_log      = true
    rules          = var.rules
  }
  contract = {
    inputs = {
      payment_id = { type = "uuid", required = true }
    }
    outputs = {
      status = { type = "string" }
    }
  }
}
