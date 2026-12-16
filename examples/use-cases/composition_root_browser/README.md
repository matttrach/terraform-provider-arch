# Composition Root Browser Use Case

Scaffolds a TypeScript project with a `PhotoApi` port and adapter of the `http_json` kind, an `UploaderSignIn` port with a hand-written `Uploader` adapter, an `UploadPhoto` use case, and an `UploadPage` composition root whose `browser` entry turns `app/UploadPage.ts` into a web page that signs the uploader in and runs `UploadPhoto` once for each file dropped on it.

- `entry = { kind = "browser", use_case = "UploadPhoto", sign_in = "Uploader" }` generates `app/UploadPage.ts`, which starts with `/// <reference lib="dom" />` and exports:
  - `attributes(env)`, which returns the attributes of the element the page mounts in: `data-arch-root="UploadPage"` and a `data-env-<variable>` (lowercase) for each environment variable the adapters read that `env` sets, here `data-env-photo_api_base_url`. It doesn't touch the DOM, so it runs where the page is built, such as an Astro frontmatter given `process.env`. Every value ends up in the page, so they must be public.
  - `mount(root)`, which reads those attributes back in the browser and constructs the adapters with them (`new PhotoApi(env)`), never `process.env`. It renders a sign-in form, a drop zone with a file picker, and a list with one item per file, whose `data-status` is `queued`, `uploading`, `done` or `failed`.
  - `reduce(state, event)` and `run(state, dispatch, useCase)`, the page's state machine and the loop that runs the use case for each queued file, one at a time. They don't need a DOM, so the generated spec, `app/UploadPage.spec.ts`, tests them with a fake use case.
- The use case's inputs must be among `token`, `file_name`, `content_type`, `size` (an `int`) and `file_url` (a `blob:` URL of the file, revoked after the run). With `sign_in`, `token` is required: the token `SignIn` resolves to, kept only in memory. A wrong username or password (`SignIn` resolving to nothing) shows "Wrong username or password", and a failure of kind `unauthorized` signs the user out and queues the file again, with the remaining files.
- The `sign_in` adapter's port declares `SignIn(username string, password string) -> optional string`. Here `Uploader` has no kind, so it extends `UnimplementedUploaderSignIn` and is written by hand.
- Every adapter the page constructs must run in browsers: a kind that does, such as `http_json`, or none. A kind that imports Node's modules, such as `aws_s3_presign`, is rejected.
- The `environment` output maps the `http_json` kind's keys to the variables the adapter reads (`{ base_url = "PHOTO_API_BASE_URL" }`), so the page's build can set them.

The `bundle` output says how to build the page for browsers: `command` bundles it with esbuild (`--platform=browser --format=esm`) into `dist/UploadPage/UploadPage.mjs`, and `handler` is null. A page imports `attributes` where it's built and calls `mount()` in a client script. The `dist/` directory isn't managed by Terraform.

Kinds and entries are TypeScript only, and need the project's dependencies installed (`install = true`): the spec uses Node's types, and the bundle uses esbuild.

Tested by `test/composition_root/browser` (TypeScript).
