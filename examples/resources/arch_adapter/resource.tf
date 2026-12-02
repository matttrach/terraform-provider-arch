resource "arch_adapter" "payment_reader_sql" {
  name   = "PaymentReaderSQL"
  domain = "refunds"
  port   = "PaymentReader"
  type   = "sql"
}
