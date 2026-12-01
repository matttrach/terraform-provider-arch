# Test Fixtures

Seed target repositories for the acceptance tests.
Each test copies a fixture to `test/data/<id>/target` and points the provider's `target_path` at the copy, so the fixtures themselves are never modified.

| Fixture | Language | Contents |
|---|---|---|
| `go_target` | go | `go.mod` (`example.com/mytarget`), an empty `main.go`, and a hand-supplied `domain/refunds/PaymentReader.go` port |

The `PaymentReader` port is hand-supplied for two reasons:

- `arch_port` does not generate code yet.
- The Go use-case generator hard-codes the import `example.com/mytarget/domain/refunds`.

Remove it when both are fixed.
