---
page_title: "http_json adapter kind"
subcategory: "Adapter kinds"
description: |-
  The http_json adapter kind calls a JSON HTTP API with fetch, in Node.js and in browsers.
---

# http_json adapter kind

The `http_json` kind generates an adapter that calls a JSON HTTP API with `fetch`. `Get(path)` resolves to the response body, or to nothing on a 404. `Post(path, body)` sends `body` as JSON and resolves to the response body. Any other status that isn't 2xx rejects. The adapter imports no `node:` module, so it runs in browsers too.

## Port

The port declares both methods with these signatures. It may declare others, which the adapter leaves unimplemented.

```terraform
resource "arch_port" "weather_client" {
  name   = "WeatherClient"
  domain = "weather"
  methods = [
    {
      name             = "Get"
      params           = [{ name = "path", type = "string" }]
      returns          = "string"
      returns_optional = true
    },
    {
      name    = "Post"
      params  = [{ name = "path", type = "string" }, { name = "body", type = "string" }]
      returns = "string"
    },
  ]
}
```

## Configuration

| Setting      | Default | Allowed values                                                    |
| ------------ | ------- | ----------------------------------------------------------------- |
| `timeout_ms` | `10000` | How long a request may take before it is aborted: 1 to 900000 ms. |

## Environment

| Key        | Variable for the adapter `WeatherApi` | Value                                                 |
| ---------- | ------------------------------------- | ----------------------------------------------------- |
| `base_url` | `WEATHER_API_BASE_URL`                | The API's base URL. Request paths are appended to it. |

The adapter needs no credentials. In a browser, the API must allow the page's origin (CORS).

## Generated code

- `adapters/WeatherApi.ts`: `class WeatherApi extends UnimplementedWeatherClient`, whose constructor takes `(env = process.env, fetchFn = fetch)`.
- `static readonly environment = ["WEATHER_API_BASE_URL"]`, so a `browser` entry of [`arch_composition_root`](../resources/composition_root.md) passes the variable from the page.
- `adapters/WeatherApi.spec.ts`: tests `Get` and `Post` offline, against a fake `fetch`.

## Example

```terraform
resource "arch_adapter" "weather_api" {
  name   = "WeatherApi"
  domain = arch_port.weather_client.domain
  port   = arch_port.weather_client.name
  type   = "http"
  kind   = "http_json"
  config = { timeout_ms = "5000" }
}

resource "aws_lambda_function" "forecast" {
  # ...
  environment {
    variables = {
      (arch_adapter.weather_api.environment.base_url) = "https://api.example.com/v1"
    }
  }
}
```

The tested example is [adapter_http_json](https://github.com/matttrach/terraform-provider-arch/tree/main/examples/use-cases/adapter_http_json).
