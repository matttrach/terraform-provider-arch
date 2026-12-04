output "function_url" {
  description = "The public URL of the API's Lambda function."
  value       = aws_lambda_function_url.function["api"].function_url
  # The URLs answer only once both permissions exist.
  depends_on = [aws_lambda_permission.url, aws_lambda_permission.invoke]
}

output "uploads_url" {
  description = "The public URL of the upload signer's Lambda function."
  value       = aws_lambda_function_url.function["uploads"].function_url
  depends_on  = [aws_lambda_permission.url, aws_lambda_permission.invoke]
}

output "originals_bucket" {
  description = "The name of the bucket originals are uploaded to."
  value       = aws_s3_bucket.originals.bucket
}
