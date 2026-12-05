# Copyright matttrach 2026

variable "region" {
  type        = string
  description = "Region the e2e workflow deploys to. us-east-1 is always allowed too, for ACM certificates used by CloudFront."
  default     = "us-west-2"
}

variable "hosted_zone_name" {
  type        = string
  description = "Name of the existing public Route53 hosted zone in the test account, e.g. 'example.com'."
}

variable "e2e_domain" {
  type        = string
  description = "Domain the e2e runs may create records under, e.g. 'e2e.example.com'. Each run uses '<run-id>.<e2e_domain>'. It must be the hosted zone itself or a subdomain of it."

  validation {
    condition     = var.e2e_domain == var.hosted_zone_name || endswith(var.e2e_domain, ".${var.hosted_zone_name}")
    error_message = "e2e_domain must be hosted_zone_name or a subdomain of it."
  }
  validation {
    condition     = var.e2e_domain == lower(trimsuffix(var.e2e_domain, "."))
    error_message = "e2e_domain must be lowercase, without a trailing dot (Route53 compares normalized names)."
  }
}

variable "budget_email" {
  type        = string
  description = "Email address that receives the AWS Budgets alerts."
}

variable "monthly_budget_usd" {
  type        = number
  description = "Monthly budget for the costs of resources tagged arch-e2e=true, in USD."
  default     = 25
}

variable "github_repository" {
  type        = string
  description = "GitHub repository, as 'owner/name', whose e2e environments may assume the role."
  default     = "matttrach/terraform-provider-arch"
}

variable "github_subject_prefix" {
  type        = string
  description = "Prefix of the sub claim of github_repository's OIDC tokens, before ':environment:<name>'. Repositories with immutable subject claims (the default for new repositories) use 'repo:<owner>@<owner id>/<name>@<repository id>', which keeps working after a rename and can't be reused by another repository with the same name; others use 'repo:<owner>/<name>'. Get it with: gh api repos/<owner>/<name>/actions/oidc/customization/sub --jq .sub_claim_prefix"
  default     = "repo:matttrach@6484852/terraform-provider-arch@1478231342"

  validation {
    condition     = can(regex("^repo:[^:]+/[^:]+$", var.github_subject_prefix))
    error_message = "github_subject_prefix must look like 'repo:<owner>/<name>' or 'repo:<owner>@<id>/<name>@<id>'."
  }
}

variable "create_oidc_provider" {
  type        = bool
  description = "Whether to create the GitHub OIDC identity provider. Set to false if the account already has one for token.actions.githubusercontent.com (there can only be one per URL)."
  default     = true
}

variable "max_session_duration" {
  type        = number
  description = "Maximum session duration of the role, in seconds. The workflow requests 3 hours, so the destroy and sweep steps still have credentials after a slow test."
  default     = 10800
}

variable "block_public_s3" {
  type        = bool
  description = "Whether to turn on S3 Block Public Access for the whole account, which affects every bucket in it. The bird app only serves through CloudFront OAC, so it doesn't need public buckets."
  default     = true
}
