# Use Case Steps Use Case

Generates a `GetPhoto` use case whose `Execute` (Go) or `execute` (TypeScript) is generated from its steps and result.

- `PhotoStore` has typed methods: `FindByID` returns an optional `Photo`, and `CountViews` returns an int.
- `ports` passes `arch_port.photo_store.methods` as is, so the provider checks each call against the port.
- The `banned` step fails with `forbidden` when the viewer is banned.
- The `found` step calls `FindByID` and fails with `not_found` when there is no photo.
- The `count` step calls `CountViews`, whose result is used in CEL by `result`.
- `result` maps each contract output to an expression, and fills a `GetPhotoOutput`.
- Failures are a `GetPhotoError` with a kind and a message; errors of the dependencies are returned as they are.

Setting `with_steps = false` drops the steps and the result, which removes `Execute`, `GetPhotoOutput` and `GetPhotoError`.

Tested by `test/use_case/steps` (Go and TypeScript).
