# Writes the PaymentReader interface, and an UnimplementedPaymentReader whose methods fail as not
# implemented, to domain/refunds/PaymentReader.go (.ts for TypeScript). Because the port has
# methods, it also gets an in-memory FakePaymentReader in domain/refunds/refundstest/.
resource "arch_port" "payment_reader" {
  name   = "PaymentReader"
  domain = "refunds"
  methods = [
    {
      name             = "FindByID"
      params           = [{ name = "id", type = "string" }]
      returns          = arch_entity.payment.name
      returns_optional = true
    },
    {
      name    = "ListSince"
      params  = [{ name = "since", type = "time" }]
      returns = "list(${arch_entity.payment.name})"
    },
  ]
}

resource "arch_entity" "payment" {
  name   = "Payment"
  domain = "refunds"
  fields = [
    { name = "amount", type = "int", optional = false },
  ]
}
