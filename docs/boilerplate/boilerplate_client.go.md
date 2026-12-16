<!-- markdownlint-disable-file MD041 -->

Add a `Write<Resource>` method to the code client, alongside `WriteEntity` and `WriteUseCase`.

The IR type, in `internal/ir/ir.go`.
Replace it with your resource's IR type (`ir.Port`, `ir.Adapter` and `ir.CompositionRoot` already exist).

```Go
// Boilerplate is the IR of the boilerplate resource.
type Boilerplate struct {
	Name   string
	Domain string
}
```

The interface method, in `internal/provider/code_client/code_client.go`.

```Go
type CodeClient interface {
	// ...

	// WriteBoilerplate upserts the boilerplate's declarations in the file at path, creating it if needed.
	WriteBoilerplate(path string, language string, b ir.Boilerplate) error
}
```

The OS implementation, in `internal/provider/code_client/code_os_client.go`.
`Locate` and `Remove` already work on any symbol, so only the write is new.

```Go
// WriteBoilerplate upserts the boilerplate's declarations in the file at path, creating it if needed.
// Upsert means remove the symbol, then generate it: the generators append without deduping.
// Replace AddStruct with a go_ast generator for your IR type, and add a ts_ast generator
// (a sidecar RPC) wrapped in upsertTS for TypeScript.
func (c *OsCodeClient) WriteBoilerplate(path string, language string, b ir.Boilerplate) error {
	if err := ensureDir(path); err != nil {
		return err
	}
	if language == "typescript" {
		return fmt.Errorf("boilerplate is not implemented for typescript yet")
	}
	return editGoFile(path, b.Domain, func(e *go_ast.Editor) {
		e.RemoveSymbol(b.Name)
		e.AddStruct(b.Name, nil)
	})
}
```

Its test, in `internal/provider/code_client/code_os_client_test.go`.
It checks the upsert only; the generators are tested in `go_ast` and `ts_ast`.

```Go
func TestOsCodeClient_WriteBoilerplateUpserts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "boilerplate", "billing", "Example.go")
	client := &c.OsCodeClient{}
	b := ir.Boilerplate{Name: "Example", Domain: "billing"}

	for range 2 { // writing twice must not duplicate the symbol
		if err := client.WriteBoilerplate(path, "go", b); err != nil {
			t.Fatalf("WriteBoilerplate() error: %v", err)
		}
	}

	if got, want := readFile(t, path), "package billing\n\ntype Example struct {\n}\n"; got != want {
		t.Errorf("file mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}
	if start, end, err := client.Locate(path, "Example"); err != nil || start != 3 || end != 4 {
		t.Errorf("Locate() = %d, %d, %v; want 3, 4, nil", start, end, err)
	}
}
```
