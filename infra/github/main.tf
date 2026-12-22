# Copyright matttrach 2026

# The e2e AWS bootstrap (infra/bootstrap) publishes the values the workflow needs as its
# github_variables output. Reading its state needs AWS credentials that can read the bucket.
data "terraform_remote_state" "bootstrap" {
  backend = "s3"
  config = {
    bucket = var.bootstrap_state.bucket
    key    = var.bootstrap_state.key
    region = var.bootstrap_state.region
  }
}

locals {
  # The variables the e2e workflow (.github/workflows/e2e.yml) reads.
  e2e_variable_names = [
    "AWS_E2E_ROLE_ARN",
    "AWS_E2E_REGION",
    "AWS_E2E_PERMISSIONS_BOUNDARY_ARN",
    "E2E_HOSTED_ZONE_NAME",
    "E2E_DOMAIN",
  ]
  e2e_variables = {
    for name in local.e2e_variable_names :
    name => data.terraform_remote_state.bootstrap.outputs.github_variables[name]
  }
}

data "github_user" "e2e_reviewer" {
  for_each = toset(var.e2e_reviewers)
  username = each.value
}

module "repository" {
  source = "./modules/repository"

  name = var.repository

  # The Tests workflow's CI job, which passes only when all of its jobs did. The Auto-merge
  # workflow turns auto-merge on, so pull requests merge once it passes.
  required_checks = ["CI"]

  environments = {
    # Manual runs. The AWS role trusts only this environment and e2e-nightly, so
    # the ref restriction and the approval here are what keep other branches out of AWS.
    "e2e" = {
      reviewers = [for u in data.github_user.e2e_reviewer : tonumber(u.id)]
      branches  = ["main"]
      tags      = ["v*"]
    }
    # Unattended runs: the schedule every other night, and the release workflow's run of each release
    # pull request update, which merges the pull request when it passes. Nobody approves
    # those, so there are no reviewers; only main can deploy.
    "e2e-nightly" = {
      branches = ["main"]
    }
  }

  actions_variables = merge(local.e2e_variables, local.release_app_variables)
}
