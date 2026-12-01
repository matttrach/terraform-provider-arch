output "port" {
  value = jsonencode(arch_port.payment_reader)
}

output "port_id" {
  value = arch_port.payment_reader.id
}
