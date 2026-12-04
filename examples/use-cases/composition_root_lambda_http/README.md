# Composition Root Lambda HTTP Use Case

Scaffolds a TypeScript project with a `Greet` use case, and a `Hello` composition root whose `lambda_http` entry turns `app/Hello.ts` into an AWS Lambda function URL handler that runs `Greet`.

- `Greet` has steps and a result, so it has a generated `execute`. The `nobody` step fails with `forbidden`.
- `entry = { kind = "lambda_http", use_case = "Greet" }` generates an exported `handler(event)` in `app/Hello.ts`.
- `handler` reads the input as JSON from the request body, base64 decoded when `isBase64Encoded` is set. Without a body, it reads the query string. Keys are snake_case, as in the contract.
- On success it responds 200 with the output as JSON. A use case without an output responds 204.
- A `GreetError` responds with `{"kind": ..., "message": ...}` and the status of its kind: `invalid_input` 400, `unauthorized` 401, `forbidden` 403, `not_found` 404 and `conflict` 409. A body that isn't JSON is `invalid_input`.
- Any other error is logged to stderr (CloudWatch Logs, in Lambda) and responds 500 with the kind `internal` and a generic message.

The `bundle` output says how to build the file Lambda runs. In the target directory, after `npm install`:

```shell
npx --no esbuild app/Hello.ts --bundle --platform=node --target=node24 --format=esm --main-fields=module,main --outfile=dist/Hello/index.mjs
```

Zip `dist/Hello/index.mjs` and deploy it with the runtime `nodejs24.x` and the handler `index.handler`. The `dist/` directory isn't managed by Terraform: delete it before destroying, or keep it out of the target.

Entries are TypeScript only, and need the project's dependencies installed (`install = true`): `handler` uses Node's types, and the bundle uses esbuild.

Setting `entry_kind = "cli"` replaces `handler` with `main`, and sets `bundle` to null.

Tested by `test/composition_root/lambda_http` (TypeScript).
