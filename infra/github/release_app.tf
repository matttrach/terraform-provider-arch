# Copyright matttrach 2026

# The release App itself can't be managed here: GitHub only creates Apps through the manifest
# flow in a browser (scripts/create-release-app.mjs). This file gives the existing App access to
# the repository and hands its credentials to the release workflow.

locals {
  # The Actions variable the release workflow reads, next to the e2e variables.
  release_app_variables = var.release_app == null ? {} : tomap({
    RELEASE_APP_CLIENT_ID = var.release_app.client_id
  })
}

# Keeps the App installed on this repository. Install it on selected repositories only: with
# "All repositories" there is no list to add the repository to.
resource "github_app_installation_repository" "release_app" {
  count = var.release_app == null ? 0 : 1

  installation_id = tostring(var.release_app.installation_id)
  repository      = var.repository

  depends_on = [module.repository]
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
