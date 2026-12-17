provider "arch" {
  target_path = var.target_path
  language    = "typescript"
}

resource "arch_project" "this" {
  module  = "site"
  install = var.install
}

# Rebuilds a static site. The aws_codebuild_trigger kind implements Start, so the port declares it
# with the kind's signature.
resource "arch_port" "site_builder" {
  name   = "SiteBuilder"
  domain = "site"
  methods = [
    {
      name    = "Start"
      returns = "map(string)"
    },
  ]
  depends_on = [arch_project.this]
}

# With a kind, the adapter starts a CodeBuild build with signed requests, unless one of the
# project's newest builds is in progress and hasn't reached the BUILD phase, where the site's
# buildspec reads the data. It waits up to 300 seconds for a build at or past BUILD to end, then
# starts another, and adapters/SiteBuild.spec.ts tests it offline. Without a kind
# (with_kind = false), it only extends UnimplementedSiteBuilder and its spec is removed.
resource "arch_adapter" "site_build" {
  name   = "SiteBuild"
  domain = arch_port.site_builder.domain
  port   = arch_port.site_builder.name
  type   = "codebuild"
  kind   = var.with_kind ? "aws_codebuild_trigger" : null
  config = var.with_kind ? {
    check_builds = "3"
    read_phase   = "BUILD"
    wait_seconds = "300"
  } : null
}
