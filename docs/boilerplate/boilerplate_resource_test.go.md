<!-- markdownlint-disable-file MD041 -->

```Go
// Copyright matttrach 2026

package arch_boilerplate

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
	exampleGoID   = "boilerplate/billing/Example.go#Example"
	exampleGoPath = "boilerplate/billing/Example.go"
)

// check inspects the memory clients after the call.
type check func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient)

func TestBoilerplateResourceMetadata(t *testing.T) {
	t.Run("Metadata function", func(t *testing.T) {
		testCases := []struct {
			name string
			fit  BoilerplateResource
			want resource.MetadataResponse
		}{
			{"Basic test", BoilerplateResource{}, resource.MetadataResponse{TypeName: "arch_boilerplate"}},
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

func TestBoilerplateResourceSchema(t *testing.T) {
	t.Run("Schema function", func(t *testing.T) {
		testCases := []struct {
			name string
			fit  BoilerplateResource
			want resource.SchemaResponse
		}{
			{"Basic test", BoilerplateResource{}, *getResourceSchema()},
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

func TestBoilerplateResourceCreate(t *testing.T) {
	t.Run("Create function", func(t *testing.T) {
		testCases := []struct {
			name  string
			fit   BoilerplateResource
			have  resource.CreateRequest
			want  resource.CreateResponse
			check check
		}{
			{
				"Go writes the symbol under its domain",
				newFit("go", nil),
				// have
				getCreateRequest(t, map[string]string{"id": defaultID, "name": "Example", "domain": "billing"}),
				// want
				getCreateResponse(t, map[string]string{"id": exampleGoID, "name": "Example", "domain": "billing"},
					getFragmentsValue(t, []map[string]string{{"path": exampleGoPath, "symbol": "Example", "start_line": "3", "end_line": "12"}})),
				// check
				func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
					assertWorkflow(t, ws, true)
					if _, _, err := code.Locate(defaultTarget+"/"+exampleGoPath, "Example"); err != nil {
						t.Errorf("expected Example to be written: %v", err)
					}
				},
			},
			{
				"Typescript writes a .ts file under its domain",
				newFit("typescript", nil),
				// have
				getCreateRequest(t, map[string]string{"id": defaultID, "name": "Example", "domain": "billing"}),
				// want
				getCreateResponse(t, map[string]string{"id": "boilerplate/billing/Example.ts#Example", "name": "Example", "domain": "billing"},
					getFragmentsValue(t, []map[string]string{{"path": "boilerplate/billing/Example.ts", "symbol": "Example", "start_line": "3", "end_line": "12"}})),
				// check
				func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) { assertWorkflow(t, ws, true) },
			},
			{
				"Failed verification commits nothing",
				newFit("go", errors.New("tests failed")),
				// have
				getCreateRequest(t, map[string]string{"id": defaultID, "name": "Example", "domain": "billing"}),
				// want
				withCreateError(getCreateResponseContainer(), "TDD Verification Failed", "tests failed"),
				// check
				func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) { assertWorkflow(t, ws, false) },
			},
			{
				"Missing target_path is a configuration error",
				BoilerplateResource{language: "go", codeClient: &cc.MemoryCodeClient{}, workspaceClient: &wc.MemoryWorkspaceClient{}},
				// have
				getCreateRequest(t, map[string]string{"id": defaultID, "name": "Example", "domain": "billing"}),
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

func TestBoilerplateResourceRead(t *testing.T) {
	t.Run("Read function", func(t *testing.T) {
		state := map[string]string{"id": exampleGoID, "name": "Example", "domain": "billing"}
		fragments := getFragmentsValue(t, []map[string]string{{"path": exampleGoPath, "symbol": "Example", "start_line": "3", "end_line": "12"}})
		testCases := []struct {
			name  string
			fit   BoilerplateResource
			have  resource.ReadRequest
			want  resource.ReadResponse
			check check
		}{
			{
				"Unchanged fragment keeps its state",
				newFit("go", nil, seed{exampleGoPath, "Example", 3, 12}),
				// have
				getReadRequest(t, state, fragments),
				// want
				getReadResponse(t, state, fragments),
				// check
				func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
					if len(ws.Opened) != 0 {
						t.Errorf("expected Read not to open a staging workspace, got %v", ws.Opened)
					}
				},
			},
			{
				"Moved fragment refreshes its line numbers",
				newFit("go", nil, seed{exampleGoPath, "Example", 20, 29}),
				// have
				getReadRequest(t, state, fragments),
				// want
				getReadResponse(t, state,
					getFragmentsValue(t, []map[string]string{{"path": exampleGoPath, "symbol": "Example", "start_line": "20", "end_line": "29"}})),
				// check
				func(*testing.T, *cc.MemoryCodeClient, *wc.MemoryWorkspaceClient) {},
			},
			{
				"Missing symbol removes the resource from state",
				newFit("go", nil),
				// have
				getReadRequest(t, state, fragments),
				// want
				getRemovedReadResponse(),
				// check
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

func TestBoilerplateResourceUpdate(t *testing.T) {
	t.Run("Update function", func(t *testing.T) {
		state := map[string]string{"id": exampleGoID, "name": "Example", "domain": "billing"}
		testCases := []struct {
			name  string
			fit   BoilerplateResource
			have  resource.UpdateRequest
			want  resource.UpdateResponse
			check check
		}{
			{
				"Update rewrites the symbol and refreshes fragments",
				newFit("go", nil, seed{exampleGoPath, "Example", 3, 12}),
				// have
				getUpdateRequest(t,
					state, getFragmentsValue(t, []map[string]string{{"path": exampleGoPath, "symbol": "Example", "start_line": "1", "end_line": "1"}}),
					state, getFragmentsValue(t, nil)),
				// want
				getUpdateResponse(t, state,
					getFragmentsValue(t, []map[string]string{{"path": exampleGoPath, "symbol": "Example", "start_line": "3", "end_line": "12"}})),
				// check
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

func TestBoilerplateResourceDelete(t *testing.T) {
	t.Run("Delete function", func(t *testing.T) {
		state := map[string]string{"id": exampleGoID, "name": "Example", "domain": "billing"}
		fragments := getFragmentsValue(t, []map[string]string{{"path": exampleGoPath, "symbol": "Example", "start_line": "3", "end_line": "12"}})
		testCases := []struct {
			name  string
			fit   BoilerplateResource
			have  resource.DeleteRequest
			want  resource.DeleteResponse
			check check
		}{
			{
				"Delete removes the fragment and commits",
				newFit("go", nil, seed{exampleGoPath, "Example", 3, 12}),
				// have
				getDeleteRequest(t, state, fragments),
				// want
				getDeleteResponse(),
				// check
				func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
					assertWorkflow(t, ws, true)
					if _, _, err := code.Locate(defaultTarget+"/"+exampleGoPath, "Example"); !errors.Is(err, cc.ErrSymbolNotFound) {
						t.Errorf("expected Example to be removed, got %v", err)
					}
					if _, ok := code.Order[defaultTarget+"/"+exampleGoPath]; ok {
						t.Errorf("expected the file to be left empty")
					}
				},
			},
			{
				"Failed verification commits nothing",
				newFit("go", errors.New("still referenced"), seed{exampleGoPath, "Example", 3, 12}),
				// have
				getDeleteRequest(t, state, fragments),
				// want
				withDeleteError(getDeleteResponse(), "TDD Verification Failed", "still referenced"),
				// check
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

// newFit builds the function in test with memory clients, seeding the code client with existing fragments.
// A non-nil verifyErr makes the workspace client's Verify fail.
func newFit(language string, verifyErr error, seeds ...seed) BoilerplateResource {
	code := &cc.MemoryCodeClient{Fragments: map[string]cc.LineRange{}, Order: map[string][]string{}}
	for _, s := range seeds {
		p := defaultTarget + "/" + s.path
		code.Fragments[cc.Key(p, s.symbol)] = cc.LineRange{Start: s.start, End: s.end}
		code.Order[p] = append(code.Order[p], s.symbol)
	}
	return BoilerplateResource{
		targetPath:      defaultTarget,
		language:        language,
		codeClient:      code,
		workspaceClient: &wc.MemoryWorkspaceClient{VerifyErr: verifyErr},
	}
}

func memoryClients(t *testing.T, r BoilerplateResource) (*cc.MemoryCodeClient, *wc.MemoryWorkspaceClient) {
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

// getObjectValue builds a resource object. In a plan, empty strings are unknown.
// Add a case here for any boolean, number or nested attribute your resource has.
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
		}))
	}
	return tftypes.NewValue(listType, elems)
}

// Create.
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

// Read.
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

// Update.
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

// Delete.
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

// The helpers helpers.
func getFragmentType() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"path":       tftypes.String,
		"symbol":     tftypes.String,
		"start_line": tftypes.Number,
		"end_line":   tftypes.Number,
	}}
}

func getAttributeTypes() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"id":        tftypes.String,
		"name":      tftypes.String,
		"domain":    tftypes.String,
		"fragments": tftypes.List{ElementType: getFragmentType()},
	}}
}

func getResourceSchema() *resource.SchemaResponse {
	var testResource BoilerplateResource
	r := &resource.SchemaResponse{}
	testResource.Schema(context.Background(), resource.SchemaRequest{}, r)
	return r
}
```
