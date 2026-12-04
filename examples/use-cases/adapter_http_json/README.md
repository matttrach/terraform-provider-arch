# Adapter HTTP JSON Use Case

Scaffolds a TypeScript project with a `WeatherClient` port, and a `WeatherApi` adapter of the `http_json` kind, which calls a JSON HTTP API with `fetch` instead of leaving the port's methods unimplemented.

- The kind implements `Get(path string) -> optional string` and `Post(path string, body string) -> string`, so the port declares both with those signatures. The adapter overrides them: a port that declares one differently fails staging with TS2416, and one that lacks one fails with TS4113. The port's other methods (`Forecast`) still reject as not implemented.
- `get` resolves to the response body, or to `undefined` on a 404. `post` sends the body with `content-type: application/json` and resolves to the response body. Any other status that isn't 2xx rejects with `WeatherApi: <METHOD> <path> responded <status>`.
- Requests go to the URL in the `WEATHER_API_BASE_URL` environment variable, with the path appended. The `environment` output maps the kind's keys to the variables the adapter reads (`{ base_url = "WEATHER_API_BASE_URL" }`), so the infrastructure can set them, e.g. in a Lambda function's environment.
- `config = { timeout_ms = "5000" }` aborts a request after 5 seconds; the default is 10000. The provider checks the settings at plan time.
- `adapters/WeatherApi.spec.ts` tests the adapter against a fake `fetch` and environment, so the target's suite runs offline.
- The adapter's constructor takes the environment and `fetch` (defaulting to `process.env` and the global `fetch`), so tests can pass their own.

Kinds are TypeScript only, and need the project's dependencies installed (`install = true`): the adapter uses Node's types.

Setting `with_kind = false` turns the adapter back into a class that only extends `UnimplementedWeatherClient`, removes its spec, and sets `environment` to null.

Tested by `test/adapter/http_json` (TypeScript).
