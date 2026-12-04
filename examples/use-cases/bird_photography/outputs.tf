output "function_url" {
  description = "The public URL of the API's Lambda function. GET <url>/health answers {\"status\":\"ok\"}."
  value       = module.infrastructure.function_url
}
