// Copyright (c) HashiCorp, Inc.

package code_client

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ast/go_ast"
	"github.com/matttrach/terraform-provider-arch/internal/ast/ts_ast"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// OsCodeClient edits real files with go_ast (Go) or the ts-morph sidecar (TypeScript).
type OsCodeClient struct{}

var _ CodeClient = &OsCodeClient{} // make sure the OsCodeClient implements the CodeClient

func (c *OsCodeClient) WriteEntity(path string, language string, entity ir.Entity) error {
	if err := ensureDir(path); err != nil {
		return err
	}
	if language == "typescript" {
		if err := ts_ast.GenerateEntity(path, entity); err != nil {
			return fmt.Errorf("TS AST error: %w", err)
		}
		return nil
	}
	return editGoFile(path, entity.Domain, func(e *go_ast.Editor) {
		e.RemoveSymbol(entity.Name)
		e.GenerateEntity(entity)
	})
}

func (c *OsCodeClient) WriteUseCase(path string, language string, uc *ir.UseCase) error {
	if err := ensureDir(path); err != nil {
		return err
	}
	if language == "typescript" {
		if err := ts_ast.GenerateUseCase(path, uc); err != nil {
			return fmt.Errorf("TS AST error: %w", err)
		}
		return nil
	}
	return editGoFile(path, "application", func(e *go_ast.Editor) {
		e.RemoveSymbol(uc.Name)
		e.GenerateUseCase(uc)
	})
}

func (c *OsCodeClient) WriteUseCaseTest(path string, language string, uc *ir.UseCase, scenarios []ir.Scenario) error {
	if err := ensureDir(path); err != nil {
		return err
	}
	if language == "typescript" {
		if err := ts_ast.GenerateUseCaseTest(path, uc, scenarios); err != nil {
			return fmt.Errorf("TS AST test error: %w", err)
		}
		return nil
	}
	return editGoFile(path, "application_test", func(e *go_ast.Editor) {
		e.RemoveSymbol("Test" + uc.Name)
		e.GenerateUseCaseTest(uc, scenarios)
	})
}

func ensureDir(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("staging IO error: %w", err)
	}
	return nil
}

func (c *OsCodeClient) Locate(path string, symbol string) (int, int, error) {
	if isTypeScript(path) {
		return 0, 0, errTypeScriptUnsupported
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

func (c *OsCodeClient) Remove(path string, symbol string) error {
	if isTypeScript(path) {
		return errTypeScriptUnsupported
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

// errTypeScriptUnsupported is returned until the ts-morph sidecar gains locate/remove RPCs.
var errTypeScriptUnsupported = errors.New("locate/remove is not implemented for typescript yet")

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
