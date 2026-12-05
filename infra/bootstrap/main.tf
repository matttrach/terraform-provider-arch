# Copyright matttrach 2026

# One-time bootstrap of the e2e AWS account. See docs/e2e-bootstrap.md.
# Run it once, by hand, with administrator credentials for the test account.
# It is not run by CI, and its resources are never touched by the e2e sweeper.

provider "aws" {
  region = var.region
  default_tags {
    tags = {
      "arch-e2e-bootstrap" = "true"
    }
  }
}

data "aws_caller_identity" "current" {}

data "aws_route53_zone" "e2e" {
  name         = var.hosted_zone_name
  private_zone = false
}

locals {
  account_id = data.aws_caller_identity.current.account_id
  oidc_provider_arn = (var.create_oidc_provider ?
    aws_iam_openid_connect_provider.github[0].arn :
    data.aws_iam_openid_connect_provider.github[0].arn
  )
}

# GitHub's OIDC issuer. AWS trusts it through its own root CA library, so no thumbprint is needed.
resource "aws_iam_openid_connect_provider" "github" {
  count          = var.create_oidc_provider ? 1 : 0
  url            = "https://token.actions.githubusercontent.com"
  client_id_list = ["sts.amazonaws.com"]
}

data "aws_iam_openid_connect_provider" "github" {
  count = var.create_oidc_provider ? 0 : 1
  url   = "https://token.actions.githubusercontent.com"
}

# The permissions boundary is also the role's only identity policy, so the role can do exactly
# what the boundary allows. Roles the e2e run creates must carry the same boundary.
resource "aws_iam_policy" "boundary" {
  name        = "arch-e2e-boundary"
  path        = "/arch-e2e-ci/"
  description = "Permissions boundary for the arch e2e CI role and every role it creates."
  policy = templatefile("${path.module}/policies/boundary.json.tftpl", {
    account_id     = local.account_id
    region         = var.region
    hosted_zone_id = data.aws_route53_zone.e2e.zone_id
    domain         = var.e2e_domain
  })
}

resource "aws_iam_role" "github" {
  name                 = "arch-e2e-github"
  path                 = "/arch-e2e-ci/"
  description          = "Assumed by the e2e workflow of ${var.github_repository} through GitHub OIDC."
  max_session_duration = var.max_session_duration
  permissions_boundary = aws_iam_policy.boundary.arn
  assume_role_policy = templatefile("${path.module}/policies/trust.json.tftpl", {
    oidc_provider_arn = local.oidc_provider_arn
    subject_prefix    = var.github_subject_prefix
  })
}

resource "aws_iam_role_policy_attachment" "github" {
  role       = aws_iam_role.github.name
  policy_arn = aws_iam_policy.boundary.arn
}

# Alerts only: AWS Budgets doesn't stop spending. The sweeper and the always-run destroy do that.
# The budget counts only costs tagged arch-e2e=true, so other resources in the account don't
# trigger it. That needs the arch-e2e cost allocation tag activated in Billing (see
# docs/e2e-bootstrap.md); until then the budget reports no costs.
resource "aws_budgets_budget" "e2e" {
  name         = "arch-e2e-monthly"
  budget_type  = "COST"
  limit_amount = tostring(var.monthly_budget_usd)
  limit_unit   = "USD"
  time_unit    = "MONTHLY"

  cost_filter {
    name   = "TagKeyValue"
    values = ["user:arch-e2e$true"]
  }

  dynamic "notification" {
    for_each = [
      { threshold = 50, type = "ACTUAL" },
      { threshold = 100, type = "ACTUAL" },
      { threshold = 100, type = "FORECASTED" },
    ]
    content {
      comparison_operator        = "GREATER_THAN"
      threshold                  = notification.value.threshold
      threshold_type             = "PERCENTAGE"
      notification_type          = notification.value.type
      subscriber_email_addresses = [var.budget_email]
    }
  }
}

resource "aws_s3_account_public_access_block" "this" {
  count                   = var.block_public_s3 ? 1 : 0
  block_public_acls       = true
  ignore_public_acls      = true
  block_public_policy     = true
  restrict_public_buckets = true
}
