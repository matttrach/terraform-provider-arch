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

func callSidecar(method string, params interface{}) error {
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

	return nil
}

func GenerateEntity(filepath string, entity ir.Entity) error {
	return callSidecar("GenerateEntity", map[string]interface{}{
		"filePath": filepath,
		"entity":   entity,
	})
}

func GenerateUseCase(filepath string, uc *ir.UseCase) error {
	return callSidecar("GenerateUseCase", map[string]interface{}{
		"filePath": filepath,
		"uc":       uc,
	})
}

func GenerateUseCaseTest(filepath string, uc *ir.UseCase, scenarios []ir.Scenario) error {
	return callSidecar("GenerateUseCaseTest", map[string]interface{}{
		"filePath":  filepath,
		"uc":        uc,
		"scenarios": scenarios,
	})
}
