// Copyright matttrach 2026

// Package code_client writes generated code fragments into source files
// behind a small interface so resources can be unit-tested with an in-memory
// implementation. Path derivation stays in the resources; the client only
// dispatches to the language-specific AST editor.
package code_client

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// Digest is the hex SHA-256 of lines start..end (1-based, inclusive) of src. Carriage returns
// are dropped first so a checkout with CRLF line endings hashes like one with LF. A range past
// the end of src is clamped.
func Digest(src []byte, start int, end int) string {
	lines := strings.Split(strings.ReplaceAll(string(src), "\r", ""), "\n")
	if start < 1 {
		start = 1
	}
	if end > len(lines) {
		end = len(lines)
	}
	var span string
	if start <= end {
		span = strings.Join(lines[start-1:end], "\n")
	}
	sum := sha256.Sum256([]byte(span))
	return hex.EncodeToString(sum[:])
}

// ErrSymbolNotFound is returned by Locate when the file or the symbol does not exist.
var ErrSymbolNotFound = errors.New("symbol not found")

// TestSymbol names the single test function that holds a use case's scenarios:
// `Test<Name>` in Go, and the `describe("<Name>")` block (symbol `<Name>`) in TypeScript.
func TestSymbol(language string, useCase string) string {
	if language == "typescript" {
		return useCase
	}
	return "Test" + useCase
}

// ConstructorSymbol names the use case's constructor when it is a separate symbol:
// `New<Name>` in Go. It is "" in TypeScript, where the constructor is part of the class.
func ConstructorSymbol(language string, useCase string) string {
	if language == "typescript" {
		return ""
	}
	return "New" + useCase
}

// InputSymbol names the type holding a use case's inputs and invariants: `<Name>Input`, a struct
// with its methods in Go and a class in TypeScript.
func InputSymbol(useCase string) string {
	return useCase + "Input"
}

// InputTestSymbol names the test that checks a use case's invariants against each scenario:
// `Test<Name>Input` in Go, and the `describe("<Name>Input")` block in TypeScript.
func InputTestSymbol(language string, useCase string) string {
	return TestSymbol(language, InputSymbol(useCase))
}

// HasInput reports whether the use case gets an InputSymbol: it has inputs or invariants.
func HasInput(uc *ir.UseCase) bool {
	return len(uc.Inputs) > 0 || len(uc.Invariants) > 0
}

// HasInputTest reports whether the use case gets an InputTestSymbol: it has invariants and
// scenarios to check them against.
func HasInputTest(uc *ir.UseCase) bool {
	return len(uc.Invariants) > 0 && len(uc.InvariantCases) > 0
}

// RunsExecute reports whether the scenario test of a use case runs its Execute against fakes of
// the dependencies: it generates Execute and has scenario cases. A TypeScript test only does when
// the ports are the target's own, since Node can't import the fakes of another package's .ts
// files; otherwise the test only records the scenarios.
func RunsExecute(language string, uc *ir.UseCase) bool {
	if !uc.Execute || len(uc.ScenarioCases) == 0 {
		return false
	}
	return language != "typescript" || uc.Module == ""
}

// HasOutput reports whether the use case gets a <Name>Output type (see ir.OutputName): it
// generates Execute and has outputs. With Execute it always gets a <Name>Error (see ir.ErrorName).
func HasOutput(uc *ir.UseCase) bool {
	return uc.Execute && len(uc.Outputs) > 0
}

// EntitySymbols names every symbol an entity owns: the `<Name>` struct, its `New<Name>`
// constructor, its `<Name>FromRecord` decoder and its `<Name>RecordError` type in Go; the
// `<Name>` class, which holds its constructor and fromRecord, and its `<Name>RecordError` class in
// TypeScript. A constrained entity also owns its `<Name>ValidationError` type.
func EntitySymbols(language string, name string, constrained bool) []string {
	symbols := []string{name, "New" + name, ir.FromRecordName(name), ir.RecordErrorName(name)}
	if language == "typescript" {
		symbols = []string{name, ir.RecordErrorName(name)}
	}
	if constrained {
		symbols = append(symbols, ir.ValidationErrorName(name))
	}
	return symbols
}

// PresenterSymbols names every symbol a presenter owns: its class and, when it reads its output
// from a source, the const object of one function per view.
func PresenterSymbols(presenter ir.Presenter) []string {
	if presenter.Source != nil {
		return []string{presenter.Name, ir.PresenterConstName(presenter.Name)}
	}
	return []string{presenter.Name}
}

// CompositionRootSymbols names every symbol a composition root owns: the `<Name>` struct, its
// `New<Name>` constructor and `main` in Go; the `<Name>` interface and its `create<Name>`
// factory in TypeScript, and the entry's symbols (ir.EntrySymbols) when it has an entry of the
// given kind ("" for none): `main` with the guard that runs it, `handler`, or the page of a
// browser entry.
func CompositionRootSymbols(language string, name string, entryKind string) []string {
	if language == "typescript" {
		return append([]string{name, "create" + name}, ir.EntrySymbols(entryKind)...)
	}
	return []string{name, "New" + name, "main"}
}

// CompositionRootTestPath returns the path of the spec of the TypeScript composition root at path,
// <Name>.spec.ts beside it, which a browser entry has. Its symbol is the root's name.
func CompositionRootTestPath(path string) string {
	return strings.TrimSuffix(path, ".ts") + ".spec.ts"
}

// compositionRootRemovals names every symbol a TypeScript composition root may own, whatever its
// entry, so regenerating it drops the symbols of an entry that was removed or changed kind.
func compositionRootRemovals(name string) []string {
	symbols := []string{name, "create" + name}
	for _, kind := range ir.EntryKinds {
		for _, symbol := range ir.EntrySymbols(kind) {
			if !slices.Contains(symbols, symbol) {
				symbols = append(symbols, symbol)
			}
		}
	}
	return symbols
}

type CodeClient interface {
	// WriteEntity upserts the entity's declarations in the file at path, creating it if needed.
	WriteEntity(path string, language string, entity ir.Entity) error
	// WritePort upserts the port's interface in the file at path, creating it if needed.
	WritePort(path string, language string, port ir.Port) error
	// WritePortFake upserts the port's Fake<Port> test double in the file at path, creating it if needed.
	WritePortFake(path string, language string, port ir.Port) error
	// WriteUseCase upserts the use case's declarations (and its ConstructorSymbol, if any)
	// in the file at path, creating it if needed. Its InputSymbol is written when HasInput,
	// and removed otherwise; likewise its <Name>Output when HasOutput and its <Name>Error
	// when uc.Execute.
	WriteUseCase(path string, language string, uc *ir.UseCase) error
	// WriteUseCaseTest upserts the use case's scenario tests in the file at path, creating it if needed.
	// Its InputTestSymbol is written when HasInputTest, and removed otherwise.
	WriteUseCaseTest(path string, language string, uc *ir.UseCase, scenarios []ir.Scenario) error
	// WriteAdapter upserts the adapter's declarations in the file at path, creating it if needed.
	WriteAdapter(path string, language string, adapter ir.Adapter) error
	// WriteAdapterTest upserts the spec of an adapter with a kind, named after the adapter, in the
	// file at path, creating it if needed. Kinds are TypeScript only.
	WriteAdapterTest(path string, language string, adapter ir.Adapter) error
	// WritePresenter upserts the presenter's PresenterSymbols in the file at path, creating it if
	// needed. Presenters are TypeScript only.
	WritePresenter(path string, language string, presenter ir.Presenter) error
	// WritePresenterTest upserts the spec of a presenter, named after the presenter, in the file
	// at path, creating it if needed. Presenters are TypeScript only.
	WritePresenterTest(path string, language string, presenter ir.Presenter) error
	// WriteCompositionRoot upserts every one of the root's CompositionRootSymbols in the file
	// at path, creating it if needed. An entry's use case must have an execute method in the
	// target (application/<UseCase>.ts beside the root's directory); its shape fills in the entry's
	// HasInput and HasOutput. A browser entry also gets its spec, named after the root, at
	// CompositionRootTestPath; any other entry has it removed. Its use case's input must be among
	// ir.BrowserInputs, with a token exactly when the entry has sign_in, and the adapters it
	// constructs must import nothing from node:.
	WriteCompositionRoot(path string, language string, root ir.CompositionRoot) error
	// Locate returns the 1-based, inclusive line span of symbol in the file at path,
	// or ErrSymbolNotFound when the file or symbol is missing.
	Locate(path string, symbol string) (start int, end int, err error)
	// Inspect is Locate plus the Digest of the symbol's lines, so callers can tell whether the
	// fragment was edited since it was generated.
	Inspect(path string, symbol string) (start int, end int, digest string, err error)
	// Remove deletes symbol from the file at path, deleting the file once nothing is left.
	// A missing file or symbol is not an error.
	Remove(path string, symbol string) error
}
