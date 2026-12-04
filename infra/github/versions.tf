# Copyright matttrach 2026

terraform {
  required_version = ">= 1.7"
  required_providers {
    github = {
      source  = "integrations/github"
      version = "~> 6.13"
    }
  }
}

# Authenticates with GITHUB_TOKEN, or with the GitHub CLI's login when GITHUB_TOKEN is unset.
# The token needs admin access to the repository.
provider "github" {
  owner = var.owner
}
