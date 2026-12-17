---
page_title: "cli entry kind"
subcategory: "Entry kinds"
description: |-
  The cli entry kind runs one use case as a program: JSON in, JSON out, with an exit status.
---

# cli entry kind

A `cli` entry runs one use case as a program, such as a step of a build pipeline. It adds an exported `main(args)` to `app/<Name>.ts`, and an `if (import.meta.main)` guard that calls it, so running the file runs the use case and importing it doesn't.

## Input and output

- `main` reads the input as JSON, with the contract's snake_case keys, from its first argument, or from stdin when there is no argument.
- On success it prints the output as JSON, with snake_case keys, and exits with 0.
- On failure it prints `{"kind": …, "message": …}` to stderr and exits with 1. A failure that isn't the use case's error is of kind `internal`, and input that isn't JSON is of kind `invalid_input`.

## Running it

From the target, with Node.js 24 or later:

```shell
node --experimental-transform-types --no-warnings app/Hello.ts '{"name":"Ann"}'
# {"message":"Hello, Ann"}
echo '{"name":"nobody"}' | node --experimental-transform-types --no-warnings app/Hello.ts
# {"kind":"forbidden","message":"there is nobody to greet"} (stderr, exit code 1)
```

Or bundle it: `bundle.command` writes `dist/<Name>/index.mjs`, which runs with `node dist/<Name>/index.mjs` and needs no other file, so it can be copied to where it runs. A `cli` bundle includes everything, so the composition root's `dependencies` are ignored. `bundle.handler` is null.

## Example

```terraform
resource "arch_composition_root" "hello" {
  name      = "Hello"
  use_cases = [{ name = arch_use_case.greet.name }]
  entry     = { kind = "cli", use_case = arch_use_case.greet.name }
}
```

The [bird_photography](https://github.com/matttrach/terraform-provider-arch/tree/main/examples/use-cases/bird_photography) example's site build runs a `cli` bundle, `Catalog`, which lists the photos for the site generator.

The tested example is [composition_root_cli](https://github.com/matttrach/terraform-provider-arch/tree/main/examples/use-cases/composition_root_cli).
