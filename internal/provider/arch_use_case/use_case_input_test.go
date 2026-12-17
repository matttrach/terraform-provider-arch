// Copyright matttrach 2026

package arch_use_case

import (
	"context"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	cc "github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
	wc "github.com/matttrach/terraform-provider-arch/internal/provider/workspace_client"
)

const (
	ucInputSymbol       = "RefundPaymentInput"
	ucGoInputTest       = "TestRefundPaymentInput"
	ucTSPath            = "application/RefundPayment.ts"
	ucTSTestPath        = "application/RefundPayment.spec.ts"
	ucTSID              = "application/RefundPayment.ts#RefundPayment"
	invalidScenarioHint = "Invariants are evaluated on each scenario's when values, so each must match its input type."
)

var refundInput = useCaseInput{
	inputs:     map[string]string{"amount": "int", "reason": "string"},
	invariants: map[string]string{"amount_positive": "amount > 0", "reason_given": "size(reason) > 0"},
}

// refundScenarios has one scenario where both invariants hold, and one where neither does.
var refundScenarios = []scenario{
	{id: "happy", when: map[string]string{"amount": "100", "reason": "damaged"}, then: map[string]string{"status": "refunded"}},
	{id: "zero", when: map[string]string{"amount": "0"}, then: map[string]string{"error": "invalid"}},
}

func TestUseCaseResourceCreateWithInput(t *testing.T) {
	plan := map[string]string{"id": defaultID, "name": ucName, "spec_lock_id": "abc123", "domain": ucDomain}
	goState := map[string]string{"id": ucGoID, "name": ucName, "spec_lock_id": "abc123", "domain": ucDomain}
	tsState := map[string]string{"id": ucTSID, "name": ucName, "spec_lock_id": "abc123", "domain": ucDomain}
	noStaging := func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
		if len(ws.Opened) != 0 {
			t.Errorf("expected no staging workspace, got %v", ws.Opened)
		}
	}
	testCases := []struct {
		name      string
		fit       useCaseResource
		in        useCaseInput
		scenarios []scenario
		want      resource.CreateResponse
		check     check
	}{
		{
			"Go use case with inputs, invariants and scenarios writes the input type and its test",
			newFit("go", nil),
			refundInput,
			refundScenarios,
			getCreateResponseFull(t, goState, refundScenarios, refundInput, getFragmentsValue(t, []map[string]string{
				{"path": ucGoPath, "symbol": ucName, "start_line": "3", "end_line": "12"},
				{"path": ucGoPath, "symbol": ucGoCtor, "start_line": "14", "end_line": "23"},
				{"path": ucGoPath, "symbol": ucInputSymbol, "start_line": "25", "end_line": "34"},
				{"path": ucGoTestPath, "symbol": ucTestSymbol, "start_line": "3", "end_line": "12"},
				{"path": ucGoTestPath, "symbol": ucGoInputTest, "start_line": "14", "end_line": "23"},
			})),
			func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
				assertWorkflow(t, ws, true)
				uc := code.UseCases[defaultTarget+"/"+ucGoPath]
				wantInputs := []ir.Input{{Name: "amount", Type: ir.TypeInt}, {Name: "reason", Type: ir.TypeString}}
				if diff := cmp.Diff(wantInputs, uc.Inputs); diff != "" {
					t.Errorf("Inputs mismatch (-want +got):\n%s", diff)
				}
				var names []string
				for _, inv := range uc.Invariants {
					names = append(names, inv.Name+"="+inv.CEL)
					if inv.Expr.Type != ir.TypeBool {
						t.Errorf("expected invariant %s to be compiled into a bool expression, got %+v", inv.Name, inv.Expr)
					}
				}
				if diff := cmp.Diff([]string{"amount_positive=amount > 0", "reason_given=size(reason) > 0"}, names); diff != "" {
					t.Errorf("Invariants mismatch (-want +got):\n%s", diff)
				}
				wantCases := []ir.InvariantCase{
					{
						Scenario: "happy",
						Values:   map[string]any{"amount": int64(100), "reason": "damaged"},
						Holds:    map[string]bool{"amount_positive": true, "reason_given": true},
					},
					{
						Scenario: "zero",
						Values:   map[string]any{"amount": int64(0), "reason": ""},
						Holds:    map[string]bool{"amount_positive": false, "reason_given": false},
					},
				}
				if diff := cmp.Diff(wantCases, uc.InvariantCases); diff != "" {
					t.Errorf("InvariantCases mismatch (-want +got):\n%s", diff)
				}
			},
		},
		{
			"Typescript use case writes the input class and its describe block",
			newFit("typescript", nil),
			refundInput,
			refundScenarios,
			getCreateResponseFull(t, tsState, refundScenarios, refundInput, getFragmentsValue(t, []map[string]string{
				{"path": ucTSPath, "symbol": ucName, "start_line": "3", "end_line": "12"},
				{"path": ucTSPath, "symbol": ucInputSymbol, "start_line": "14", "end_line": "23"},
				{"path": ucTSTestPath, "symbol": ucName, "start_line": "3", "end_line": "12"},
				{"path": ucTSTestPath, "symbol": ucInputSymbol, "start_line": "14", "end_line": "23"},
			})),
			func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) { assertWorkflow(t, ws, true) },
		},
		{
			"Inputs without invariants write the input type but no input test",
			newFit("go", nil),
			useCaseInput{inputs: refundInput.inputs},
			refundScenarios,
			getCreateResponseFull(t, goState, refundScenarios, useCaseInput{inputs: refundInput.inputs}, getFragmentsValue(t, []map[string]string{
				{"path": ucGoPath, "symbol": ucName, "start_line": "3", "end_line": "12"},
				{"path": ucGoPath, "symbol": ucGoCtor, "start_line": "14", "end_line": "23"},
				{"path": ucGoPath, "symbol": ucInputSymbol, "start_line": "25", "end_line": "34"},
				{"path": ucGoTestPath, "symbol": ucTestSymbol, "start_line": "3", "end_line": "12"},
			})),
			func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
				assertWorkflow(t, ws, true)
				if uc := code.UseCases[defaultTarget+"/"+ucGoPath]; len(uc.InvariantCases) != 0 {
					t.Errorf("expected no invariant cases, got %+v", uc.InvariantCases)
				}
			},
		},
		{
			"Invariants without scenarios write the input type but no test",
			newFit("go", nil),
			refundInput,
			nil,
			getCreateResponseFull(t, goState, nil, refundInput, getFragmentsValue(t, []map[string]string{
				{"path": ucGoPath, "symbol": ucName, "start_line": "3", "end_line": "12"},
				{"path": ucGoPath, "symbol": ucGoCtor, "start_line": "14", "end_line": "23"},
				{"path": ucGoPath, "symbol": ucInputSymbol, "start_line": "25", "end_line": "34"},
			})),
			func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
				assertWorkflow(t, ws, true)
				if _, ok := code.Order[defaultTarget+"/"+ucGoTestPath]; ok {
					t.Errorf("expected no test file")
				}
			},
		},
		{
			"Empty contract and no invariants write no input type",
			newFit("go", nil),
			useCaseInput{inputs: map[string]string{}, invariants: map[string]string{}},
			nil,
			getCreateResponseFull(t, goState, nil, useCaseInput{inputs: map[string]string{}, invariants: map[string]string{}},
				getFragmentsValue(t, []map[string]string{
					{"path": ucGoPath, "symbol": ucName, "start_line": "3", "end_line": "12"},
					{"path": ucGoPath, "symbol": ucGoCtor, "start_line": "14", "end_line": "23"},
				})),
			func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) { assertWorkflow(t, ws, true) },
		},
		{
			"Input of an unsupported type fails before staging",
			newFit("go", nil),
			useCaseInput{inputs: map[string]string{"amount": "int", "tags": "list"}},
			nil,
			withCreateError(getCreateResponseContainer(), "Invalid Use Case Input",
				`input "tags" has type "list"; arch_use_case can only generate string, uuid, int, number and bool inputs`),
			noStaging,
		},
		{
			"Scenario value that doesn't match its input type fails at the scenario",
			newFit("go", nil),
			refundInput,
			[]scenario{{id: "bad", when: map[string]string{"amount": "abc"}, then: map[string]string{"status": "refunded"}}},
			withCreateDiagnostics(getCreateResponseContainer(), diag.NewAttributeErrorDiagnostic(
				path.Root("scenarios").AtListIndex(0).AtName("when"), "Invalid scenario value",
				`Scenario "bad": input amount: "abc" is not an int. `+invalidScenarioHint)),
			noStaging,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			r := getCreateResponseContainer()
			req := resource.CreateRequest{Plan: tfsdk.Plan{
				Raw:    getObjectValueFull(t, plan, tc.scenarios, nil, tc.in, getFragmentsValue(t, nil), true),
				Schema: getResourceSchema().Schema,
			}}
			tc.fit.Create(context.Background(), req, &r)
			if diff := cmp.Diff(tc.want, r); diff != "" {
				t.Errorf("Create() mismatch (-want +got):\n%s", diff)
			}
			code, ws := memoryClients(t, tc.fit)
			tc.check(t, code, ws)
		})
	}
}

func TestUseCaseResourceCreateWithBadInvariant(t *testing.T) {
	plan := map[string]string{"id": defaultID, "name": ucName, "spec_lock_id": "abc123", "domain": ucDomain}
	in := useCaseInput{inputs: refundInput.inputs, invariants: map[string]string{"amount_known": "amount > missing"}}
	fit := newFit("go", nil)
	r := getCreateResponseContainer()
	fit.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{
		Raw:    getObjectValueFull(t, plan, nil, nil, in, getFragmentsValue(t, nil), true),
		Schema: getResourceSchema().Schema,
	}}, &r)
	assertSingleError(t, r.Diagnostics, path.Root("invariants").AtMapKey("amount_known"), "Invalid invariant", "missing")
	_, ws := memoryClients(t, fit)
	if len(ws.Opened) != 0 {
		t.Errorf("expected no staging workspace, got %v", ws.Opened)
	}
}

func TestUseCaseResourceUpdateWithInput(t *testing.T) {
	data := map[string]string{"id": ucGoID, "name": ucName, "spec_lock_id": "abc123", "domain": ucDomain}
	full := []seed{
		{ucGoPath, ucName, 3, 12}, {ucGoPath, ucGoCtor, 14, 23}, {ucGoPath, ucInputSymbol, 25, 34},
		{ucGoTestPath, ucTestSymbol, 3, 12}, {ucGoTestPath, ucGoInputTest, 14, 23},
	}
	priorFragments := getFragmentsValue(t, []map[string]string{
		{"path": ucGoPath, "symbol": ucName, "start_line": "3", "end_line": "12"},
		{"path": ucGoPath, "symbol": ucGoCtor, "start_line": "14", "end_line": "23"},
		{"path": ucGoPath, "symbol": ucInputSymbol, "start_line": "25", "end_line": "34"},
		{"path": ucGoTestPath, "symbol": ucTestSymbol, "start_line": "3", "end_line": "12"},
		{"path": ucGoTestPath, "symbol": ucGoInputTest, "start_line": "14", "end_line": "23"},
	})
	testCases := []struct {
		name      string
		in        useCaseInput
		scenarios []scenario
		want      []map[string]string
		gone      []string // keys of fragments that must be removed
	}{
		{
			"Dropping the contract and invariants removes the input type and its test",
			useCaseInput{},
			refundScenarios,
			[]map[string]string{
				{"path": ucGoPath, "symbol": ucName, "start_line": "3", "end_line": "12"},
				{"path": ucGoPath, "symbol": ucGoCtor, "start_line": "14", "end_line": "23"},
				{"path": ucGoTestPath, "symbol": ucTestSymbol, "start_line": "3", "end_line": "12"},
			},
			[]string{cc.Key(defaultTarget+"/"+ucGoPath, ucInputSymbol), cc.Key(defaultTarget+"/"+ucGoTestPath, ucGoInputTest)},
		},
		{
			"Dropping the scenarios removes both tests but keeps the input type",
			refundInput,
			nil,
			[]map[string]string{
				{"path": ucGoPath, "symbol": ucName, "start_line": "3", "end_line": "12"},
				{"path": ucGoPath, "symbol": ucGoCtor, "start_line": "14", "end_line": "23"},
				{"path": ucGoPath, "symbol": ucInputSymbol, "start_line": "25", "end_line": "34"},
			},
			[]string{cc.Key(defaultTarget+"/"+ucGoTestPath, ucTestSymbol), cc.Key(defaultTarget+"/"+ucGoTestPath, ucGoInputTest)},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fit := newFit("go", nil, full...)
			req := resource.UpdateRequest{
				State: tfsdk.State{Raw: getObjectValueFull(t, data, refundScenarios, nil, refundInput, priorFragments, false), Schema: getResourceSchema().Schema},
				Plan:  tfsdk.Plan{Raw: getObjectValueFull(t, data, tc.scenarios, nil, tc.in, getFragmentsValue(t, nil), true), Schema: getResourceSchema().Schema},
			}
			r := getUpdateResponseContainer()
			fit.Update(context.Background(), req, &r)
			want := resource.UpdateResponse{State: tfsdk.State{
				Raw:    getObjectValueFull(t, data, tc.scenarios, nil, tc.in, getFragmentsValue(t, tc.want), false),
				Schema: getResourceSchema().Schema,
			}}
			if diff := cmp.Diff(want, r); diff != "" {
				t.Errorf("Update() mismatch (-want +got):\n%s", diff)
			}
			code, ws := memoryClients(t, fit)
			assertWorkflow(t, ws, true)
			for _, key := range tc.gone {
				if _, ok := code.Fragments[key]; ok {
					t.Errorf("expected %s to be removed", key)
				}
			}
		})
	}
}

func TestUseCaseResourceReadWithInput(t *testing.T) {
	data := map[string]string{"id": ucGoID, "name": ucName, "spec_lock_id": "abc123", "domain": ucDomain}
	fragments := getFragmentsValue(t, []map[string]string{
		{"path": ucGoPath, "symbol": ucName, "start_line": "3", "end_line": "12"},
		{"path": ucGoPath, "symbol": ucGoCtor, "start_line": "14", "end_line": "23"},
		{"path": ucGoPath, "symbol": ucInputSymbol, "start_line": "25", "end_line": "34"},
		{"path": ucGoTestPath, "symbol": ucTestSymbol, "start_line": "3", "end_line": "12"},
		{"path": ucGoTestPath, "symbol": ucGoInputTest, "start_line": "14", "end_line": "23"},
	})
	base := []seed{{ucGoPath, ucName, 3, 12}, {ucGoPath, ucGoCtor, 14, 23}, {ucGoTestPath, ucTestSymbol, 3, 12}}
	testCases := []struct {
		name  string
		seeds []seed
		want  func(req resource.ReadRequest) resource.ReadResponse
	}{
		{
			"All fragments present keeps the resource",
			append(append([]seed(nil), base...), seed{ucGoPath, ucInputSymbol, 25, 34}, seed{ucGoTestPath, ucGoInputTest, 14, 23}),
			func(req resource.ReadRequest) resource.ReadResponse {
				return resource.ReadResponse{State: tfsdk.State{Raw: req.State.Raw.Copy(), Schema: req.State.Schema}}
			},
		},
		{
			"Missing input type removes the resource",
			append(append([]seed(nil), base...), seed{ucGoTestPath, ucGoInputTest, 14, 23}),
			func(resource.ReadRequest) resource.ReadResponse { return getRemovedReadResponse() },
		},
		{
			"Missing input test removes the resource",
			append(append([]seed(nil), base...), seed{ucGoPath, ucInputSymbol, 25, 34}),
			func(resource.ReadRequest) resource.ReadResponse { return getRemovedReadResponse() },
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fit := newFit("go", nil, tc.seeds...)
			req := resource.ReadRequest{State: tfsdk.State{
				Raw:    getObjectValueFull(t, data, refundScenarios, nil, refundInput, fragments, false),
				Schema: getResourceSchema().Schema,
			}}
			r := getReadResponseContainer(req)
			fit.Read(context.Background(), req, &r)
			if diff := cmp.Diff(tc.want(req), r); diff != "" {
				t.Errorf("Read() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestUseCaseResourceDeleteWithInput(t *testing.T) {
	data := map[string]string{"id": ucGoID, "name": ucName, "spec_lock_id": "abc123", "domain": ucDomain}
	// The state records no contract, invariants or scenarios, yet every fragment is removed.
	fit := newFit("go", nil,
		seed{ucGoPath, ucName, 3, 12}, seed{ucGoPath, ucGoCtor, 14, 23}, seed{ucGoPath, ucInputSymbol, 25, 34},
		seed{ucGoTestPath, ucTestSymbol, 3, 12}, seed{ucGoTestPath, ucGoInputTest, 14, 23})
	req := resource.DeleteRequest{State: tfsdk.State{
		Raw:    getObjectValueFull(t, data, nil, nil, useCaseInput{}, getFragmentsValue(t, []map[string]string{}), false),
		Schema: getResourceSchema().Schema,
	}}
	r := getDeleteResponseContainer()
	fit.Delete(context.Background(), req, &r)
	if diff := cmp.Diff(getDeleteResponse(), r); diff != "" {
		t.Errorf("Delete() mismatch (-want +got):\n%s", diff)
	}
	code, ws := memoryClients(t, fit)
	assertWorkflow(t, ws, true)
	if len(code.Fragments) != 0 {
		t.Errorf("expected every fragment to be removed, got %v", code.Fragments)
	}
}

func TestUseCaseResourceValidateConfig(t *testing.T) {
	unknownInvariants := tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, tftypes.UnknownValue)
	unknownWhen := tftypes.NewValue(getScenarioType(), map[string]tftypes.Value{
		"id":    tftypes.NewValue(tftypes.String, "later"),
		"given": getStringMapValue(nil),
		"when":  tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, tftypes.UnknownValue),
		"then":  getStringMapValue(map[string]string{"status": "refunded"}),
	})
	testCases := []struct {
		name      string
		in        useCaseInput
		scenarios []scenario
		overrides map[string]tftypes.Value
		want      diag.Diagnostics
	}{
		{"Valid input has no diagnostics", refundInput, refundScenarios, nil, nil},
		{"No contract or invariants has no diagnostics", useCaseInput{}, happyPath, nil, nil},
		{
			"Unsupported input type is reported",
			useCaseInput{inputs: map[string]string{"tags": "list"}}, nil, nil,
			diag.Diagnostics{diag.NewErrorDiagnostic("Invalid Use Case Input",
				`input "tags" has type "list"; arch_use_case can only generate string, uuid, int, number and bool inputs`)},
		},
		{
			"Bad scenario value is reported at the scenario",
			refundInput,
			[]scenario{refundScenarios[0], {id: "bad", when: map[string]string{"reason": "x", "amount": "1.5"}, then: map[string]string{}}},
			nil,
			diag.Diagnostics{diag.NewAttributeErrorDiagnostic(path.Root("scenarios").AtListIndex(1).AtName("when"), "Invalid scenario value",
				`Scenario "bad": input amount: "1.5" is not an int. `+invalidScenarioHint)},
		},
		{
			"Unknown invariants are skipped",
			useCaseInput{inputs: map[string]string{"tags": "list"}}, nil,
			map[string]tftypes.Value{"invariants": unknownInvariants},
			nil,
		},
		{
			"Unknown scenario values are skipped",
			useCaseInput{inputs: map[string]string{"tags": "list"}}, nil,
			map[string]tftypes.Value{"scenarios": tftypes.NewValue(tftypes.List{ElementType: getScenarioType()}, []tftypes.Value{unknownWhen})},
			nil,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			req := resource.ValidateConfigRequest{Config: tfsdk.Config{
				Raw:    getConfigValue(t, tc.in, tc.scenarios, tc.overrides),
				Schema: getResourceSchema().Schema,
			}}
			r := resource.ValidateConfigResponse{}
			(&useCaseResource{}).ValidateConfig(context.Background(), req, &r)
			if diff := cmp.Diff(tc.want, r.Diagnostics); diff != "" {
				t.Errorf("ValidateConfig() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// *** Test Helper Functions *** //

func getCreateResponseFull(t *testing.T, data map[string]string, scenarios []scenario, in useCaseInput, fragments tftypes.Value) resource.CreateResponse {
	return resource.CreateResponse{
		State: tfsdk.State{Raw: getObjectValueFull(t, data, scenarios, nil, in, fragments, false), Schema: getResourceSchema().Schema},
	}
}

func withCreateDiagnostics(r resource.CreateResponse, d ...diag.Diagnostic) resource.CreateResponse {
	r.Diagnostics = d
	return r
}

// getConfigValue builds a configuration: computed attributes are null, and overrides replace attributes.
func getConfigValue(t *testing.T, in useCaseInput, scenarios []scenario, overrides map[string]tftypes.Value) tftypes.Value {
	t.Helper()
	values := map[string]tftypes.Value{
		"id":              tftypes.NewValue(tftypes.String, nil),
		"name":            tftypes.NewValue(tftypes.String, ucName),
		"spec_lock_id":    tftypes.NewValue(tftypes.String, "abc123"),
		"domain":          tftypes.NewValue(tftypes.String, ucDomain),
		"module":          tftypes.NewValue(tftypes.String, nil),
		"scenarios":       getScenariosValue(scenarios),
		"edge_scenarios":  getScenariosValue(nil),
		"edge_lock_id":    tftypes.NewValue(tftypes.String, nil),
		"contract":        getContractValue(in.inputs),
		"invariants":      getStringMapValue(in.invariants),
		"dependencies":    getDependenciesValue(nil),
		"fragments":       tftypes.NewValue(tftypes.List{ElementType: getFragmentType()}, nil),
		"drift":           tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil),
		"ports":           tftypes.NewValue(schemaAttrType("ports"), nil),
		"entities":        tftypes.NewValue(schemaAttrType("entities"), nil),
		"steps":           tftypes.NewValue(schemaAttrType("steps"), nil),
		"result":          tftypes.NewValue(schemaAttrType("result"), nil),
		"security_policy": tftypes.NewValue(schemaAttrType("security_policy"), nil),
	}
	for k, v := range overrides {
		values[k] = v
	}
	return tftypes.NewValue(getAttributeTypes(), values)
}

// assertSingleError checks the diagnostics hold one error at the path, with the summary and a detail containing want.
func assertSingleError(t *testing.T, diags diag.Diagnostics, p path.Path, summary string, want string) {
	t.Helper()
	if len(diags) != 1 {
		t.Fatalf("expected one diagnostic, got %v", diags)
	}
	d, ok := diags[0].(diag.DiagnosticWithPath)
	if !ok || !d.Path().Equal(p) || d.Severity() != diag.SeverityError || d.Summary() != summary || !strings.Contains(d.Detail(), want) {
		t.Errorf("expected error %q at %s containing %q, got %v", summary, p, want, diags[0])
	}
}
