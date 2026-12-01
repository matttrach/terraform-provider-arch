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
