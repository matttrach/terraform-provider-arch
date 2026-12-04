output "project" {
  value = jsonencode(arch_project.this)
}

output "bird_id" {
  value = arch_entity.bird.id
}
