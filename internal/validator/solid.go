// Copyright (c) HashiCorp, Inc.

package validator

import (
	"fmt"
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

// ValidateUseCase ensures the use case only depends on defined ports.
func ValidateUseCase(uc *ir.UseCase) error {
	for name, dep := range uc.Dependencies {
		if dep.Port == "" {
			return fmt.Errorf("use case %s has dependency %s with no port defined", uc.Name, name)
		}
	}
	return nil
}
