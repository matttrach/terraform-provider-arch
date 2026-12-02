provider "arch" {
  target_path = var.target_path
  language    = var.language
}

resource "arch_port" "payment_reader" {
  name   = "PaymentReader"
  domain = "refunds"
}

# Referencing the port orders the apply (port first) and the destroy (adapter first).
resource "arch_adapter" "payment_reader_sql" {
  name   = "PaymentReaderSQL"
  domain = arch_port.payment_reader.domain
  port   = arch_port.payment_reader.name
  type   = "sql"
}
