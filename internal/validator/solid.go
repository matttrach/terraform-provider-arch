// Copyright (c) matttrach

package validator

import (
	"fmt"
	"go/token"
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// ValidateDependencyInversion checks that domain elements don't depend on outer layers.
func ValidateDependencyInversion(domainImports []string) error {
	for _, imp := range domainImports {
		if strings.HasPrefix(imp, "application/") || strings.HasPrefix(imp, "adapters/") || strings.HasPrefix(imp, "cmd/") {
			return fmt.Errorf("dependency inversion violation: domain cannot import %s", imp)
		}
	}
	return nil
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
	return nil
}

func isExportedIdentifier(name string) bool {
	return token.IsIdentifier(name) && token.IsExported(name)
}
