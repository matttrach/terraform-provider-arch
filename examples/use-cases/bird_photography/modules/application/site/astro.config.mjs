// The site is static, served from S3 through CloudFront. Each page is a directory with an
// index.html, and a CloudFront function maps /birds/x/ to /birds/x/index.html.
import { defineConfig } from "astro/config";

export default defineConfig({
  // The site's absolute URL, for the sitemap and structured data. The build's environment sets
  // SITE_URL to the distribution's address.
  site: process.env.SITE_URL ?? "http://localhost:4321",
  output: "static",
  trailingSlash: "always",
  build: { format: "directory" },
});
