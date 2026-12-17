---
page_title: "aws_dynamodb_repository adapter kind"
subcategory: "Adapter kinds"
description: |-
  The aws_dynamodb_repository adapter kind stores string maps in an Amazon DynamoDB table.
---

# aws_dynamodb_repository adapter kind

The `aws_dynamodb_repository` kind generates an adapter that stores items in an Amazon DynamoDB table. An item is a map of strings, with the table's hash key (`key`) among them.

- `Put(item)` writes the item, replacing any with the same key, and rejects an item without the key.
- `Get(id)` resolves to the item whose key is `id`, or to nothing.
- `List()` resolves to every item. It scans every page with strongly consistent reads, so it sees every item written before it, and is meant for small tables.

Attributes are stored as strings. Attributes of other types, written elsewhere, read as JSON, and numbers as they are.

## Port

The port declares the three methods with these signatures. A use case that only writes still needs all three declared, and the adapter implements them all.

```terraform
resource "arch_port" "photo_table" {
  name   = "PhotoTable"
  domain = "photos"
  methods = [
    {
      name   = "Put"
      params = [{ name = "item", type = "map(string)" }]
    },
    {
      name             = "Get"
      params           = [{ name = "id", type = "string" }]
      returns          = "map(string)"
      returns_optional = true
    },
    {
      name    = "List"
      returns = "list(map(string))"
    },
  ]
}
```

## Configuration

| Setting | Default | Allowed values                                                            |
| ------- | ------- | ------------------------------------------------------------------------- |
| `key`   | `id`    | The name of the table's hash key attribute, which must be a string (`S`). |

## Environment

| Key     | Variable for the adapter `PhotoRecords` | Value                  |
| ------- | --------------------------------------- | ---------------------- |
| `table` | `PHOTO_RECORDS_TABLE`                   | The name of the table. |

The adapter signs with the [AWS credentials](adapter-kinds.md#aws-credentials) of the environment, which need `dynamodb:PutItem`, `dynamodb:GetItem` and `dynamodb:Scan` on the table, as the methods used need them. `AWS_ENDPOINT_URL_DYNAMODB` overrides the DynamoDB endpoint, such as for DynamoDB local.

## Generated code

- `adapters/PhotoRecords.ts`: `class PhotoRecords extends UnimplementedPhotoTable`, whose constructor takes `(env = process.env, fetchFn = fetch, now = () => new Date())`.
- `adapters/PhotoRecords.spec.ts`: tests `Put`, `Get` and a paginated `List` offline, against a fake `fetch`.

The adapter uses `node:crypto`, so it doesn't run in browsers.

## Example

```terraform
resource "arch_adapter" "photo_records" {
  name   = "PhotoRecords"
  domain = arch_port.photo_table.domain
  port   = arch_port.photo_table.name
  type   = "dynamodb"
  kind   = "aws_dynamodb_repository"
  config = { key = "photo_id" }
}

resource "aws_dynamodb_table" "photos" {
  name         = "photos"
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "photo_id"
  attribute {
    name = "photo_id"
    type = "S"
  }
}

resource "aws_lambda_function" "processor" {
  # ...
  environment {
    variables = {
      (arch_adapter.photo_records.environment.table) = aws_dynamodb_table.photos.name
    }
  }
}
```

The [bird_photography](https://github.com/matttrach/terraform-provider-arch/tree/main/examples/use-cases/bird_photography) example uses the kind to record photos, and its site's build lists them.
