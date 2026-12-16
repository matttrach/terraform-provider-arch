# Boilerplate

This is boilerplate code to get a contributor started writing a new resource.
Copy `boilerplate_resource.go.md` and `boilerplate_resource_test.go.md` into a new package in
the `internal/provider` directory (for example `internal/provider/arch_port/`), then
search and replace `Boilerplate`/`boilerplate` with your resource's name.
What you get is a fully testable stub that you can use to shape your new resource.
With the forms already in place for unit testing, just update the logic and you are good to go.

Every arch resource owns **fragments of files** in a target repository, so the stub already has:

- the computed `id` (`<relpath>#<Symbol>`, the primary fragment) and `fragments` (every fragment, with line numbers refreshed on Read) attributes, from the shared `internal/provider/fragment` package,
- a `codeClient` (`internal/provider/code_client`) to write, locate and remove symbols,
- a `workspaceClient` (`internal/provider/workspace_client`) to run every change through a staging copy of the target: Open, edit, Verify (the target's own test suite), then Commit,
- `targetPath` and `language` from the provider's `provider_data.ProviderData`.

Both clients default to their OS implementations when nil, and the unit tests inject the memory implementations.

## What this doesn't cover

- This is just a stub, you need to write out the logic for your resource and write effective unit test cases.
  Start with the tests (TDD): change the expected `id`, `fragments` and memory client side effects, watch them fail, then change the resource.
- You need to add a `Write<Resource>` method to the code client: the IR type, the interface method, the OS implementation and the memory implementation.
  See `boilerplate_client.go.md` and `memory_boilerplate_client.go.md`. The `ir.Port`, `ir.Adapter` and `ir.CompositionRoot` IR types already exist.
- Change `boilerplateDir` and `boilerplatePath` to the layer and file your resource generates into (`domain/`, `application/`, `adapters/` or `cmd/`), and `refs` if it owns more than one fragment (the primary fragment comes first).
- You need to add your resource to the provider's `Resources` function, as well as add the package to the provider's imports.
- You need to write acceptance tests for your resource, see the test directory for more on that.
- You need to add an example in the examples directory (`examples/resources/arch_<name>/resource.tf`) and a use-case in `examples/use-cases`, see the examples directory for more on that.
- The stub doesn't support import. The `id` names the primary fragment, so an `ImportState` would parse it back into the attributes.

## These unit tests are too functional

You need to use the client code effectively to inject a testing client into your tests.
This allows you to test only the logic in the provider.
Make sure your clients don't do too much or you will end up not testing anything worth while.
In arch, the logic that belongs in the resource is:

- path and symbol derivation (which file, which symbol, `_test.go` or `.spec.ts`),
- language branching,
- IR construction,
- validation,
- diagnostics.

The memory code client gives every fragment a deterministic line range (the first fragment in a file is lines 3–12, and each later one starts 2 lines after the previous ends),
so the tests assert `id` and `fragments` exactly. Set `VerifyErr` on the memory workspace client to test that a failed verification commits nothing.

## Should I test the client?

In most cases the client is a 3rd party API, it should be tested where it is written, not here.
If you feel there is a lot of logic in your client then you probably need to push that into the provider instead.
Try to limit your client to a few calls to another API, mirror too closely and you won't be able to test errors effectively,
mirror too loosely and you might end up putting too much logic into the client.

In arch the code client wraps `internal/ast/go_ast` and the `internal/ast/ts_ast` sidecar, which have their own tests.
The OS code client only adds the upsert (remove, then generate), so it gets one small test in `code_os_client_test.go` (see `boilerplate_client.go.md`).
