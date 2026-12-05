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

output "images_bucket" {
  description = "The name of the bucket the processor publishes each original's web images to."
  value       = aws_s3_bucket.images.bucket
}

output "photos_table" {
  description = "The name of the DynamoDB table the processor records each photo in."
  value       = aws_dynamodb_table.photos.name
  # The processor records originals only once the bucket notifies it.
  depends_on = [aws_s3_bucket_notification.originals]
}

output "user_pool_id" {
  description = "The ID of the uploaders' Cognito user pool."
  value       = aws_cognito_user_pool.uploaders.id
}

output "user_pool_client_id" {
  description = "The ID of the user pool's client that uploaders sign in with."
  value       = aws_cognito_user_pool_client.uploaders.id
  # Signing in works only once the uploader exists.
  depends_on = [aws_cognito_user.uploader]
}

output "build_project" {
  description = "The name of the site's CodeBuild project, which the processor starts a build of after recording a photo."
  value       = aws_codebuild_project.site.name
}

output "site_url" {
  description = "The site's URL, on its CloudFront distribution's domain."
  value       = "https://${aws_cloudfront_distribution.site.domain_name}"
  # The site is readable only once its bucket lets the distribution read it.
  depends_on = [aws_s3_bucket_policy.images]
}
