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
  methods = [
    {
      name             = "GetByID"
      params           = [{ name = "payment_id", type = "string" }]
      returns          = "string"
      returns_optional = true
    }
  ]
}

data "arch_edge_scenarios" "issue_refund" {
  spec_lock_id = data.arch_behavior_spec.issue_refund.spec_lock_id
  scenarios = [
    {
      id    = "edge_unknown_payment"
      given = { payment = "absent" }
      when  = { payment_id = "pay_missing", amount = "100" }
      then  = { expect_error = "not_found" }
    }
  ]
}

# Writes application/IssueRefund.go and one test per scenario to
# application/IssueRefund_test.go (.ts and .spec.ts for TypeScript).
# In Go, the ports are imported from <module>/domain/<domain>, with <module>
# read from the target's go.mod.
# The contract and invariants add an IssueRefundInput type with an
# AmountPositive predicate and Validate, and TestIssueRefundInput, which checks
# the predicate against each scenario.
# The edge scenarios are optional. When set, edge_lock_id must match them, and
# their tests are added after the core scenario tests.
# Steps and result generate Execute (execute in TypeScript): it validates the
# input, fails large refunds, gets the payment (failing with not_found when
# there is none) and returns an IssueRefundOutput. Failures are an
# IssueRefundError with a kind and a message. ports passes the methods of each
# port the steps call, so each call is checked.
# With steps, each scenario's test runs Execute against the generated
# FakePaymentReader: given says what each call step's dependency returns, by
# step name (present, absent, error or a value), and then expects success,
# output values, a failure kind, a broken invariant or a step's error. The
# apply fails when a scenario isn't met.
resource "arch_use_case" "issue_refund" {
  name            = "IssueRefund"
  domain          = data.arch_behavior_spec.issue_refund.domain
  spec_lock_id    = data.arch_behavior_spec.issue_refund.spec_lock_id
  security_policy = data.arch_behavior_spec.issue_refund.security_policy
  scenarios       = data.arch_behavior_spec.issue_refund.scenarios
  edge_lock_id    = data.arch_edge_scenarios.issue_refund.edge_lock_id
  edge_scenarios  = data.arch_edge_scenarios.issue_refund.scenarios
  contract        = data.arch_behavior_spec.issue_refund.contract
  invariants      = data.arch_behavior_spec.issue_refund.invariants
  dependencies = {
    payments = { port = "PaymentReader", method = "GetByID" }
  }
  ports = {
    PaymentReader = arch_port.payment_reader.methods
  }
  steps = [
    {
      name = "large"
      when = "amount > 10000"
      fail = { kind = "forbidden", message = "refunds over 10000 need approval" }
    },
    {
      name       = "payment"
      call       = "payments"
      args       = { payment_id = "payment_id" }
      if_missing = { kind = "not_found", message = "no such payment" }
    }
  ]
  result = {
    status = "payment"
  }
  depends_on = [arch_port.payment_reader]
}
