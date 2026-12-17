---
page_title: "browser entry kind"
subcategory: "Entry kinds"
description: |-
  The browser entry kind runs one use case in a web page, once for each file the user drops on it, with an optional sign-in form.
---

# browser entry kind

A `browser` entry runs one use case in a web page, once for each file the user drops on it or picks, such as to upload photos. It adds to `app/<Name>.ts`:

- `attributes(env)`, which returns the attributes of the element the page mounts in: `data-arch-root="<Name>"`, and a `data-env-<variable>` for each environment variable the adapters read that `env` sets. It doesn't touch the DOM, so it runs where the page is built.
- `mount(root)`, which reads those attributes back in the browser, constructs the adapters with them, and renders the page in the element. Without `root`, it finds the element by its `data-arch-root` attribute.
- `reduce(state, event)` and `run(state, dispatch, useCase)`, the page's state machine and the loop that runs the use case for each queued file. They need no DOM, so `app/<Name>.spec.ts` tests them with a fake use case.
- The `PageState` and `PageEvent` types.

## The page

The page shows a sign-in form when the entry has `sign_in`, then a drop zone with a file picker, and a list with one item per file, whose `data-status` is `queued`, `uploading`, `done` or `failed`. It runs the use case for one file at a time, with an input made of:

| Input          | Type     | Value                                                         |
| -------------- | -------- | ------------------------------------------------------------- |
| `token`        | `string` | The token the user signed in with, only with `sign_in`.       |
| `file_name`    | `string` | The file's name.                                              |
| `content_type` | `string` | The file's type.                                              |
| `size`         | `int`    | The file's size in bytes.                                     |
| `file_url`     | `string` | An object URL of the file, revoked once the use case is done. |

The use case's inputs must be among those, with `token` exactly when the entry has `sign_in`, and the provider checks this. A failure of kind `unauthorized` signs the user out and queues the file again. Any other failure fails the file, showing its kind and message.

## Signing in

`sign_in` names the adapter the user signs in with, such as one of the [`aws_cognito_srp`](adapter-kind-aws_cognito_srp.md) kind, whose port declares `SignIn(username string, password string)` returning an optional `string`, the token. The page keeps the token only in memory, and shows "Wrong username or password" when `SignIn` resolves to nothing.

## Adapters in the browser

Every adapter the page constructs must run in browsers: of a kind that does ([`aws_cognito_srp`](adapter-kind-aws_cognito_srp.md), [`aws_s3_presigned_upload`](adapter-kind-aws_s3_presigned_upload.md) or [`http_json`](adapter-kind-http_json.md)), or hand-written with no `node:` imports. The provider rejects a kind that imports Node's modules.

A browser has no `process.env`, so the adapters' variables travel through the page: set them in the environment where the page is built, `attributes(env)` writes them into the element's attributes, and `mount()` passes them to the adapters that declare the variables they read (`static readonly environment`). Every value ends up in the page, so it must be public, such as a user pool's ID or an API's URL, never a secret.

## Building the page

`bundle.command` bundles `app/<Name>.ts` with esbuild for browsers, as an ES module, into `dist/<Name>/<Name>.mjs`, with everything included, so the composition root's `dependencies` are ignored. `bundle.handler` is null.

A page imports `attributes` where it is built, and calls `mount()` in a client script. For example, an [Astro](https://astro.build/) page:

```astro
---
import { attributes } from "../upload.mjs";

const root = attributes(process.env);
---

<div {...root}></div>
<script>
  import { mount } from "../upload.mjs";
  mount();
</script>
```

## Example

```terraform
resource "arch_composition_root" "upload_page" {
  name = "UploadPage"
  use_cases = [
    {
      name     = arch_use_case.upload_photo.name
      bindings = { send = arch_adapter.originals_sender.name }
    },
  ]
  entry = {
    kind     = "browser"
    use_case = arch_use_case.upload_photo.name
    sign_in  = arch_adapter.uploader_srp.name
  }
}
```

The [bird_photography](https://github.com/matttrach/terraform-provider-arch/tree/main/examples/use-cases/bird_photography) example builds its upload page this way, in an AWS CodeBuild project whose environment sets the adapters' variables.

The tested example is [composition_root_browser](https://github.com/matttrach/terraform-provider-arch/tree/main/examples/use-cases/composition_root_browser).
