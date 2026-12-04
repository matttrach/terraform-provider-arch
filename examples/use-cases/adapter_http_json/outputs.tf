output "adapter_id" {
  value = arch_adapter.weather_api.id
}

output "environment" {
  description = "The environment variables the adapter reads, by key; null without a kind."
  value       = arch_adapter.weather_api.environment
}
