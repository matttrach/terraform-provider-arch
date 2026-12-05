# Copyright matttrach 2026

variable "name" {
  type        = string
  description = "Name of the repository, without the owner."
}

variable "description" {
  type        = string
  description = "Short description shown on the repository page."
  default     = null
}

variable "homepage_url" {
  type        = string
  description = "Website shown on the repository page."
  default     = null
}

variable "topics" {
  type        = list(string)
  description = "Repository topics."
  default     = []
}

variable "visibility" {
  type        = string
  description = "Either public or private."
  default     = "public"
  validation {
    condition     = contains(["public", "private"], var.visibility)
    error_message = "visibility must be public or private."
  }
}

variable "environments" {
  type = map(object({
    reviewers     = optional(list(number), [])
    branches      = optional(list(string), [])
    tags          = optional(list(string), [])
    wait_timer    = optional(number, 0)
    admins_bypass = optional(bool, false)
  }))
  description = <<-EOT
    Deployment environments, keyed by name.
    reviewers: numeric GitHub user ids that must approve a deployment.
    branches, tags: the only refs allowed to deploy (patterns like v*). When both are empty, any ref may deploy.
    admins_bypass: whether repository admins may skip the protection rules.
  EOT
  default     = {}
}

variable "actions_variables" {
  type        = map(string)
  description = "GitHub Actions repository variables, keyed by name. Workflows read them as vars.NAME."
  default     = {}
}

variable "required_checks" {
  type        = list(string)
  description = "Names of the GitHub Actions checks a pull request to the default branch must pass before it merges."
  default     = []
}
