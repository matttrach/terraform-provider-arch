output "composition_root" {
  value = jsonencode(arch_composition_root.refunds_api)
}

output "composition_root_id" {
  value = arch_composition_root.refunds_api.id
}
