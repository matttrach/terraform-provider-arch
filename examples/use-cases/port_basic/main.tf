provider "arch" {
  target_path = var.target_path
  language    = var.language
}

resource "arch_port" "payment_reader" {
  name   = "PaymentReader"
  domain = "refunds"
}
