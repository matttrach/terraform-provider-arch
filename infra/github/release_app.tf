# Copyright matttrach 2026

# The release App itself can't be managed here: GitHub only creates Apps through the manifest
# flow in a browser (scripts/create-release-app.mjs). This file hands the existing App's
# credentials to the release workflow.
#
# The App's installation on the repository isn't managed here either. The script's browser
# flow installs it on this repository, and github_app_installation_repository can't read an
# installation back with a personal access token or the GitHub CLI's login: GitHub only lists
# an installation's repositories to a user access token of a GitHub App.

locals {
  # The Actions variable the release workflow reads, next to the e2e variables.
  release_app_variables = var.release_app == null ? {} : tomap({
    RELEASE_APP_CLIENT_ID = var.release_app.client_id
  })
}

# The App's private key, which the release workflow turns into short-lived installation tokens.
# Only the encrypted value goes through Terraform.
resource "github_actions_secret" "release_app_private_key" {
  count = var.release_app == null ? 0 : 1

  repository      = var.repository
  secret_name     = "RELEASE_APP_PRIVATE_KEY"
  value_encrypted = var.release_app.private_key_encrypted
  key_id          = var.release_app.private_key_key_id

  depends_on = [module.repository]
}

# The same key as a Dependabot secret. Workflows that Dependabot starts get Dependabot secrets
# instead of Actions secrets, so this is what lets the auto-merge workflow turn on auto-merge for
# Dependabot's pull requests. Dependabot secrets have their own public key, so the value is
# encrypted separately.
resource "github_dependabot_secret" "release_app_private_key" {
  count = try(var.release_app.dependabot_private_key_encrypted, null) == null ? 0 : 1

  repository      = var.repository
  secret_name     = "RELEASE_APP_PRIVATE_KEY"
  value_encrypted = var.release_app.dependabot_private_key_encrypted
  key_id          = var.release_app.dependabot_private_key_key_id

  depends_on = [module.repository]
}
