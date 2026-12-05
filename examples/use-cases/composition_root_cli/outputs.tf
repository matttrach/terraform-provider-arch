output "composition_root_id" {
  value = arch_composition_root.hello.id
}

output "bundle" {
  description = "How to bundle the program into one file that plain node runs; null without the entry."
  value       = arch_composition_root.hello.bundle
}
