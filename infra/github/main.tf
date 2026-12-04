# Copyright matttrach 2026

locals {
  bootstrap = jsondecode(file(var.bootstrap_output_path))

  # The variables the e2e workflow (.github/workflows/e2e.yml) reads.
  e2e_variable_names = [
    "AWS_E2E_ROLE_ARN",
    "AWS_E2E_REGION",
    "AWS_E2E_PERMISSIONS_BOUNDARY_ARN",
    "E2E_HOSTED_ZONE_NAME",
    "E2E_DOMAIN",
  ]
  e2e_variables = {
    for name in local.e2e_variable_names : name => local.bootstrap.github_variables.value[name]
  }
}

data "github_user" "e2e_reviewer" {
  for_each = toset(var.e2e_reviewers)
  username = each.value
}

module "repository" {
  source = "./modules/repository"

  name = var.repository

  environments = {
    # Manual and release runs. The AWS role trusts only this environment and e2e-nightly, so
    # the ref restriction and the approval here are what keep other branches out of AWS.
    "e2e" = {
      reviewers = [for u in data.github_user.e2e_reviewer : tonumber(u.id)]
      branches  = ["main"]
      tags      = ["v*"]
    }
    # The nightly schedule. Nobody approves a 07:17 UTC run, so there are no reviewers.
    "e2e-nightly" = {
      branches = ["main"]
    }
  }

  actions_variables = local.e2e_variables
}
