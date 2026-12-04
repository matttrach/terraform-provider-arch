# Use Case BDD Use Case

Generates a `GetPhoto` use case whose scenarios are executable: each one becomes a test that runs the generated `Execute` (Go) or `execute` (TypeScript) against the generated fake of `PhotoStore`. No test is written by hand.

- `when` sets the input. Its keys must be contract inputs.
- `given` stubs the result of a step's call, by the step's name:
  - `present` returns a value (an empty entity, collection or zero value);
  - `absent` returns nothing, for optional results;
  - `error` makes the call fail;
  - any other value is a literal of the result's type, such as `"41"` for an int.
- `then` holds the expectation:
  - `expect_success = "true"` expects no error;
  - `expect_error` is a failure kind (such as `not_found`), an invariant the input breaks (which fails with `invalid_input`), or a step given `error` (whose error is returned as is);
  - any other key is a scalar output and the value it must have, with success.
- Steps that call the same dependency more than once (`before` and `after` both call `CountViews`) get their stubs in order.

The provider runs the tests before writing the files. Setting `wrong_views = true` makes `core_found` expect a views count that `Execute` doesn't return, so the apply fails with `TDD Verification Failed` and the project is left as it was.

Tested by `test/use_case/bdd` (Go and TypeScript).
