# Copyright matttrach 2026

variable "owner" {
  type        = string
  description = "User or organization that owns the repository."
  default     = "matttrach"
}

variable "repository" {
  type        = string
  description = "Name of the repository."
  default     = "terraform-provider-arch"
}

variable "bootstrap_state" {
  type = object({
    bucket = string
    key    = string
    region = string
  })
  description = <<-EOT
    S3 location of the e2e AWS bootstrap's state (infra/bootstrap/backend.tf). Its
    github_variables output becomes the Actions variables.
  EOT
  default = {
    bucket = "arch-provider-870"
    key    = "bootstrap.tfstate"
    region = "us-east-1"
  }
}

variable "e2e_reviewers" {
  type        = list(string)
  description = "GitHub usernames that must approve runs in the e2e environment."
  default     = ["matttrach"]
}

variable "release_app" {
  type = object({
    client_id             = string
    installation_id       = number
    private_key_encrypted = string
    private_key_key_id    = string

    dependabot_private_key_encrypted = optional(string)
    dependabot_private_key_key_id    = optional(string)
  })
  description = <<-EOT
    The GitHub App the release workflow uses to open and merge the release pull request
    (RELEASING.md). scripts/create-release-app.mjs creates it and writes this variable to
    release_app.auto.tfvars.json. private_key_encrypted is the App's private key encrypted with
    the repository's Actions public key (key id private_key_key_id), so the state never holds it
    in plain text. Leave it null to manage no App; the release workflow then uses the
    GITHUB_TOKEN and leaves the release pull request for a person to merge.

    dependabot_private_key_encrypted is the same key encrypted with the repository's Dependabot
    public key (key id dependabot_private_key_key_id). Workflows that Dependabot starts only get
    Dependabot secrets, so without it the auto-merge workflow can't turn on auto-merge for
    Dependabot's pull requests. scripts/encrypt-release-app-key.mjs writes both pairs.
  EOT
  default     = null

  validation {
    # try: with no App, the attributes can't be read, and there's nothing to check.
    condition = try(
      (var.release_app.dependabot_private_key_encrypted == null) == (var.release_app.dependabot_private_key_key_id == null),
      true,
    )
    error_message = "Set both dependabot_private_key_encrypted and dependabot_private_key_key_id, or neither."
  }
}
