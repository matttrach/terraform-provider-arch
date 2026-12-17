---
page_title: "Entry kinds"
subcategory: "Entry kinds"
description: |-
  How an arch_composition_root entry runs one use case as a program, an AWS Lambda handler or a web page, and how to bundle and deploy it.
---

# Entry kinds

Without an `entry`, [`arch_composition_root`](../resources/composition_root.md) generates the wiring only: `app/<Name>.ts` exports a `<Name>` interface and a `create<Name>` factory that constructs the use cases with their adapters. With an `entry`, the same file also runs one of the wired use cases, as a program, an AWS Lambda handler or a web page, and the `bundle` attribute says how to build it into a single file.

| Kind                                               | Runs the use case                                           | Input                                                                        |
| -------------------------------------------------- | ----------------------------------------------------------- | ---------------------------------------------------------------------------- |
| [`cli`](entry-kind-cli.md)                         | As a program, once                                          | JSON from the first argument or stdin                                        |
| [`lambda_http`](entry-kind-lambda_http.md)         | In AWS Lambda, once for each HTTP request to a function URL | JSON from the request body, or the query string                              |
| [`lambda_s3_event`](entry-kind-lambda_s3_event.md) | In AWS Lambda, once for each object in an S3 event          | The object's `bucket`, `key`, `size`, `etag` and `event_time`                |
| [`browser`](entry-kind-browser.md)                 | In a web page, once for each file the user drops on it      | The file's `file_name`, `content_type`, `size` and `file_url`, and a `token` |

## Rules every entry shares

- **TypeScript only.** The provider's `language` must be `typescript`, and the target needs its development dependencies, which [`arch_project`](../resources/project.md) installs with `install = true` (the default): the entries use Node's types, and the bundle uses esbuild.
- **The use case needs a generated `execute`.** Give the [`arch_use_case`](../resources/use_case.md) `steps` or a `result`, and list it in the composition root's `use_cases`.
- **Inputs and outputs use the contract's snake_case names.** The generated code converts them to and from the use case's camelCase properties.
- **Failures keep their kind.** A failure of the use case's error carries its kind (`invalid_input`, `unauthorized`, `forbidden`, `not_found` or `conflict`) and message to the caller, in the way the entry reports errors. Any other error is of kind `internal`.
- **The adapters are constructed with no arguments**, so they read their settings from the environment, except in a browser, which has no `process.env`: see [`browser`](entry-kind-browser.md).

## Bundling

The read-only `bundle` attribute holds:

- `command`: the esbuild command that writes `out_file`, run in the target after `npm install`. With a Lambda entry, it also installs the composition root's `dependencies` beside the bundle, for Linux arm64.
- `entry_point`: `app/<Name>.ts`.
- `out_file`: `dist/<Name>/index.mjs`, or `dist/<Name>/<Name>.mjs` for a `browser` entry.
- `handler`: `index.handler` for a Lambda entry, null otherwise.

Terraform doesn't manage `dist/`. Run the command whenever the generated code changes, such as from a `terraform_data` resource replaced when a fragment's hash changes:

```terraform
resource "terraform_data" "api_bundle" {
  input            = arch_composition_root.api.bundle
  triggers_replace = [for fragment in arch_composition_root.api.fragments : fragment.sha256]

  provisioner "local-exec" {
    command     = self.input.command
    working_dir = var.target_path
  }
}
```

Removing the `entry` removes the generated entry code from `app/<Name>.ts` and sets `bundle` to null.
