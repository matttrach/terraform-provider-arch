// Copyright matttrach 2026

package arch_use_case

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

// newScenarioCompiler returns a compiler for GetPhoto: inputs photo_id and viewer; call steps
// found (an optional Photo), count (an int) and touch (no result); outputs photo, views and
// tags; and the invariant photo_id_given, which does not hold for the scenario "blank".
func newScenarioCompiler(t *testing.T, diags *diag.Diagnostics) scenarioCompiler {
	t.Helper()
	inputs := map[string]string{"photo_id": "string", "viewer": "string"}
	env, err := validator.NewInvariantEnv(inputs)
	if err != nil {
		t.Fatal(err)
	}
	photo := ir.FieldType{Kind: ir.KindRef, Ref: "Photo"}
	count := ir.FieldType{Kind: ir.KindInt}
	tags := ir.FieldType{Kind: ir.KindList, Elem: &ir.FieldType{Kind: ir.KindString}}
	return scenarioCompiler{
		inputs: inputs,
		steps: map[string]ir.Step{
			"found": {Name: "found", Call: "photos", Method: ir.Method{Name: "FindByID", Returns: &photo, ReturnsOptional: true}},
			"count": {Name: "count", Call: "views", Method: ir.Method{Name: "CountViews", Returns: &count}},
			"touch": {Name: "touch", Call: "touch", Method: ir.Method{Name: "RecordView"}},
		},
		outputs: map[string]ir.Output{
			"photo": {Name: "photo", Type: photo},
			"views": {Name: "views", Type: count},
			"tags":  {Name: "tags", Type: tags},
		},
		invariants: map[string]bool{"photo_id_given": true},
		holds: map[string]map[string]bool{
			"ok":    {"photo_id_given": true},
			"blank": {"photo_id_given": false},
		},
		values: env.Values,
		diags:  diags,
	}
}

func TestScenarioCompilerCompile(t *testing.T) {
	when := map[string]string{"photo_id": "p1", "viewer": "ann"}
	values := map[string]any{"photo_id": "p1", "viewer": "ann"}
	cases := []struct {
		name     string
		scenario ir.Scenario
		want     ir.ScenarioCase
	}{
		{
			"success with stubs and outputs",
			ir.Scenario{ID: "ok", When: when,
				Given: map[string]string{"found": "present", "count": "41", "touch": "present"},
				Then:  map[string]string{"expect_success": "true", "views": "42"}},
			ir.ScenarioCase{Scenario: "ok", Values: values,
				Stubs:   map[string]ir.Stub{"found": {}, "count": {Value: int64(41)}, "touch": {}},
				Outputs: map[string]any{"views": int64(42)}},
		},
		{
			"absent result fails with a kind",
			ir.Scenario{ID: "ok", When: when,
				Given: map[string]string{"found": "absent"},
				Then:  map[string]string{"expect_error": "not_found"}},
			ir.ScenarioCase{Scenario: "ok", Values: values,
				Stubs: map[string]ir.Stub{"found": {Absent: true}}, Outputs: map[string]any{}, ExpectKind: "not_found"},
		},
		{
			"broken invariant fails with invalid_input",
			ir.Scenario{ID: "blank", When: map[string]string{"photo_id": "", "viewer": "ann"},
				Then: map[string]string{"expect_error": "photo_id_given"}},
			ir.ScenarioCase{Scenario: "blank", Values: map[string]any{"photo_id": "", "viewer": "ann"},
				Stubs: map[string]ir.Stub{}, Outputs: map[string]any{}, ExpectKind: "invalid_input"},
		},
		{
			"step given an error returns it",
			ir.Scenario{ID: "ok", When: when,
				Given: map[string]string{"touch": "error"},
				Then:  map[string]string{"expect_error": "touch"}},
			ir.ScenarioCase{Scenario: "ok", Values: values,
				Stubs: map[string]ir.Stub{"touch": {Error: true}}, Outputs: map[string]any{}, ExpectStep: "touch"},
		},
		{
			"no then",
			ir.Scenario{ID: "ok", When: when},
			ir.ScenarioCase{Scenario: "ok", Values: values, Stubs: map[string]ir.Stub{}, Outputs: map[string]any{}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var diags diag.Diagnostics
			got, ok := newScenarioCompiler(t, &diags).compile(scenariosPath.AtListIndex(0), tc.scenario)
			if !ok || diags.HasError() {
				t.Fatalf("unexpected errors: %v", diags)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestScenarioCompilerCompileErrors(t *testing.T) {
	when := map[string]string{"photo_id": "p1", "viewer": "ann"}
	cases := []struct {
		name     string
		scenario ir.Scenario
		want     string
	}{
		{"unknown when key", ir.Scenario{ID: "ok", When: map[string]string{"photo_id": "p1", "user": "ann"}},
			`"user" is not a contract input`},
		{"unknown given key", ir.Scenario{ID: "ok", When: when, Given: map[string]string{"payment": "absent"}},
			`"payment" is not a call step`},
		{"absent required result", ir.Scenario{ID: "ok", When: when, Given: map[string]string{"count": "absent"}},
			"the result of CountViews is not optional"},
		{"value for no result", ir.Scenario{ID: "ok", When: when, Given: map[string]string{"touch": "1"}},
			"RecordView returns no result"},
		{"value for an entity", ir.Scenario{ID: "ok", When: when, Given: map[string]string{"found": "heron"}},
			"can't be given as a value"},
		{"bad scalar value", ir.Scenario{ID: "ok", When: when, Given: map[string]string{"count": "many"}},
			`"many" is not an int`},
		{"both outcomes", ir.Scenario{ID: "ok", When: when, Then: map[string]string{"expect_success": "true", "expect_error": "not_found"}},
			"not both"},
		{"expect_success false", ir.Scenario{ID: "ok", When: when, Then: map[string]string{"expect_success": "false"}},
			`expect_success must be "true"`},
		{"unknown expect_error", ir.Scenario{ID: "ok", When: when, Then: map[string]string{"expect_error": "boom"}},
			`expect_error "boom" must be a failure kind`},
		{"step error not given", ir.Scenario{ID: "ok", When: when, Then: map[string]string{"expect_error": "touch"}},
			`expect_error "touch" must be a failure kind`},
		{"invariant holds", ir.Scenario{ID: "ok", When: when, Then: map[string]string{"expect_error": "photo_id_given"}},
			"the invariant photo_id_given holds"},
		{"invariant broken without expect_error", ir.Scenario{ID: "blank", When: map[string]string{"photo_id": "", "viewer": "ann"}},
			`set expect_error = "photo_id_given"`},
		{"unknown then key", ir.Scenario{ID: "ok", When: when, Then: map[string]string{"size": "1"}},
			`"size" is not expect_success, expect_error or a contract output`},
		{"output with expect_error", ir.Scenario{ID: "ok", When: when, Then: map[string]string{"expect_error": "not_found", "views": "1"}},
			"can only be expected when Execute succeeds"},
		{"non-scalar output", ir.Scenario{ID: "ok", When: when, Then: map[string]string{"tags": "a"}},
			"can't be compared to a value"},
		{"bad output value", ir.Scenario{ID: "ok", When: when, Then: map[string]string{"views": "many"}},
			`output views: "many" is not an int`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var diags diag.Diagnostics
			_, ok := newScenarioCompiler(t, &diags).compile(scenariosPath.AtListIndex(0), tc.scenario)
			if ok || !diags.HasError() {
				t.Fatalf("expected an error containing %q", tc.want)
			}
			for _, d := range diags.Errors() {
				if d.Summary() == "Invalid Scenario" && strings.Contains(d.Detail(), tc.want) {
					return
				}
			}
			t.Errorf("expected an Invalid Scenario error containing %q, got %v", tc.want, diags)
		})
	}
}

// TestUseCaseValidateConfigScenarios checks ValidateConfig compiles the scenarios against the
// steps of photoExecute, and reports a bad one at its path.
func TestUseCaseValidateConfigScenarios(t *testing.T) {
	validate := func(t *testing.T, scenarios []scenario) diag.Diagnostics {
		t.Helper()
		e := photoExecute()
		config := tfsdk.Config{Raw: getConfigValue(t, useCaseInput{inputs: e.inputs}, scenarios, executeOverrides(e)), Schema: getResourceSchema().Schema}
		resp := &resource.ValidateConfigResponse{}
		(&useCaseResource{}).ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: config}, resp)
		return resp.Diagnostics
	}
	when := map[string]string{"photo_id": "p1", "viewer": "ann"}
	t.Run("valid", func(t *testing.T) {
		diags := validate(t, []scenario{
			{id: "found", given: map[string]string{"count": "41"}, when: when, then: map[string]string{"expect_success": "true", "views": "42"}},
			{id: "missing", given: map[string]string{"found": "absent"}, when: when, then: map[string]string{"expect_error": "not_found"}},
		})
		if len(diags) != 0 {
			t.Errorf("unexpected diagnostics: %v", diags)
		}
	})
	t.Run("invalid", func(t *testing.T) {
		diags := validate(t, []scenario{
			{id: "found", when: when, then: map[string]string{"expect_success": "true"}},
			{id: "down", given: map[string]string{"counter": "error"}, when: when, then: map[string]string{"expect_success": "true"}},
		})
		assertSingleError(t, diags, scenariosPath.AtListIndex(1).AtName("given").AtMapKey("counter"), "Invalid Scenario", `"counter" is not a call step`)
	})
}

func TestCompileScenarioCasesWithoutExecute(t *testing.T) {
	var diags diag.Diagnostics
	got := compileScenarioCases(t.Context(), types.Object{}, compiledExecute{}, nil, nil,
		scenarioList{all: []ir.Scenario{{ID: "ok"}}, core: 1}, &diags)
	if got != nil || diags.HasError() {
		t.Errorf("expected nothing without Execute, got %v, %v", got, diags)
	}
}
