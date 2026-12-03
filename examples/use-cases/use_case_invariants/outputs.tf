output "behavior_spec" {
  value = jsonencode(data.arch_behavior_spec.issue_refund)
}

output "port" {
  value = jsonencode(arch_port.payment_reader)
}

output "use_case" {
  value = jsonencode(arch_use_case.issue_refund)
}
