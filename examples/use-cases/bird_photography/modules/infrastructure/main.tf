locals {
  # Each Lambda function, by key: its bundle, and the variables its environment sets.
  functions = {
    api = {
      bundle    = var.api
      variables = {}
    }
    uploads = {
      bundle = var.uploads
      # The upload signer's adapter names the variables it reads by key; the infrastructure
      # gives each one its value.
      variables = { for key, name in var.uploads.environment : name => local.settings[key] }
    }
  }
  settings = {
    bucket = aws_s3_bucket.originals.bucket
  }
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

# Browsers post the forms from the website's pages, on another origin.
resource "aws_s3_bucket_cors_configuration" "originals" {
  bucket = aws_s3_bucket.originals.id
  cors_rule {
    allowed_methods = ["POST"]
    allowed_origins = ["*"]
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
  timeout          = 10
  memory_size      = 256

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
  for_each           = local.functions
  function_name      = aws_lambda_function.function[each.key].function_name
  authorization_type = "NONE"

  # The website's pages call the functions from another origin.
  cors {
    allow_origins = ["*"]
    allow_methods = ["GET", "POST"]
    allow_headers = ["content-type"]
    max_age       = 3600
  }
}

# A public function URL needs both permissions: invoking the URL, and invoking the function
# through it.
resource "aws_lambda_permission" "url" {
  for_each               = local.functions
  statement_id           = "FunctionURLAllowPublicAccess"
  action                 = "lambda:InvokeFunctionUrl"
  function_name          = aws_lambda_function.function[each.key].function_name
  principal              = "*"
  function_url_auth_type = "NONE"
}

resource "aws_lambda_permission" "invoke" {
  for_each                 = local.functions
  statement_id             = "FunctionURLAllowInvokeAction"
  action                   = "lambda:InvokeFunction"
  function_name            = aws_lambda_function.function[each.key].function_name
  principal                = "*"
  invoked_via_function_url = true
}
