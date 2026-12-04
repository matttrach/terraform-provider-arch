// Copyright matttrach 2026

package validator_test

import (
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

func TestValidateScenarios(t *testing.T) {
	settled := ir.Scenario{
		ID:    "settled",
		Given: map[string]string{"payment": "settled"},
		When:  map[string]string{"action": "refund"},
		Then:  map[string]string{"status": "refunded"},
	}
	pending := ir.Scenario{
		ID:    "pending",
		Given: map[string]string{"payment": "pending"},
		When:  map[string]string{"action": "refund"},
		Then:  map[string]string{"error": "not_settled"},
	}
	bare := ir.Scenario{ID: "bare", When: map[string]string{"action": "void"}, Then: map[string]string{"status": "void"}}
	testCases := []struct {
		name      string
		scenarios []ir.Scenario
		wantErr   string
	}{
		{"no scenarios", nil, ""},
		{"distinct scenarios", []ir.Scenario{settled, pending, bare}, ""},
		{
			"same when with a different given is not a conflict",
			[]ir.Scenario{settled, {ID: "other", Given: map[string]string{"payment": "refunded"}, When: settled.When, Then: settled.Then}},
			"",
		},
		{
			"duplicate id",
			[]ir.Scenario{settled, {ID: "settled", When: map[string]string{"action": "void"}, Then: map[string]string{}}},
			`scenario id "settled" is used by more than one scenario`,
		},
		{
			"same given and when with a different then is a contradiction",
			[]ir.Scenario{settled, pending, {ID: "denied", Given: settled.Given, When: settled.When, Then: map[string]string{"error": "denied"}}},
			`scenario "denied" contradicts scenario "settled": they have the same given and when but a different then`,
		},
		{
			"same given, when and then is a duplicate",
			[]ir.Scenario{settled, {ID: "again", Given: settled.Given, When: settled.When, Then: settled.Then}},
			`scenario "again" duplicates scenario "settled": they have the same given, when and then`,
		},
		{
			"an unset given equals an empty given",
			[]ir.Scenario{bare, {ID: "bare_again", Given: map[string]string{}, When: bare.When, Then: bare.Then}},
			`scenario "bare_again" duplicates scenario "bare": they have the same given, when and then`,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := validator.ValidateScenarios(tc.scenarios)
			switch {
			case tc.wantErr == "" && err != nil:
				t.Errorf("unexpected error: %v", err)
			case tc.wantErr != "" && err == nil:
				t.Errorf("expected error %q, got nil", tc.wantErr)
			case tc.wantErr != "" && err.Error() != tc.wantErr:
				t.Errorf("got error %q, want %q", err, tc.wantErr)
			}
		})
	}
}
