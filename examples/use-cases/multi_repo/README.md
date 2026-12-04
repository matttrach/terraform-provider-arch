# Multi Repo Use Case

Two services generated from one configuration, through two configurations of the provider.
The default configuration writes the billing service to `target_path`; the `orders` alias writes the orders service to `orders_path`.
Each service gets a port and an adapter that implements it: `PaymentReader` and `PaymentReaderSQL` in the `billing` domain, and `OrderStore` and `OrderStoreSQL` in the `orders` domain.

The two targets can be:

- **Two repositories**, in any mix of languages. By default billing is Go and orders is TypeScript.
- **Two directories inside one module or workspace**, for example `services/billing` and `services/orders` in a Go monorepo with one `go.mod` at the root. Set `orders_language = "go"`.

## How a target inside a larger project is handled

Every operation stages a copy of the target's **build root**, the smallest directory the target's tools need, and generates and verifies the target inside that copy.
Searching up from the target, without leaving its git repository, the build root is the first of:

1. the nearest Go workspace (`go.work`) or JavaScript package workspace (`pnpm-workspace.yaml`, or a `package.json` with `workspaces`),
2. the nearest `go.mod` or `package.json`,
3. the target itself.

So a Go target in a subdirectory of a module imports its own packages through its path inside the module (`example.com/mono/services/billing/domain/billing`), and the dependency rule is checked against that path.
Outside a git repository, only the target itself is staged.

`node_modules`, `vendor` and `.terraform` directories are linked into the copy instead of being copied, and nothing is ever written back into them.
Only the files an operation changed are written back, and if any of them changed on disk while the operation ran, nothing is written and the operation fails.
Operations on targets in the same git repository run one at a time, even across the provider processes of different aliases.

Tested by `test/multi_repo/aliases` (a Go repository and a TypeScript repository) and `test/multi_repo/monorepo` (two directories inside one Go module).
