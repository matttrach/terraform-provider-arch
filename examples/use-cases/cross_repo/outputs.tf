output "port_id" {
  value = arch_port.payment_reader.id
}

output "adapter_id" {
  value = arch_adapter.payment_reader_http.id
}

output "use_case_id" {
  value = arch_use_case.issue_refund.id
}
