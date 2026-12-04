# Copyright matttrach 2026

output "html_url" {
  description = "URL of the repository."
  value       = module.repository.html_url
}

output "environments" {
  description = "Names of the managed deployment environments."
  value       = module.repository.environments
}

output "actions_variables" {
  description = "Names of the managed GitHub Actions variables."
  value       = module.repository.actions_variables
}
