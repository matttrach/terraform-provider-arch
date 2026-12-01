# Stored in state only: dependency wiring generation is planned.
resource "arch_composition_root" "refunds_api" {
  name      = "RefundsAPI"
  use_cases = ["IssueRefund"]
  adapters  = ["PaymentReaderSQL"]
}
