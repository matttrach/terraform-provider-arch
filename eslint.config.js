/**
 * Copyright matttrach 2026
 */

import js from "@eslint/js";
import globals from "globals";

export default [
  {
    ignores: [
      "**/node_modules/",
      "**/dist/",
      "**/.terraform/",
      ".agents/",
      ".gemini/tmp/",
      "bin/",
      "test/data/",
      // Byte-exact inputs for the acceptance tests.
      "test/fixtures/",
    ],
  },
  js.configs.recommended,
  {
    files: ["**/*.js", "**/*.mjs"],
    languageOptions: {
      ecmaVersion: "latest",
      sourceType: "module",
      globals: {
        ...globals.node,
      },
    },
  },
];
