resource "arch_composition_root" "refunds_api" {
  name = "RefundsAPI"
  use_cases = [
    {
      name     = arch_use_case.issue_refund.name
      bindings = { payments = arch_adapter.payment_reader_sql.name }
    }
  ]
}
