# Stored in state only: adapter code generation is planned.
resource "arch_adapter" "payment_reader_sql" {
  name = "PaymentReaderSQL"
  port = "PaymentReader"
  type = "sql"
}
