# Copyright matttrach 2026

locals {
  # One entry per allowed ref of each environment, keyed "<environment>/<branch|tag>/<pattern>".
  deployment_policies = merge([
    for env, cfg in var.environments : merge(
      { for b in cfg.branches : "${env}/branch/${b}" => { environment = env, branch = b, tag = null } },
      { for t in cfg.tags : "${env}/tag/${t}" => { environment = env, branch = null, tag = t } },
    )
  ]...)
}

resource "github_repository" "this" {
  name         = var.name
  description  = var.description
  homepage_url = var.homepage_url
  topics       = var.topics
  visibility   = var.visibility

  has_issues      = false
  has_projects    = false
  has_wiki        = false
  has_discussions = false
  is_template     = false

  # Squash merges only, titled and described by the pull request.
  allow_merge_commit          = false
  allow_rebase_merge          = false
  allow_squash_merge          = true
  squash_merge_commit_title   = "PR_TITLE"
  squash_merge_commit_message = "PR_BODY"
  allow_auto_merge            = true
  allow_update_branch         = true
  delete_branch_on_merge      = true
  web_commit_signoff_required = true

  security_and_analysis {
    secret_scanning {
      status = "enabled"
    }
    secret_scanning_push_protection {
      status = "enabled"
    }
  }

  # The repository already exists and is imported. Never delete it from here: a destroy
  # (after removing prevent_destroy) archives it instead.
  archive_on_destroy = true
  lifecycle {
    prevent_destroy = true
    # The template the repository was created from. It only matters at creation.
    ignore_changes = [template]
  }
}

# Protects the default branch: no deletion or force push, linear history, signed commits, and
# changes only through pull requests merged by squash. No approvals are required, so the only
# maintainer can merge their own pull requests. With required_checks, a pull request merges
# only after those checks pass, which is what auto-merge waits for.
resource "github_repository_ruleset" "default_branch" {
  name        = "protect-main"
  repository  = github_repository.this.name
  target      = "branch"
  enforcement = "active"

  conditions {
    ref_name {
      include = ["~DEFAULT_BRANCH"]
      exclude = []
    }
  }

  rules {
    deletion                = true
    non_fast_forward        = true
    required_linear_history = true
    required_signatures     = true

    pull_request {
      required_approving_review_count   = 0
      dismiss_stale_reviews_on_push     = false
      require_code_owner_review         = false
      require_last_push_approval        = false
      required_review_thread_resolution = false
      allowed_merge_methods             = ["squash"]
    }

    dynamic "required_status_checks" {
      for_each = length(var.required_checks) > 0 ? [true] : []
      content {
        # The pull request's head only needs to pass; it needn't be up to date with the
        # default branch, so merges don't wait on branch updates.
        strict_required_status_checks_policy = false
        dynamic "required_check" {
          for_each = var.required_checks
          content {
            context = required_check.value
            # GitHub Actions, so no other app or commit status can stand in for the check.
            integration_id = 15368
          }
        }
      }
    }
  }
}

resource "github_actions_repository_permissions" "this" {
  repository      = github_repository.this.name
  enabled         = true
  allowed_actions = "all"
}

# The default GITHUB_TOKEN is read-only. Workflows that need more ask for it in their
# permissions block. Workflows may create pull requests, which release-please needs for its
# release pull request; with no required approvals, approving them grants nothing more.
resource "github_workflow_repository_permissions" "this" {
  repository                       = github_repository.this.name
  default_workflow_permissions     = "read"
  can_approve_pull_request_reviews = true
}

resource "github_repository_environment" "this" {
  for_each = var.environments

  repository          = github_repository.this.name
  environment         = each.key
  wait_timer          = each.value.wait_timer
  can_admins_bypass   = each.value.admins_bypass
  prevent_self_review = false

  dynamic "reviewers" {
    for_each = length(each.value.reviewers) > 0 ? [each.value.reviewers] : []
    content {
      users = reviewers.value
    }
  }

  dynamic "deployment_branch_policy" {
    for_each = length(each.value.branches) + length(each.value.tags) > 0 ? [true] : []
    content {
      protected_branches     = false
      custom_branch_policies = true
    }
  }
}

resource "github_repository_environment_deployment_policy" "this" {
  for_each = local.deployment_policies

  repository     = github_repository.this.name
  environment    = github_repository_environment.this[each.value.environment].environment
  branch_pattern = each.value.branch
  tag_pattern    = each.value.tag
}

resource "github_actions_variable" "this" {
  for_each = var.actions_variables

  repository    = github_repository.this.name
  variable_name = each.key
  value         = each.value
}
