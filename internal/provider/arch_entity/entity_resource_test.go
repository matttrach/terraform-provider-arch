// Copyright matttrach 2026

package arch_entity

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	cc "github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
	"github.com/matttrach/terraform-provider-arch/internal/provider/provider_data"
	wc "github.com/matttrach/terraform-provider-arch/internal/provider/workspace_client"
)

const (
	defaultTarget = "/target"
	defaultID     = "" // unknown in a plan
	userGoID      = "domain/billing/User.go#User"
	userGoPath    = "domain/billing/User.go"
)

// check inspects the memory clients after the call.
type check func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient)

func TestEntityResourceMetadata(t *testing.T) {
	t.Run("Metadata function", func(t *testing.T) {
		testCases := []struct {
			name string
			fit  entityResource
			want resource.MetadataResponse
		}{
			{"Basic test", entityResource{}, resource.MetadataResponse{TypeName: "arch_entity"}},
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

func TestEntityResourceSchema(t *testing.T) {
	t.Run("Schema function", func(t *testing.T) {
		testCases := []struct {
			name string
			fit  entityResource
			want resource.SchemaResponse
		}{
			{"Basic test", entityResource{}, *getResourceSchema()},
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

func TestEntityResourceCreate(t *testing.T) {
	t.Run("Create function", func(t *testing.T) {
		testCases := []struct {
			name  string
			fit   entityResource
			have  resource.CreateRequest
			want  resource.CreateResponse
			check check
		}{
			{
				"Go entity writes the struct under its domain",
				newFit("go", nil),
				// have
				getCreateRequest(t, map[string]string{"id": defaultID, "name": "User", "domain": "billing"}),
				// want
				getCreateResponse(t, map[string]string{"id": userGoID, "name": "User", "domain": "billing"},
					goUserFragments(t, "3", "12")),
				// check
				func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
					assertWorkflow(t, ws, true)
					for _, symbol := range []string{"User", "NewUser", "UserFromRecord", "UserRecordError"} {
						if _, _, err := code.Locate(defaultTarget+"/"+userGoPath, symbol); err != nil {
							t.Errorf("expected %s to be written: %v", symbol, err)
						}
					}
				},
			},
			{
				"Typescript entity writes a .ts file under its domain",
				newFit("typescript", nil),
				// have
				getCreateRequest(t, map[string]string{"id": defaultID, "name": "User", "domain": "billing"}),
				// want
				getCreateResponse(t, map[string]string{"id": "domain/billing/User.ts#User", "name": "User", "domain": "billing"},
					getFragmentsValue(t, []map[string]string{
						{"path": "domain/billing/User.ts", "symbol": "User", "start_line": "3", "end_line": "12"},
						{"path": "domain/billing/User.ts", "symbol": "UserRecordError", "start_line": "14", "end_line": "23"},
					})),
				// check
				func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) { assertWorkflow(t, ws, true) },
			},
			{
				"Failed verification commits nothing",
				newFit("go", errors.New("tests failed")),
				// have
				getCreateRequest(t, map[string]string{"id": defaultID, "name": "User", "domain": "billing"}),
				// want
				withCreateError(getCreateResponseContainer(), "TDD Verification Failed", "tests failed"),
				// check
				func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) { assertWorkflow(t, ws, false) },
			},
			{
				"Missing target_path is a configuration error",
				entityResource{language: "go", codeClient: &cc.MemoryCodeClient{}, workspaceClient: &wc.MemoryWorkspaceClient{}},
				// have
				getCreateRequest(t, map[string]string{"id": defaultID, "name": "User", "domain": "billing"}),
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

func TestEntityResourceRead(t *testing.T) {
	t.Run("Read function", func(t *testing.T) {
		state := map[string]string{"id": userGoID, "name": "User", "domain": "billing"}
		fragments := goUserFragments(t, "3", "12")
		testCases := []struct {
			name  string
			fit   entityResource
			have  resource.ReadRequest
			want  resource.ReadResponse
			check check
		}{
			{
				"Unchanged fragment keeps its state",
				newFit("go", nil, seed{userGoPath, "User", 3, 12}, seed{userGoPath, "NewUser", 14, 23}, seed{userGoPath, "UserFromRecord", 25, 34}, seed{userGoPath, "UserRecordError", 36, 45}),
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
				newFit("go", nil, seed{userGoPath, "User", 20, 29}, seed{userGoPath, "NewUser", 14, 23}, seed{userGoPath, "UserFromRecord", 25, 34}, seed{userGoPath, "UserRecordError", 36, 45}),
				getReadRequest(t, state, fragments),
				getReadResponse(t, state, goUserFragments(t, "20", "29")),
				func(*testing.T, *cc.MemoryCodeClient, *wc.MemoryWorkspaceClient) {},
			},
			{
				"An entity written before the record decoder is removed from state to regenerate",
				newFit("go", nil, seed{userGoPath, "User", 3, 12}, seed{userGoPath, "NewUser", 14, 23}),
				getReadRequest(t, state, fragments),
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

func TestEntityResourceUpdate(t *testing.T) {
	t.Run("Update function", func(t *testing.T) {
		state := map[string]string{"id": userGoID, "name": "User", "domain": "billing"}
		testCases := []struct {
			name  string
			fit   entityResource
			have  resource.UpdateRequest
			want  resource.UpdateResponse
			check check
		}{
			{
				"Update rewrites the entity and refreshes fragments",
				newFit("go", nil, seed{userGoPath, "User", 3, 12}, seed{userGoPath, "NewUser", 14, 23}, seed{userGoPath, "UserFromRecord", 25, 34}, seed{userGoPath, "UserRecordError", 36, 45}),
				getUpdateRequest(t,
					state, getFragmentsValue(t, []map[string]string{{"path": userGoPath, "symbol": "User", "start_line": "1", "end_line": "1"}}),
					state, getFragmentsValue(t, nil)),
				getUpdateResponse(t, state, goUserFragments(t, "3", "12")),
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

func TestEntityResourceDelete(t *testing.T) {
	t.Run("Delete function", func(t *testing.T) {
		state := map[string]string{"id": userGoID, "name": "User", "domain": "billing"}
		fragments := goUserFragments(t, "3", "12")
		testCases := []struct {
			name  string
			fit   entityResource
			have  resource.DeleteRequest
			want  resource.DeleteResponse
			check check
		}{
			{
				"Delete removes the fragment and commits",
				newFit("go", nil, seed{userGoPath, "User", 3, 12}, seed{userGoPath, "NewUser", 14, 23}, seed{userGoPath, "UserFromRecord", 25, 34}, seed{userGoPath, "UserRecordError", 36, 45}),
				getDeleteRequest(t, state, fragments),
				getDeleteResponse(),
				func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
					assertWorkflow(t, ws, true)
					if _, _, err := code.Locate(defaultTarget+"/"+userGoPath, "User"); !errors.Is(err, cc.ErrSymbolNotFound) {
						t.Errorf("expected User to be removed, got %v", err)
					}
					if _, ok := code.Order[defaultTarget+"/"+userGoPath]; ok {
						t.Errorf("expected the file to be left empty")
					}
				},
			},
			{
				"Failed verification commits nothing",
				newFit("go", errors.New("still referenced"), seed{userGoPath, "User", 3, 12}, seed{userGoPath, "NewUser", 14, 23}, seed{userGoPath, "UserFromRecord", 25, 34}, seed{userGoPath, "UserRecordError", 36, 45}),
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

func TestEntityResourceDrift(t *testing.T) {
	ctx := context.Background()
	state := map[string]string{"id": userGoID, "name": "User", "domain": "billing"}
	fragments := goUserFragments(t, "3", "12")

	fit := newFit("go", nil, seed{userGoPath, "User", 3, 12}, seed{userGoPath, "NewUser", 14, 23}, seed{userGoPath, "UserFromRecord", 25, 34}, seed{userGoPath, "UserRecordError", 36, 45})
	code, _ := memoryClients(t, fit)
	code.Tamper(filepath.Join(defaultTarget, userGoPath), "User")

	// Read reports the edited fragment and keeps the recorded digest.
	req := getReadRequest(t, state, fragments)
	read := getReadResponseContainer(req)
	fit.Read(ctx, req, &read)
	if read.Diagnostics.HasError() {
		t.Fatal(read.Diagnostics)
	}
	var drift []string
	read.State.GetAttribute(ctx, path.Root("drift"), &drift)
	if len(drift) != 1 || drift[0] != userGoID {
		t.Fatalf("expected %s to drift, got %v", userGoID, drift)
	}
	var got types.List
	read.State.GetAttribute(ctx, path.Root("fragments"), &got)
	var want types.List
	req.State.GetAttribute(ctx, path.Root("fragments"), &want)
	if !got.Equal(want) {
		t.Errorf("expected the recorded fragments to be kept, got %v", got)
	}

	// ModifyPlan turns the drift into an update.
	plan := tfsdk.Plan{Raw: read.State.Raw.Copy(), Schema: read.State.Schema}
	mp := resource.ModifyPlanResponse{Plan: plan}
	fit.ModifyPlan(ctx, resource.ModifyPlanRequest{State: read.State, Plan: plan}, &mp)
	if mp.Diagnostics.WarningsCount() != 1 {
		t.Errorf("expected one warning, got %v", mp.Diagnostics)
	}
	mp.Plan.GetAttribute(ctx, path.Root("fragments"), &got)
	if !got.IsUnknown() {
		t.Errorf("expected fragments to be planned unknown, got %v", got)
	}

	// Update regenerates the fragment and clears the drift.
	update := getUpdateResponseContainer()
	fit.Update(ctx, resource.UpdateRequest{State: read.State, Plan: mp.Plan}, &update)
	if diff := cmp.Diff(getUpdateResponse(t, state, fragments), update); diff != "" {
		t.Errorf("Update() mismatch (-want +got):\n%s", diff)
	}
}

func TestEntityResourceValidateConfig(t *testing.T) {
	data := map[string]string{"id": defaultID, "name": "Album", "domain": "catalog"}
	testCases := []struct {
		name   string
		fields []field
		errs   []string
	}{
		{"No fields are valid", nil, nil},
		{"Typed fields are valid", []field{{"title", "string", false}, {"photos", "list(Photo)", false}, {"taken_at", "time", true}}, nil},
		{"An unknown type waits for apply", []field{{"photo", "", false}}, nil},
		{"A bad type is reported on the field", []field{{"title", "text", false}}, []string{"Invalid Field Type"}},
		{"A duplicate field is reported", []field{{"title", "string", false}, {"title", "int", false}}, []string{"Invalid Entity Fields"}},
		{"A field named id is reported", []field{{"id", "string", false}}, []string{"Invalid Entity Fields"}},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			raw := withFields(getObjectValue(t, data, getFragmentsValue(t, nil), true), tc.fields)
			var r entityResource
			resp := resource.ValidateConfigResponse{}
			r.ValidateConfig(context.Background(), resource.ValidateConfigRequest{
				Config: tfsdk.Config{Raw: raw, Schema: getResourceSchema().Schema},
			}, &resp)
			var got []string
			for _, d := range resp.Diagnostics.Errors() {
				got = append(got, d.Summary())
			}
			if diff := cmp.Diff(tc.errs, got); diff != "" {
				t.Errorf("ValidateConfig() errors mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestEntityResourceCreateWithFields(t *testing.T) {
	fit := newFit("typescript", nil)
	data := map[string]string{"id": defaultID, "name": "Album", "domain": "catalog"}
	fields := []field{{"title", "string", false}, {"photos", "list(Photo)", false}, {"taken_at", "time", true}}
	req := resource.CreateRequest{Plan: tfsdk.Plan{
		Raw:    withFields(getObjectValue(t, data, getFragmentsValue(t, nil), true), fields),
		Schema: getResourceSchema().Schema,
	}}
	resp := getCreateResponseContainer()
	fit.Create(context.Background(), req, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	code, _ := memoryClients(t, fit)
	got := code.Entities[defaultTarget+"/domain/catalog/Album.ts"]
	var names []string
	for _, f := range got.Fields {
		names = append(names, f.Name+":"+f.Type.String()+":"+strconv.FormatBool(f.Optional))
	}
	want := []string{"title:string:false", "photos:list(Photo):false", "taken_at:time:true"}
	if diff := cmp.Diff(want, names); diff != "" {
		t.Errorf("written fields mismatch (-want +got):\n%s", diff)
	}
}

// *** Test Helper Functions *** //

// seed is a fragment already present in the memory code client, relative to defaultTarget.
type seed struct {
	path   string
	symbol string
	start  int
	end    int
}

func newFit(language string, verifyErr error, seeds ...seed) entityResource {
	code := &cc.MemoryCodeClient{Fragments: map[string]cc.LineRange{}, Order: map[string][]string{}}
	for _, s := range seeds {
		p := defaultTarget + "/" + s.path
		code.Fragments[cc.Key(p, s.symbol)] = cc.LineRange{Start: s.start, End: s.end}
		code.Order[p] = append(code.Order[p], s.symbol)
	}
	return entityResource{
		targetPath:      defaultTarget,
		language:        language,
		codeClient:      code,
		workspaceClient: &wc.MemoryWorkspaceClient{VerifyErr: verifyErr},
	}
}

func memoryClients(t *testing.T, r entityResource) (*cc.MemoryCodeClient, *wc.MemoryWorkspaceClient) {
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
	if _, ok := values["fields"]; !ok {
		values["fields"] = getFieldsValue(nil)
	}
	if _, ok := values["kind"]; !ok {
		values["kind"] = tftypes.NewValue(tftypes.String, kindEntity)
	}
	if _, ok := values["constraints"]; !ok {
		values["constraints"] = getConstraintsValue(nil)
	}
	return tftypes.NewValue(getAttributeTypes(), values)
}

// withConstraints replaces the kind and constraints of a resource object.
func withConstraints(v tftypes.Value, kind string, constraints []constraint) tftypes.Value {
	values := map[string]tftypes.Value{}
	if err := v.As(&values); err != nil {
		panic(err)
	}
	values["kind"] = tftypes.NewValue(tftypes.String, kind)
	values["constraints"] = getConstraintsValue(constraints)
	return tftypes.NewValue(getAttributeTypes(), values)
}

// constraint is a configured entity constraint; an empty message is null.
type constraint struct {
	name    string
	rule    string
	message string
}

func getConstraintType() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"name":    tftypes.String,
		"rule":    tftypes.String,
		"message": tftypes.String,
	}}
}

// getConstraintsValue builds the constraints list; nil means null.
func getConstraintsValue(constraints []constraint) tftypes.Value {
	listType := tftypes.List{ElementType: getConstraintType()}
	if constraints == nil {
		return tftypes.NewValue(listType, nil)
	}
	elems := make([]tftypes.Value, 0, len(constraints))
	for _, c := range constraints {
		message := tftypes.NewValue(tftypes.String, nil)
		if c.message != "" {
			message = tftypes.NewValue(tftypes.String, c.message)
		}
		elems = append(elems, tftypes.NewValue(getConstraintType(), map[string]tftypes.Value{
			"name":    tftypes.NewValue(tftypes.String, c.name),
			"rule":    tftypes.NewValue(tftypes.String, c.rule),
			"message": message,
		}))
	}
	return tftypes.NewValue(listType, elems)
}

// withFields replaces the fields of a resource object.
func withFields(v tftypes.Value, fields []field) tftypes.Value {
	values := map[string]tftypes.Value{}
	if err := v.As(&values); err != nil {
		panic(err)
	}
	values["fields"] = getFieldsValue(fields)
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
		"id":          tftypes.String,
		"name":        tftypes.String,
		"domain":      tftypes.String,
		"kind":        tftypes.String,
		"fields":      tftypes.List{ElementType: getFieldType()},
		"constraints": tftypes.List{ElementType: getConstraintType()},
		"fragments":   tftypes.List{ElementType: getFragmentType()},
		"drift":       tftypes.List{ElementType: tftypes.String},
	}}
}

func getFieldType() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"name":     tftypes.String,
		"type":     tftypes.String,
		"optional": tftypes.Bool,
	}}
}

// field is a configured entity field; an empty typ is unknown.
type field struct {
	name     string
	typ      string
	optional bool
}

// getFieldsValue builds the fields list; nil means null.
func getFieldsValue(fields []field) tftypes.Value {
	listType := tftypes.List{ElementType: getFieldType()}
	if fields == nil {
		return tftypes.NewValue(listType, nil)
	}
	elems := make([]tftypes.Value, 0, len(fields))
	for _, f := range fields {
		typ := tftypes.NewValue(tftypes.String, f.typ)
		if f.typ == "" {
			typ = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
		}
		elems = append(elems, tftypes.NewValue(getFieldType(), map[string]tftypes.Value{
			"name":     tftypes.NewValue(tftypes.String, f.name),
			"type":     typ,
			"optional": tftypes.NewValue(tftypes.Bool, f.optional),
		}))
	}
	return tftypes.NewValue(listType, elems)
}

// goUserFragments are the four fragments of the Go User entity, with User at the given lines.
func goUserFragments(t *testing.T, start, end string) tftypes.Value {
	t.Helper()
	return getFragmentsValue(t, []map[string]string{
		{"path": userGoPath, "symbol": "User", "start_line": start, "end_line": end},
		{"path": userGoPath, "symbol": "NewUser", "start_line": "14", "end_line": "23"},
		{"path": userGoPath, "symbol": "UserFromRecord", "start_line": "25", "end_line": "34"},
		{"path": userGoPath, "symbol": "UserRecordError", "start_line": "36", "end_line": "45"},
	})
}

func getResourceSchema() *resource.SchemaResponse {
	var testResource entityResource
	r := &resource.SchemaResponse{}
	testResource.Schema(context.Background(), resource.SchemaRequest{}, r)
	return r
}
