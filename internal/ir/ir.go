// Copyright (c) matttrach

package ir

// Entity represents a Clean Architecture domain entity.
type Entity struct {
	Name   string
	Domain string
}

// Port represents an interface (e.g. Repository) in the application layer.
type Port struct {
	Name   string
	Domain string
}

// Dependency maps a dependency name to a Port and Method.
type Dependency struct {
	Port   string
	Method string
	Key    string
}

// UseCase binds specifications and dependencies.
type UseCase struct {
	Name         string
	Domain       string // domain whose ports the dependencies reference
	SpecLockID   string
	Dependencies map[string]Dependency
}

// Adapter synthesizes HTTP/RPC/SQL implementations for Ports.
type Adapter struct {
	Name   string
	Port   string
	Domain string // domain the port belongs to
	Type   string // e.g., "http", "rpc", "sql"
}

// CompositionRoot wires adapters into use cases.
type CompositionRoot struct {
	Name     string
	UseCases []UseCaseWiring // in configuration order
}

// UseCaseWiring names a use case and the adapter injected into each of its dependencies.
type UseCaseWiring struct {
	Name     string
	Bindings map[string]string // dependency name -> adapter name
}

// Scenario represents a BDD given/when/then test case.
type Scenario struct {
	ID    string
	Given map[string]string
	When  map[string]string
	Then  map[string]string
}
