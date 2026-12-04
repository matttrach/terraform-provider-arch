# Entity Fields Use Case

Generates two entities with typed fields into a new project.

- `Photo` uses every scalar type (`string`, `int`, `double`, `bool`, `time`) and an optional field.
- `Album` references `Photo` as a list and as an optional field, and has an optional `map(string)`.
  It interpolates `arch_entity.photo.name` into its field types, so `Photo` is generated first.

Go gets a struct with JSON tags and a `New<Name>` constructor taking the id and the required fields.
TypeScript gets a class with a constructor, `toJSON` and `fromJSON`, which round-trip through `JSON.stringify`.

Setting `with_rating = true` adds an optional `rating` field to `Photo`, which regenerates it in place.

Tested by `test/entity/fields` (Go and TypeScript).
