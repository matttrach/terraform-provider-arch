# Cross Repo Use Case

A port in one repository, implemented and used in another.
The default configuration writes the billing service to `target_path`, which owns the `PaymentReader` port in the `billing` domain.
The `payments` alias writes the payments service to `payments_path`: the `PaymentReaderHTTP` adapter that implements the port, and the `IssueRefund` use case that depends on it.
Both set `module` to `billing_module`, so they import the port from the billing service instead of from their own target:

- Go: `module` is the billing service's module path, and the port is imported from `<module>/domain/billing`.
- TypeScript: `module` is the billing service's npm package name, and the port is imported from `<module>/domain/billing/PaymentReader`.

Because the adapter and the use case reference the port, Terraform commits the port to the billing service before it generates and verifies the payments service.

## Resolving the other repository

The provider never edits `go.mod`, `go.work` or `package.json`, so the payments service must already resolve the billing service:

- Go: `require` the billing module and point it at a checkout with a `replace` directive (`replace example.com/billing => ../billing`), or `use` both modules in a `go.work`.
- TypeScript: depend on the billing package through a package workspace or a `file:` dependency (`"billing": "file:../billing"`), installed in `node_modules`.

Every operation verifies a staged copy of the target's build root in a temporary directory, so relative paths that leave the build root would no longer resolve there.
For Go, verification runs against a temporary copy of `go.mod` (passed with `-modfile`) or `go.work` (passed with `GOWORK`) whose relative `replace` and `use` paths point at the original directories; the files in the target are left as they are.
Vendored modules (`vendor/modules.txt`) and a `GOWORK` that names a `go.work` file are used unchanged.
For TypeScript, `node_modules` is linked into the staged copy, so installed `file:` and workspace dependencies keep resolving.

Tested by `test/multi_repo/cross_repo` (two Go repositories, the second with a relative `replace` of the first).
