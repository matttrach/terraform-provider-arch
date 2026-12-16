// Copyright matttrach 2026

package code_client

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ast/go_ast"
	"github.com/matttrach/terraform-provider-arch/internal/ast/ts_ast"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/kinds"
)

// OsCodeClient edits real files with go_ast (Go) or the ts-morph sidecar (TypeScript).
type OsCodeClient struct{}

var _ CodeClient = &OsCodeClient{} // make sure the OsCodeClient implements the CodeClient

func (c *OsCodeClient) WriteEntity(path string, language string, entity ir.Entity) error {
	if err := ensureDir(path); err != nil {
		return err
	}
	// Every symbol the entity could own is removed, so dropping its last constraint also drops
	// its validation error type.
	symbols := EntitySymbols(language, entity.Name, true)
	if language == "typescript" {
		if err := upsertTS(path, symbols, func() error { return ts_ast.GenerateEntity(path, entity) }); err != nil {
			return fmt.Errorf("TS AST error: %w", err)
		}
		return nil
	}
	var genErr error
	if err := editGoFile(path, entity.Domain, func(e *go_ast.Editor) {
		for _, symbol := range symbols {
			e.RemoveSymbol(symbol)
		}
		genErr = e.GenerateEntity(entity)
	}); err != nil {
		return err
	}
	if genErr != nil {
		return fmt.Errorf("AST error: %w", genErr)
	}
	return nil
}

// WritePort upserts the port interface and its Unimplemented<Port> in the file at path.
func (c *OsCodeClient) WritePort(path string, language string, port ir.Port) error {
	if err := ensureDir(path); err != nil {
		return err
	}
	unimplemented := ir.UnimplementedName(port.Name)
	if language == "typescript" {
		if err := upsertTS(path, []string{port.Name, unimplemented}, func() error {
			if err := ts_ast.GeneratePort(path, port); err != nil {
				return err
			}
			return ts_ast.GeneratePortUnimplemented(path, port)
		}); err != nil {
			return fmt.Errorf("TS AST error: %w", err)
		}
		return nil
	}
	var genErr error
	if err := editGoFile(path, port.Domain, func(e *go_ast.Editor) {
		e.RemoveSymbol(port.Name)
		e.RemoveSymbol(unimplemented)
		if genErr = e.GeneratePort(port); genErr == nil {
			genErr = e.GeneratePortUnimplemented(port)
		}
	}); err != nil {
		return err
	}
	if genErr != nil {
		return fmt.Errorf("AST error: %w", genErr)
	}
	return nil
}

// WritePortFake upserts the port's Fake<Port> test double in the file at path, which sits in the
// <domain>test directory beside the domain (domain/<domain>/<domain>test/), creating it if needed.
func (c *OsCodeClient) WritePortFake(path string, language string, port ir.Port) error {
	if err := ensureDir(path); err != nil {
		return err
	}
	symbol := ir.FakeName(port.Name)
	if language == "typescript" {
		if err := upsertTS(path, []string{symbol}, func() error { return ts_ast.GeneratePortFake(path, port) }); err != nil {
			return fmt.Errorf("TS AST error: %w", err)
		}
		return nil
	}
	// The fake imports the port's package, so its path comes from the target's go.mod.
	modulePath, err := targetImportPath(path, 3)
	if err != nil {
		return fmt.Errorf("resolving the target Go module: %w", err)
	}
	var genErr error
	if err := editGoFile(path, port.Domain+"test", func(e *go_ast.Editor) {
		e.RemoveSymbol(symbol)
		genErr = e.GeneratePortFake(port, modulePath)
	}); err != nil {
		return err
	}
	if genErr != nil {
		return fmt.Errorf("AST error: %w", genErr)
	}
	return nil
}

func (c *OsCodeClient) WriteUseCase(path string, language string, uc *ir.UseCase) error {
	if language == "typescript" {
		if err := ensureDir(path); err != nil {
			return err
		}
		symbols := []string{uc.Name, InputSymbol(uc.Name), ir.OutputName(uc.Name), ir.ErrorName(uc.Name)}
		if err := upsertTS(path, symbols, func() error {
			if err := ts_ast.GenerateUseCase(path, uc); err != nil {
				return err
			}
			if HasInput(uc) {
				if err := ts_ast.GenerateUseCaseInput(path, uc); err != nil {
					return err
				}
			}
			if uc.Execute {
				return ts_ast.GenerateUseCaseResults(path, uc)
			}
			return nil
		}); err != nil {
			return fmt.Errorf("TS AST error: %w", err)
		}
		return nil
	}
	// Ports live in uc.Module when set, otherwise in the target's own module (read from its go.mod).
	modulePath, err := portImportPath(path, uc.Module)
	if err != nil {
		return err
	}
	if err := ensureDir(path); err != nil {
		return err
	}
	var genErr error
	if err := editGoFile(path, "application", func(e *go_ast.Editor) {
		e.RemoveSymbol(uc.Name)
		e.RemoveSymbol(ConstructorSymbol(language, uc.Name))
		e.RemoveSymbol(InputSymbol(uc.Name))
		e.RemoveSymbol(ir.OutputName(uc.Name))
		e.RemoveSymbol(ir.ErrorName(uc.Name))
		if genErr = e.GenerateUseCase(uc, modulePath); genErr != nil {
			return
		}
		if HasInput(uc) {
			if genErr = e.GenerateUseCaseInput(uc); genErr != nil {
				return
			}
		}
		if uc.Execute {
			genErr = e.GenerateUseCaseResults(uc)
		}
	}); err != nil {
		return err
	}
	if genErr != nil {
		return fmt.Errorf("AST error: %w", genErr)
	}
	return nil
}

// WriteUseCaseTest writes one test function holding every scenario, named by TestSymbol, and the
// InputTestSymbol when HasInputTest. When RunsExecute, each scenario runs Execute.
func (c *OsCodeClient) WriteUseCaseTest(path string, language string, uc *ir.UseCase, scenarios []ir.Scenario) error {
	if err := ensureDir(path); err != nil {
		return err
	}
	symbol := TestSymbol(language, uc.Name)
	inputSymbol := InputTestSymbol(language, uc.Name)
	runs := RunsExecute(language, uc)
	if language == "typescript" {
		if err := upsertTS(path, []string{symbol, inputSymbol}, func() error {
			if runs {
				if err := ts_ast.GenerateUseCaseScenarios(path, uc); err != nil {
					return err
				}
			} else if err := ts_ast.GenerateUseCaseTest(path, uc, scenarios); err != nil {
				return err
			}
			if HasInputTest(uc) {
				return ts_ast.GenerateUseCaseInputTest(path, uc)
			}
			return nil
		}); err != nil {
			return fmt.Errorf("TS AST test error: %w", err)
		}
		return nil
	}
	// The input and scenario tests import the application package, so its path comes from the
	// target's go.mod; the fakes live beside the ports.
	var modulePath, portModule string
	if HasInputTest(uc) || runs {
		var err error
		if modulePath, err = targetImportPath(path, 1); err != nil {
			return fmt.Errorf("resolving the target Go module: %w", err)
		}
	}
	if runs {
		var err error
		if portModule, err = portImportPath(path, uc.Module); err != nil {
			return err
		}
	}
	var genErr error
	if err := editGoFile(path, "application_test", func(e *go_ast.Editor) {
		e.RemoveSymbol(symbol)
		e.RemoveSymbol(inputSymbol)
		if runs {
			genErr = e.GenerateUseCaseScenarios(uc, modulePath, portModule)
		} else {
			e.GenerateUseCaseTest(uc, scenarios)
		}
		if HasInputTest(uc) && genErr == nil {
			genErr = e.GenerateUseCaseInputTest(uc, modulePath)
		}
	}); err != nil {
		return err
	}
	if genErr != nil {
		return fmt.Errorf("AST error: %w", genErr)
	}
	return nil
}

func (c *OsCodeClient) WritePresenter(path string, language string, presenter ir.Presenter) error {
	if language != "typescript" {
		return fmt.Errorf("presenters are TypeScript only; presenter %s is %s", presenter.Name, language)
	}
	if err := ensureDir(path); err != nil {
		return err
	}
	// The const object is removed even without a source, so dropping the source drops it too.
	symbols := []string{presenter.Name, ir.PresenterConstName(presenter.Name)}
	if err := upsertTS(path, symbols, func() error { return ts_ast.GeneratePresenter(path, presenter) }); err != nil {
		return fmt.Errorf("TS AST error: %w", err)
	}
	return nil
}

func (c *OsCodeClient) WritePresenterTest(path string, language string, presenter ir.Presenter) error {
	if language != "typescript" {
		return fmt.Errorf("presenters are TypeScript only; presenter %s is %s", presenter.Name, language)
	}
	if err := ensureDir(path); err != nil {
		return err
	}
	if err := upsertTS(path, []string{presenter.Name}, func() error { return ts_ast.GeneratePresenterTest(path, presenter) }); err != nil {
		return fmt.Errorf("TS AST test error: %w", err)
	}
	return nil
}

func (c *OsCodeClient) WriteAdapterTest(path string, language string, adapter ir.Adapter) error {
	if language != "typescript" {
		return fmt.Errorf("adapter kinds are TypeScript only; adapter %s is %s", adapter.Name, language)
	}
	if err := ensureDir(path); err != nil {
		return err
	}
	if err := upsertTS(path, []string{adapter.Name}, func() error { return ts_ast.GenerateAdapterTest(path, adapter) }); err != nil {
		return fmt.Errorf("TS AST test error: %w", err)
	}
	return nil
}

func (c *OsCodeClient) WriteAdapter(path string, language string, adapter ir.Adapter) error {
	if language == "typescript" {
		if err := ensureDir(path); err != nil {
			return err
		}
		if err := upsertTS(path, []string{adapter.Name}, func() error { return ts_ast.GenerateAdapter(path, adapter) }); err != nil {
			return fmt.Errorf("TS AST error: %w", err)
		}
		return nil
	}
	if adapter.Kind != "" {
		return fmt.Errorf("adapter kinds are TypeScript only; adapter %s is %s", adapter.Name, language)
	}
	// The port lives in adapter.Module when set, otherwise in the target's own module (read from its go.mod).
	modulePath, err := portImportPath(path, adapter.Module)
	if err != nil {
		return err
	}
	if err := ensureDir(path); err != nil {
		return err
	}
	var genErr error
	if err := editGoFile(path, "adapters", func(e *go_ast.Editor) {
		e.RemoveSymbol(adapter.Name)
		genErr = e.GenerateAdapter(adapter, modulePath)
	}); err != nil {
		return err
	}
	if genErr != nil {
		return fmt.Errorf("AST error: %w", genErr)
	}
	return nil
}

func (c *OsCodeClient) WriteCompositionRoot(path string, language string, root ir.CompositionRoot) error {
	entryKind := ""
	if root.Entry != nil {
		entryKind = root.Entry.Kind
	}
	symbols := CompositionRootSymbols(language, root.Name, entryKind)
	if language == "typescript" {
		if root.Entry != nil {
			entry := *root.Entry
			ucFile := filepath.Join(filepath.Dir(filepath.Dir(path)), "application", entry.UseCase+".ts")
			shape, err := ts_ast.DescribeExecute(ucFile, entry.UseCase)
			if err != nil {
				return fmt.Errorf("TS AST error: %w", err)
			}
			if !shape.Found {
				return fmt.Errorf("composition root %s runs use case %s, which has no execute method in %s: give the use case steps or a result",
					root.Name, entry.UseCase, filepath.ToSlash(filepath.Join("application", entry.UseCase+".ts")))
			}
			entry.HasInput, entry.HasOutput = shape.HasInput, shape.HasOutput
			if entry.Kind == ir.EntryBrowser {
				if err := describeBrowserEntry(filepath.Dir(filepath.Dir(path)), root, &entry, shape.Inputs); err != nil {
					return err
				}
			}
			root.Entry = &entry
		}
		if err := ensureDir(path); err != nil {
			return err
		}
		// Every entry symbol is removed, so dropping the entry or changing its kind removes the
		// old ones.
		if err := upsertTS(path, compositionRootRemovals(root.Name), func() error { return ts_ast.GenerateCompositionRoot(path, root) }); err != nil {
			return fmt.Errorf("TS AST error: %w", err)
		}
		specPath := CompositionRootTestPath(path)
		if root.Entry == nil || root.Entry.Kind != ir.EntryBrowser {
			return removeTS(specPath, root.Name)
		}
		if err := upsertTS(specPath, []string{root.Name}, func() error { return ts_ast.GenerateCompositionRootTest(specPath, root) }); err != nil {
			return fmt.Errorf("TS AST error: %w", err)
		}
		return nil
	}
	// Use cases and adapters live in the target's own module, so import paths come from its go.mod.
	modulePath, err := targetImportPath(path, 2)
	if err != nil {
		return fmt.Errorf("resolving the target Go module: %w", err)
	}
	if err := ensureDir(path); err != nil {
		return err
	}
	return editGoFile(path, "main", func(e *go_ast.Editor) {
		for _, symbol := range symbols {
			e.RemoveSymbol(symbol)
		}
		e.GenerateCompositionRoot(root, modulePath)
	})
}

// describeBrowserEntry fills in a browser entry from the target at targetRoot: the inputs its use
// case takes, which must be among ir.BrowserInputs, with a token exactly when it has sign_in, and
// the adapters it constructs that read the environment. Those adapters must import nothing from
// node:, which browsers lack.
func describeBrowserEntry(targetRoot string, root ir.CompositionRoot, entry *ir.Entry, inputs []string) error {
	entry.Inputs = nil
	if entry.HasInput {
		entry.Inputs = inputs
	}
	allowed := make([]string, 0, len(ir.BrowserInputs))
	for name := range ir.BrowserInputs {
		allowed = append(allowed, name)
	}
	slices.Sort(allowed)
	token := false
	for _, input := range entry.Inputs {
		name, ok := ir.BrowserInputName(input)
		if !ok {
			return fmt.Errorf("composition root %s has a browser entry, but use case %s takes input %s, which a browser entry can't give: its input must be among %s",
				root.Name, entry.UseCase, snakeName(input), strings.Join(allowed, ", "))
		}
		token = token || name == "token"
	}
	if token && entry.SignIn == "" {
		return fmt.Errorf("composition root %s has a browser entry without sign_in, but use case %s takes a token: set sign_in to the adapter the user signs in with",
			root.Name, entry.UseCase)
	}
	if !token && entry.SignIn != "" {
		return fmt.Errorf("composition root %s has a browser entry with sign_in, but use case %s takes no token: give its input a token, or drop sign_in",
			root.Name, entry.UseCase)
	}
	var adapters []string
	for _, uc := range root.UseCases {
		if uc.Name == entry.UseCase {
			for _, adapter := range uc.Bindings {
				adapters = append(adapters, adapter)
			}
		}
	}
	if entry.SignIn != "" {
		adapters = append(adapters, entry.SignIn)
	}
	slices.Sort(adapters)
	adapters = slices.Compact(adapters)
	entry.Environment = nil
	for _, adapter := range adapters {
		shape, err := ts_ast.DescribeAdapter(filepath.Join(targetRoot, "adapters", adapter+".ts"), adapter)
		if err != nil {
			return fmt.Errorf("TS AST error: %w", err)
		}
		for _, module := range shape.Imports {
			if strings.HasPrefix(module, "node:") {
				return fmt.Errorf("composition root %s has a browser entry, but adapter %s imports %s, which browsers lack: use an adapter of a kind that runs in browsers (%s), or a hand-written one that imports no node: module",
					root.Name, adapter, module, strings.Join(kinds.BrowserNames(), ", "))
			}
		}
		if shape.Environment {
			entry.Environment = append(entry.Environment, adapter)
		}
	}
	return nil
}

// snakeName returns the snake_case form of a camelCase property name.
func snakeName(property string) string {
	var b strings.Builder
	for _, r := range property {
		if r >= 'A' && r <= 'Z' {
			b.WriteByte('_')
			r += 'a' - 'A'
		}
		b.WriteRune(r)
	}
	return b.String()
}

// upsertTS removes the symbols before generating them, because the TS generators only add what
// is missing and would otherwise keep stale members (for example, a scenario that was removed).
func upsertTS(path string, symbols []string, generate func() error) error {
	for _, symbol := range symbols {
		if _, _, err := ts_ast.RemoveSymbol(path, symbol); err != nil {
			return err
		}
	}
	return generate()
}

func ensureDir(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("staging IO error: %w", err)
	}
	return nil
}

// portImportPath returns the Go import path of the module owning the ports used by file, which
// sits one directory below the target root (application/<name>.go, adapters/<name>.go). That is
// module when set (ports in another repository), otherwise the target's own import path.
func portImportPath(file, module string) (string, error) {
	if module != "" {
		return module, nil
	}
	modulePath, err := targetImportPath(file, 1)
	if err != nil {
		return "", fmt.Errorf("resolving the target Go module: %w", err)
	}
	return modulePath, nil
}

// targetImportPath returns the Go import path of the target root, given a file that sits depth
// directories below it: application/<name>.go and adapters/<name>.go are 1, cmd/<name>/main.go
// is 2. The target may be a subdirectory of its module, so this is the module path from go.mod
// joined with the target's path inside the module.
func targetImportPath(file string, depth int) (string, error) {
	dir := filepath.Dir(file)
	for range depth {
		dir = filepath.Dir(dir)
	}
	return go_ast.ImportPath(dir)
}

func (c *OsCodeClient) Locate(path string, symbol string) (int, int, error) {
	if isTypeScript(path) {
		start, end, found, err := ts_ast.LocateSymbol(path, symbol)
		if err != nil {
			return 0, 0, fmt.Errorf("TS AST error: %w", err)
		}
		if !found {
			return 0, 0, ErrSymbolNotFound
		}
		return start, end, nil
	}
	src, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return 0, 0, ErrSymbolNotFound
	}
	if err != nil {
		return 0, 0, fmt.Errorf("read error: %w", err)
	}
	start, end, found, err := go_ast.LocateSymbol(src, symbol)
	if err != nil {
		return 0, 0, fmt.Errorf("AST parse error: %w", err)
	}
	if !found {
		return 0, 0, ErrSymbolNotFound
	}
	return start, end, nil
}

func (c *OsCodeClient) Inspect(path string, symbol string) (int, int, string, error) {
	start, end, err := c.Locate(path, symbol)
	if err != nil {
		return 0, 0, "", err
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, "", fmt.Errorf("read error: %w", err)
	}
	return start, end, Digest(src, start, end), nil
}

func (c *OsCodeClient) Remove(path string, symbol string) error {
	if isTypeScript(path) {
		return removeTS(path, symbol)
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil
	}
	editor, err := go_ast.ParseFile(path)
	if err != nil {
		return fmt.Errorf("AST parse error: %w", err)
	}
	if !editor.RemoveSymbol(symbol) {
		return nil
	}
	if editor.IsEmpty() {
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("remove error: %w", err)
		}
		return nil
	}
	if err := editor.SaveToFile(path); err != nil {
		return fmt.Errorf("AST save error: %w", err)
	}
	return nil
}

// removeTS removes symbol through the sidecar, and deletes the file if only imports remain. A
// missing file has nothing to remove.
func removeTS(path string, symbol string) error {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil
	}
	removed, empty, err := ts_ast.RemoveSymbol(path, symbol)
	if err != nil {
		return fmt.Errorf("TS AST error: %w", err)
	}
	if removed && empty {
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("remove error: %w", err)
		}
	}
	return nil
}

func isTypeScript(path string) bool {
	return strings.HasSuffix(path, ".ts")
}

// editGoFile parses path (or starts a new file in pkgName), applies edit, and saves it.
func editGoFile(path string, pkgName string, edit func(*go_ast.Editor)) error {
	var editor *go_ast.Editor
	var err error
	if _, statErr := os.Stat(path); os.IsNotExist(statErr) {
		editor, err = go_ast.NewFile(pkgName)
		if err != nil {
			return fmt.Errorf("AST error: %w", err)
		}
	} else {
		editor, err = go_ast.ParseFile(path)
		if err != nil {
			return fmt.Errorf("AST parse error: %w", err)
		}
	}

	edit(editor)

	if err := editor.SaveToFile(path); err != nil {
		return fmt.Errorf("AST save error: %w", err)
	}
	return nil
}
