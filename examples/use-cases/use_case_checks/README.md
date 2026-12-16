# Use Case Checks Use Case

Generates an `ImportPhoto` use case whose `valid_photo` step checks that a record is a valid `Photo` before it is returned.

- `arch_entity` generates `Photo` with a `wide_enough` constraint, and its decoder: `Photo.fromRecord` (TypeScript) or `PhotoFromRecord` (Go), which decodes a record of strings into a `Photo` and throws or returns a `PhotoRecordError` listing the missing and invalid fields.
- `PhotoSource.Describe` returns a `map(string)`, as a metadata reader would.
- `entities` passes the entity's `kind`, `fields` and `constraints`, with `id_key = "photo_id"`, so the provider can check the records of the scenarios at plan time.
- The `valid_photo` step, `{ check = "described", entity = "Photo" }`, decodes the record. A record that isn't a valid `Photo` fails `Execute` with `invalid_input` and the decoder's message, such as `described is not a valid Photo: missing species`.
- Each scenario's `given` for `described` is the JSON of the record.
  - `core_imported` succeeds.
  - `core_no_species` and `core_bad_time` expect the `valid_photo` step to fail.
  - `core_too_narrow` breaks the constraint and expects `invalid_input`.
  - `core_unreadable` makes `Describe` fail.
- The generated scenario tests assert the failure message, so the decoder and the provider must agree on each record.

Setting `mismatch = true` makes `core_no_species` expect success, which the provider rejects at plan time: its record fails the check.

Tested by `test/use_case/checks` (Go and TypeScript).
