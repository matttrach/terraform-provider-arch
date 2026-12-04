# Copyright matttrach 2026

output "html_url" {
  description = "URL of the repository."
  value       = github_repository.this.html_url
}

output "environments" {
  description = "Names of the managed deployment environments."
  value       = sort([for e in github_repository_environment.this : e.environment])
}

output "actions_variables" {
  description = "Names of the managed GitHub Actions variables."
  value       = sort([for v in github_actions_variable.this : v.variable_name])
}
