// Copyright matttrach 2026

package arch_port

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	cc "github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
	"github.com/matttrach/terraform-provider-arch/internal/provider/provider_data"
	wc "github.com/matttrach/terraform-provider-arch/internal/provider/workspace_client"
)

const (
	defaultTarget = "/target"
	defaultID     = "" // unknown in a plan
	portGoID      = "domain/refunds/PaymentReader.go#PaymentReader"
	portGoPath    = "domain/refunds/PaymentReader.go"
)

// check inspects the memory clients after the call.
type check func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient)

func TestPortResourceMetadata(t *testing.T) {
	t.Run("Metadata function", func(t *testing.T) {
		testCases := []struct {
			name string
			fit  portResource
			want resource.MetadataResponse
		}{
			{"Basic test", portResource{}, resource.MetadataResponse{TypeName: "arch_port"}},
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

func TestPortResourceSchema(t *testing.T) {
	t.Run("Schema function", func(t *testing.T) {
		testCases := []struct {
			name string
			fit  portResource
			want resource.SchemaResponse
		}{
			{"Basic test", portResource{}, *getResourceSchema()},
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
				for _, replace := range []string{"name", "domain"} {
					a, ok := r.Schema.Attributes[replace].(schema.StringAttribute)
					if !ok || len(a.PlanModifiers) == 0 {
						t.Errorf("expected %s to require replacement", replace)
					}
				}
			})
		}
	})
}

func TestPortResourceCreate(t *testing.T) {
	t.Run("Create function", func(t *testing.T) {
		testCases := []struct {
			name  string
			fit   portResource
			have  resource.CreateRequest
			want  resource.CreateResponse
			check check
		}{
			{
				"Go port writes the interface under its domain",
				newFit("go", nil),
				// have
				getCreateRequest(t, map[string]string{"id": defaultID, "name": "PaymentReader", "domain": "refunds"}),
				// want
				getCreateResponse(t, map[string]string{"id": portGoID, "name": "PaymentReader", "domain": "refunds"},
					portFragments(t, portGoPath)),
				// check
				func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
					assertWorkflow(t, ws, true)
					if _, _, err := code.Locate(defaultTarget+"/"+portGoPath, "PaymentReader"); err != nil {
						t.Errorf("expected PaymentReader to be written: %v", err)
					}
				},
			},
			{
				"Typescript port writes a .ts file under its domain",
				newFit("typescript", nil),
				// have
				getCreateRequest(t, map[string]string{"id": defaultID, "name": "PaymentReader", "domain": "refunds"}),
				// want
				getCreateResponse(t, map[string]string{"id": "domain/refunds/PaymentReader.ts#PaymentReader", "name": "PaymentReader", "domain": "refunds"},
					portFragments(t, "domain/refunds/PaymentReader.ts")),
				// check
				func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) { assertWorkflow(t, ws, true) },
			},
			{
				"Failed verification commits nothing",
				newFit("go", errors.New("tests failed")),
				// have
				getCreateRequest(t, map[string]string{"id": defaultID, "name": "PaymentReader", "domain": "refunds"}),
				// want
				withCreateError(getCreateResponseContainer(), "TDD Verification Failed", "tests failed"),
				// check
				func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) { assertWorkflow(t, ws, false) },
			},
			{
				"Missing target_path is a configuration error",
				portResource{language: "go", codeClient: &cc.MemoryCodeClient{}, workspaceClient: &wc.MemoryWorkspaceClient{}},
				// have
				getCreateRequest(t, map[string]string{"id": defaultID, "name": "PaymentReader", "domain": "refunds"}),
				// want
				withCreateError(getCreateResponseContainer(), provider_data.MissingTargetPathSummary, provider_data.MissingTargetPathDetail),
				// check
				func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
					if len(ws.Opened) != 0 {
						t.Errorf("expected no staging workspace, got %v", ws.Opened)
					}
				},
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

func TestPortResourceRead(t *testing.T) {
	t.Run("Read function", func(t *testing.T) {
		state := map[string]string{"id": portGoID, "name": "PaymentReader", "domain": "refunds"}
		fragments := portFragments(t, portGoPath)
		testCases := []struct {
			name  string
			fit   portResource
			have  resource.ReadRequest
			want  resource.ReadResponse
			check check
		}{
			{
				"Unchanged fragment keeps its state",
				newFit("go", nil, seed{portGoPath, "PaymentReader", 3, 12}, seed{portGoPath, "UnimplementedPaymentReader", 14, 23}),
				getReadRequest(t, state, fragments),
				getReadResponse(t, state, fragments),
				func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
					if len(ws.Opened) != 0 {
						t.Errorf("expected Read not to open a staging workspace, got %v", ws.Opened)
					}
				},
			},
			{
				"Moved fragment refreshes its line numbers",
				newFit("go", nil, seed{portGoPath, "PaymentReader", 20, 29}, seed{portGoPath, "UnimplementedPaymentReader", 31, 40}),
				getReadRequest(t, state, fragments),
				getReadResponse(t, state,
					getFragmentsValue(t, []map[string]string{
						{"path": portGoPath, "symbol": "PaymentReader", "start_line": "20", "end_line": "29"},
						{"path": portGoPath, "symbol": "UnimplementedPaymentReader", "start_line": "31", "end_line": "40"},
					})),
				func(*testing.T, *cc.MemoryCodeClient, *wc.MemoryWorkspaceClient) {},
			},
			{
				"Missing Unimplemented, as generated before 0.7, removes the resource from state",
				newFit("go", nil, seed{portGoPath, "PaymentReader", 3, 12}),
				getReadRequest(t, state, fragments),
				getRemovedReadResponse(),
				func(*testing.T, *cc.MemoryCodeClient, *wc.MemoryWorkspaceClient) {},
			},
			{
				"Missing fake of a port with methods removes the resource from state",
				newFit("go", nil, seed{portGoPath, "PaymentReader", 3, 12}, seed{portGoPath, "UnimplementedPaymentReader", 14, 23}),
				resource.ReadRequest{State: tfsdk.State{
					Raw:    withMethods(getObjectValue(t, state, fragments, false), []method{{name: "List", returns: "list(Payment)"}}),
					Schema: getResourceSchema().Schema,
				}},
				getRemovedReadResponse(),
				func(*testing.T, *cc.MemoryCodeClient, *wc.MemoryWorkspaceClient) {},
			},
			{
				"Missing symbol removes the resource from state",
				newFit("go", nil),
				getReadRequest(t, state, fragments),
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

func TestPortResourceUpdate(t *testing.T) {
	t.Run("Update function", func(t *testing.T) {
		state := map[string]string{"id": portGoID, "name": "PaymentReader", "domain": "refunds"}
		testCases := []struct {
			name  string
			fit   portResource
			have  resource.UpdateRequest
			want  resource.UpdateResponse
			check check
		}{
			{
				"Update rewrites the port and refreshes fragments",
				newFit("go", nil, seed{portGoPath, "PaymentReader", 3, 12}, seed{portGoPath, "UnimplementedPaymentReader", 14, 23}),
				getUpdateRequest(t,
					state, getFragmentsValue(t, []map[string]string{{"path": portGoPath, "symbol": "PaymentReader", "start_line": "1", "end_line": "1"}}),
					state, getFragmentsValue(t, nil)),
				getUpdateResponse(t, state,
					portFragments(t, portGoPath)),
				func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) { assertWorkflow(t, ws, true) },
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

func TestPortResourceDelete(t *testing.T) {
	t.Run("Delete function", func(t *testing.T) {
		state := map[string]string{"id": portGoID, "name": "PaymentReader", "domain": "refunds"}
		fragments := portFragments(t, portGoPath)
		testCases := []struct {
			name  string
			fit   portResource
			have  resource.DeleteRequest
			want  resource.DeleteResponse
			check check
		}{
			{
				"Delete removes the fragment and commits",
				newFit("go", nil, seed{portGoPath, "PaymentReader", 3, 12}, seed{portGoPath, "UnimplementedPaymentReader", 14, 23}),
				getDeleteRequest(t, state, fragments),
				getDeleteResponse(),
				func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
					assertWorkflow(t, ws, true)
					if _, _, err := code.Locate(defaultTarget+"/"+portGoPath, "PaymentReader"); !errors.Is(err, cc.ErrSymbolNotFound) {
						t.Errorf("expected PaymentReader to be removed, got %v", err)
					}
					if _, ok := code.Order[defaultTarget+"/"+portGoPath]; ok {
						t.Errorf("expected the file to be left empty")
					}
				},
			},
			{
				"Failed verification commits nothing",
				newFit("go", errors.New("still referenced"), seed{portGoPath, "PaymentReader", 3, 12}, seed{portGoPath, "UnimplementedPaymentReader", 14, 23}),
				getDeleteRequest(t, state, fragments),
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

func newFit(language string, verifyErr error, seeds ...seed) portResource {
	code := &cc.MemoryCodeClient{Fragments: map[string]cc.LineRange{}, Order: map[string][]string{}}
	for _, s := range seeds {
		p := defaultTarget + "/" + s.path
		code.Fragments[cc.Key(p, s.symbol)] = cc.LineRange{Start: s.start, End: s.end}
		code.Order[p] = append(code.Order[p], s.symbol)
	}
	return portResource{
		targetPath:      defaultTarget,
		language:        language,
		codeClient:      code,
		workspaceClient: &wc.MemoryWorkspaceClient{VerifyErr: verifyErr},
	}
}

func memoryClients(t *testing.T, r portResource) (*cc.MemoryCodeClient, *wc.MemoryWorkspaceClient) {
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

// getObjectValue builds a resource object. In a plan, empty strings and a nil fragments value are unknown.
func getObjectValue(t *testing.T, data map[string]string, fragments tftypes.Value, plan bool) tftypes.Value {
	t.Helper()
	values := make(map[string]tftypes.Value)
	for key, value := range data {
		switch {
		case plan && value == "":
			values[key] = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
		default:
			values[key] = tftypes.NewValue(tftypes.String, value)
		}
	}
	values["fragments"] = fragments
	values["drift"] = driftValue(fragments, plan)
	values["methods"] = getMethodsValue(nil)
	return tftypes.NewValue(getAttributeTypes(), values)
}

// portFragments are the fragments of a port without methods at path, as the memory client writes
// them: the interface, then its Unimplemented implementation.
func portFragments(t *testing.T, path string) tftypes.Value {
	t.Helper()
	return getFragmentsValue(t, []map[string]string{
		{"path": path, "symbol": "PaymentReader", "start_line": "3", "end_line": "12"},
		{"path": path, "symbol": "UnimplementedPaymentReader", "start_line": "14", "end_line": "23"},
	})
}

// method is a configured port method; params are name/type pairs.
type method struct {
	name            string
	params          [][2]string
	returns         string // "" is null and "?" unknown
	returnsOptional bool
}

func getParamType() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{"name": tftypes.String, "type": tftypes.String}}
}

func getMethodType() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"name":             tftypes.String,
		"params":           tftypes.List{ElementType: getParamType()},
		"returns":          tftypes.String,
		"returns_optional": tftypes.Bool,
	}}
}

// getMethodsValue builds the methods list; nil is null.
func getMethodsValue(methods []method) tftypes.Value {
	listType := tftypes.List{ElementType: getMethodType()}
	if methods == nil {
		return tftypes.NewValue(listType, nil)
	}
	elems := make([]tftypes.Value, 0, len(methods))
	for _, m := range methods {
		paramsType := tftypes.List{ElementType: getParamType()}
		params := tftypes.NewValue(paramsType, nil)
		if m.params != nil {
			ps := make([]tftypes.Value, 0, len(m.params))
			for _, p := range m.params {
				ps = append(ps, tftypes.NewValue(getParamType(), map[string]tftypes.Value{
					"name": tftypes.NewValue(tftypes.String, p[0]),
					"type": tftypes.NewValue(tftypes.String, p[1]),
				}))
			}
			params = tftypes.NewValue(paramsType, ps)
		}
		returns := tftypes.NewValue(tftypes.String, nil)
		switch m.returns {
		case "":
		case "?":
			returns = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
		default:
			returns = tftypes.NewValue(tftypes.String, m.returns)
		}
		elems = append(elems, tftypes.NewValue(getMethodType(), map[string]tftypes.Value{
			"name":             tftypes.NewValue(tftypes.String, m.name),
			"params":           params,
			"returns":          returns,
			"returns_optional": tftypes.NewValue(tftypes.Bool, m.returnsOptional),
		}))
	}
	return tftypes.NewValue(listType, elems)
}

// withMethods replaces the methods of a resource object.
func withMethods(v tftypes.Value, methods []method) tftypes.Value {
	values := map[string]tftypes.Value{}
	if err := v.As(&values); err != nil {
		panic(err)
	}
	values["methods"] = getMethodsValue(methods)
	return tftypes.NewValue(getAttributeTypes(), values)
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

func getCreateRequest(t *testing.T, data map[string]string) resource.CreateRequest {
	return resource.CreateRequest{
		Plan: tfsdk.Plan{Raw: getObjectValue(t, data, getFragmentsValue(t, nil), true), Schema: getResourceSchema().Schema},
	}
}
func getCreateResponseContainer() resource.CreateResponse {
	return resource.CreateResponse{State: tfsdk.State{Schema: getResourceSchema().Schema}}
}
func getCreateResponse(t *testing.T, data map[string]string, fragments tftypes.Value) resource.CreateResponse {
	return resource.CreateResponse{
		State: tfsdk.State{Raw: getObjectValue(t, data, fragments, false), Schema: getResourceSchema().Schema},
	}
}
func withCreateError(r resource.CreateResponse, summary string, detail string) resource.CreateResponse {
	r.Diagnostics = diag.Diagnostics{diag.NewErrorDiagnostic(summary, detail)}
	return r
}

func getReadRequest(t *testing.T, data map[string]string, fragments tftypes.Value) resource.ReadRequest {
	return resource.ReadRequest{
		State: tfsdk.State{Raw: getObjectValue(t, data, fragments, false), Schema: getResourceSchema().Schema},
	}
}

// getReadResponseContainer starts from the prior state, as the framework does.
func getReadResponseContainer(req resource.ReadRequest) resource.ReadResponse {
	return resource.ReadResponse{State: tfsdk.State{Raw: req.State.Raw.Copy(), Schema: req.State.Schema}}
}
func getReadResponse(t *testing.T, data map[string]string, fragments tftypes.Value) resource.ReadResponse {
	return resource.ReadResponse{
		State: tfsdk.State{Raw: getObjectValue(t, data, fragments, false), Schema: getResourceSchema().Schema},
	}
}
func getRemovedReadResponse() resource.ReadResponse {
	return resource.ReadResponse{
		State: tfsdk.State{Raw: tftypes.NewValue(getAttributeTypes(), nil), Schema: getResourceSchema().Schema},
	}
}

func getUpdateRequest(t *testing.T, prior map[string]string, priorFragments tftypes.Value, plan map[string]string, planFragments tftypes.Value) resource.UpdateRequest {
	return resource.UpdateRequest{
		State: tfsdk.State{Raw: getObjectValue(t, prior, priorFragments, false), Schema: getResourceSchema().Schema},
		Plan:  tfsdk.Plan{Raw: getObjectValue(t, plan, planFragments, true), Schema: getResourceSchema().Schema},
	}
}
func getUpdateResponseContainer() resource.UpdateResponse {
	return resource.UpdateResponse{State: tfsdk.State{Schema: getResourceSchema().Schema}}
}
func getUpdateResponse(t *testing.T, data map[string]string, fragments tftypes.Value) resource.UpdateResponse {
	return resource.UpdateResponse{
		State: tfsdk.State{Raw: getObjectValue(t, data, fragments, false), Schema: getResourceSchema().Schema},
	}
}

func getDeleteRequest(t *testing.T, data map[string]string, fragments tftypes.Value) resource.DeleteRequest {
	return resource.DeleteRequest{
		State: tfsdk.State{Raw: getObjectValue(t, data, fragments, false), Schema: getResourceSchema().Schema},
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

func getFragmentType() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"path":       tftypes.String,
		"symbol":     tftypes.String,
		"start_line": tftypes.Number,
		"end_line":   tftypes.Number,
		"sha256":     tftypes.String,
	}}
}

func getAttributeTypes() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"id":        tftypes.String,
		"name":      tftypes.String,
		"domain":    tftypes.String,
		"methods":   tftypes.List{ElementType: getMethodType()},
		"fragments": tftypes.List{ElementType: getFragmentType()},
		"drift":     tftypes.List{ElementType: tftypes.String},
	}}
}

func getResourceSchema() *resource.SchemaResponse {
	var testResource portResource
	r := &resource.SchemaResponse{}
	testResource.Schema(context.Background(), resource.SchemaRequest{}, r)
	return r
}
