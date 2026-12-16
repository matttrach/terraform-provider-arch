// Copyright matttrach 2026

package validator

import (
	"errors"
	"fmt"
	"go/token"
	"slices"
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// layerDepth orders the Clean Architecture layers from the inside out. A layer may depend only on
// layers at its own depth or deeper. adapters and presenters (TypeScript) are both interface
// adapters; cmd (Go) and app (TypeScript) are the composition root.
var layerDepth = map[string]int{
	"domain":      0,
	"application": 1,
	"adapters":    2,
	"presenters":  2,
	"cmd":         3,
	"app":         3,
}

// ValidateDependencyRule checks one file's imports against the dependency rule: domain must not
// depend on application, adapters or the composition root; application must not depend on
// adapters or the composition root; adapters must not depend on the composition root. file and
// imports are slash-separated paths relative to the repository root; imports outside the layers,
// such as the standard library, are ignored. Every violation is reported.
func ValidateDependencyRule(file string, imports []string) error {
	fileLayer := firstSegment(file)
	fileDepth, ok := layerDepth[fileLayer]
	if !ok {
		return nil
	}
	var errs []error
	for _, imp := range imports {
		impLayer := firstSegment(imp)
		if impDepth, ok := layerDepth[impLayer]; ok && impDepth > fileDepth {
			errs = append(errs, fmt.Errorf("%s imports %s: %s must not depend on %s", file, imp, fileLayer, impLayer))
		}
	}
	return errors.Join(errs...)
}

func firstSegment(p string) string {
	first, _, _ := strings.Cut(p, "/")
	return first
}

// ValidateUseCase ensures the use case only depends on defined ports, and that its
// domain can be used as the Go package name the ports are imported under.
func ValidateUseCase(uc *ir.UseCase) error {
	if !token.IsIdentifier(uc.Domain) || uc.Domain == "_" {
		return fmt.Errorf("use case %s has domain %q which is not a valid Go package name", uc.Name, uc.Domain)
	}
	for name, dep := range uc.Dependencies {
		if dep.Port == "" {
			return fmt.Errorf("use case %s has dependency %s with no port defined", uc.Name, name)
		}
	}
	return nil
}

// ValidateCompositionRoot ensures every name the composition root generates or references
// is an exported identifier, and that each use case is wired once (it becomes one field).
func ValidateCompositionRoot(root *ir.CompositionRoot) error {
	if !isExportedIdentifier(root.Name) {
		return fmt.Errorf("composition root name %q must be an exported identifier", root.Name)
	}
	seen := make(map[string]bool)
	for _, uc := range root.UseCases {
		if !isExportedIdentifier(uc.Name) {
			return fmt.Errorf("composition root %s has use case %q which is not an exported identifier", root.Name, uc.Name)
		}
		if seen[uc.Name] {
			return fmt.Errorf("composition root %s wires use case %s more than once", root.Name, uc.Name)
		}
		seen[uc.Name] = true
		for dep, adapter := range uc.Bindings {
			if !isExportedIdentifier(adapter) {
				return fmt.Errorf("composition root %s binds dependency %s of %s to adapter %q which is not an exported identifier",
					root.Name, dep, uc.Name, adapter)
			}
		}
	}
	if root.Entry != nil {
		if !slices.Contains(ir.EntryKinds, root.Entry.Kind) {
			return fmt.Errorf("composition root %s has entry kind %q, which must be one of %s",
				root.Name, root.Entry.Kind, strings.Join(ir.EntryKinds, ", "))
		}
		if !seen[root.Entry.UseCase] {
			return fmt.Errorf("composition root %s runs use case %q, which it does not wire: add it to use_cases",
				root.Name, root.Entry.UseCase)
		}
		if root.Entry.Auth != "" && root.Entry.Kind != ir.EntryLambdaHTTP {
			return fmt.Errorf("composition root %s has entry auth, which only a %s entry supports", root.Name, ir.EntryLambdaHTTP)
		}
		if root.Entry.Auth != "" && !isExportedIdentifier(root.Entry.Auth) {
			return fmt.Errorf("composition root %s has entry auth %q, which is not an exported identifier", root.Name, root.Entry.Auth)
		}
		if root.Entry.SignIn != "" && root.Entry.Kind != ir.EntryBrowser {
			return fmt.Errorf("composition root %s has entry sign_in, which only a %s entry supports", root.Name, ir.EntryBrowser)
		}
		if root.Entry.SignIn != "" && !isExportedIdentifier(root.Entry.SignIn) {
			return fmt.Errorf("composition root %s has entry sign_in %q, which is not an exported identifier", root.Name, root.Entry.SignIn)
		}
	}
	return nil
}

func isExportedIdentifier(name string) bool {
	return token.IsIdentifier(name) && token.IsExported(name)
}
