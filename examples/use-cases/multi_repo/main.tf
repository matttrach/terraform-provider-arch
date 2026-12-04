# The default configuration generates the billing service into var.target_path.
provider "arch" {
  target_path = var.target_path
  language    = var.language
}

# The "orders" alias generates the orders service into var.orders_path. Terraform runs a
# separate provider process for each configuration; the two never write the same files, and
# targets in the same git repository take turns through a lock the processes share.
provider "arch" {
  alias       = "orders"
  target_path = var.orders_path
  language    = var.orders_language
}

resource "arch_port" "payment_reader" {
  name   = "PaymentReader"
  domain = "billing"
}

resource "arch_adapter" "payment_reader_sql" {
  name   = "PaymentReaderSQL"
  domain = arch_port.payment_reader.domain
  port   = arch_port.payment_reader.name
  type   = "sql"
}

resource "arch_port" "order_store" {
  provider = arch.orders
  name     = "OrderStore"
  domain   = "orders"
}

resource "arch_adapter" "order_store_sql" {
  provider = arch.orders
  name     = "OrderStoreSQL"
  domain   = arch_port.order_store.domain
  port     = arch_port.order_store.name
  type     = "sql"
}
