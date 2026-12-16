// Copyright matttrach 2026

package ts_ast

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

//go:embed sidecar/dist/bundle.js
var bundleJS []byte

var (
	sidecarCmd    *exec.Cmd
	sidecarStdin  io.WriteCloser
	sidecarStdout *bufio.Scanner
	sidecarMu     sync.Mutex
	reqID         uint64
)

func initSidecar() error {
	sidecarMu.Lock()
	defer sidecarMu.Unlock()

	if sidecarCmd != nil {
		return nil
	}

	// Write bundle to a temporary file
	tmpFile, err := os.CreateTemp("", "arch-ts-sidecar-*.js")
	if err != nil {
		return err
	}
	if _, err := tmpFile.Write(bundleJS); err != nil {
		return err
	}
	tmpFile.Close()

	sidecarCmd = exec.Command("node", tmpFile.Name())
	stdin, err := sidecarCmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := sidecarCmd.StdoutPipe()
	if err != nil {
		return err
	}

	sidecarCmd.Stderr = os.Stderr

	if err := sidecarCmd.Start(); err != nil {
		return err
	}

	sidecarStdin = stdin
	sidecarStdout = bufio.NewScanner(stdout)
	return nil
}

type rpcRequest struct {
	JSONRPC string      `json:"jsonrpc"`
	ID      uint64      `json:"id"`
	Method  string      `json:"method"`
	Params  interface{} `json:"params"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      uint64          `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Stack   string `json:"stack,omitempty"`
}

// callSidecar sends one JSON-RPC request. When result is non-nil, the response's result is decoded into it.
func callSidecar(method string, params interface{}, result interface{}) error {
	if err := initSidecar(); err != nil {
		return err
	}

	id := atomic.AddUint64(&reqID, 1)
	req := rpcRequest{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	}

	b, err := json.Marshal(req)
	if err != nil {
		return err
	}

	sidecarMu.Lock()
	defer sidecarMu.Unlock()

	if _, err := sidecarStdin.Write(append(b, '\n')); err != nil {
		return err
	}

	if !sidecarStdout.Scan() {
		if err := sidecarStdout.Err(); err != nil {
			return err
		}
		return fmt.Errorf("sidecar exited unexpectedly")
	}

	line := sidecarStdout.Bytes()
	var res rpcResponse
	if err := json.Unmarshal(line, &res); err != nil {
		return fmt.Errorf("failed to unmarshal sidecar response: %v\nLine: %s", err, string(line))
	}

	if res.Error != nil {
		return fmt.Errorf("sidecar error: %s (code %d)\nStack:\n%s", res.Error.Message, res.Error.Code, res.Error.Stack)
	}

	if res.ID != id {
		return fmt.Errorf("sidecar response ID mismatch: expected %d, got %d", id, res.ID)
	}

	if result != nil {
		if err := json.Unmarshal(res.Result, result); err != nil {
			return fmt.Errorf("failed to decode sidecar %s result: %v", method, err)
		}
	}
	return nil
}

// GenerateUseCase adds the exported class of a use case, with a constructor taking each
// dependency as a private readonly property, importing the ports type-only. With uc.Execute, the
// class also gets its execute method (see renderExecute), unless it has one.
func GenerateUseCase(filepath string, uc *ir.UseCase) error {
	execute := ""
	if uc.Execute {
		src, err := renderExecute(uc)
		if err != nil {
			return err
		}
		execute = src
	}
	return callSidecar("GenerateUseCase", map[string]interface{}{
		"filePath": filepath,
		"uc":       uc,
		"execute":  execute,
	}, nil)
}

func GenerateUseCaseTest(filepath string, uc *ir.UseCase, scenarios []ir.Scenario) error {
	return callSidecar("GenerateUseCaseTest", map[string]interface{}{
		"filePath":  filepath,
		"uc":        uc,
		"scenarios": scenarios,
	}, nil)
}

// GenerateCompositionRoot adds an exported <Name> interface holding the wired use cases and an
// exported create<Name> function that constructs each use case with its bound adapters, importing
// them from ../application/<UseCase>.ts and ../adapters/<Adapter>.ts. With an entry, it also adds
// the entry's exported function: for cli, main and the `if (import.meta.main)` guard that runs it;
// for the Lambda entries, handler; for browser, mount and the functions and types it is made of,
// with a reference to the DOM's types at the top of the file. Each is added only if missing.
func GenerateCompositionRoot(filepath string, root ir.CompositionRoot) error {
	params := map[string]interface{}{
		"filePath": filepath,
		"root":     root,
	}
	if root.Entry != nil {
		source, imports := renderEntry(root)
		var adapters []string
		if root.Entry.Auth != "" {
			adapters = append(adapters, root.Entry.Auth)
		}
		if root.Entry.SignIn != "" {
			adapters = append(adapters, root.Entry.SignIn)
		}
		params["entry"] = map[string]interface{}{
			"source":   source,
			"useCase":  root.Entry.UseCase,
			"imports":  imports,
			"adapters": adapters,
			"symbol":   ir.EntrySymbol(root.Entry.Kind),
			"dom":      root.Entry.Kind == ir.EntryBrowser,
		}
	}
	return callSidecar("GenerateCompositionRoot", params, nil)
}

// A TypeScript symbol owns these top-level statements:
//   - the class, interface, function (with its overloads), type alias, enum or variable named after it,
//   - a `describe("<symbol>", …)` call, which is how generated test suites are named,
//   - for main, the `if (import.meta.main) { … }` guard that runs a generated entry.
//
// JSDoc comments belong to the statement they document.

// LocateSymbol returns the 1-based, inclusive line span covering every statement owned by
// symbol in the file at path. found is false when the file is missing or nothing belongs to symbol.
func LocateSymbol(filepath string, symbol string) (start int, end int, found bool, err error) {
	var res struct {
		Found bool `json:"found"`
		Start int  `json:"start"`
		End   int  `json:"end"`
	}
	if err := callSidecar("LocateSymbol", map[string]interface{}{
		"filePath": filepath,
		"symbol":   symbol,
	}, &res); err != nil {
		return 0, 0, false, err
	}
	return res.Start, res.End, res.Found, nil
}

// RemoveSymbol deletes every statement owned by symbol and saves the file. It reports whether
// anything was removed, and whether the file is left empty (nothing but imports). A missing
// file is a no-op; the file is never deleted here.
func RemoveSymbol(filepath string, symbol string) (removed bool, empty bool, err error) {
	var res struct {
		Removed bool `json:"removed"`
		Empty   bool `json:"empty"`
	}
	if err := callSidecar("RemoveSymbol", map[string]interface{}{
		"filePath": filepath,
		"symbol":   symbol,
	}, &res); err != nil {
		return false, false, err
	}
	return res.Removed, res.Empty, nil
}

// TypeCheck type-checks the TypeScript project in dir, using its tsconfig.json when present and
// strict defaults otherwise. It returns the type errors (formatted like tsc) in files under layers,
// the directories relative to dir that generated code lives in. Errors elsewhere are ignored.
func TypeCheck(dir string, layers []string) ([]string, error) {
	var res struct {
		Diagnostics []string `json:"diagnostics"`
	}
	if err := callSidecar("TypeCheck", map[string]interface{}{
		"dir":    dir,
		"layers": layers,
	}, &res); err != nil {
		return nil, err
	}
	return res.Diagnostics, nil
}

// Imports returns the module specifiers each file imports or re-exports, keyed by the paths given,
// in source order. Type-only imports, dynamic import() and require() calls are included.
func Imports(files []string) (map[string][]string, error) {
	var res struct {
		Imports map[string][]string `json:"imports"`
	}
	if err := callSidecar("Imports", map[string]interface{}{"files": files}, &res); err != nil {
		return nil, err
	}
	return res.Imports, nil
}
