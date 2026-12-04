provider "arch" {
  target_path = var.target_path
  language    = "typescript"
}

resource "arch_project" "this" {
  module  = "uploads"
  install = var.install
}

# Signs browser uploads to S3. The aws_s3_presign kind implements PostUrl and PresignPost, so the
# port declares both with the kind's signatures.
resource "arch_port" "upload_signer" {
  name   = "UploadSigner"
  domain = "uploads"
  methods = [
    {
      name    = "PostUrl"
      returns = "string"
    },
    {
      name    = "PresignPost"
      params  = [{ name = "file_name", type = "string" }, { name = "content_type", type = "string" }]
      returns = "map(string)"
    },
  ]
  depends_on = [arch_project.this]
}

# With a kind, the adapter signs presigned POST policies with node:crypto, and
# adapters/OriginalsUpload.spec.ts tests it offline. Without one (with_kind = false), it only
# extends UnimplementedUploadSigner and its spec is removed.
resource "arch_adapter" "originals_upload" {
  name   = "OriginalsUpload"
  domain = arch_port.upload_signer.domain
  port   = arch_port.upload_signer.name
  type   = "s3"
  kind   = var.with_kind ? "aws_s3_presign" : null
  config = var.with_kind ? {
    content_types   = "image/jpeg"
    max_bytes       = "26214400"
    expires_seconds = "300"
    key_prefix      = "uploads/"
  } : null
}
