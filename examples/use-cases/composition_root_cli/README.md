# Composition Root CLI Use Case

Scaffolds a TypeScript project with a `Greet` use case, and a `Hello` composition root whose `cli` entry turns `app/Hello.ts` into a program that runs `Greet`.

- `Greet` has steps and a result, so it has a generated `execute`. The `nobody` step fails with `forbidden`.
- `entry = { kind = "cli", use_case = "Greet" }` generates an exported `main(args)` in `app/Hello.ts`, which runs only when the file is the program (`import.meta.main`). Importing the file doesn't run it.
- `main` reads the input as JSON from its first argument, or from stdin when there is no argument. Keys are snake_case, as in the contract.
- On success it prints the output as JSON and exits with 0.
- On failure it prints `{"kind": ..., "message": ...}` to stderr and exits with 1. Errors that aren't a `GreetError` have the kind `internal`, and input that isn't JSON has the kind `invalid_input`.

Run it from the target directory:

```shell
node --experimental-transform-types --no-warnings app/Hello.ts '{"name":"Ann"}'
# {"message":"Hello, Ann"}
echo '{"name":"nobody"}' | node --experimental-transform-types --no-warnings app/Hello.ts
# {"kind":"forbidden","message":"there is nobody to greet"} (stderr, exit code 1)
```

Entries are TypeScript only, and need the project's dependencies installed (`install = true`), since `main` uses Node's types.

Setting `with_entry = false` drops the entry, which removes `main` from `app/Hello.ts`.

Tested by `test/composition_root/cli` (TypeScript).
