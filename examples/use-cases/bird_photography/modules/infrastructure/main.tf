locals {
  # Each Lambda function, by key: its bundle, the variables its environment sets, and its size.
  functions = {
    api = {
      bundle    = var.api
      variables = {}
      memory    = 256
      timeout   = 10
    }
    uploads = {
      bundle = var.uploads
      # The upload signer's adapters name the variables they read by key; the infrastructure
      # gives each one its value.
      variables = { for key, name in var.uploads.environment : name => local.settings[key] }
      memory    = 256
      timeout   = 10
    }
    processor = {
      bundle = var.processor
      # The processor's bucket is the one it publishes images to.
      variables = { for key, name in var.processor.environment : name => merge(local.settings, { bucket = aws_s3_bucket.images.bucket })[key] }
      # Decoding a large photo and encoding three WebP images needs memory, and memory brings CPU.
      # The timeout covers that and SiteBuild's wait of up to 600 seconds for a running build to
      # end (see the application module's site_build adapter).
      memory  = 2048
      timeout = 720
    }
  }
  # The functions browsers call through a public function URL. S3 invokes the processor.
  public_functions = { for key, function in local.functions : key => function if key != "processor" }
  # The site's CodeBuild project's name. It is known before the project exists, so the settings
  # can name it while the project's own environment reads the settings.
  site_project = "${var.name}-site"
  settings = {
    bucket       = aws_s3_bucket.originals.bucket
    user_pool_id = aws_cognito_user_pool.uploaders.id
    client_id    = aws_cognito_user_pool_client.uploaders.id
    table        = aws_dynamodb_table.photos.name
    project      = local.site_project
  }
}

# The uploaders' user pool holds the photographers who may upload. Nobody signs themselves up:
# an administrator creates each uploader.
resource "aws_cognito_user_pool" "uploaders" {
  name                = "${var.name}-uploaders"
  deletion_protection = "INACTIVE"
  user_pool_tier      = "LITE"

  admin_create_user_config {
    allow_admin_create_user_only = true
  }

  password_policy {
    minimum_length                   = 12
    require_lowercase                = true
    require_uppercase                = true
    require_numbers                  = true
    require_symbols                  = true
    temporary_password_validity_days = 7
  }
}

# The upload page signs in from the browser with SRP, so the client has no secret, and it allows
# no password flow, which would send the password itself. The e2e test signs in with SRP too.
resource "aws_cognito_user_pool_client" "uploaders" {
  name         = "${var.name}-uploaders"
  user_pool_id = aws_cognito_user_pool.uploaders.id
  explicit_auth_flows = [
    "ALLOW_USER_SRP_AUTH",
    "ALLOW_REFRESH_TOKEN_AUTH",
  ]
  prevent_user_existence_errors = "ENABLED"
}

# The uploader, if one is given, with a permanent password and no invitation message.
resource "aws_cognito_user" "uploader" {
  count          = var.uploader == null ? 0 : 1
  user_pool_id   = aws_cognito_user_pool.uploaders.id
  username       = var.uploader.username
  password       = var.uploader.password
  message_action = "SUPPRESS"
}

data "aws_iam_policy_document" "lambda_trust" {
  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "Service"
      identifiers = ["lambda.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "function" {
  for_each             = local.functions
  name                 = "${var.name}-${each.key}"
  path                 = var.iam_path
  permissions_boundary = var.permissions_boundary
  assume_role_policy   = data.aws_iam_policy_document.lambda_trust.json
}

# The log groups are created here rather than by Lambda, so destroy removes them.
resource "aws_cloudwatch_log_group" "function" {
  for_each          = local.functions
  name              = "/aws/lambda/${var.name}-${each.key}"
  retention_in_days = 1
}

data "aws_iam_policy_document" "logs" {
  for_each = local.functions
  statement {
    actions   = ["logs:CreateLogStream", "logs:PutLogEvents"]
    resources = ["${aws_cloudwatch_log_group.function[each.key].arn}:*"]
  }
}

resource "aws_iam_role_policy" "logs" {
  for_each = local.functions
  name     = "logs"
  role     = aws_iam_role.function[each.key].id
  policy   = data.aws_iam_policy_document.logs[each.key].json
}

# The originals bucket holds the photos as uploaded. It is private: browsers upload to it with
# the presigned POST forms the upload signer gives them.
resource "aws_s3_bucket" "originals" {
  bucket        = "${var.name}-originals"
  force_destroy = true
}

resource "aws_s3_bucket_public_access_block" "originals" {
  bucket                  = aws_s3_bucket.originals.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

# The upload page posts the forms from the website's origin, and only from there.
resource "aws_s3_bucket_cors_configuration" "originals" {
  bucket = aws_s3_bucket.originals.id
  cors_rule {
    allowed_methods = ["POST"]
    allowed_origins = ["https://${local.site_domain}"]
    allowed_headers = ["*"]
    max_age_seconds = 3600
  }
}

# The upload signer signs with its role's credentials, so the role must be allowed the uploads
# the forms make.
data "aws_iam_policy_document" "uploads_put" {
  statement {
    actions   = ["s3:PutObject"]
    resources = ["${aws_s3_bucket.originals.arn}/uploads/*"]
  }
}

resource "aws_iam_role_policy" "uploads_put" {
  name   = "put-originals"
  role   = aws_iam_role.function["uploads"].id
  policy = data.aws_iam_policy_document.uploads_put.json
}

resource "aws_lambda_function" "function" {
  for_each         = local.functions
  function_name    = "${var.name}-${each.key}"
  role             = aws_iam_role.function[each.key].arn
  runtime          = "nodejs24.x"
  architectures    = ["arm64"]
  handler          = each.value.bundle.handler
  filename         = each.value.bundle.zip_path
  source_code_hash = each.value.bundle.zip_sha256
  timeout          = each.value.timeout
  memory_size      = each.value.memory

  dynamic "environment" {
    for_each = length(each.value.variables) > 0 ? [each.value.variables] : []
    content {
      variables = environment.value
    }
  }

  logging_config {
    log_format = "Text"
    log_group  = aws_cloudwatch_log_group.function[each.key].name
  }

  depends_on = [aws_iam_role_policy.logs]
}

resource "aws_lambda_function_url" "function" {
  for_each           = local.public_functions
  function_name      = aws_lambda_function.function[each.key].function_name
  authorization_type = "NONE"

  # The website's pages call the functions from another origin. Anyone may read the API, but
  # only the upload page, on the website's origin, may ask the upload signer for a form, with the
  # uploader's ID token.
  cors {
    allow_origins = each.key == "uploads" ? ["https://${local.site_domain}"] : ["*"]
    allow_methods = ["GET", "POST"]
    allow_headers = ["authorization", "content-type"]
    max_age       = 3600
  }
}

# A public function URL needs both permissions: invoking the URL, and invoking the function
# through it. Recent AWS provider versions add both themselves when they create a URL with
# authorization_type NONE, as FunctionURLAllowPublicAccess and FunctionURLAllowInvokeAction,
# and leave them behind on destroy; older ones don't. So these use their own statement ids,
# and wait for the URL: two concurrent changes to a function's policy fail with a conflict.
resource "aws_lambda_permission" "url" {
  for_each               = local.public_functions
  statement_id           = "ArchFunctionURLPublicAccess"
  action                 = "lambda:InvokeFunctionUrl"
  function_name          = aws_lambda_function.function[each.key].function_name
  principal              = "*"
  function_url_auth_type = "NONE"

  depends_on = [aws_lambda_function_url.function]
}

resource "aws_lambda_permission" "invoke" {
  for_each                 = local.public_functions
  statement_id             = "ArchFunctionURLInvoke"
  action                   = "lambda:InvokeFunction"
  function_name            = aws_lambda_function.function[each.key].function_name
  principal                = "*"
  invoked_via_function_url = true

  # After the other permission too, for the same reason.
  depends_on = [aws_lambda_permission.url]
}

# The photo table holds a record of each photo, by photo_id.
resource "aws_dynamodb_table" "photos" {
  name         = "${var.name}-photos"
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "photo_id"

  attribute {
    name = "photo_id"
    type = "S"
  }
}

# The images bucket holds the web images the processor publishes of each original, under
# images/, and the site's pages, which the site's build syncs to the rest of the bucket. It stays
# private: visitors reach it through CloudFront.
resource "aws_s3_bucket" "images" {
  bucket        = "${var.name}-images"
  force_destroy = true
}

resource "aws_s3_bucket_public_access_block" "images" {
  bucket                  = aws_s3_bucket.images.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

# Only the site's distribution may read the bucket. A policy for a service principal,
# conditioned on the distribution, isn't public, so the public access block allows it.
data "aws_iam_policy_document" "images" {
  statement {
    actions   = ["s3:GetObject"]
    resources = ["${aws_s3_bucket.images.arn}/*"]
    principals {
      type        = "Service"
      identifiers = ["cloudfront.amazonaws.com"]
    }
    condition {
      test     = "StringEquals"
      variable = "AWS:SourceArn"
      values   = [aws_cloudfront_distribution.site.arn]
    }
  }
}

resource "aws_s3_bucket_policy" "images" {
  bucket     = aws_s3_bucket.images.id
  policy     = data.aws_iam_policy_document.images.json
  depends_on = [aws_s3_bucket_public_access_block.images]
}

# CloudFront signs its requests to the bucket (origin access control).
resource "aws_cloudfront_origin_access_control" "site" {
  name                              = "${var.name}-site"
  origin_access_control_origin_type = "s3"
  signing_behavior                  = "always"
  signing_protocol                  = "sigv4"
}

# Maps a page's path to its index.html: /birds/x/ and /birds/x (no dot in the last segment)
# become /birds/x/index.html.
resource "aws_cloudfront_function" "rewrite" {
  name    = "${var.name}-rewrite"
  runtime = "cloudfront-js-2.0"
  publish = true
  code    = <<-EOT
    function handler(event) {
      var request = event.request;
      if (request.uri.endsWith("/")) {
        request.uri += "index.html";
      } else if (!request.uri.split("/").pop().includes(".")) {
        request.uri += "/index.html";
      }
      return request;
    }
  EOT
}

# The site's distribution, on var.domain when it's set (domain.tf), or on CloudFront's default
# domain.
resource "aws_cloudfront_distribution" "site" {
  enabled             = true
  is_ipv6_enabled     = true
  comment             = "${var.name} site"
  default_root_object = "index.html"
  price_class         = "PriceClass_100"
  aliases             = local.custom_domain ? [var.domain] : []

  origin {
    origin_id                = "site"
    domain_name              = aws_s3_bucket.images.bucket_regional_domain_name
    origin_access_control_id = aws_cloudfront_origin_access_control.site.id
  }

  default_cache_behavior {
    target_origin_id       = "site"
    viewer_protocol_policy = "redirect-to-https"
    allowed_methods        = ["GET", "HEAD"]
    cached_methods         = ["GET", "HEAD"]
    compress               = true
    # The managed CachingOptimized policy. Each site build invalidates the cache.
    cache_policy_id = "658327ea-f89d-4fab-a63d-7e88639e58f6"

    function_association {
      event_type   = "viewer-request"
      function_arn = aws_cloudfront_function.rewrite.arn
    }
  }

  restrictions {
    geo_restriction {
      restriction_type = "none"
    }
  }

  viewer_certificate {
    cloudfront_default_certificate = !local.custom_domain
    acm_certificate_arn            = local.custom_domain ? aws_acm_certificate_validation.site[0].certificate_arn : null
    ssl_support_method             = local.custom_domain ? "sni-only" : null
    minimum_protocol_version       = local.custom_domain ? "TLSv1.2_2021" : "TLSv1"
  }
}

# The processor reads each original, publishes its images, writes its record and starts a
# rebuild of the site.
data "aws_iam_policy_document" "processor" {
  statement {
    actions   = ["dynamodb:PutItem"]
    resources = [aws_dynamodb_table.photos.arn]
  }
  statement {
    actions   = ["s3:GetObject"]
    resources = ["${aws_s3_bucket.originals.arn}/uploads/*"]
  }
  statement {
    actions   = ["s3:PutObject"]
    resources = ["${aws_s3_bucket.images.arn}/images/*"]
  }
  statement {
    actions   = ["codebuild:ListBuildsForProject", "codebuild:BatchGetBuilds", "codebuild:StartBuild"]
    resources = [aws_codebuild_project.site.arn]
  }
}

resource "aws_iam_role_policy" "processor" {
  name   = "process-originals"
  role   = aws_iam_role.function["processor"].id
  policy = data.aws_iam_policy_document.processor.json
}

# The originals bucket invokes the processor for each JPEG uploaded under uploads/.
resource "aws_lambda_permission" "originals" {
  statement_id   = "AllowOriginalsNotification"
  action         = "lambda:InvokeFunction"
  function_name  = aws_lambda_function.function["processor"].function_name
  principal      = "s3.amazonaws.com"
  source_arn     = aws_s3_bucket.originals.arn
  source_account = data.aws_caller_identity.current.account_id
}

data "aws_caller_identity" "current" {}

resource "aws_s3_bucket_notification" "originals" {
  bucket = aws_s3_bucket.originals.id

  dynamic "lambda_function" {
    for_each = toset([".jpg", ".jpeg", ".JPG", ".JPEG"])
    content {
      lambda_function_arn = aws_lambda_function.function["processor"].arn
      events              = ["s3:ObjectCreated:*"]
      filter_prefix       = "uploads/"
      filter_suffix       = lambda_function.value
    }
  }

  depends_on = [aws_lambda_permission.originals]
}

# The sources bucket holds the site's source, which the site's CodeBuild project builds.
resource "aws_s3_bucket" "sources" {
  bucket        = "${var.name}-sources"
  force_destroy = true
}

resource "aws_s3_bucket_public_access_block" "sources" {
  bucket                  = aws_s3_bucket.sources.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_object" "site_source" {
  bucket      = aws_s3_bucket.sources.id
  key         = "site/source.zip"
  source      = var.site_source.zip_path
  source_hash = var.site_source.zip_sha256
}

data "aws_iam_policy_document" "codebuild_trust" {
  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "Service"
      identifiers = ["codebuild.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "site" {
  name                 = "${var.name}-site"
  path                 = var.iam_path
  permissions_boundary = var.permissions_boundary
  assume_role_policy   = data.aws_iam_policy_document.codebuild_trust.json
}

# The log group is created here rather than by CodeBuild, so destroy removes it.
resource "aws_cloudwatch_log_group" "site" {
  name              = "/aws/codebuild/${var.name}-site"
  retention_in_days = 1
}

# The site's builds read its source, write their logs, read the photo table, sync the pages to
# the images bucket and invalidate the distribution's cache.
data "aws_iam_policy_document" "site" {
  statement {
    actions   = ["logs:CreateLogStream", "logs:PutLogEvents"]
    resources = ["${aws_cloudwatch_log_group.site.arn}:*"]
  }
  statement {
    actions   = ["s3:GetObject", "s3:GetObjectVersion"]
    resources = ["${aws_s3_bucket.sources.arn}/site/*"]
  }
  statement {
    actions   = ["s3:GetBucketAcl", "s3:GetBucketLocation"]
    resources = [aws_s3_bucket.sources.arn]
  }
  statement {
    actions   = ["dynamodb:Scan"]
    resources = [aws_dynamodb_table.photos.arn]
  }
  statement {
    actions   = ["s3:ListBucket"]
    resources = [aws_s3_bucket.images.arn]
  }
  statement {
    actions   = ["s3:GetObject", "s3:PutObject", "s3:DeleteObject"]
    resources = ["${aws_s3_bucket.images.arn}/*"]
  }
  statement {
    actions   = ["cloudfront:CreateInvalidation"]
    resources = [aws_cloudfront_distribution.site.arn]
  }
}

resource "aws_iam_role_policy" "site" {
  name   = "build-site"
  role   = aws_iam_role.site.id
  policy = data.aws_iam_policy_document.site.json
}

# The site's CodeBuild project builds the site from its source. It runs one build at a time, so
# when several processors wait to start a follow-up build, the limit refuses all but one.
resource "aws_codebuild_project" "site" {
  name                   = local.site_project
  service_role           = aws_iam_role.site.arn
  build_timeout          = 10
  concurrent_build_limit = 1

  source {
    type     = "S3"
    location = "${aws_s3_object.site_source.bucket}/${aws_s3_object.site_source.key}"
  }

  artifacts {
    type = "NO_ARTIFACTS"
  }

  environment {
    compute_type = "BUILD_GENERAL1_SMALL"
    image        = "aws/codebuild/standard:8.0"
    type         = "LINUX_CONTAINER"

    # The variables the Catalog program's and the upload page's adapters read, named by their
    # environment outputs. The upload page signs its forms through the upload signer's URL, which
    # local.settings can't hold: the upload signer's own environment reads the settings.
    dynamic "environment_variable" {
      for_each = var.site_source.environment
      content {
        name  = environment_variable.value
        value = merge(local.settings, { signer_url = aws_lambda_function_url.function["uploads"].function_url })[environment_variable.key]
      }
    }

    # The site's address, which its sitemap and structured data link to.
    environment_variable {
      name  = "SITE_URL"
      value = "https://${local.site_domain}"
    }

    # Where the buildspec publishes the site.
    environment_variable {
      name  = "SITE_BUCKET"
      value = aws_s3_bucket.images.bucket
    }
    environment_variable {
      name  = "SITE_DISTRIBUTION_ID"
      value = aws_cloudfront_distribution.site.id
    }
  }

  logs_config {
    cloudwatch_logs {
      group_name = aws_cloudwatch_log_group.site.name
    }
  }

  depends_on = [aws_iam_role_policy.site]
}

data "aws_region" "current" {}

# Builds the site once its project exists, and again whenever its source or project changes, so
# the site and its upload page are published before the first photo, and a change to the
# generated code is published without waiting for the next photo. The AWS provider can't start a
# build, so start-site-build.sh does with the AWS CLI. It waits until the build gets past
# provisioning, not for the build itself. A new project's role can be too new for CodeBuild,
# because IAM hasn't propagated its policy yet; the build then fails while queued with
# ACCESS_DENIED, and the script starts another, backing off, for up to three minutes. The project
# runs one build at a time, so a photo recorded while this build runs doesn't start another: it
# is published with the next one.
resource "terraform_data" "site_build" {
  triggers_replace = [aws_s3_object.site_source.source_hash, aws_codebuild_project.site.arn]

  provisioner "local-exec" {
    command = "bash ${path.module}/start-site-build.sh"
    environment = {
      PROJECT = aws_codebuild_project.site.name
      REGION  = data.aws_region.current.region
    }
  }
}
