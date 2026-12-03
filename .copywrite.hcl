schema_version = 1

project {
  # No SPDX identifier: the code is proprietary (see LICENSE), so headers
  # carry only the copyright statement.
  copyright_holder = "matttrach"

  header_ignore = [
    # Terraform examples are embedded verbatim in the generated docs.
    "examples/**",

    # Fixture target repositories that acceptance tests copy and generate into.
    "test/fixtures/**",

    # Built sidecar bundle and installed dependencies.
    "**/dist/**",
    "**/node_modules/**",

    # Agent platform tooling.
    ".gemini/**",
    ".agents/**",

    # Root wrapper rewritten verbatim by .gemini/orchestrator/gemini-dir-update.js.
    "gemini-dir-update.js",
  ]
}
