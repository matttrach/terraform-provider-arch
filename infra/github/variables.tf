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

variable "bootstrap_output_path" {
  type        = string
  description = <<-EOT
    Path to the output of `terraform output -json` from the e2e AWS bootstrap
    (docs/e2e-bootstrap/). Its github_variables output becomes the Actions variables. Relative
    paths are relative to this directory.
  EOT
  default     = "../../bootstrap-output.json"
}

variable "e2e_reviewers" {
  type        = list(string)
  description = "GitHub usernames that must approve runs in the e2e environment."
  default     = ["matttrach"]
}
