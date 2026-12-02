variable "target_path" {
  type        = string
  description = "Path to the target repository checkout that arch generates code into."
}

variable "language" {
  type        = string
  description = "Target language, 'go' or 'typescript'."
  default     = "go"
}
