output "adapter" {
  value = jsonencode(arch_adapter.payment_reader_sql)
}

output "adapter_id" {
  value = arch_adapter.payment_reader_sql.id
}
