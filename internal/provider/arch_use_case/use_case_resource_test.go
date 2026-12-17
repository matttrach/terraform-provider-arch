// Copyright matttrach 2026

package arch_use_case

import (
	"context"
	"errors"
	"maps"
	"strconv"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	cc "github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
	wc "github.com/matttrach/terraform-provider-arch/internal/provider/workspace_client"
)

const (
	defaultTarget = "/target"
	defaultID     = "" // unknown in a plan
	ucName        = "RefundPayment"
	ucDomain      = "refunds"
	ucGoPath      = "application/RefundPayment.go"
	ucGoTestPath  = "application/RefundPayment_test.go"
	ucGoID        = "application/RefundPayment.go#RefundPayment"
	ucGoCtor      = "NewRefundPayment"
	ucTestSymbol  = "TestRefundPayment"
)

// check inspects the memory clients after the call.
type check func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient)

// scenario is the test-side shape of one element of the scenarios list.
type scenario struct {
	id    string
	given map[string]string
	when  map[string]string
	then  map[string]string
}

var happyPath = []scenario{{
	id:    "happy",
	given: map[string]string{"payment": "settled"},
	when:  map[string]string{"action": "refund"},
	then:  map[string]string{"status": "refunded"},
}}

var paymentDeps = map[string]map[string]string{"payments": {"port": "PaymentReader", "method": "Get", "key": ""}}

func TestUseCaseResourceMetadata(t *testing.T) {
	t.Run("Metadata function", func(t *testing.T) {
		testCases := []struct {
			name string
			fit  useCaseResource
			want resource.MetadataResponse
		}{
			{"Basic test", useCaseResource{}, resource.MetadataResponse{TypeName: "arch_use_case"}},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				res := resource.MetadataResponse{}
				tc.fit.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "arch"}, &res)
				if res != tc.want {
					t.Errorf("Metadata() is %v; want %v", res, tc.want)
				}
			})
		}
	})
}

func TestUseCaseResourceSchema(t *testing.T) {
	t.Run("Schema function", func(t *testing.T) {
		testCases := []struct {
			name string
			fit  useCaseResource
			want resource.SchemaResponse
		}{
			{"Basic test", useCaseResource{}, *getResourceSchema()},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				r := resource.SchemaResponse{}
				tc.fit.Schema(context.Background(), resource.SchemaRequest{}, &r)
				if diff := cmp.Diff(tc.want, r); diff != "" {
					t.Errorf("Schema() mismatch (-want +got):\n%s", diff)
				}
				for _, computed := range []string{"id", "fragments"} {
					if a, ok := r.Schema.Attributes[computed]; !ok || !a.IsComputed() {
						t.Errorf("expected %s to be computed", computed)
					}
				}
				if a, ok := r.Schema.Attributes["name"].(schema.StringAttribute); !ok || len(a.PlanModifiers) == 0 {
					t.Errorf("expected name to require replacement")
				}
				// The module owning the ports is optional and updated in place.
				if a, ok := r.Schema.Attributes["module"].(schema.StringAttribute); !ok || !a.IsOptional() || a.IsComputed() || len(a.PlanModifiers) != 0 {
					t.Errorf("expected module to be optional and updated in place")
				}
			})
		}
	})
}

func TestUseCaseResourceCreate(t *testing.T) {
	t.Run("Create function", func(t *testing.T) {
		plan := map[string]string{"id": defaultID, "name": ucName, "spec_lock_id": "abc123", "domain": ucDomain}
		state := map[string]string{"id": ucGoID, "name": ucName, "spec_lock_id": "abc123", "domain": ucDomain}
		testCases := []struct {
			name  string
			fit   useCaseResource
			have  resource.CreateRequest
			want  resource.CreateResponse
			check check
		}{
			{
				"Go use case with scenarios writes the use case, its constructor and its test",
				newFit("go", nil),
				getCreateRequest(t, plan, happyPath, paymentDeps),
				getCreateResponse(t, state, happyPath, paymentDeps, getFragmentsValue(t, []map[string]string{
					{"path": ucGoPath, "symbol": ucName, "start_line": "3", "end_line": "12"},
					{"path": ucGoPath, "symbol": ucGoCtor, "start_line": "14", "end_line": "23"},
					{"path": ucGoTestPath, "symbol": ucTestSymbol, "start_line": "3", "end_line": "12"},
				})),
				func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
					assertWorkflow(t, ws, true)
					uc := code.UseCases[defaultTarget+"/"+ucGoPath]
					if uc.Domain != ucDomain || uc.Dependencies["payments"].Port != "PaymentReader" {
						t.Errorf("expected the domain and dependencies to reach the code client, got %+v", uc)
					}
				},
			},
			{
				"Go use case without scenarios writes no test",
				newFit("go", nil),
				getCreateRequest(t, plan, nil, nil),
				getCreateResponse(t, state, nil, nil, getFragmentsValue(t, []map[string]string{
					{"path": ucGoPath, "symbol": ucName, "start_line": "3", "end_line": "12"},
					{"path": ucGoPath, "symbol": ucGoCtor, "start_line": "14", "end_line": "23"},
				})),
				func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
					assertWorkflow(t, ws, true)
					if _, ok := code.Order[defaultTarget+"/"+ucGoTestPath]; ok {
						t.Errorf("expected no test file")
					}
				},
			},
			{
				"Typescript use case writes .ts and .spec.ts files",
				newFit("typescript", nil),
				getCreateRequest(t, plan, happyPath, nil),
				getCreateResponse(t,
					map[string]string{"id": "application/RefundPayment.ts#RefundPayment", "name": ucName, "spec_lock_id": "abc123", "domain": ucDomain},
					happyPath, nil, getFragmentsValue(t, []map[string]string{
						{"path": "application/RefundPayment.ts", "symbol": ucName, "start_line": "3", "end_line": "12"},
						{"path": "application/RefundPayment.spec.ts", "symbol": ucName, "start_line": "3", "end_line": "12"},
					})),
				func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
					assertWorkflow(t, ws, true)
					// The TypeScript test is a describe block named after the use case.
					if _, _, err := code.Locate(defaultTarget+"/application/RefundPayment.spec.ts", ucName); err != nil {
						t.Errorf("expected the describe block to be written: %v", err)
					}
				},
			},
			{
				"Dependency without a port fails SOLID validation",
				newFit("go", nil),
				getCreateRequest(t, plan, nil, map[string]map[string]string{"payments": {"port": "", "method": "Get", "key": ""}}),
				withCreateError(getCreateResponseContainer(), "SOLID Validation Error",
					"use case RefundPayment has dependency payments with no port defined"),
				func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
					if len(ws.Opened) != 0 {
						t.Errorf("expected no staging workspace, got %v", ws.Opened)
					}
				},
			},
			{
				"Domain that is not a Go package name fails SOLID validation",
				newFit("go", nil),
				getCreateRequest(t, map[string]string{"id": defaultID, "name": ucName, "spec_lock_id": "abc123", "domain": "my-refunds"}, nil, nil),
				withCreateError(getCreateResponseContainer(), "SOLID Validation Error",
					`use case RefundPayment has domain "my-refunds" which is not a valid Go package name`),
				func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
					if len(ws.Opened) != 0 {
						t.Errorf("expected no staging workspace, got %v", ws.Opened)
					}
				},
			},
			{
				"Ports owned by another Go module reach the code client",
				newFit("go", nil),
				getCreateRequest(t, withModule(plan, "github.com/acme/refunds"), nil, paymentDeps),
				getCreateResponse(t, withModule(state, "github.com/acme/refunds"), nil, paymentDeps, getFragmentsValue(t, []map[string]string{
					{"path": ucGoPath, "symbol": ucName, "start_line": "3", "end_line": "12"},
					{"path": ucGoPath, "symbol": ucGoCtor, "start_line": "14", "end_line": "23"},
				})),
				func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
					assertWorkflow(t, ws, true)
					if got := code.UseCases[defaultTarget+"/"+ucGoPath].Module; got != "github.com/acme/refunds" {
						t.Errorf("expected the module to reach the code client, got %q", got)
					}
				},
			},
			{
				"Invalid module is a configuration error",
				newFit("go", nil),
				getCreateRequest(t, withModule(plan, "not a module"), nil, nil),
				withCreateError(getCreateResponseContainer(), "Configuration Error",
					`module "not a module" is not a valid Go import path: malformed import path "not a module": invalid char ' '`),
				func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
					if len(ws.Opened) != 0 {
						t.Errorf("expected no staging workspace, got %v", ws.Opened)
					}
				},
			},
			{
				"Failed verification commits nothing",
				newFit("go", errors.New("tests failed")),
				getCreateRequest(t, plan, happyPath, nil),
				withCreateError(getCreateResponseContainer(), "TDD Verification Failed", "tests failed"),
				func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) { assertWorkflow(t, ws, false) },
			},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				r := getCreateResponseContainer()
				tc.fit.Create(context.Background(), tc.have, &r)
				if diff := cmp.Diff(tc.want, r); diff != "" {
					t.Errorf("Create() mismatch (-want +got):\n%s", diff)
				}
				code, ws := memoryClients(t, tc.fit)
				tc.check(t, code, ws)
			})
		}
	})
}

func TestUseCaseResourceRead(t *testing.T) {
	t.Run("Read function", func(t *testing.T) {
		state := map[string]string{"id": ucGoID, "name": ucName, "spec_lock_id": "abc123", "domain": ucDomain}
		fragments := getFragmentsValue(t, []map[string]string{
			{"path": ucGoPath, "symbol": ucName, "start_line": "3", "end_line": "12"},
			{"path": ucGoPath, "symbol": ucGoCtor, "start_line": "14", "end_line": "23"},
			{"path": ucGoTestPath, "symbol": ucTestSymbol, "start_line": "3", "end_line": "12"},
		})
		testCases := []struct {
			name  string
			fit   useCaseResource
			have  resource.ReadRequest
			want  resource.ReadResponse
			check check
		}{
			{
				"Moved fragments refresh their line numbers",
				newFit("go", nil, seed{ucGoPath, ucName, 5, 14}, seed{ucGoPath, ucGoCtor, 16, 25}, seed{ucGoTestPath, ucTestSymbol, 7, 16}),
				getReadRequest(t, state, happyPath, paymentDeps, fragments),
				getReadResponse(t, state, happyPath, paymentDeps, getFragmentsValue(t, []map[string]string{
					{"path": ucGoPath, "symbol": ucName, "start_line": "5", "end_line": "14"},
					{"path": ucGoPath, "symbol": ucGoCtor, "start_line": "16", "end_line": "25"},
					{"path": ucGoTestPath, "symbol": ucTestSymbol, "start_line": "7", "end_line": "16"},
				})),
				func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
					if len(ws.Opened) != 0 {
						t.Errorf("expected Read not to open a staging workspace, got %v", ws.Opened)
					}
				},
			},
			{
				"Missing test fragment removes the resource from state",
				newFit("go", nil, seed{ucGoPath, ucName, 3, 12}, seed{ucGoPath, ucGoCtor, 14, 23}),
				getReadRequest(t, state, happyPath, nil, fragments),
				getRemovedReadResponse(),
				func(*testing.T, *cc.MemoryCodeClient, *wc.MemoryWorkspaceClient) {},
			},
			{
				"Missing constructor fragment removes the resource from state",
				newFit("go", nil, seed{ucGoPath, ucName, 3, 12}, seed{ucGoTestPath, ucTestSymbol, 3, 12}),
				getReadRequest(t, state, happyPath, nil, fragments),
				getRemovedReadResponse(),
				func(*testing.T, *cc.MemoryCodeClient, *wc.MemoryWorkspaceClient) {},
			},
			{
				"Missing primary fragment removes the resource from state",
				newFit("go", nil, seed{ucGoPath, ucGoCtor, 14, 23}, seed{ucGoTestPath, ucTestSymbol, 3, 12}),
				getReadRequest(t, state, happyPath, nil, fragments),
				getRemovedReadResponse(),
				func(*testing.T, *cc.MemoryCodeClient, *wc.MemoryWorkspaceClient) {},
			},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				r := getReadResponseContainer(tc.have)
				tc.fit.Read(context.Background(), tc.have, &r)
				if diff := cmp.Diff(tc.want, r); diff != "" {
					t.Errorf("Read() mismatch (-want +got):\n%s", diff)
				}
				code, ws := memoryClients(t, tc.fit)
				tc.check(t, code, ws)
			})
		}
	})
}

func TestUseCaseResourceUpdate(t *testing.T) {
	t.Run("Update function", func(t *testing.T) {
		state := map[string]string{"id": ucGoID, "name": ucName, "spec_lock_id": "abc123", "domain": ucDomain}
		bothFragments := getFragmentsValue(t, []map[string]string{
			{"path": ucGoPath, "symbol": ucName, "start_line": "3", "end_line": "12"},
			{"path": ucGoPath, "symbol": ucGoCtor, "start_line": "14", "end_line": "23"},
			{"path": ucGoTestPath, "symbol": ucTestSymbol, "start_line": "3", "end_line": "12"},
		})
		seeds := []seed{{ucGoPath, ucName, 3, 12}, {ucGoPath, ucGoCtor, 14, 23}, {ucGoTestPath, ucTestSymbol, 3, 12}}
		testCases := []struct {
			name  string
			fit   useCaseResource
			have  resource.UpdateRequest
			want  resource.UpdateResponse
			check check
		}{
			{
				"Changed scenarios rewrite the test",
				newFit("go", nil, seeds...),
				getUpdateRequest(t,
					updateSide{state, nil, nil, bothFragments},
					updateSide{state, happyPath, nil, getFragmentsValue(t, nil)}),
				getUpdateResponse(t, state, happyPath, nil, bothFragments),
				func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) { assertWorkflow(t, ws, true) },
			},
			{
				"Removing all scenarios removes the test",
				newFit("go", nil, seeds...),
				getUpdateRequest(t,
					updateSide{state, happyPath, nil, bothFragments},
					updateSide{state, nil, nil, getFragmentsValue(t, nil)}),
				getUpdateResponse(t, state, nil, nil, getFragmentsValue(t, []map[string]string{
					{"path": ucGoPath, "symbol": ucName, "start_line": "3", "end_line": "12"},
					{"path": ucGoPath, "symbol": ucGoCtor, "start_line": "14", "end_line": "23"},
				})),
				func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
					assertWorkflow(t, ws, true)
					if _, _, err := code.Locate(defaultTarget+"/"+ucGoTestPath, ucTestSymbol); !errors.Is(err, cc.ErrSymbolNotFound) {
						t.Errorf("expected the test to be removed, got %v", err)
					}
				},
			},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				r := getUpdateResponseContainer()
				tc.fit.Update(context.Background(), tc.have, &r)
				if diff := cmp.Diff(tc.want, r); diff != "" {
					t.Errorf("Update() mismatch (-want +got):\n%s", diff)
				}
				code, ws := memoryClients(t, tc.fit)
				tc.check(t, code, ws)
			})
		}
	})
}

func TestUseCaseResourceDelete(t *testing.T) {
	t.Run("Delete function", func(t *testing.T) {
		state := map[string]string{"id": ucGoID, "name": ucName, "spec_lock_id": "abc123", "domain": ucDomain}
		fragments := getFragmentsValue(t, []map[string]string{
			{"path": ucGoPath, "symbol": ucName, "start_line": "3", "end_line": "12"},
			{"path": ucGoPath, "symbol": ucGoCtor, "start_line": "14", "end_line": "23"},
			{"path": ucGoTestPath, "symbol": ucTestSymbol, "start_line": "3", "end_line": "12"},
		})
		seeds := []seed{{ucGoPath, ucName, 3, 12}, {ucGoPath, ucGoCtor, 14, 23}, {ucGoTestPath, ucTestSymbol, 3, 12}}
		testCases := []struct {
			name  string
			fit   useCaseResource
			have  resource.DeleteRequest
			want  resource.DeleteResponse
			check check
		}{
			{
				"Delete removes every fragment and commits",
				newFit("go", nil, seeds...),
				getDeleteRequest(t, state, happyPath, paymentDeps, fragments),
				getDeleteResponse(),
				func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
					assertWorkflow(t, ws, true)
					if len(code.Fragments) != 0 || len(code.Order) != 0 {
						t.Errorf("expected every fragment and file to be removed, got %v / %v", code.Fragments, code.Order)
					}
				},
			},
			{
				"Failed verification commits nothing",
				newFit("go", errors.New("still referenced"), seeds...),
				getDeleteRequest(t, state, happyPath, nil, fragments),
				withDeleteError(getDeleteResponse(), "TDD Verification Failed", "still referenced"),
				func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) { assertWorkflow(t, ws, false) },
			},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				r := getDeleteResponseContainer()
				tc.fit.Delete(context.Background(), tc.have, &r)
				if diff := cmp.Diff(tc.want, r); diff != "" {
					t.Errorf("Delete() mismatch (-want +got):\n%s", diff)
				}
				code, ws := memoryClients(t, tc.fit)
				tc.check(t, code, ws)
			})
		}
	})
}

// *** Test Helper Functions *** //

// seed is a fragment already present in the memory code client, relative to defaultTarget.
type seed struct {
	path   string
	symbol string
	start  int
	end    int
}

func newFit(language string, verifyErr error, seeds ...seed) useCaseResource {
	code := &cc.MemoryCodeClient{Fragments: map[string]cc.LineRange{}, Order: map[string][]string{}}
	for _, s := range seeds {
		p := defaultTarget + "/" + s.path
		code.Fragments[cc.Key(p, s.symbol)] = cc.LineRange{Start: s.start, End: s.end}
		code.Order[p] = append(code.Order[p], s.symbol)
	}
	return useCaseResource{
		targetPath:      defaultTarget,
		language:        language,
		codeClient:      code,
		workspaceClient: &wc.MemoryWorkspaceClient{VerifyErr: verifyErr},
	}
}

func memoryClients(t *testing.T, r useCaseResource) (*cc.MemoryCodeClient, *wc.MemoryWorkspaceClient) {
	t.Helper()
	code, ok := r.codeClient.(*cc.MemoryCodeClient)
	if !ok {
		t.Fatalf("expected a memory code client, got %T", r.codeClient)
	}
	ws, ok := r.workspaceClient.(*wc.MemoryWorkspaceClient)
	if !ok {
		t.Fatalf("expected a memory workspace client, got %T", r.workspaceClient)
	}
	return code, ws
}

// assertWorkflow checks the staging workflow ran once, and whether it was committed.
func assertWorkflow(t *testing.T, ws *wc.MemoryWorkspaceClient, committed bool) {
	t.Helper()
	if len(ws.Opened) != 1 || len(ws.Verified) != 1 || len(ws.Cleaned) != 1 || ws.Released != 1 {
		t.Errorf("expected one open/verify/cleanup/release, got %+v", ws)
	}
	if committed && len(ws.Committed) != 1 {
		t.Errorf("expected one commit, got %v", ws.Committed)
	}
	if !committed && len(ws.Committed) != 0 {
		t.Errorf("expected nothing committed, got %v", ws.Committed)
	}
}

// getObjectValue builds a resource object with no contract and no invariants. In a plan, empty strings are unknown.
func getObjectValue(t *testing.T, data map[string]string, scenarios []scenario, deps map[string]map[string]string, fragments tftypes.Value, plan bool) tftypes.Value {
	t.Helper()
	return getObjectValueFull(t, data, scenarios, deps, useCaseInput{}, fragments, plan)
}

// useCaseInput is the test-side shape of the contract and invariants attributes.
type useCaseInput struct {
	inputs     map[string]string // input name to type; nil means a null contract
	invariants map[string]string // nil means null
	// execute overrides the ports, steps and result attributes, which are null by default.
	execute map[string]tftypes.Value
}

// getObjectValueFull builds a resource object with no edge scenarios. In a plan, empty strings are unknown.
func getObjectValueFull(t *testing.T, data map[string]string, scenarios []scenario, deps map[string]map[string]string, in useCaseInput, fragments tftypes.Value, plan bool) tftypes.Value {
	t.Helper()
	return getObjectValueEdge(t, data, scenarios, nil, deps, in, fragments, plan)
}

// getObjectValueEdge builds a resource object; edge_lock_id and module are read from data and are null when missing.
// In a plan, empty strings are unknown.
func getObjectValueEdge(t *testing.T, data map[string]string, scenarios []scenario, edge []scenario, deps map[string]map[string]string, in useCaseInput, fragments tftypes.Value, plan bool) tftypes.Value {
	t.Helper()
	values := map[string]tftypes.Value{
		"edge_lock_id": tftypes.NewValue(tftypes.String, nil),
		"module":       tftypes.NewValue(tftypes.String, nil),
	}
	for key, value := range data {
		if plan && value == "" {
			values[key] = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
		} else {
			values[key] = tftypes.NewValue(tftypes.String, value)
		}
	}
	values["scenarios"] = getScenariosValue(scenarios)
	values["edge_scenarios"] = getScenariosValue(edge)
	values["contract"] = getContractValue(in.inputs)
	values["invariants"] = getStringMapValue(in.invariants)
	values["dependencies"] = getDependenciesValue(deps)
	values["fragments"] = fragments
	values["drift"] = driftValue(fragments, plan)
	for _, name := range []string{"ports", "entities", "steps", "result", "security_policy"} {
		values[name] = tftypes.NewValue(schemaAttrType(name), nil)
	}
	for k, v := range in.execute {
		values[k] = v
	}
	return tftypes.NewValue(getAttributeTypes(), values)
}

// getContractValue builds a contract with the inputs (all required) and no outputs; nil means null.
func getContractValue(inputs map[string]string) tftypes.Value {
	if inputs == nil {
		return tftypes.NewValue(getContractType(), nil)
	}
	values := make(map[string]tftypes.Value, len(inputs))
	for name, typ := range inputs {
		values[name] = tftypes.NewValue(getContractInputType(), map[string]tftypes.Value{
			"type":      tftypes.NewValue(tftypes.String, typ),
			"required":  tftypes.NewValue(tftypes.Bool, true),
			"sensitive": tftypes.NewValue(tftypes.Bool, nil),
			"max_len":   tftypes.NewValue(tftypes.Number, nil),
		})
	}
	return tftypes.NewValue(getContractType(), map[string]tftypes.Value{
		"inputs":  tftypes.NewValue(tftypes.Map{ElementType: getContractInputType()}, values),
		"outputs": tftypes.NewValue(tftypes.Map{ElementType: getContractOutputType()}, map[string]tftypes.Value{}),
	})
}

func getStringMapValue(m map[string]string) tftypes.Value {
	mapType := tftypes.Map{ElementType: tftypes.String}
	if m == nil {
		return tftypes.NewValue(mapType, nil)
	}
	values := make(map[string]tftypes.Value, len(m))
	for k, v := range m {
		values[k] = tftypes.NewValue(tftypes.String, v)
	}
	return tftypes.NewValue(mapType, values)
}

// getScenariosValue builds the scenarios list; nil means null (not configured).
func getScenariosValue(scenarios []scenario) tftypes.Value {
	listType := tftypes.List{ElementType: getScenarioType()}
	if scenarios == nil {
		return tftypes.NewValue(listType, nil)
	}
	elems := make([]tftypes.Value, 0, len(scenarios))
	for _, s := range scenarios {
		elems = append(elems, tftypes.NewValue(getScenarioType(), map[string]tftypes.Value{
			"id":    tftypes.NewValue(tftypes.String, s.id),
			"given": getStringMapValue(s.given),
			"when":  getStringMapValue(s.when),
			"then":  getStringMapValue(s.then),
		}))
	}
	return tftypes.NewValue(listType, elems)
}

// getDependenciesValue builds the dependencies map; nil means null. An empty key is null.
func getDependenciesValue(deps map[string]map[string]string) tftypes.Value {
	mapType := tftypes.Map{ElementType: getDependencyType()}
	if deps == nil {
		return tftypes.NewValue(mapType, nil)
	}
	values := make(map[string]tftypes.Value, len(deps))
	for name, d := range deps {
		key := tftypes.NewValue(tftypes.String, nil)
		if d["key"] != "" {
			key = tftypes.NewValue(tftypes.String, d["key"])
		}
		values[name] = tftypes.NewValue(getDependencyType(), map[string]tftypes.Value{
			"port":   tftypes.NewValue(tftypes.String, d["port"]),
			"method": tftypes.NewValue(tftypes.String, d["method"]),
			"key":    key,
		})
	}
	return tftypes.NewValue(mapType, values)
}

// getFragmentsValue builds the fragments list; nil means unknown (a plan for a computed attribute).
func getFragmentsValue(t *testing.T, fragments []map[string]string) tftypes.Value {
	t.Helper()
	listType := tftypes.List{ElementType: getFragmentType()}
	if fragments == nil {
		return tftypes.NewValue(listType, tftypes.UnknownValue)
	}
	elems := make([]tftypes.Value, 0, len(fragments))
	for _, f := range fragments {
		start, err := strconv.ParseInt(f["start_line"], 10, 64)
		if err != nil {
			t.Fatalf("bad start_line %q: %v", f["start_line"], err)
		}
		end, err := strconv.ParseInt(f["end_line"], 10, 64)
		if err != nil {
			t.Fatalf("bad end_line %q: %v", f["end_line"], err)
		}
		elems = append(elems, tftypes.NewValue(getFragmentType(), map[string]tftypes.Value{
			"path":       tftypes.NewValue(tftypes.String, f["path"]),
			"symbol":     tftypes.NewValue(tftypes.String, f["symbol"]),
			"start_line": tftypes.NewValue(tftypes.Number, start),
			"end_line":   tftypes.NewValue(tftypes.Number, end),
			"sha256":     tftypes.NewValue(tftypes.String, fragmentDigest(f)),
		}))
	}
	return tftypes.NewValue(listType, elems)
}

func getCreateRequest(t *testing.T, data map[string]string, scenarios []scenario, deps map[string]map[string]string) resource.CreateRequest {
	return resource.CreateRequest{
		Plan: tfsdk.Plan{Raw: getObjectValue(t, data, scenarios, deps, getFragmentsValue(t, nil), true), Schema: getResourceSchema().Schema},
	}
}
func getCreateResponseContainer() resource.CreateResponse {
	return resource.CreateResponse{State: tfsdk.State{Schema: getResourceSchema().Schema}}
}
func getCreateResponse(t *testing.T, data map[string]string, scenarios []scenario, deps map[string]map[string]string, fragments tftypes.Value) resource.CreateResponse {
	return resource.CreateResponse{
		State: tfsdk.State{Raw: getObjectValue(t, data, scenarios, deps, fragments, false), Schema: getResourceSchema().Schema},
	}
}
func withCreateError(r resource.CreateResponse, summary string, detail string) resource.CreateResponse {
	r.Diagnostics = diag.Diagnostics{diag.NewErrorDiagnostic(summary, detail)}
	return r
}

func getReadRequest(t *testing.T, data map[string]string, scenarios []scenario, deps map[string]map[string]string, fragments tftypes.Value) resource.ReadRequest {
	return resource.ReadRequest{
		State: tfsdk.State{Raw: getObjectValue(t, data, scenarios, deps, fragments, false), Schema: getResourceSchema().Schema},
	}
}

// getReadResponseContainer starts from the prior state, as the framework does.
func getReadResponseContainer(req resource.ReadRequest) resource.ReadResponse {
	return resource.ReadResponse{State: tfsdk.State{Raw: req.State.Raw.Copy(), Schema: req.State.Schema}}
}
func getReadResponse(t *testing.T, data map[string]string, scenarios []scenario, deps map[string]map[string]string, fragments tftypes.Value) resource.ReadResponse {
	return resource.ReadResponse{
		State: tfsdk.State{Raw: getObjectValue(t, data, scenarios, deps, fragments, false), Schema: getResourceSchema().Schema},
	}
}
func getRemovedReadResponse() resource.ReadResponse {
	return resource.ReadResponse{
		State: tfsdk.State{Raw: tftypes.NewValue(getAttributeTypes(), nil), Schema: getResourceSchema().Schema},
	}
}

// updateSide is the prior state or the plan of an update request.
type updateSide struct {
	data      map[string]string
	scenarios []scenario
	deps      map[string]map[string]string
	fragments tftypes.Value
}

func getUpdateRequest(t *testing.T, prior updateSide, plan updateSide) resource.UpdateRequest {
	return resource.UpdateRequest{
		State: tfsdk.State{Raw: getObjectValue(t, prior.data, prior.scenarios, prior.deps, prior.fragments, false), Schema: getResourceSchema().Schema},
		Plan:  tfsdk.Plan{Raw: getObjectValue(t, plan.data, plan.scenarios, plan.deps, plan.fragments, true), Schema: getResourceSchema().Schema},
	}
}
func getUpdateResponseContainer() resource.UpdateResponse {
	return resource.UpdateResponse{State: tfsdk.State{Schema: getResourceSchema().Schema}}
}
func getUpdateResponse(t *testing.T, data map[string]string, scenarios []scenario, deps map[string]map[string]string, fragments tftypes.Value) resource.UpdateResponse {
	return resource.UpdateResponse{
		State: tfsdk.State{Raw: getObjectValue(t, data, scenarios, deps, fragments, false), Schema: getResourceSchema().Schema},
	}
}

func getDeleteRequest(t *testing.T, data map[string]string, scenarios []scenario, deps map[string]map[string]string, fragments tftypes.Value) resource.DeleteRequest {
	return resource.DeleteRequest{
		State: tfsdk.State{Raw: getObjectValue(t, data, scenarios, deps, fragments, false), Schema: getResourceSchema().Schema},
	}
}
func getDeleteResponseContainer() resource.DeleteResponse {
	// A delete response does not need a schema as it results in a null state.
	return resource.DeleteResponse{}
}
func getDeleteResponse() resource.DeleteResponse {
	return resource.DeleteResponse{}
}
func withDeleteError(r resource.DeleteResponse, summary string, detail string) resource.DeleteResponse {
	r.Diagnostics = diag.Diagnostics{diag.NewErrorDiagnostic(summary, detail)}
	return r
}

func getScenarioType() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"id":    tftypes.String,
		"given": tftypes.Map{ElementType: tftypes.String},
		"when":  tftypes.Map{ElementType: tftypes.String},
		"then":  tftypes.Map{ElementType: tftypes.String},
	}}
}

func getDependencyType() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"port":   tftypes.String,
		"method": tftypes.String,
		"key":    tftypes.String,
	}}
}

func getFragmentType() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"path":       tftypes.String,
		"symbol":     tftypes.String,
		"start_line": tftypes.Number,
		"end_line":   tftypes.Number,
		"sha256":     tftypes.String,
	}}
}

func getContractInputType() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"type":      tftypes.String,
		"required":  tftypes.Bool,
		"sensitive": tftypes.Bool,
		"max_len":   tftypes.Number,
	}}
}

func getContractOutputType() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{"type": tftypes.String}}
}

func getContractType() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"inputs":  tftypes.Map{ElementType: getContractInputType()},
		"outputs": tftypes.Map{ElementType: getContractOutputType()},
	}}
}

func getAttributeTypes() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"id":              tftypes.String,
		"name":            tftypes.String,
		"spec_lock_id":    tftypes.String,
		"domain":          tftypes.String,
		"module":          tftypes.String,
		"scenarios":       tftypes.List{ElementType: getScenarioType()},
		"edge_scenarios":  tftypes.List{ElementType: getScenarioType()},
		"edge_lock_id":    tftypes.String,
		"contract":        getContractType(),
		"invariants":      tftypes.Map{ElementType: tftypes.String},
		"dependencies":    tftypes.Map{ElementType: getDependencyType()},
		"fragments":       tftypes.List{ElementType: getFragmentType()},
		"drift":           tftypes.List{ElementType: tftypes.String},
		"ports":           schemaAttrType("ports"),
		"entities":        schemaAttrType("entities"),
		"steps":           schemaAttrType("steps"),
		"result":          schemaAttrType("result"),
		"security_policy": schemaAttrType("security_policy"),
	}}
}

func getResourceSchema() *resource.SchemaResponse {
	var testResource useCaseResource
	r := &resource.SchemaResponse{}
	testResource.Schema(context.Background(), resource.SchemaRequest{}, r)
	return r
}

// withModule returns a copy of data with the module owning the use case's ports set.
func withModule(data map[string]string, module string) map[string]string {
	out := maps.Clone(data)
	out["module"] = module
	return out
}

// schemaAttrType is the Terraform type of a top-level schema attribute.
func schemaAttrType(name string) tftypes.Type {
	return getResourceSchema().Schema.Attributes[name].GetType().TerraformType(context.Background())
}
