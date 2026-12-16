// Copyright matttrach 2026

package code_client

import (
	"fmt"
	"slices"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// fragmentLines is the deterministic height of every fragment the memory client writes.
const fragmentLines = 10

// LineRange is the 1-based, inclusive span of a fragment in its file.
type LineRange struct {
	Start int
	End   int
}

// MemoryCodeClient records fragments as "<path>#<symbol>" keys with deterministic line ranges.
// The first fragment in a file starts at line 3 (after the package clause and a blank line);
// each later fragment starts two lines after the previous one ends.
// Writing a symbol that already exists keeps its range.
type MemoryCodeClient struct {
	Fragments map[string]LineRange
	// Order holds the symbols of each path in insertion order.
	Order map[string][]string
	// Entities holds a copy of the last entity written to each path.
	Entities map[string]ir.Entity
	// Ports holds a copy of the last port written to each path.
	Ports map[string]ir.Port
	// UseCases holds a copy of the last use case written to each path.
	UseCases map[string]ir.UseCase
	// Adapters holds the last adapter written to each path.
	Adapters map[string]ir.Adapter
	// AdapterTests holds the last adapter whose spec was written to each path.
	AdapterTests map[string]ir.Adapter
	// Presenters holds the last presenter written to each path.
	Presenters map[string]ir.Presenter
	// PresenterTests holds the last presenter whose spec was written to each path.
	PresenterTests map[string]ir.Presenter
	// TestScenarios holds a copy of the last scenarios written to each use case test path.
	TestScenarios map[string][]ir.Scenario
	// CompositionRoots holds a copy of the last composition root written to each path.
	CompositionRoots map[string]ir.CompositionRoot
	// Edited counts the Tamper calls on each fragment key since the symbol was last written.
	Edited map[string]int
}

var _ CodeClient = &MemoryCodeClient{} // make sure the MemoryCodeClient implements the CodeClient

func (c *MemoryCodeClient) WriteEntity(path string, language string, entity ir.Entity) error {
	if c.Entities == nil {
		c.Entities = make(map[string]ir.Entity)
	}
	c.Entities[path] = ir.Entity{
		Name: entity.Name, Domain: entity.Domain, ValueObject: entity.ValueObject,
		Fields: slices.Clone(entity.Fields), Constraints: slices.Clone(entity.Constraints),
	}
	constrained := len(entity.Constraints) > 0
	for _, symbol := range EntitySymbols(language, entity.Name, constrained) {
		c.add(path, symbol)
	}
	if !constrained {
		_ = c.Remove(path, ir.ValidationErrorName(entity.Name))
	}
	return nil
}

func (c *MemoryCodeClient) WritePort(path string, _ string, port ir.Port) error {
	if c.Ports == nil {
		c.Ports = make(map[string]ir.Port)
	}
	c.Ports[path] = ir.Port{Name: port.Name, Domain: port.Domain, Methods: slices.Clone(port.Methods)}
	c.add(path, port.Name)
	c.add(path, ir.UnimplementedName(port.Name))
	return nil
}

func (c *MemoryCodeClient) WritePortFake(path string, _ string, port ir.Port) error {
	c.add(path, ir.FakeName(port.Name))
	return nil
}

func (c *MemoryCodeClient) WriteUseCase(path string, language string, uc *ir.UseCase) error {
	if c.UseCases == nil {
		c.UseCases = make(map[string]ir.UseCase)
	}
	c.UseCases[path] = *uc
	c.add(path, uc.Name)
	if ctor := ConstructorSymbol(language, uc.Name); ctor != "" {
		c.add(path, ctor)
	}
	if HasInput(uc) {
		c.add(path, InputSymbol(uc.Name))
	} else {
		_ = c.Remove(path, InputSymbol(uc.Name))
	}
	if HasOutput(uc) {
		c.add(path, ir.OutputName(uc.Name))
	} else {
		_ = c.Remove(path, ir.OutputName(uc.Name))
	}
	if uc.Execute {
		c.add(path, ir.ErrorName(uc.Name))
	} else {
		_ = c.Remove(path, ir.ErrorName(uc.Name))
	}
	return nil
}

func (c *MemoryCodeClient) WriteUseCaseTest(path string, language string, uc *ir.UseCase, scenarios []ir.Scenario) error {
	if c.TestScenarios == nil {
		c.TestScenarios = make(map[string][]ir.Scenario)
	}
	c.TestScenarios[path] = slices.Clone(scenarios)
	c.add(path, TestSymbol(language, uc.Name))
	if HasInputTest(uc) {
		c.add(path, InputTestSymbol(language, uc.Name))
	} else {
		_ = c.Remove(path, InputTestSymbol(language, uc.Name))
	}
	return nil
}

func (c *MemoryCodeClient) WriteAdapter(path string, _ string, adapter ir.Adapter) error {
	if c.Adapters == nil {
		c.Adapters = make(map[string]ir.Adapter)
	}
	c.Adapters[path] = adapter
	c.add(path, adapter.Name)
	return nil
}

func (c *MemoryCodeClient) WriteAdapterTest(path string, _ string, adapter ir.Adapter) error {
	if c.AdapterTests == nil {
		c.AdapterTests = make(map[string]ir.Adapter)
	}
	c.AdapterTests[path] = adapter
	c.add(path, adapter.Name)
	return nil
}

func (c *MemoryCodeClient) WritePresenter(path string, _ string, presenter ir.Presenter) error {
	if c.Presenters == nil {
		c.Presenters = make(map[string]ir.Presenter)
	}
	c.Presenters[path] = presenter
	_ = c.Remove(path, ir.PresenterConstName(presenter.Name))
	for _, symbol := range PresenterSymbols(presenter) {
		c.add(path, symbol)
	}
	return nil
}

func (c *MemoryCodeClient) WritePresenterTest(path string, _ string, presenter ir.Presenter) error {
	if c.PresenterTests == nil {
		c.PresenterTests = make(map[string]ir.Presenter)
	}
	c.PresenterTests[path] = presenter
	c.add(path, presenter.Name)
	return nil
}

func (c *MemoryCodeClient) WriteCompositionRoot(path string, language string, root ir.CompositionRoot) error {
	if c.CompositionRoots == nil {
		c.CompositionRoots = make(map[string]ir.CompositionRoot)
	}
	recorded := ir.CompositionRoot{Name: root.Name}
	if root.Entry != nil {
		entry := *root.Entry
		recorded.Entry = &entry
	}
	for _, uc := range root.UseCases {
		wiring := ir.UseCaseWiring{Name: uc.Name}
		if uc.Bindings != nil {
			wiring.Bindings = make(map[string]string, len(uc.Bindings))
			for dep, adapter := range uc.Bindings {
				wiring.Bindings[dep] = adapter
			}
		}
		recorded.UseCases = append(recorded.UseCases, wiring)
	}
	c.CompositionRoots[path] = recorded
	entryKind := ""
	if root.Entry != nil {
		entryKind = root.Entry.Kind
	}
	symbols := CompositionRootSymbols(language, root.Name, entryKind)
	// As on disk, an entry's symbols replace those of the entry it had before, and only a browser
	// entry has a spec.
	for _, kind := range ir.EntryKinds {
		for _, symbol := range ir.EntrySymbols(kind) {
			if !slices.Contains(symbols, symbol) {
				_ = c.Remove(path, symbol)
			}
		}
	}
	for _, symbol := range symbols {
		c.add(path, symbol)
	}
	if language == "typescript" && entryKind == ir.EntryBrowser {
		c.add(CompositionRootTestPath(path), root.Name)
	} else {
		_ = c.Remove(CompositionRootTestPath(path), root.Name)
	}
	return nil
}

// Key returns the map key for a fragment.
func Key(path string, symbol string) string {
	return path + "#" + symbol
}

func (c *MemoryCodeClient) Locate(path string, symbol string) (int, int, error) {
	r, ok := c.Fragments[Key(path, symbol)]
	if !ok {
		return 0, 0, ErrSymbolNotFound
	}
	return r.Start, r.End, nil
}

// Inspect digests the fragment's key, plus the number of times it was Tampered with since it
// was last written, so a tampered fragment digests differently until it is written again.
func (c *MemoryCodeClient) Inspect(path string, symbol string) (int, int, string, error) {
	start, end, err := c.Locate(path, symbol)
	if err != nil {
		return 0, 0, "", err
	}
	key := Key(path, symbol)
	content := key
	if n := c.Edited[key]; n > 0 {
		content = fmt.Sprintf("%s (edited %d)", key, n)
	}
	return start, end, Digest([]byte(content), 1, 1), nil
}

// Tamper simulates an edit made outside Terraform: the fragment's digest changes until the
// next write of the symbol. It reports whether the fragment exists.
func (c *MemoryCodeClient) Tamper(path string, symbol string) bool {
	key := Key(path, symbol)
	if _, ok := c.Fragments[key]; !ok {
		return false
	}
	if c.Edited == nil {
		c.Edited = make(map[string]int)
	}
	c.Edited[key]++
	return true
}

// Remove drops the fragment; the ranges of the remaining fragments are left as they were.
func (c *MemoryCodeClient) Remove(path string, symbol string) error {
	key := Key(path, symbol)
	if _, ok := c.Fragments[key]; !ok {
		return nil
	}
	delete(c.Fragments, key)
	var remaining []string
	for _, s := range c.Order[path] {
		if s != symbol {
			remaining = append(remaining, s)
		}
	}
	if len(remaining) == 0 {
		delete(c.Order, path)
	} else {
		c.Order[path] = remaining
	}
	return nil
}

func (c *MemoryCodeClient) add(path string, symbol string) {
	if c.Fragments == nil {
		c.Fragments = make(map[string]LineRange)
	}
	if c.Order == nil {
		c.Order = make(map[string][]string)
	}
	key := Key(path, symbol)
	delete(c.Edited, key) // writing a symbol regenerates it, undoing any Tamper
	if _, ok := c.Fragments[key]; ok {
		return
	}
	start := 3
	if symbols := c.Order[path]; len(symbols) > 0 {
		start = c.Fragments[Key(path, symbols[len(symbols)-1])].End + 2
	}
	c.Fragments[key] = LineRange{Start: start, End: start + fragmentLines - 1}
	c.Order[path] = append(c.Order[path], symbol)
}
