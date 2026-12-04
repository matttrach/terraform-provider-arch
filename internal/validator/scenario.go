// Copyright matttrach 2026

package validator

import (
	"fmt"
	"maps"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// ValidateScenarios checks that a set of scenarios is consistent: every id is used once, and no
// two scenarios have the same given and when. Two such scenarios either contradict each other
// (a different then) or duplicate each other (the same then). An unset given equals an empty one.
// The first problem in list order is returned.
func ValidateScenarios(scenarios []ir.Scenario) error {
	ids := make(map[string]bool, len(scenarios))
	for i, s := range scenarios {
		if ids[s.ID] {
			return fmt.Errorf("scenario id %q is used by more than one scenario", s.ID)
		}
		ids[s.ID] = true
		for _, prior := range scenarios[:i] {
			if !maps.Equal(prior.Given, s.Given) || !maps.Equal(prior.When, s.When) {
				continue
			}
			if maps.Equal(prior.Then, s.Then) {
				return fmt.Errorf("scenario %q duplicates scenario %q: they have the same given, when and then", s.ID, prior.ID)
			}
			return fmt.Errorf("scenario %q contradicts scenario %q: they have the same given and when but a different then", s.ID, prior.ID)
		}
	}
	return nil
}
