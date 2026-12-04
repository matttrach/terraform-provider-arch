output "environment" {
  description = "The environment variables MemberAuth reads, by key."
  value       = arch_adapter.member_auth.environment
}

output "bundle" {
  description = "How to build the file Lambda runs."
  value       = arch_composition_root.members.bundle
}
