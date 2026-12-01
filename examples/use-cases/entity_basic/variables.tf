variable "target_path" {
  type        = string
  description = "Path to the target repository checkout that arch generates code into."
}

variable "language" {
  type        = string
  description = "Target language, 'go' or 'typescript'."
  default     = "go"
}

variable "extra_entities" {
  type        = set(string)
  description = "More entities to add to the billing domain alongside User."
  default     = []
}
