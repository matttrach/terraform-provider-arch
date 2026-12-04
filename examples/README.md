# Examples

This directory contains examples that are mostly used for documentation, but can also be run/tested manually via the Terraform CLI.

The document generation tool looks for files in the following locations by default. All other *.tf files besides the ones mentioned below are ignored by the documentation tool. This is useful for creating examples that can run and/or are testable even if some parts are not relevant for the documentation.

- **provider/provider.tf** example file for the provider index page
- **data-sources/`full data source name`/data-source.tf** example file for the named data source page
- **resources/`full resource name`/resource.tf** example file for the named resource page

The **use-cases/** directory holds complete root modules that take `target_path` and `language` variables. The acceptance tests in [`test/`](../test) apply them to copies of the [fixture repositories](../test/fixtures), and they are the best starting point for a manual run. [`use-cases/multi_repo`](use-cases/multi_repo) also takes `orders_path` and `orders_language` for its second, aliased provider.
