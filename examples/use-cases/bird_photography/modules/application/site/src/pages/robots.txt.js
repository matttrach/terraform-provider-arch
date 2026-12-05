// robots.txt: every crawler may index the whole site, and the sitemap lists its pages.
export function GET({ site }) {
  const text = [
    "User-agent: *",
    "Allow: /",
    "",
    `Sitemap: ${new URL("/sitemap.xml", site).href}`,
    "",
  ];
  return new Response(text.join("\n"), {
    headers: { "Content-Type": "text/plain" },
  });
}
