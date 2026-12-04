provider "arch" {
  target_path = var.target_path
  language    = "typescript"
}

resource "arch_project" "this" {
  module  = "weather"
  install = var.install
}

# A client for a JSON weather API. The http_json kind implements Get and Post, so the port declares
# both with the kind's signatures. Forecast isn't part of the kind, so the adapter leaves it
# unimplemented.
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
    {
      name    = "Forecast"
      returns = "int"
    },
  ]
  depends_on = [arch_project.this]
}

# With a kind, the adapter calls the API with fetch, and adapters/WeatherApi.spec.ts tests it
# against a fake fetch. Without one (with_kind = false), it only extends UnimplementedWeatherClient
# and its spec is removed.
resource "arch_adapter" "weather_api" {
  name   = "WeatherApi"
  domain = arch_port.weather_client.domain
  port   = arch_port.weather_client.name
  type   = "http"
  kind   = var.with_kind ? "http_json" : null
  config = var.with_kind ? { timeout_ms = "5000" } : null
}
