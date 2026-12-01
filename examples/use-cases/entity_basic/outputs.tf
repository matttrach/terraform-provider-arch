output "entity" {
  value = jsonencode(arch_entity.user)
}

output "user_id" {
  value = arch_entity.user.id
}
