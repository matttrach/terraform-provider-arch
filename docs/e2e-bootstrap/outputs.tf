# Copyright matttrach 2026

output "role_arn" {
  description = "Value for the AWS_E2E_ROLE_ARN GitHub variable."
  value       = aws_iam_role.github.arn
}

output "permissions_boundary_arn" {
  description = "Value for the AWS_E2E_PERMISSIONS_BOUNDARY_ARN GitHub variable."
  value       = aws_iam_policy.boundary.arn
}

output "hosted_zone_id" {
  description = "ID of the e2e hosted zone, for reference."
  value       = data.aws_route53_zone.e2e.zone_id
}

output "github_variables" {
  description = "Repository variables the e2e workflow reads. Set them with the 'gh variable set' commands in docs/e2e-bootstrap.md."
  value = {
    AWS_E2E_ROLE_ARN                 = aws_iam_role.github.arn
    AWS_E2E_REGION                   = var.region
    AWS_E2E_PERMISSIONS_BOUNDARY_ARN = aws_iam_policy.boundary.arn
    E2E_HOSTED_ZONE_NAME             = var.hosted_zone_name
    E2E_DOMAIN                       = var.e2e_domain
  }
}
