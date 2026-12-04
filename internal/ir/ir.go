// Copyright matttrach 2026

package ir

// Entity represents a Clean Architecture domain entity.
type Entity struct {
	Name   string
	Domain string
	// ValueObject is set for a value object: it has no id, is immutable and is compared by value.
	ValueObject bool
	// Fields are the entity's fields besides its id, in configuration order.
	Fields []Field
	// Constraints are the compiled constraints over the fields, in configuration order.
	Constraints []Constraint
}

// Port represents an interface (e.g. Repository) in the application layer.
type Port struct {
	Name    string
	Domain  string
	Methods []Method // in order; a port without methods is an empty interface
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
	Module       string // Go import path or npm package name that owns the ports; "" for the target itself
	SpecLockID   string
	Dependencies map[string]Dependency
	// Inputs are the contract inputs, sorted by name. The use case's <Name>Input type is
	// generated only when there are inputs.
	Inputs []Input
	// Invariants are the compiled domain invariants over the inputs, sorted by name.
	Invariants []Invariant
	// InvariantCases are the expected invariant results for each scenario, in scenario order.
	InvariantCases []InvariantCase
}

// ValueType is the type of an input or of an invariant expression.
type ValueType string

const (
	TypeString ValueType = "string"
	TypeInt    ValueType = "int"
	TypeDouble ValueType = "double"
	TypeBool   ValueType = "bool"
)

// Input is one contract input of a use case.
type Input struct {
	Name string // snake_case, as declared in the contract
	Type ValueType
}

// Invariant is a domain invariant: a named CEL predicate over the inputs.
type Invariant struct {
	Name string // snake_case, as declared in the spec
	CEL  string // the source expression
	Expr Expr   // the compiled expression; its Type is TypeBool
}

// InvariantCase holds, for one scenario, the input values and whether each invariant holds for them.
type InvariantCase struct {
	Scenario string
	// Values holds a value for every input: a string, int64, float64 or bool matching its type.
	// Inputs the scenario does not set hold their zero value.
	Values map[string]any
	// Holds maps each invariant name to whether it holds for Values.
	Holds map[string]bool
}

// Op is the operation of an expression node.
type Op string

const (
	OpLiteral    Op = "literal"    // Value is a bool, int64, float64 or string
	OpInput      Op = "input"      // Value is the input name
	OpNot        Op = "not"        // !Args[0]
	OpNeg        Op = "neg"        // -Args[0]
	OpAnd        Op = "and"        // Args[0] && Args[1]
	OpOr         Op = "or"         // Args[0] || Args[1]
	OpCond       Op = "cond"       // Args[0] ? Args[1] : Args[2]
	OpEq         Op = "eq"         // Args[0] == Args[1]
	OpNe         Op = "ne"         // Args[0] != Args[1]
	OpLt         Op = "lt"         // Args[0] < Args[1]
	OpLe         Op = "le"         // Args[0] <= Args[1]
	OpGt         Op = "gt"         // Args[0] > Args[1]
	OpGe         Op = "ge"         // Args[0] >= Args[1]
	OpAdd        Op = "add"        // Args[0] + Args[1], numbers or strings
	OpSub        Op = "sub"        // Args[0] - Args[1]
	OpMul        Op = "mul"        // Args[0] * Args[1]
	OpSize       Op = "size"       // the number of code points in the string Args[0]
	OpStartsWith Op = "startsWith" // the string Args[0] starts with Args[1]
	OpEndsWith   Op = "endsWith"   // the string Args[0] ends with Args[1]
	OpContains   Op = "contains"   // the string Args[0] contains Args[1]
	OpIn         Op = "in"         // Args[0] equals one of Args[1:], which all have Args[0]'s type
)

// Expr is a language-neutral expression compiled from CEL. Every node is typed, and only
// operations that cannot fail at run time (integer overflow aside) are allowed, so it means the
// same thing in every target language.
type Expr struct {
	Op    Op
	Type  ValueType
	Value any
	Args  []Expr
}

// Adapter synthesizes HTTP/RPC/SQL implementations for Ports.
type Adapter struct {
	Name   string
	Port   string
	Domain string // domain the port belongs to
	Module string // Go import path or npm package name that owns the port; "" for the target itself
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
