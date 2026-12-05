# The site's custom domain. With var.domain set, the distribution serves the site on it with an
# ACM certificate validated through DNS; without it, the site stays on CloudFront's default domain.

locals {
  custom_domain = var.domain != null
  # The domain the site is served on, which its URL, sitemap and structured data use.
  site_domain = local.custom_domain ? var.domain : aws_cloudfront_distribution.site.domain_name
}

data "aws_route53_zone" "site" {
  count        = local.custom_domain ? 1 : 0
  name         = var.hosted_zone_name
  private_zone = false
}

# CloudFront only accepts certificates from us-east-1.
resource "aws_acm_certificate" "site" {
  count             = local.custom_domain ? 1 : 0
  provider          = aws.us_east_1
  domain_name       = var.domain
  validation_method = "DNS"

  lifecycle {
    create_before_destroy = true
  }
}

# The records ACM checks to validate the certificate. The domain names are known at plan time,
# so they key the records.
resource "aws_route53_record" "site_validation" {
  for_each = {
    for option in flatten(aws_acm_certificate.site[*].domain_validation_options) : option.domain_name => {
      name   = option.resource_record_name
      type   = option.resource_record_type
      record = option.resource_record_value
    }
  }
  zone_id         = data.aws_route53_zone.site[0].zone_id
  name            = each.value.name
  type            = each.value.type
  records         = [each.value.record]
  ttl             = 60
  allow_overwrite = true
}

# Waits until ACM has issued the certificate, so the distribution can use it.
resource "aws_acm_certificate_validation" "site" {
  count                   = local.custom_domain ? 1 : 0
  provider                = aws.us_east_1
  certificate_arn         = aws_acm_certificate.site[0].arn
  validation_record_fqdns = [for record in aws_route53_record.site_validation : record.fqdn]
}

# The domain's addresses, aliases of the distribution's.
resource "aws_route53_record" "site" {
  for_each = local.custom_domain ? toset(["A", "AAAA"]) : toset([])
  zone_id  = data.aws_route53_zone.site[0].zone_id
  name     = var.domain
  type     = each.key

  alias {
    name                   = aws_cloudfront_distribution.site.domain_name
    zone_id                = aws_cloudfront_distribution.site.hosted_zone_id
    evaluate_target_health = false
  }
}
