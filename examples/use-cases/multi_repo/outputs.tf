output "billing_adapter_id" {
  value = arch_adapter.payment_reader_sql.id
}

output "orders_adapter_id" {
  value = arch_adapter.order_store_sql.id
}
