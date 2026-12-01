// Imports every non-spec module in the target, so a target holding only entities
// (and therefore no generated specs) still has its generated code loaded and checked.
import { readdirSync } from "node:fs";
import { join, relative, sep } from "node:path";
import { pathToFileURL } from "node:url";

const root = join(import.meta.dirname, "..");

const modules = (readdirSync(root, { recursive: true }) as string[])
  .filter((file) => file.endsWith(".ts") && !file.endsWith(".spec.ts"))
  .filter((file) => {
    const top = file.split(sep)[0];
    return top !== "test" && top !== "node_modules";
  })
  .sort();

describe("target modules", () => {
  for (const file of modules) {
    it(`loads ${relative(root, join(root, file))}`, async () => {
      await import(pathToFileURL(join(root, file)).href);
    });
  }
});
