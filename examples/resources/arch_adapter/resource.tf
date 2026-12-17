resource "arch_adapter" "payment_reader_sql" {
  name   = "PaymentReaderSQL"
  domain = "refunds"
  port   = "PaymentReader"
  type   = "sql"
}

# TypeScript only: a kind generates a working adapter, here a client for a JSON HTTP API, with a
# spec (adapters/WeatherApi.spec.ts) that tests it against a fake fetch. The port must declare the
# kind's methods, Get(path) and Post(path, body), with the kind's signatures.
resource "arch_adapter" "weather_api" {
  name   = "WeatherApi"
  domain = "weather"
  port   = "WeatherClient"
  type   = "http"
  kind   = "http_json"
  config = { timeout_ms = "5000" }
}

# The adapter reads the API's URL from WEATHER_API_BASE_URL: environment maps the kind's keys to
# the variables, so the infrastructure can set them.
output "weather_api_environment" {
  value = arch_adapter.weather_api.environment # { base_url = "WEATHER_API_BASE_URL" }
}
