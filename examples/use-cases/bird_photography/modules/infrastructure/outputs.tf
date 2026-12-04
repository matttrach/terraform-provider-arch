output "function_url" {
  description = "The public URL of the API's Lambda function."
  value       = aws_lambda_function_url.api.function_url
  # The URL answers only once both permissions exist.
  depends_on = [aws_lambda_permission.api_url, aws_lambda_permission.api_invoke]
}
