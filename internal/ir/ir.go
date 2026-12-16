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
	// Execute is set when the use case generates an Execute method (Go) or execute method
	// (TypeScript) that runs Steps and returns Results, beside a <Name>Error type and, when there
	// are Outputs, a <Name>Output type.
	Execute bool
	// Outputs are the contract outputs, sorted by name. They are only set with Execute.
	Outputs []Output
	// Steps are the steps Execute runs, in order.
	Steps []Step
	// Results holds the value of each output, in Outputs order.
	Results []Expr
	// ScenarioCases holds each scenario compiled for Execute, in scenario order. They are only
	// set with Execute, and make the scenario tests run Execute against fakes of the dependencies.
	ScenarioCases []ScenarioCase
}

// Scenario given values with a meaning of their own; any other value is the result itself.
const (
	GivenPresent = "present" // the step's result is there: a zero value or an empty entity
	GivenAbsent  = "absent"  // the step's optional result is missing
	GivenError   = "error"   // the step's call fails
)

// Scenario then keys.
const (
	ThenExpectSuccess = "expect_success"
	ThenExpectError   = "expect_error"
)

// ScenarioCase is a scenario compiled for a use case's Execute: the input values, what the
// dependency of each call step returns, and the outcome Execute is expected to have.
type ScenarioCase struct {
	Scenario string
	// Values holds a value for every input: a string, int64, float64 or bool matching its type.
	// Inputs the scenario does not set hold their zero value.
	Values map[string]any
	// Stubs holds what the dependency of a call step returns, by step name. A call step without a
	// stub gets a present result.
	Stubs map[string]Stub
	// ExpectKind is the kind of the failure Execute is expected to return; it is "" when Execute
	// is expected to succeed or to return the error of ExpectStep.
	ExpectKind string
	// ExpectStep names the call step whose dependency error Execute is expected to return as is.
	ExpectStep string
	// ExpectMessage is the message of the failure Execute is expected to return; it is "" when the
	// message is not checked. It is set when a check step is expected to fail.
	ExpectMessage string
	// Outputs holds the expected value of some scalar outputs, by output name, when Execute is
	// expected to succeed: a string, int64, float64 or bool matching its type.
	Outputs map[string]any
}

// Stub is what the dependency of a call step returns in a scenario. With neither Absent nor
// Error, it returns Value, or a present result when Value is nil.
type Stub struct {
	Absent bool // the optional result is missing
	Error  bool // the call fails
	// Value is a scalar result: a string, int64, float64 or bool matching the result type, or a
	// map[string]string for a map(string) result.
	Value any
}

// Output is one contract output of a use case.
type Output struct {
	Name string // snake_case, as declared in the contract
	Type FieldType
}

// Step is one step of a use case's Execute. A call step calls a method of a dependency and binds
// its result, if any, to the step name; a fail step returns a Failure when its condition holds; a
// check step decodes a record into an entity and fails with FailInvalidInput when it does not
// decode.
type Step struct {
	Name string // snake_case
	// Call names the dependency a call step calls; it is "" for a fail or check step.
	Call string
	// Method is the signature of the dependency's method a call step calls.
	Method Method
	// Args holds the argument of each parameter of Method, in parameter order.
	Args []Expr
	// IfMissing is the failure a call step returns when its optional result is absent.
	IfMissing *Failure
	// When is the condition under which a fail step fails; its Type is TypeBool.
	When *Expr
	// Fail is the failure a fail step returns.
	Fail *Failure
	// Check is what a check step decodes.
	Check *Check
}

// Check is the record a check step decodes and the entity it decodes it into.
type Check struct {
	// Value is the record; its Type is TypeStringMap.
	Value Expr
	// Entity is the entity the record must decode into; it lives in the use case's domain.
	Entity Entity
	// IDKey is the record key holding the entity's id; it is "" for a value object.
	IDKey string
	// Label names the record in the failure message: the check expression when it is a bare
	// name, else the step name.
	Label string
}

// Failure is an error a use case returns on purpose: a kind the caller can act on, such as
// not_found, and a message.
type Failure struct {
	Kind    string
	Message string
}

// Failure kinds a use case can return. Execute returns FailInvalidInput when an invariant does
// not hold. An HTTP entry point maps them to the status codes 400, 401, 403, 404 and 409.
const (
	FailInvalidInput = "invalid_input"
	FailUnauthorized = "unauthorized"
	FailForbidden    = "forbidden"
	FailNotFound     = "not_found"
	FailConflict     = "conflict"
)

// FailureKinds lists the failure kinds, in the order the documentation gives them.
var FailureKinds = []string{FailInvalidInput, FailUnauthorized, FailForbidden, FailNotFound, FailConflict}

// ErrorName names the error type a use case's Execute returns for a Failure.
func ErrorName(useCase string) string {
	return useCase + "Error"
}

// OutputName names the type holding a use case's outputs.
func OutputName(useCase string) string {
	return useCase + "Output"
}

// StepVarName is the Go and TypeScript name of the local variable holding a step's result:
// lower camelCase, with a trailing underscore for a reserved word or a name the generated
// Execute uses itself.
func StepVarName(step string) string {
	name := MethodParamName(step)
	switch name {
	case "in", "input", "uc", "err", "out":
		return name + "_"
	}
	return name
}

// TypeOf is the value type of a field type: the scalar value types for string, int, double and
// bool, and the field type syntax, such as list(Photo), otherwise.
func TypeOf(t FieldType) ValueType {
	return ValueType(t.String())
}

// Scalar reports whether a value of type t can be used in a CEL expression: a string, int,
// double or bool.
func (t ValueType) Scalar() bool {
	switch t {
	case TypeString, TypeInt, TypeDouble, TypeBool:
		return true
	}
	return false
}

// ValueType is the type of an input or of an invariant expression. Step results and outputs can
// also have the type of any field, in the field type syntax (see TypeOf); such values can only be
// passed whole, by an OpInput or OpVar expression.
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
	OpVar        Op = "var"        // Value is the name of the step whose result it is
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
	OpSize       Op = "size"       // the number of code points in the string Args[0], or of elements in the list Args[0]
	OpStartsWith Op = "startsWith" // the string Args[0] starts with Args[1]
	OpEndsWith   Op = "endsWith"   // the string Args[0] ends with Args[1]
	OpContains   Op = "contains"   // the string Args[0] contains Args[1]
	OpIn         Op = "in"         // Args[0] equals one of Args[1:], which all have Args[0]'s type
	OpMap        Op = "map"        // a map(string) of key Args[2i] (a string literal) to value Args[2i+1]
	OpJoin       Op = "join"       // the elements of the list(string) Args[0], separated by Args[1]
)

// TypeStringList is the value type of a list(string) entity field in a presenter expression,
// which only OpJoin and OpSize take.
const TypeStringList ValueType = "list(string)"

// TypeStringMap is the value type of a map literal (OpMap): a map of strings.
const TypeStringMap ValueType = "map(string)"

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
	// Kind generates a working adapter of that kind (see internal/kinds) instead of one that only
	// extends Unimplemented<Port>; "" for none. TypeScript only.
	Kind string
	// Config holds the kind's settings, as configured; the generators apply the defaults.
	Config map[string]string
}

// CompositionRoot wires adapters into use cases.
type CompositionRoot struct {
	Name     string
	UseCases []UseCaseWiring // in configuration order
	Entry    *Entry          // how the application is run; nil for none
}

// Entry kinds a composition root can run its application as.
const (
	// EntryCLI runs one use case from the command line: JSON in, JSON out.
	EntryCLI = "cli"
	// EntryLambdaHTTP runs one use case as an AWS Lambda handler behind a Function URL (or an API
	// Gateway HTTP API): a JSON request body in, a JSON response with an HTTP status out.
	EntryLambdaHTTP = "lambda_http"
	// EntryLambdaS3Event runs one use case as an AWS Lambda handler for Amazon S3 event
	// notifications: once for each record, with the record's bucket and object as the input.
	EntryLambdaS3Event = "lambda_s3_event"
	// EntryBrowser runs one use case in a web page: once for each file the user adds, with the
	// file's name, type, size and object URL, and the token of the user who signed in, as the input.
	EntryBrowser = "browser"
)

// EntryKinds lists the entry kinds.
var EntryKinds = []string{EntryCLI, EntryLambdaHTTP, EntryLambdaS3Event, EntryBrowser}

// BrowserInputs maps the inputs a browser entry can give its use case, by snake_case name, to
// what they hold. They are all strings, except size, an int.
var BrowserInputs = map[string]string{
	"token":        "the token of the user who signed in",
	"file_name":    "the file's name",
	"content_type": "the file's type",
	"size":         "the file's size in bytes",
	"file_url":     "an object URL of the file, revoked once the use case is done",
}

// BrowserInputName returns the snake_case name of the browser input (BrowserInputs) whose
// property name is property, and whether there is one.
func BrowserInputName(property string) (string, bool) {
	for name := range BrowserInputs {
		if TSName(name) == property {
			return name, true
		}
	}
	return "", false
}

// EntryIsLambda reports whether an entry of the given kind runs on AWS Lambda, so its bundle gets
// a handler and the packages it loads at run time.
func EntryIsLambda(kind string) bool {
	return kind == EntryLambdaHTTP || kind == EntryLambdaS3Event
}

// EntrySymbol names the function an entry of the given kind generates: main for cli, handler for
// the Lambda entries. It is "" for an unknown kind.
func EntrySymbol(kind string) string {
	switch kind {
	case EntryCLI:
		return "main"
	case EntryLambdaHTTP, EntryLambdaS3Event:
		return "handler"
	case EntryBrowser:
		return "mount"
	}
	return ""
}

// EntrySymbols names every top-level symbol an entry of the given kind generates: its function
// (EntrySymbol) and, for browser, the attributes function, the page's reduce and run functions,
// and its PageState and PageEvent types. It is empty for an unknown kind.
func EntrySymbols(kind string) []string {
	if kind == EntryBrowser {
		return []string{"mount", "attributes", "reduce", "run", "PageState", "PageEvent"}
	}
	if symbol := EntrySymbol(kind); symbol != "" {
		return []string{symbol}
	}
	return nil
}

// HTTPStatus maps a failure kind to the HTTP status a lambda_http entry responds with. Kinds that
// are not failure kinds, such as internal, map to 500.
func HTTPStatus(kind string) int {
	switch kind {
	case FailInvalidInput:
		return 400
	case FailUnauthorized:
		return 401
	case FailForbidden:
		return 403
	case FailNotFound:
		return 404
	case FailConflict:
		return 409
	}
	return 500
}

// Entry runs one of a composition root's use cases. HasInput and HasOutput describe the use case's
// generated execute method; the code client reads them from the generated code.
type Entry struct {
	Kind      string
	UseCase   string
	HasInput  bool
	HasOutput bool
	// Auth names the adapter that verifies a lambda_http request's bearer token; "" for none. Its
	// verify(token) resolves to the token's claims, or to undefined when the token isn't valid.
	Auth string
	// SignIn names the adapter a browser entry signs the user in with; "" for none. Its
	// signIn(username, password) resolves to a token, or to undefined when the password is wrong.
	SignIn string
	// Inputs are the property names of the use case's input, in the order it declares them; the
	// code client reads them from the generated code.
	Inputs []string
	// Environment names the adapters a browser entry constructs that declare the environment
	// variables they read, in a static environment property; the code client reads them from the
	// generated code. The entry passes them the environment; it constructs the others with no
	// arguments.
	Environment []string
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
