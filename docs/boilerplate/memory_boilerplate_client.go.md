<!-- markdownlint-disable-file MD041 -->

The memory implementation, in `internal/provider/code_client/code_memory_client.go`.
`add` gives the symbol a deterministic line range, and `Locate` and `Remove` already work on any symbol.

```Go
// WriteBoilerplate records the boilerplate's symbol with a deterministic line range.
func (c *MemoryCodeClient) WriteBoilerplate(path string, _ string, b ir.Boilerplate) error {
	c.add(path, b.Name)
	return nil
}
```

If your resource owns more than one fragment, record each symbol it writes.
For example `WriteUseCaseTest` records `TestSymbol(language, uc.Name)`.
