terraform {
  required_version = ">= 1.16.0"
  required_providers {
    aws = {
      source = "hashicorp/aws"
      # 6.28.0 added invoked_via_function_url, which a public function URL needs.
      version = ">= 6.28.0"
      # CloudFront only accepts certificates from us-east-1.
      configuration_aliases = [aws.us_east_1]
    }
  }
}
