# Test Fixtures

Seed target repositories for the acceptance tests.
Each test copies a fixture to `test/data/<id>/target` and points the provider's `target_path` at the copy, so the fixtures themselves are never modified.

| Fixture | Language | Contents |
|---|---|---|
| `go_target` | go | `go.mod` (`example.com/archtarget`), an empty `main.go`, and a hand-supplied `domain/refunds/PaymentReader.go` port |
| `ts_target` | typescript | `package.json` with an `npm test` script, `test/globals.ts`, `test/load.spec.ts`, and a hand-supplied `domain/refunds/PaymentReader.ts` port |

The `PaymentReader` port is hand-supplied because `arch_port` does not generate code yet.
Remove it when it does.

The Go use-case generator reads the import path of the ports from the target's `go.mod`.
The fixture's module is deliberately not a path the provider could guess, so the Go acceptance tests fail if that ever regresses.

## `ts_target`

The TypeScript target has no npm dependencies.
`npm test` runs Node's built-in test runner on every `*.spec.ts` file:

`node --experimental-transform-types --no-warnings --import ./test/globals.ts --test "**/*.spec.ts"`

- `--experimental-transform-types` lets Node run the TypeScript directly. Types are stripped, not checked, so type errors in generated code are not caught.
- The generated specs call `describe` and `it` as globals. `test/globals.ts` provides them from `node:test`.
- `test/load.spec.ts` imports every non-spec `.ts` module in the target, so a target with only entities, and therefore no generated specs, still loads its generated code.

The suite needs Node 24 or later.
