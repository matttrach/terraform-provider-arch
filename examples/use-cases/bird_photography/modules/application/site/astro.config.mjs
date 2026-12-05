// The site is static, served from S3 through CloudFront. Each page is a directory with an
// index.html, and a CloudFront function maps /birds/x/ to /birds/x/index.html.
import { defineConfig } from "astro/config";

export default defineConfig({
  output: "static",
  trailingSlash: "always",
  build: { format: "directory" },
});
