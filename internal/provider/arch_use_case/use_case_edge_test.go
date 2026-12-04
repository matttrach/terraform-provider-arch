// Copyright matttrach 2026

package arch_use_case

import (
	"context"
	"strconv"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/lockid"
	cc "github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
	wc "github.com/matttrach/terraform-provider-arch/internal/provider/workspace_client"
)

const (
	specLockID         = "abc123" // the spec_lock_id of every test use case
	missingEdgeLock    = "edge_scenarios is set, so edge_lock_id must be set too: pass the edge_lock_id of the arch_edge_scenarios data source that holds the edge scenarios."
	missingEdge        = "edge_lock_id is set, so edge_scenarios must be set too: pass the scenarios of the arch_edge_scenarios data source that produced edge_lock_id."
	edgeLockMismatch   = "edge_lock_id is not the lock ID of spec_lock_id and edge_scenarios, so the edge scenarios were changed or extend a different behavior spec. Pass the scenarios and edge_lock_id of an arch_edge_scenarios data source whose spec_lock_id is the spec_lock_id of this use case."
	contradictsHappy   = `scenario "denied" contradicts scenario "happy": they have the same given and when but a different then`
	duplicatesHappy    = `scenario "again" duplicates scenario "happy": they have the same given, when and then`
	happyIDUsedTwice   = `scenario id "happy" is used by more than one scenario`
	invalidScenarios   = "Invalid Scenarios"
	edgeLockIDMismatch = "Edge Lock ID Mismatch"
)

var (
	edgeScenariosRoot = path.Root("edge_scenarios")
	edgeLockRoot      = path.Root("edge_lock_id")
)

// unsettled is an edge case of happyPath: the same action on a payment that has not settled.
var unsettled = []scenario{{
	id:    "unsettled",
	given: map[string]string{"payment": "pending"},
	when:  map[string]string{"action": "refund"},
	then:  map[string]string{"error": "not_settled"},
}}

// denied contradicts happyPath, again duplicates it, and reusedID reuses its id.
var (
	denied   = []scenario{{id: "denied", given: happyPath[0].given, when: happyPath[0].when, then: map[string]string{"error": "denied"}}}
	again    = []scenario{{id: "again", given: happyPath[0].given, when: happyPath[0].when, then: happyPath[0].then}}
	reusedID = []scenario{{id: "happy", given: map[string]string{"payment": "refunded"}, when: happyPath[0].when, then: map[string]string{"error": "refunded"}}}
)

func TestUseCaseResourceCreateWithEdgeScenarios(t *testing.T) {
	negative := []scenario{{id: "negative", when: map[string]string{"amount": "-5", "reason": "fraud"}, then: map[string]string{"error": "invalid"}}}
	badValue := []scenario{{id: "bad", when: map[string]string{"amount": "abc"}, then: map[string]string{"error": "invalid"}}}
	base := []map[string]string{
		{"path": ucGoPath, "symbol": ucName, "start_line": "3", "end_line": "12"},
		{"path": ucGoPath, "symbol": ucGoCtor, "start_line": "14", "end_line": "23"},
		{"path": ucGoTestPath, "symbol": ucTestSymbol, "start_line": "3", "end_line": "12"},
	}
	noStaging := func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
		if len(ws.Opened) != 0 {
			t.Errorf("expected no staging workspace, got %v", ws.Opened)
		}
	}
	failsAt := func(p path.Path, summary string, detail string) resource.CreateResponse {
		return withCreateDiagnostics(getCreateResponseContainer(), diag.NewAttributeErrorDiagnostic(p, summary, detail))
	}
	testCases := []struct {
		name      string
		in        useCaseInput
		scenarios []scenario
		edge      []scenario
		lock      string // the edge_lock_id; empty means null
		want      func(data map[string]string) resource.CreateResponse
		check     check
	}{
		{
			"Edge scenarios are written to the test after the core scenarios",
			useCaseInput{}, happyPath, unsettled, edgeLock(unsettled),
			func(data map[string]string) resource.CreateResponse {
				return getCreateResponseEdge(t, data, happyPath, unsettled, useCaseInput{}, getFragmentsValue(t, base))
			},
			func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
				assertWorkflow(t, ws, true)
				assertTestScenarios(t, code, "happy", "unsettled")
			},
		},
		{
			"Edge scenarios without core scenarios still write the test",
			useCaseInput{}, nil, unsettled, edgeLock(unsettled),
			func(data map[string]string) resource.CreateResponse {
				return getCreateResponseEdge(t, data, nil, unsettled, useCaseInput{}, getFragmentsValue(t, base))
			},
			func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
				assertWorkflow(t, ws, true)
				assertTestScenarios(t, code, "unsettled")
			},
		},
		{
			"Invariants are evaluated on the edge scenarios too",
			refundInput, refundScenarios, negative, edgeLock(negative),
			func(data map[string]string) resource.CreateResponse {
				return getCreateResponseEdge(t, data, refundScenarios, negative, refundInput, getFragmentsValue(t, []map[string]string{
					{"path": ucGoPath, "symbol": ucName, "start_line": "3", "end_line": "12"},
					{"path": ucGoPath, "symbol": ucGoCtor, "start_line": "14", "end_line": "23"},
					{"path": ucGoPath, "symbol": ucInputSymbol, "start_line": "25", "end_line": "34"},
					{"path": ucGoTestPath, "symbol": ucTestSymbol, "start_line": "3", "end_line": "12"},
					{"path": ucGoTestPath, "symbol": ucGoInputTest, "start_line": "14", "end_line": "23"},
				}))
			},
			func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
				assertWorkflow(t, ws, true)
				var got []string
				for _, c := range code.UseCases[defaultTarget+"/"+ucGoPath].InvariantCases {
					got = append(got, c.Scenario)
				}
				if diff := cmp.Diff([]string{"happy", "zero", "negative"}, got); diff != "" {
					t.Errorf("InvariantCases scenarios mismatch (-want +got):\n%s", diff)
				}
			},
		},
		{
			"Edge scenario value that does not match its input type fails at the edge scenario",
			refundInput, refundScenarios, badValue, edgeLock(badValue),
			func(map[string]string) resource.CreateResponse {
				return failsAt(edgeScenariosRoot.AtListIndex(0).AtName("when"), "Invalid scenario value",
					`Scenario "bad": input amount: "abc" is not an int. `+invalidScenarioHint)
			},
			noStaging,
		},
		{
			"Edge lock ID that does not match fails before staging",
			useCaseInput{}, happyPath, unsettled, edgeLock(denied),
			func(map[string]string) resource.CreateResponse {
				return failsAt(edgeLockRoot, edgeLockIDMismatch, edgeLockMismatch)
			},
			noStaging,
		},
		{
			"Edge scenarios without an edge lock ID fail before staging",
			useCaseInput{}, happyPath, unsettled, "",
			func(map[string]string) resource.CreateResponse {
				return failsAt(edgeLockRoot, "Missing Edge Lock ID", missingEdgeLock)
			},
			noStaging,
		},
		{
			"Edge lock ID without edge scenarios fails before staging",
			useCaseInput{}, happyPath, nil, edgeLock(unsettled),
			func(map[string]string) resource.CreateResponse {
				return failsAt(edgeScenariosRoot, "Missing Edge Scenarios", missingEdge)
			},
			noStaging,
		},
		{
			"Edge scenario that contradicts a core scenario fails before staging",
			useCaseInput{}, happyPath, denied, edgeLock(denied),
			func(map[string]string) resource.CreateResponse {
				return failsAt(edgeScenariosRoot, invalidScenarios, contradictsHappy)
			},
			noStaging,
		},
		{
			"Edge scenario that duplicates a core scenario fails before staging",
			useCaseInput{}, happyPath, again, edgeLock(again),
			func(map[string]string) resource.CreateResponse {
				return failsAt(edgeScenariosRoot, invalidScenarios, duplicatesHappy)
			},
			noStaging,
		},
		{
			"Edge scenario with the id of a core scenario fails before staging",
			useCaseInput{}, happyPath, reusedID, edgeLock(reusedID),
			func(map[string]string) resource.CreateResponse {
				return failsAt(edgeScenariosRoot, invalidScenarios, happyIDUsedTwice)
			},
			noStaging,
		},
		{
			"Inconsistent core scenarios fail at the core scenarios",
			useCaseInput{}, append(append([]scenario(nil), happyPath...), again...), nil, "",
			func(map[string]string) resource.CreateResponse {
				return failsAt(scenariosPath, invalidScenarios, duplicatesHappy)
			},
			noStaging,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fit := newFit("go", nil)
			plan := withEdgeLock(map[string]string{"id": defaultID, "name": ucName, "spec_lock_id": specLockID, "domain": ucDomain}, tc.lock)
			state := withEdgeLock(map[string]string{"id": ucGoID, "name": ucName, "spec_lock_id": specLockID, "domain": ucDomain}, tc.lock)
			req := resource.CreateRequest{Plan: tfsdk.Plan{
				Raw:    getObjectValueEdge(t, plan, tc.scenarios, tc.edge, nil, tc.in, getFragmentsValue(t, nil), true),
				Schema: getResourceSchema().Schema,
			}}
			r := getCreateResponseContainer()
			fit.Create(context.Background(), req, &r)
			if diff := cmp.Diff(tc.want(state), r); diff != "" {
				t.Errorf("Create() mismatch (-want +got):\n%s", diff)
			}
			code, ws := memoryClients(t, fit)
			tc.check(t, code, ws)
		})
	}
}

func TestUseCaseResourceReadWithEdgeScenarios(t *testing.T) {
	data := withEdgeLock(map[string]string{"id": ucGoID, "name": ucName, "spec_lock_id": specLockID, "domain": ucDomain}, edgeLock(unsettled))
	base := []seed{{ucGoPath, ucName, 3, 12}, {ucGoPath, ucGoCtor, 14, 23}}
	testCases := []struct {
		name  string
		in    useCaseInput
		seeds []seed
		kept  bool
	}{
		{"Edge scenarios own the test", useCaseInput{}, append(append([]seed(nil), base...), seed{ucGoTestPath, ucTestSymbol, 3, 12}), true},
		{"Missing test removes the resource", useCaseInput{}, base, false},
		{
			"Invariants and edge scenarios own the input test",
			refundInput,
			append(append([]seed(nil), base...), seed{ucGoPath, ucInputSymbol, 25, 34}, seed{ucGoTestPath, ucTestSymbol, 3, 12}),
			false,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fit := newFit("go", nil, tc.seeds...)
			fragments := make([]map[string]string, 0, len(tc.seeds))
			for _, s := range tc.seeds {
				fragments = append(fragments, map[string]string{"path": s.path, "symbol": s.symbol, "start_line": strconv.Itoa(s.start), "end_line": strconv.Itoa(s.end)})
			}
			req := resource.ReadRequest{State: tfsdk.State{
				Raw:    getObjectValueEdge(t, data, nil, unsettled, nil, tc.in, getFragmentsValue(t, fragments), false),
				Schema: getResourceSchema().Schema,
			}}
			r := getReadResponseContainer(req)
			fit.Read(context.Background(), req, &r)
			want := getRemovedReadResponse()
			if tc.kept {
				want = resource.ReadResponse{State: tfsdk.State{Raw: req.State.Raw.Copy(), Schema: req.State.Schema}}
			}
			if diff := cmp.Diff(want, r); diff != "" {
				t.Errorf("Read() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestUseCaseResourceValidateConfigWithEdgeScenarios(t *testing.T) {
	unknownString := tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
	unknownEdge := tftypes.NewValue(tftypes.List{ElementType: getScenarioType()}, tftypes.UnknownValue)
	edgeConfig := func(edge []scenario, lock string) map[string]tftypes.Value {
		overrides := map[string]tftypes.Value{"edge_scenarios": getScenariosValue(edge), "edge_lock_id": tftypes.NewValue(tftypes.String, nil)}
		if lock != "" {
			overrides["edge_lock_id"] = tftypes.NewValue(tftypes.String, lock)
		}
		return overrides
	}
	with := func(overrides map[string]tftypes.Value, key string, value tftypes.Value) map[string]tftypes.Value {
		overrides[key] = value
		return overrides
	}
	errorAt := func(p path.Path, summary string, detail string) diag.Diagnostics {
		return diag.Diagnostics{diag.NewAttributeErrorDiagnostic(p, summary, detail)}
	}
	badValue := []scenario{{id: "bad", when: map[string]string{"amount": "1.5"}, then: map[string]string{}}}
	testCases := []struct {
		name      string
		in        useCaseInput
		scenarios []scenario
		overrides map[string]tftypes.Value
		want      diag.Diagnostics
	}{
		{"Matching edge lock has no diagnostics", useCaseInput{}, happyPath, edgeConfig(unsettled, edgeLock(unsettled)), nil},
		{"Edge lock mismatch is reported", useCaseInput{}, happyPath, edgeConfig(unsettled, edgeLock(again)), errorAt(edgeLockRoot, edgeLockIDMismatch, edgeLockMismatch)},
		{"Missing edge lock is reported", useCaseInput{}, happyPath, edgeConfig(unsettled, ""), errorAt(edgeLockRoot, "Missing Edge Lock ID", missingEdgeLock)},
		{"Missing edge scenarios are reported", useCaseInput{}, happyPath, edgeConfig(nil, edgeLock(unsettled)), errorAt(edgeScenariosRoot, "Missing Edge Scenarios", missingEdge)},
		{"Contradiction is reported", useCaseInput{}, happyPath, edgeConfig(denied, edgeLock(denied)), errorAt(edgeScenariosRoot, invalidScenarios, contradictsHappy)},
		{
			"Inconsistent core scenarios are reported without edge scenarios",
			useCaseInput{}, append(append([]scenario(nil), happyPath...), again...), nil,
			errorAt(scenariosPath, invalidScenarios, duplicatesHappy),
		},
		{
			"Bad edge scenario value is reported at the edge scenario",
			refundInput, refundScenarios, edgeConfig(badValue, edgeLock(badValue)),
			errorAt(edgeScenariosRoot.AtListIndex(0).AtName("when"), "Invalid scenario value", `Scenario "bad": input amount: "1.5" is not an int. `+invalidScenarioHint),
		},
		{"Unknown edge lock is skipped", useCaseInput{}, happyPath, with(edgeConfig(denied, ""), "edge_lock_id", unknownString), nil},
		{"Unknown spec lock is skipped", useCaseInput{}, happyPath, with(edgeConfig(denied, edgeLock(denied)), "spec_lock_id", unknownString), nil},
		{
			"Unknown edge scenarios without an edge lock are still reported",
			useCaseInput{}, happyPath, with(edgeConfig(nil, ""), "edge_scenarios", unknownEdge),
			errorAt(edgeLockRoot, "Missing Edge Lock ID", missingEdgeLock),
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

// edgeLock is the edge_lock_id of edge scenarios that extend the test spec.
func edgeLock(edge []scenario) string {
	scenarios := make([]ir.Scenario, 0, len(edge))
	for _, s := range edge {
		scenarios = append(scenarios, ir.Scenario{ID: s.id, Given: s.given, When: s.when, Then: s.then})
	}
	return lockid.EdgeLockID(specLockID, scenarios)
}

// withEdgeLock sets edge_lock_id in data unless lock is empty, which leaves it null.
func withEdgeLock(data map[string]string, lock string) map[string]string {
	if lock != "" {
		data["edge_lock_id"] = lock
	}
	return data
}

func getCreateResponseEdge(t *testing.T, data map[string]string, scenarios []scenario, edge []scenario, in useCaseInput, fragments tftypes.Value) resource.CreateResponse {
	return resource.CreateResponse{
		State: tfsdk.State{Raw: getObjectValueEdge(t, data, scenarios, edge, nil, in, fragments, false), Schema: getResourceSchema().Schema},
	}
}

// assertTestScenarios checks the ids of the scenarios written to the Go use case test, in order.
func assertTestScenarios(t *testing.T, code *cc.MemoryCodeClient, ids ...string) {
	t.Helper()
	var got []string
	for _, s := range code.TestScenarios[defaultTarget+"/"+ucGoTestPath] {
		got = append(got, s.ID)
	}
	if diff := cmp.Diff(ids, got); diff != "" {
		t.Errorf("test scenarios mismatch (-want +got):\n%s", diff)
	}
}
