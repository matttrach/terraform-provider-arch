# Adds defensive edge cases to an existing behavior spec.
data "arch_edge_scenarios" "issue_refund" {
  spec_lock_id = data.arch_behavior_spec.issue_refund.spec_lock_id
  scenarios = [
    {
      id    = "edge_unknown_payment"
      given = { payment = "absent" }
      when  = { payment_id = "pay_missing" }
      then  = { expect_error = "not_found" }
    }
  ]
}
