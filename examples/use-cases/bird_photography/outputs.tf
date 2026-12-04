output "function_url" {
  description = "The public URL of the API's Lambda function. GET <url>/health answers {\"status\":\"ok\"}."
  value       = module.infrastructure.function_url
}

output "uploads_url" {
  description = "The public URL of the upload signer's Lambda function. POST {\"file_name\", \"content_type\"} answers the url and fields of a presigned POST form."
  value       = module.infrastructure.uploads_url
}

output "originals_bucket" {
  description = "The name of the bucket originals are uploaded to."
  value       = module.infrastructure.originals_bucket
}
