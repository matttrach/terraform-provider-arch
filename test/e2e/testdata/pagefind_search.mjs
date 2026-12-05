/**
 * Copyright matttrach 2026
 */

// Searches a site's published Pagefind index the way its search bar does, and prints the pages
// it finds as a JSON array of { url, title }.
//
//   node pagefind_search.mjs <site URL> <term>
//
// Node can't import a module over HTTPS, so this downloads the site's pagefind.js and imports
// it from a file; Pagefind then fetches its index from the site.
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

const [site, term] = process.argv.slice(2);
if (!site || !term) {
  console.error("usage: node pagefind_search.mjs <site URL> <term>");
  process.exit(2);
}
const base = new URL("/pagefind/", site).href;
const resp = await fetch(base + "pagefind.js");
if (!resp.ok) {
  console.error(`GET ${base}pagefind.js: ${resp.status}`);
  process.exit(1);
}
const dir = mkdtempSync(join(tmpdir(), "pagefind-"));
try {
  const file = join(dir, "pagefind.mjs");
  writeFileSync(file, await resp.text());
  const pagefind = await import(pathToFileURL(file).href);
  await pagefind.options({ basePath: base });
  const search = await pagefind.search(term);
  const pages = await Promise.all(
    search.results.map((result) => result.data()),
  );
  console.log(
    JSON.stringify(
      pages.map((page) => ({ url: page.url, title: page.meta.title })),
    ),
  );
} finally {
  rmSync(dir, { recursive: true, force: true });
}
