output "adapter_id" {
  value = arch_adapter.site_build.id
}

output "environment" {
  description = "The environment variables the adapter reads, by key: the project's name, null without a kind."
  value       = arch_adapter.site_build.environment
}
