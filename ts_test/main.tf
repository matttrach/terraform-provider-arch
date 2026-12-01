terraform {
  required_providers {
    arch = {
      source  = "matttrach/arch"
      version = "0.1.0"
    }
  }
}

provider "arch" {
  target_path = "../examples/provider/my-target-ts-repo"
  language    = "typescript"
}

resource "arch_entity" "user" {
  name   = "User"
  domain = "billing"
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

resource "arch_use_case" "issue_refund" {
  name         = "IssueRefund"
  spec_lock_id = data.arch_behavior_spec.issue_refund.spec_lock_id
  scenarios    = data.arch_behavior_spec.issue_refund.scenarios
  dependencies = {
    payments = { port = "PaymentReader", method = "GetByID" }
  }
  depends_on = [arch_port.payment_reader]
}