# Port Methods Use Case

Generates a `Photo` entity, a `PhotoStore` port with typed methods, and a `PhotoStoreS3` adapter into a new project.

- `Save` takes a `Photo`, `FindByID` returns an optional `Photo`, and `List` returns a list of photos.
  The methods interpolate `arch_entity.photo.name`, so `Photo` is generated first.
- Beside the port, `UnimplementedPhotoStore` implements every method by failing as not implemented.
- The adapter embeds (Go) or extends (TypeScript) `UnimplementedPhotoStore`, so it compiles whatever methods the port has.
- A port with methods gets an in-memory `FakePhotoStore` in `domain/catalog/catalogtest/`, which records its calls
  and runs the handlers a test sets.

Setting `with_methods = false` drops the methods, which regenerates the port as an empty interface and removes its fake.

Tested by `test/port/methods` (Go and TypeScript).
