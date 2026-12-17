// Copyright matttrach 2026

package arch_adapter

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/matttrach/terraform-provider-arch/internal/kinds"
	cc "github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
	"github.com/matttrach/terraform-provider-arch/internal/provider/provider_data"
	wc "github.com/matttrach/terraform-provider-arch/internal/provider/workspace_client"
)

const (
	defaultTarget = "/target"
	defaultID     = "" // unknown in a plan
	adapterGoID   = "adapters/PaymentReaderSQL.go#PaymentReaderSQL"
	adapterGoPath = "adapters/PaymentReaderSQL.go"
)

// check inspects the memory clients after the call.
type check func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient)

// adapterData is the configured adapter with the given id.
func adapterData(id string) map[string]string {
	return map[string]string{"id": id, "name": "PaymentReaderSQL", "domain": "refunds", "port": "PaymentReader", "type": "sql"}
}

// withModule sets the module owning the adapter's port.
func withModule(data map[string]string, module string) map[string]string {
	data["module"] = module
	return data
}

func TestAdapterResourceMetadata(t *testing.T) {
	t.Run("Metadata function", func(t *testing.T) {
		testCases := []struct {
			name string
			fit  adapterResource
			want resource.MetadataResponse
		}{
			{"Basic test", adapterResource{}, resource.MetadataResponse{TypeName: "arch_adapter"}},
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

func TestAdapterResourceSchema(t *testing.T) {
	t.Run("Schema function", func(t *testing.T) {
		testCases := []struct {
			name string
			fit  adapterResource
			want resource.SchemaResponse
		}{
			{"Basic test", adapterResource{}, *getResourceSchema()},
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
				// The adapter's file doesn't depend on these, so changing them regenerates it in place.
				for _, update := range []string{"domain", "port", "type"} {
					a, ok := r.Schema.Attributes[update].(schema.StringAttribute)
					if !ok || !a.IsRequired() || len(a.PlanModifiers) != 0 {
						t.Errorf("expected %s to be required and updated in place", update)
					}
				}
				// The module owning the port is optional and also updated in place.
				if a, ok := r.Schema.Attributes["module"].(schema.StringAttribute); !ok || !a.IsOptional() || a.IsComputed() || len(a.PlanModifiers) != 0 {
					t.Errorf("expected module to be optional and updated in place")
				}
			})
		}
	})
}

func TestAdapterResourceCreate(t *testing.T) {
	t.Run("Create function", func(t *testing.T) {
		testCases := []struct {
			name  string
			fit   adapterResource
			have  resource.CreateRequest
			want  resource.CreateResponse
			check check
		}{
			{
				"Go adapter writes the struct under adapters",
				newFit("go", nil),
				// have
				getCreateRequest(t, adapterData(defaultID)),
				// want
				getCreateResponse(t, adapterData(adapterGoID),
					getFragmentsValue(t, []map[string]string{{"path": adapterGoPath, "symbol": "PaymentReaderSQL", "start_line": "3", "end_line": "12"}})),
				// check
				func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
					assertWorkflow(t, ws, true)
					if _, _, err := code.Locate(defaultTarget+"/"+adapterGoPath, "PaymentReaderSQL"); err != nil {
						t.Errorf("expected PaymentReaderSQL to be written: %v", err)
					}
				},
			},
			{
				"Typescript adapter writes a .ts file under adapters",
				newFit("typescript", nil),
				// have
				getCreateRequest(t, adapterData(defaultID)),
				// want
				getCreateResponse(t, adapterData("adapters/PaymentReaderSQL.ts#PaymentReaderSQL"),
					getFragmentsValue(t, []map[string]string{{"path": "adapters/PaymentReaderSQL.ts", "symbol": "PaymentReaderSQL", "start_line": "3", "end_line": "12"}})),
				// check
				func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) { assertWorkflow(t, ws, true) },
			},
			{
				"Port owned by another Go module is generated from that module",
				newFit("go", nil),
				// have
				getCreateRequest(t, withModule(adapterData(defaultID), "github.com/acme/refunds")),
				// want
				getCreateResponse(t, withModule(adapterData(adapterGoID), "github.com/acme/refunds"),
					getFragmentsValue(t, []map[string]string{{"path": adapterGoPath, "symbol": "PaymentReaderSQL", "start_line": "3", "end_line": "12"}})),
				// check
				func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
					assertWorkflow(t, ws, true)
					if got := code.Adapters[defaultTarget+"/"+adapterGoPath].Module; got != "github.com/acme/refunds" {
						t.Errorf("expected the adapter to be written with its port's module, got %q", got)
					}
				},
			},
			{
				"Port owned by a scoped npm package is generated from that package",
				newFit("typescript", nil),
				// have
				getCreateRequest(t, withModule(adapterData(defaultID), "@acme/refunds")),
				// want
				getCreateResponse(t, withModule(adapterData("adapters/PaymentReaderSQL.ts#PaymentReaderSQL"), "@acme/refunds"),
					getFragmentsValue(t, []map[string]string{{"path": "adapters/PaymentReaderSQL.ts", "symbol": "PaymentReaderSQL", "start_line": "3", "end_line": "12"}})),
				// check
				func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
					assertWorkflow(t, ws, true)
					if got := code.Adapters[defaultTarget+"/adapters/PaymentReaderSQL.ts"].Module; got != "@acme/refunds" {
						t.Errorf("expected the adapter to be written with its port's package, got %q", got)
					}
				},
			},
			{
				"Invalid module is a configuration error",
				newFit("typescript", nil),
				// have
				getCreateRequest(t, withModule(adapterData(defaultID), "Not A Package")),
				// want
				withCreateError(getCreateResponseContainer(), "Configuration Error", `module "Not A Package" is not a valid npm package name`),
				// check
				func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
					if len(ws.Opened) != 0 {
						t.Errorf("expected no staging workspace, got %v", ws.Opened)
					}
				},
			},
			{
				"Failed verification commits nothing",
				newFit("go", errors.New("does not implement PaymentReader")),
				// have
				getCreateRequest(t, adapterData(defaultID)),
				// want
				withCreateError(getCreateResponseContainer(), "TDD Verification Failed", "does not implement PaymentReader"),
				// check
				func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) { assertWorkflow(t, ws, false) },
			},
			{
				"Missing target_path is a configuration error",
				adapterResource{language: "go", codeClient: &cc.MemoryCodeClient{}, workspaceClient: &wc.MemoryWorkspaceClient{}},
				// have
				getCreateRequest(t, adapterData(defaultID)),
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

func TestAdapterResourceRead(t *testing.T) {
	t.Run("Read function", func(t *testing.T) {
		state := adapterData(adapterGoID)
		fragments := getFragmentsValue(t, []map[string]string{{"path": adapterGoPath, "symbol": "PaymentReaderSQL", "start_line": "3", "end_line": "12"}})
		testCases := []struct {
			name  string
			fit   adapterResource
			have  resource.ReadRequest
			want  resource.ReadResponse
			check check
		}{
			{
				"Unchanged fragment keeps its state",
				newFit("go", nil, seed{adapterGoPath, "PaymentReaderSQL", 3, 12}),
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
				newFit("go", nil, seed{adapterGoPath, "PaymentReaderSQL", 20, 29}),
				getReadRequest(t, state, fragments),
				getReadResponse(t, state,
					getFragmentsValue(t, []map[string]string{{"path": adapterGoPath, "symbol": "PaymentReaderSQL", "start_line": "20", "end_line": "29"}})),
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

func TestAdapterResourceUpdate(t *testing.T) {
	t.Run("Update function", func(t *testing.T) {
		prior := adapterData(adapterGoID)
		plan := adapterData(adapterGoID)
		plan["port"] = "PaymentLookup"
		testCases := []struct {
			name  string
			fit   adapterResource
			have  resource.UpdateRequest
			want  resource.UpdateResponse
			check check
		}{
			{
				"Changing the port regenerates the adapter and refreshes fragments",
				newFit("go", nil, seed{adapterGoPath, "PaymentReaderSQL", 3, 12}),
				getUpdateRequest(t,
					prior, getFragmentsValue(t, []map[string]string{{"path": adapterGoPath, "symbol": "PaymentReaderSQL", "start_line": "1", "end_line": "1"}}),
					plan, getFragmentsValue(t, nil)),
				getUpdateResponse(t, plan,
					getFragmentsValue(t, []map[string]string{{"path": adapterGoPath, "symbol": "PaymentReaderSQL", "start_line": "3", "end_line": "12"}})),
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

func TestAdapterResourceDelete(t *testing.T) {
	t.Run("Delete function", func(t *testing.T) {
		state := adapterData(adapterGoID)
		fragments := getFragmentsValue(t, []map[string]string{{"path": adapterGoPath, "symbol": "PaymentReaderSQL", "start_line": "3", "end_line": "12"}})
		testCases := []struct {
			name  string
			fit   adapterResource
			have  resource.DeleteRequest
			want  resource.DeleteResponse
			check check
		}{
			{
				"Delete removes the fragment and commits",
				newFit("go", nil, seed{adapterGoPath, "PaymentReaderSQL", 3, 12}),
				getDeleteRequest(t, state, fragments),
				getDeleteResponse(),
				func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
					assertWorkflow(t, ws, true)
					if _, _, err := code.Locate(defaultTarget+"/"+adapterGoPath, "PaymentReaderSQL"); !errors.Is(err, cc.ErrSymbolNotFound) {
						t.Errorf("expected PaymentReaderSQL to be removed, got %v", err)
					}
					if _, ok := code.Order[defaultTarget+"/"+adapterGoPath]; ok {
						t.Errorf("expected the file to be left empty")
					}
				},
			},
			{
				"Failed verification commits nothing",
				newFit("go", errors.New("still referenced"), seed{adapterGoPath, "PaymentReaderSQL", 3, 12}),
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

func newFit(language string, verifyErr error, seeds ...seed) adapterResource {
	code := &cc.MemoryCodeClient{Fragments: map[string]cc.LineRange{}, Order: map[string][]string{}}
	for _, s := range seeds {
		p := defaultTarget + "/" + s.path
		code.Fragments[cc.Key(p, s.symbol)] = cc.LineRange{Start: s.start, End: s.end}
		code.Order[p] = append(code.Order[p], s.symbol)
	}
	return adapterResource{
		targetPath:      defaultTarget,
		language:        language,
		codeClient:      code,
		workspaceClient: &wc.MemoryWorkspaceClient{VerifyErr: verifyErr},
	}
}

func memoryClients(t *testing.T, r adapterResource) (*cc.MemoryCodeClient, *wc.MemoryWorkspaceClient) {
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

// getObjectValue builds a resource object. In a plan, empty strings and a nil fragments value are
// unknown. An absent module, kind or config is null (the optional attribute is unset). Keys
// starting with "config." are config entries. The environment and dependencies follow the kind: null without
// one, unknown while it is unknown, and the kind's variables for the adapter otherwise.
func getObjectValue(t *testing.T, data map[string]string, fragments tftypes.Value, plan bool) tftypes.Value {
	t.Helper()
	stringMap := tftypes.Map{ElementType: tftypes.String}
	values := map[string]tftypes.Value{
		"module": tftypes.NewValue(tftypes.String, nil),
		"kind":   tftypes.NewValue(tftypes.String, nil),
		"config": tftypes.NewValue(stringMap, nil),
	}
	config := map[string]tftypes.Value{}
	for key, value := range data {
		switch {
		case strings.HasPrefix(key, "config."):
			config[strings.TrimPrefix(key, "config.")] = tftypes.NewValue(tftypes.String, value)
		case plan && value == "":
			values[key] = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
		default:
			values[key] = tftypes.NewValue(tftypes.String, value)
		}
	}
	if len(config) > 0 {
		values["config"] = tftypes.NewValue(stringMap, config)
	}
	kind, hasKind := data["kind"]
	switch {
	case !hasKind:
		values["environment"] = tftypes.NewValue(stringMap, nil)
		values["dependencies"] = tftypes.NewValue(stringMap, nil)
	case plan && kind == "":
		values["environment"] = tftypes.NewValue(stringMap, tftypes.UnknownValue)
		values["dependencies"] = tftypes.NewValue(stringMap, tftypes.UnknownValue)
	default:
		// A kind that doesn't exist has no environment or dependencies; ValidateConfig rejects it.
		k, _ := kinds.Get(kind)
		env := map[string]tftypes.Value{}
		for key, name := range k.Environment(data["name"]) {
			env[key] = tftypes.NewValue(tftypes.String, name)
		}
		deps := map[string]tftypes.Value{}
		for name, version := range k.Dependencies {
			deps[name] = tftypes.NewValue(tftypes.String, version)
		}
		values["environment"] = tftypes.NewValue(stringMap, env)
		values["dependencies"] = tftypes.NewValue(stringMap, deps)
	}
	values["fragments"] = fragments
	values["drift"] = driftValue(fragments, plan)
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
		"id":           tftypes.String,
		"name":         tftypes.String,
		"domain":       tftypes.String,
		"port":         tftypes.String,
		"module":       tftypes.String,
		"type":         tftypes.String,
		"kind":         tftypes.String,
		"config":       tftypes.Map{ElementType: tftypes.String},
		"environment":  tftypes.Map{ElementType: tftypes.String},
		"dependencies": tftypes.Map{ElementType: tftypes.String},
		"fragments":    tftypes.List{ElementType: getFragmentType()},
		"drift":        tftypes.List{ElementType: tftypes.String},
	}}
}

func getResourceSchema() *resource.SchemaResponse {
	var testResource adapterResource
	r := &resource.SchemaResponse{}
	testResource.Schema(context.Background(), resource.SchemaRequest{}, r)
	return r
}
