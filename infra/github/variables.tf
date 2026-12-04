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
