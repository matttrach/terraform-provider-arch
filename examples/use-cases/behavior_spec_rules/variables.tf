variable "target_path" {
  type        = string
  description = "Path to the target repository checkout that arch generates code into."
}

variable "language" {
  type        = string
  description = "Target language, 'go' or 'typescript'."
  default     = "go"
}

variable "rules" {
  type        = list(string)
  description = "CEL rules the security policy must satisfy."
  default = [
    "!tenant_scoped || audit_log",
    "authentication != \"none\"",
    "\"refund_agent\" in required_roles",
    "rate_limit_rps > 0 && rate_limit_rps <= 100",
  ]
}
