# Entity Constraints Use Case

Generates an entity and a value object with constraints into a new project.

- `Dimensions` is a value object (`kind = "value_object"`): it has no id, is immutable and is compared by value.
  Its constructor rejects dimensions that are not positive, with a custom message, or larger than 10000 pixels.
- `Photo` is an entity whose `Validate` (Go) or `validate` (TypeScript) reports a missing species or a width
  under 100 pixels. Its optional `size` field holds a `Dimensions`.

Each failing constraint is reported as a `<Name>ValidationError` that names the constraint.

Setting `with_constraints = false` drops the constraints of `Photo`, which removes its `Validate` method and
its `PhotoValidationError` type.

Tested by `test/entity/constraints` (Go and TypeScript).
