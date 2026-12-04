# Copyright matttrach 2026

# The repository and its ruleset existed before this configuration. These blocks adopt them on
# the first apply and do nothing afterwards. Find a ruleset id with:
#   gh api repos/matttrach/terraform-provider-arch/rulesets --jq '.[] | [.id, .name]'

import {
  to = module.repository.github_repository.this
  id = var.repository
}

import {
  to = module.repository.github_repository_ruleset.default_branch
  id = "${var.repository}:28494156"
}
