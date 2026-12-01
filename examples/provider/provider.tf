terraform {
  required_providers {
    arch = {
      source = "matttrach/arch"
    }
  }
}

# Generate Go code into a repository with a go.mod.
provider "arch" {
  target_path = "/path/to/go-repo"
}

# Generate TypeScript code into a repository whose `npm test` runs its specs.
provider "arch" {
  alias       = "portal"
  target_path = "/path/to/ts-repo"
  language    = "typescript"
}
