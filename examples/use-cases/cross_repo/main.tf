# The default configuration generates the billing service into var.target_path. It owns the
# PaymentReader port.
provider "arch" {
  target_path = var.target_path
  language    = var.language
}

# The "payments" alias generates the payments service into var.payments_path. Its adapter and
# use case depend on the billing service's port, so they set `module` to import it from there.
provider "arch" {
  alias       = "payments"
  target_path = var.payments_path
  language    = var.language
}

resource "arch_port" "payment_reader" {
  name   = "PaymentReader"
  domain = "billing"
}

# Referencing the port orders the operations: the port is committed to the billing service
# before the payments service is generated and verified against it.
resource "arch_adapter" "payment_reader_http" {
  provider = arch.payments
  name     = "PaymentReaderHTTP"
  domain   = arch_port.payment_reader.domain
  port     = arch_port.payment_reader.name
  module   = var.billing_module
  type     = "http"
}

data "arch_behavior_spec" "issue_refund" {
  domain   = arch_port.payment_reader.domain
  use_case = "IssueRefund"
  security_policy = {
    authentication = "jwt_bearer"
    tenant_scoped  = true
    audit_log      = true
    rules          = ["!tenant_scoped || audit_log"]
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

resource "arch_use_case" "issue_refund" {
  provider        = arch.payments
  name            = "IssueRefund"
  domain          = data.arch_behavior_spec.issue_refund.domain
  module          = var.billing_module
  spec_lock_id    = data.arch_behavior_spec.issue_refund.spec_lock_id
  security_policy = data.arch_behavior_spec.issue_refund.security_policy
  contract        = data.arch_behavior_spec.issue_refund.contract
  scenarios       = data.arch_behavior_spec.issue_refund.scenarios
  dependencies = {
    payments = { port = arch_port.payment_reader.name, method = "GetByID" }
  }
}
