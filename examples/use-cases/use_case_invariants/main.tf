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
      reason     = { type = "string", required = false, max_len = 200 }
      fee_rate   = { type = "number", required = false }
      partial    = { type = "bool", required = false }
    }
    outputs = {
      status = { type = "string" }
    }
  }
  invariants = {
    amount_positive      = "amount > 0"
    payment_id_prefixed  = "payment_id.startsWith('pay_')"
    fee_rate_in_range    = "fee_rate >= 0.0 && fee_rate < 0.5"
    partial_needs_reason = "!partial || size(reason) > 0"
    reason_known         = "reason in ['', 'damaged', 'late', 'duplicate']"
  }
  scenarios = [
    {
      id   = "core_valid_refund"
      when = { payment_id = "pay_01", amount = "100", reason = "damaged", fee_rate = "0.1" }
      then = { expect_success = "true" }
    },
    {
      id   = "core_zero_amount"
      when = { payment_id = "pay_02", amount = "0" }
      then = { expect_error = "amount_positive" }
    },
    {
      id   = "core_partial_without_reason"
      when = { payment_id = "ref_03", amount = "50", fee_rate = "0.75", partial = "true", reason = "" }
      then = { expect_error = "partial_needs_reason" }
    },
    {
      id   = "core_unknown_reason"
      when = { payment_id = "pay_04", amount = "25", reason = "changed my mind" }
      then = { expect_error = "reason_known" }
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
  contract        = data.arch_behavior_spec.issue_refund.contract
  invariants      = data.arch_behavior_spec.issue_refund.invariants
  dependencies = {
    payments = { port = "PaymentReader", method = "GetByID" }
  }
  depends_on = [arch_port.payment_reader]
}
