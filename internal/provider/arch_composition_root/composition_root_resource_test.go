// Copyright matttrach 2026

package arch_composition_root

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	cc "github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
	"github.com/matttrach/terraform-provider-arch/internal/provider/provider_data"
	wc "github.com/matttrach/terraform-provider-arch/internal/provider/workspace_client"
)

const (
	defaultTarget = "/target"
	defaultID     = "" // unknown in a plan
	rootName      = "RefundsAPI"
	rootGoPath    = "cmd/refundsapi/main.go"
	rootGoID      = rootGoPath + "#RefundsAPI"
	rootTSPath    = "app/RefundsAPI.ts"
	rootTSID      = rootTSPath + "#RefundsAPI"
)

// check inspects the memory clients after the call.
type check func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient)

// wiring is a configured use_cases element; nil bindings are null.
type wiring struct {
	name     string
	bindings map[string]string
}

// defaultWirings wires one use case with a binding and one without.
var defaultWirings = []wiring{
	{"ListRefunds", nil},
	{"IssueRefund", map[string]string{"payments": "PaymentReaderSQL", "ledger": "LedgerWriterSQL"}},
}

// goFragments are the Go symbols the memory client records for the composition root, in order.
func goFragments(t *testing.T) tftypes.Value {
	return getFragmentsValue(t, []map[string]string{
		{"path": rootGoPath, "symbol": "RefundsAPI", "start_line": "3", "end_line": "12"},
		{"path": rootGoPath, "symbol": "NewRefundsAPI", "start_line": "14", "end_line": "23"},
		{"path": rootGoPath, "symbol": "main", "start_line": "25", "end_line": "34"},
	})
}

// goSeeds puts the Go composition root's symbols in the memory client, matching goFragments.
var goSeeds = []seed{
	{rootGoPath, "RefundsAPI", 3, 12},
	{rootGoPath, "NewRefundsAPI", 14, 23},
	{rootGoPath, "main", 25, 34},
}

func TestCompositionRootResourceMetadata(t *testing.T) {
	res := resource.MetadataResponse{}
	(&compositionRootResource{}).Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "arch"}, &res)
	if want := (resource.MetadataResponse{TypeName: "arch_composition_root"}); res != want {
		t.Errorf("Metadata() is %v; want %v", res, want)
	}
}

func TestCompositionRootResourceSchema(t *testing.T) {
	r := getResourceSchema()
	for _, computed := range []string{"id", "fragments"} {
		if a, ok := r.Schema.Attributes[computed]; !ok || !a.IsComputed() {
			t.Errorf("expected %s to be computed", computed)
		}
	}
	if a, ok := r.Schema.Attributes["name"].(schema.StringAttribute); !ok || !a.IsRequired() || len(a.PlanModifiers) == 0 {
		t.Errorf("expected name to be required and to require replacement")
	}
	// Changing the wiring regenerates the composition root in place.
	useCases, ok := r.Schema.Attributes["use_cases"].(schema.ListNestedAttribute)
	if !ok || !useCases.IsOptional() || len(useCases.PlanModifiers) != 0 {
		t.Fatalf("expected use_cases to be an optional list updated in place, got %#v", r.Schema.Attributes["use_cases"])
	}
	if a, ok := useCases.NestedObject.Attributes["name"]; !ok || !a.IsRequired() {
		t.Errorf("expected use_cases.name to be required")
	}
	if a, ok := useCases.NestedObject.Attributes["bindings"].(schema.MapAttribute); !ok || !a.IsOptional() {
		t.Errorf("expected use_cases.bindings to be an optional map")
	}
	if _, ok := r.Schema.Attributes["adapters"]; ok {
		t.Errorf("expected no top-level adapters attribute; bindings name the adapters")
	}
	entry, ok := r.Schema.Attributes["entry"].(schema.SingleNestedAttribute)
	if !ok || !entry.IsOptional() {
		t.Fatalf("expected entry to be an optional object, got %#v", r.Schema.Attributes["entry"])
	}
	for _, required := range []string{"kind", "use_case"} {
		if a, ok := entry.Attributes[required]; !ok || !a.IsRequired() {
			t.Errorf("expected entry.%s to be required", required)
		}
	}
	for _, optional := range []string{"auth", "sign_in"} {
		if a, ok := entry.Attributes[optional]; !ok || !a.IsOptional() {
			t.Errorf("expected entry.%s to be optional", optional)
		}
	}
	bundle, ok := r.Schema.Attributes["bundle"].(schema.SingleNestedAttribute)
	if !ok || !bundle.IsComputed() || bundle.IsOptional() {
		t.Fatalf("expected bundle to be a computed object, got %#v", r.Schema.Attributes["bundle"])
	}
	for _, computed := range []string{"entry_point", "out_file", "handler", "command"} {
		if a, ok := bundle.Attributes[computed]; !ok || !a.IsComputed() {
			t.Errorf("expected bundle.%s to be computed", computed)
		}
	}
	if a, ok := r.Schema.Attributes["dependencies"].(schema.MapAttribute); !ok || !a.IsOptional() || a.IsComputed() {
		t.Errorf("expected dependencies to be an optional map, got %#v", r.Schema.Attributes["dependencies"])
	}
}

// dependenciesValue is a dependencies map; nil is null, and a value of "" is unknown.
func dependenciesValue(deps map[string]string) tftypes.Value {
	stringMap := tftypes.Map{ElementType: tftypes.String}
	if deps == nil {
		return tftypes.NewValue(stringMap, nil)
	}
	values := map[string]tftypes.Value{}
	for name, version := range deps {
		values[name] = tftypes.NewValue(tftypes.String, version)
		if version == "" {
			values[name] = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
		}
	}
	return tftypes.NewValue(stringMap, values)
}

func TestCompositionRootResourceValidateConfig(t *testing.T) {
	testCases := []struct {
		name string
		deps tftypes.Value
		errs []string
	}{
		{"No dependencies", dependenciesValue(nil), nil},
		{"Unknown dependencies", tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, tftypes.UnknownValue), nil},
		{"An unknown version", dependenciesValue(map[string]string{"sharp": ""}), nil},
		{"Exact versions", dependenciesValue(map[string]string{"sharp": "0.35.6", "@scope/pkg": "1.2.3-rc.1"}), nil},
		{"A range", dependenciesValue(map[string]string{"sharp": "^0.35.6"}), []string{"Invalid Composition Root Dependencies"}},
		{"A shell word", dependenciesValue(map[string]string{"sharp;rm": "0.35.6"}), []string{"Invalid Composition Root Dependencies"}},
		{"Two bad entries", dependenciesValue(map[string]string{"A": "1.0.0", "b": "latest"}),
			[]string{"Invalid Composition Root Dependencies", "Invalid Composition Root Dependencies"}},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			raw := withAttribute(t, getEntryObjectValue(t, defaultID, rootName, defaultWirings, []string{"lambda_http", "IssueRefund"},
				getFragmentsValue(t, nil), true), "dependencies", tc.deps)
			resp := resource.ValidateConfigResponse{}
			(&compositionRootResource{}).ValidateConfig(context.Background(), resource.ValidateConfigRequest{
				Config: tfsdk.Config{Raw: raw, Schema: getResourceSchema().Schema},
			}, &resp)
			var errs []string
			for _, d := range resp.Diagnostics.Errors() {
				errs = append(errs, d.Summary())
			}
			if diff := cmp.Diff(tc.errs, errs); diff != "" {
				t.Errorf("ValidateConfig() errors mismatch (-want +got):\n%s\n%v", diff, resp.Diagnostics)
			}
		})
	}
}

func TestCompositionRootResourceModifyPlan(t *testing.T) {
	bundleType := getBundleType()
	testCases := []struct {
		name  string
		entry []string
		plan  func(tftypes.Value) tftypes.Value
		want  tftypes.Value
	}{
		{"A lambda_http entry plans the bundle", []string{"lambda_http", "IssueRefund"}, nil, getBundleValue(rootName, []string{"lambda_http", "IssueRefund"})},
		{"A lambda_s3_event entry plans the bundle", []string{"lambda_s3_event", "IssueRefund"}, nil, getBundleValue(rootName, []string{"lambda_s3_event", "IssueRefund"})},
		{"A cli entry plans a bundle without a handler", []string{"cli", "IssueRefund"}, nil, getBundleValue(rootName, []string{"cli", "IssueRefund"})},
		{"A browser entry plans a bundle for browsers", []string{"browser", "IssueRefund"}, nil, getBundleValue(rootName, []string{"browser", "IssueRefund"})},
		{"No entry plans no bundle", nil, nil, tftypes.NewValue(bundleType, nil)},
		{"An unknown entry plans an unknown bundle", nil, func(v tftypes.Value) tftypes.Value {
			return withAttribute(t, v, "entry", tftypes.NewValue(getEntryType(), tftypes.UnknownValue))
		}, tftypes.NewValue(bundleType, tftypes.UnknownValue)},
		{"An unknown name plans an unknown bundle", []string{"lambda_http", "IssueRefund"}, func(v tftypes.Value) tftypes.Value {
			return withAttribute(t, v, "name", tftypes.NewValue(tftypes.String, tftypes.UnknownValue))
		}, tftypes.NewValue(bundleType, tftypes.UnknownValue)},
		{"Dependencies are installed next to the bundle, sorted", []string{"lambda_s3_event", "IssueRefund"}, func(v tftypes.Value) tftypes.Value {
			return withAttribute(t, v, "dependencies", dependenciesValue(map[string]string{"sharp": "0.35.6", "@img/x": "1.0.0"}))
		}, getInstallBundleValue(rootName, []string{"lambda_s3_event", "IssueRefund"}, "@img/x@1.0.0 sharp@0.35.6")},
		{"No dependencies install nothing", []string{"lambda_http", "IssueRefund"}, func(v tftypes.Value) tftypes.Value {
			return withAttribute(t, v, "dependencies", dependenciesValue(map[string]string{}))
		}, getBundleValue(rootName, []string{"lambda_http", "IssueRefund"})},
		{"Unknown dependencies plan an unknown bundle", []string{"lambda_http", "IssueRefund"}, func(v tftypes.Value) tftypes.Value {
			return withAttribute(t, v, "dependencies", tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, tftypes.UnknownValue))
		}, tftypes.NewValue(bundleType, tftypes.UnknownValue)},
		{"An unknown version plans an unknown bundle", []string{"lambda_http", "IssueRefund"}, func(v tftypes.Value) tftypes.Value {
			return withAttribute(t, v, "dependencies", dependenciesValue(map[string]string{"sharp": ""}))
		}, tftypes.NewValue(bundleType, tftypes.UnknownValue)},
		{"A cli entry ignores dependencies", []string{"cli", "IssueRefund"}, func(v tftypes.Value) tftypes.Value {
			return withAttribute(t, v, "dependencies", dependenciesValue(map[string]string{"sharp": "0.35.6"}))
		}, getInstallBundleValue(rootName, []string{"cli", "IssueRefund"}, "sharp@0.35.6")},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			raw := getEntryObjectValue(t, defaultID, rootName, defaultWirings, tc.entry, getFragmentsValue(t, nil), true)
			if tc.plan != nil {
				raw = tc.plan(raw)
			}
			schema := getResourceSchema().Schema
			req := resource.ModifyPlanRequest{
				State: tfsdk.State{Raw: tftypes.NewValue(getAttributeTypes(), nil), Schema: schema},
				Plan:  tfsdk.Plan{Raw: raw, Schema: schema},
			}
			resp := resource.ModifyPlanResponse{Plan: tfsdk.Plan{Raw: raw.Copy(), Schema: schema}}
			(&compositionRootResource{language: "typescript"}).ModifyPlan(context.Background(), req, &resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("ModifyPlan() diagnostics: %v", resp.Diagnostics)
			}
			got := attribute(t, resp.Plan.Raw, "bundle")
			if !got.Equal(tc.want) {
				t.Errorf("planned bundle is %v; want %v", got, tc.want)
			}
		})
	}
}

func TestCompositionRootResourceCreate(t *testing.T) {
	testCases := []struct {
		name  string
		fit   compositionRootResource
		have  resource.CreateRequest
		want  resource.CreateResponse
		check check
	}{
		{
			"Go composition root writes cmd/<name>/main.go",
			newFit("go", nil),
			getCreateRequest(t, rootName, defaultWirings),
			getCreateResponse(t, rootGoID, rootName, defaultWirings, goFragments(t)),
			func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
				assertWorkflow(t, ws, true)
				want := ir.CompositionRoot{Name: rootName, UseCases: []ir.UseCaseWiring{
					{Name: "ListRefunds"},
					{Name: "IssueRefund", Bindings: map[string]string{"payments": "PaymentReaderSQL", "ledger": "LedgerWriterSQL"}},
				}}
				if diff := cmp.Diff(want, code.CompositionRoots[defaultTarget+"/"+rootGoPath]); diff != "" {
					t.Errorf("written composition root mismatch (-want +got):\n%s", diff)
				}
			},
		},
		{
			"Typescript composition root writes app/<Name>.ts",
			newFit("typescript", nil),
			getCreateRequest(t, rootName, defaultWirings),
			getCreateResponse(t, rootTSID, rootName, defaultWirings, getFragmentsValue(t, []map[string]string{
				{"path": rootTSPath, "symbol": "RefundsAPI", "start_line": "3", "end_line": "12"},
				{"path": rootTSPath, "symbol": "createRefundsAPI", "start_line": "14", "end_line": "23"},
			})),
			func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) { assertWorkflow(t, ws, true) },
		},
		{
			"No use cases writes an empty composition root",
			newFit("go", nil),
			getCreateRequest(t, rootName, nil),
			getCreateResponse(t, rootGoID, rootName, nil, goFragments(t)),
			func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
				assertWorkflow(t, ws, true)
				if got := code.CompositionRoots[defaultTarget+"/"+rootGoPath]; len(got.UseCases) != 0 {
					t.Errorf("expected no use cases, got %v", got.UseCases)
				}
			},
		},
		{
			"Invalid name fails validation before staging",
			newFit("go", nil),
			getCreateRequest(t, "refundsAPI", defaultWirings),
			withCreateError(getCreateResponseContainer(), "SOLID Validation Error",
				`composition root name "refundsAPI" must be an exported identifier`),
			func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
				if len(ws.Opened) != 0 {
					t.Errorf("expected no staging workspace, got %v", ws.Opened)
				}
			},
		},
		{
			"A use case wired twice fails validation",
			newFit("go", nil),
			getCreateRequest(t, rootName, []wiring{{"IssueRefund", nil}, {"IssueRefund", nil}}),
			withCreateError(getCreateResponseContainer(), "SOLID Validation Error",
				"composition root RefundsAPI wires use case IssueRefund more than once"),
			func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
				if len(ws.Opened) != 0 {
					t.Errorf("expected no staging workspace, got %v", ws.Opened)
				}
			},
		},
		{
			"Failed verification commits nothing",
			newFit("go", errors.New("not enough arguments in call to application.NewIssueRefund")),
			getCreateRequest(t, rootName, defaultWirings),
			withCreateError(getCreateResponseContainer(), "TDD Verification Failed",
				"not enough arguments in call to application.NewIssueRefund"),
			func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) { assertWorkflow(t, ws, false) },
		},
		{
			"Missing target_path is a configuration error",
			compositionRootResource{language: "go", codeClient: &cc.MemoryCodeClient{}, workspaceClient: &wc.MemoryWorkspaceClient{}},
			getCreateRequest(t, rootName, defaultWirings),
			withCreateError(getCreateResponseContainer(), provider_data.MissingTargetPathSummary, provider_data.MissingTargetPathDetail),
			func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
				if len(ws.Opened) != 0 {
					t.Errorf("expected no staging workspace, got %v", ws.Opened)
				}
			},
		},
		{
			"A TypeScript entry writes main",
			newFit("typescript", nil),
			getEntryCreateRequest(t, []string{"cli", "IssueRefund"}),
			resource.CreateResponse{State: tfsdk.State{
				Raw: getEntryObjectValue(t, rootTSID, rootName, defaultWirings, []string{"cli", "IssueRefund"}, getFragmentsValue(t, []map[string]string{
					{"path": rootTSPath, "symbol": "RefundsAPI", "start_line": "3", "end_line": "12"},
					{"path": rootTSPath, "symbol": "createRefundsAPI", "start_line": "14", "end_line": "23"},
					{"path": rootTSPath, "symbol": "main", "start_line": "25", "end_line": "34"},
				}), false),
				Schema: getResourceSchema().Schema,
			}},
			func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
				assertWorkflow(t, ws, true)
				want := &ir.Entry{Kind: "cli", UseCase: "IssueRefund"}
				if diff := cmp.Diff(want, code.CompositionRoots[defaultTarget+"/"+rootTSPath].Entry); diff != "" {
					t.Errorf("written entry mismatch (-want +got):\n%s", diff)
				}
			},
		},
		{
			"A lambda_http entry writes handler and records the bundle",
			newFit("typescript", nil),
			getEntryCreateRequest(t, []string{"lambda_http", "IssueRefund"}),
			resource.CreateResponse{State: tfsdk.State{
				Raw: getEntryObjectValue(t, rootTSID, rootName, defaultWirings, []string{"lambda_http", "IssueRefund"}, getFragmentsValue(t, []map[string]string{
					{"path": rootTSPath, "symbol": "RefundsAPI", "start_line": "3", "end_line": "12"},
					{"path": rootTSPath, "symbol": "createRefundsAPI", "start_line": "14", "end_line": "23"},
					{"path": rootTSPath, "symbol": "handler", "start_line": "25", "end_line": "34"},
				}), false),
				Schema: getResourceSchema().Schema,
			}},
			func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
				assertWorkflow(t, ws, true)
				want := &ir.Entry{Kind: "lambda_http", UseCase: "IssueRefund"}
				if diff := cmp.Diff(want, code.CompositionRoots[defaultTarget+"/"+rootTSPath].Entry); diff != "" {
					t.Errorf("written entry mismatch (-want +got):\n%s", diff)
				}
			},
		},
		{
			"A lambda_http entry with auth writes it",
			newFit("typescript", nil),
			getEntryCreateRequest(t, []string{"lambda_http", "IssueRefund", "StaffAuth"}),
			resource.CreateResponse{State: tfsdk.State{
				Raw: getEntryObjectValue(t, rootTSID, rootName, defaultWirings, []string{"lambda_http", "IssueRefund", "StaffAuth"}, getFragmentsValue(t, []map[string]string{
					{"path": rootTSPath, "symbol": "RefundsAPI", "start_line": "3", "end_line": "12"},
					{"path": rootTSPath, "symbol": "createRefundsAPI", "start_line": "14", "end_line": "23"},
					{"path": rootTSPath, "symbol": "handler", "start_line": "25", "end_line": "34"},
				}), false),
				Schema: getResourceSchema().Schema,
			}},
			func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
				assertWorkflow(t, ws, true)
				want := &ir.Entry{Kind: "lambda_http", UseCase: "IssueRefund", Auth: "StaffAuth"}
				if diff := cmp.Diff(want, code.CompositionRoots[defaultTarget+"/"+rootTSPath].Entry); diff != "" {
					t.Errorf("written entry mismatch (-want +got):\n%s", diff)
				}
			},
		},
		{
			"A browser entry with sign_in writes the page and its spec",
			newFit("typescript", nil),
			getEntryCreateRequest(t, []string{"browser", "IssueRefund", "", "StaffSignIn"}),
			resource.CreateResponse{State: tfsdk.State{
				Raw: getEntryObjectValue(t, rootTSID, rootName, defaultWirings, []string{"browser", "IssueRefund", "", "StaffSignIn"}, getFragmentsValue(t, []map[string]string{
					{"path": rootTSPath, "symbol": "RefundsAPI", "start_line": "3", "end_line": "12"},
					{"path": rootTSPath, "symbol": "createRefundsAPI", "start_line": "14", "end_line": "23"},
					{"path": rootTSPath, "symbol": "mount", "start_line": "25", "end_line": "34"},
					{"path": rootTSPath, "symbol": "attributes", "start_line": "36", "end_line": "45"},
					{"path": rootTSPath, "symbol": "reduce", "start_line": "47", "end_line": "56"},
					{"path": rootTSPath, "symbol": "run", "start_line": "58", "end_line": "67"},
					{"path": rootTSPath, "symbol": "PageState", "start_line": "69", "end_line": "78"},
					{"path": rootTSPath, "symbol": "PageEvent", "start_line": "80", "end_line": "89"},
					{"path": "app/RefundsAPI.spec.ts", "symbol": "RefundsAPI", "start_line": "3", "end_line": "12"},
				}), false),
				Schema: getResourceSchema().Schema,
			}},
			func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
				assertWorkflow(t, ws, true)
				want := &ir.Entry{Kind: "browser", UseCase: "IssueRefund", SignIn: "StaffSignIn"}
				if diff := cmp.Diff(want, code.CompositionRoots[defaultTarget+"/"+rootTSPath].Entry); diff != "" {
					t.Errorf("written entry mismatch (-want +got):\n%s", diff)
				}
			},
		},
		{
			"sign_in on a lambda_http entry fails validation",
			newFit("typescript", nil),
			getEntryCreateRequest(t, []string{"lambda_http", "IssueRefund", "", "StaffSignIn"}),
			withCreateError(getCreateResponseContainer(), "SOLID Validation Error",
				`composition root RefundsAPI has entry sign_in, which only a browser entry supports`),
			func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
				if len(ws.Opened) != 0 {
					t.Errorf("expected no staging workspace, got %v", ws.Opened)
				}
			},
		},
		{
			"Auth on a cli entry fails validation",
			newFit("typescript", nil),
			getEntryCreateRequest(t, []string{"cli", "IssueRefund", "StaffAuth"}),
			withCreateError(getCreateResponseContainer(), "SOLID Validation Error",
				`composition root RefundsAPI has entry auth, which only a lambda_http entry supports`),
			func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
				if len(ws.Opened) != 0 {
					t.Errorf("expected no staging workspace, got %v", ws.Opened)
				}
			},
		},
		{
			"An entry for an unwired use case fails validation",
			newFit("typescript", nil),
			getEntryCreateRequest(t, []string{"cli", "GetRefund"}),
			withCreateError(getCreateResponseContainer(), "SOLID Validation Error",
				`composition root RefundsAPI runs use case "GetRefund", which it does not wire: add it to use_cases`),
			func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
				if len(ws.Opened) != 0 {
					t.Errorf("expected no staging workspace, got %v", ws.Opened)
				}
			},
		},
		{
			"A Go entry is a configuration error",
			newFit("go", nil),
			getEntryCreateRequest(t, []string{"cli", "IssueRefund"}),
			resource.CreateResponse{
				State: tfsdk.State{Schema: getResourceSchema().Schema},
				Diagnostics: diag.Diagnostics{diag.NewAttributeErrorDiagnostic(path.Root("entry"), "Unsupported Language",
					`entry is only supported for TypeScript targets, and the provider's language is "go". Set language = "typescript" in the provider block, or remove entry.`)},
			},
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
}

func TestCompositionRootResourceRead(t *testing.T) {
	testCases := []struct {
		name  string
		fit   compositionRootResource
		have  resource.ReadRequest
		want  resource.ReadResponse
		check check
	}{
		{
			"Unchanged fragments keep their state",
			newFit("go", nil, goSeeds...),
			getReadRequest(t, defaultWirings, goFragments(t)),
			getReadResponse(t, defaultWirings, goFragments(t)),
			func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
				if len(ws.Opened) != 0 {
					t.Errorf("expected Read not to open a staging workspace, got %v", ws.Opened)
				}
			},
		},
		{
			"Moved fragments refresh their line numbers",
			newFit("go", nil, seed{rootGoPath, "RefundsAPI", 5, 14}, seed{rootGoPath, "NewRefundsAPI", 16, 25}, seed{rootGoPath, "main", 27, 36}),
			getReadRequest(t, defaultWirings, goFragments(t)),
			getReadResponse(t, defaultWirings, getFragmentsValue(t, []map[string]string{
				{"path": rootGoPath, "symbol": "RefundsAPI", "start_line": "5", "end_line": "14"},
				{"path": rootGoPath, "symbol": "NewRefundsAPI", "start_line": "16", "end_line": "25"},
				{"path": rootGoPath, "symbol": "main", "start_line": "27", "end_line": "36"},
			})),
			func(*testing.T, *cc.MemoryCodeClient, *wc.MemoryWorkspaceClient) {},
		},
		{
			"A missing symbol removes the resource from state",
			newFit("go", nil, goSeeds[:2]...),
			getReadRequest(t, defaultWirings, goFragments(t)),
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
}

func TestCompositionRootResourceUpdate(t *testing.T) {
	rebound := []wiring{{"IssueRefund", map[string]string{"payments": "PaymentReaderHTTP"}}}
	fit := newFit("go", nil, goSeeds...)
	have := resource.UpdateRequest{
		State: tfsdk.State{Raw: getObjectValue(t, rootGoID, rootName, defaultWirings, goFragments(t), false), Schema: getResourceSchema().Schema},
		Plan:  tfsdk.Plan{Raw: getObjectValue(t, rootGoID, rootName, rebound, getFragmentsValue(t, nil), true), Schema: getResourceSchema().Schema},
	}
	want := resource.UpdateResponse{
		State: tfsdk.State{Raw: getObjectValue(t, rootGoID, rootName, rebound, goFragments(t), false), Schema: getResourceSchema().Schema},
	}

	r := resource.UpdateResponse{State: tfsdk.State{Schema: getResourceSchema().Schema}}
	fit.Update(context.Background(), have, &r)
	if diff := cmp.Diff(want, r); diff != "" {
		t.Errorf("Update() mismatch (-want +got):\n%s", diff)
	}
	code, ws := memoryClients(t, fit)
	assertWorkflow(t, ws, true)
	wantIR := ir.CompositionRoot{Name: rootName, UseCases: []ir.UseCaseWiring{{Name: "IssueRefund", Bindings: map[string]string{"payments": "PaymentReaderHTTP"}}}}
	if diff := cmp.Diff(wantIR, code.CompositionRoots[defaultTarget+"/"+rootGoPath]); diff != "" {
		t.Errorf("written composition root mismatch (-want +got):\n%s", diff)
	}
}

func TestCompositionRootResourceDelete(t *testing.T) {
	testCases := []struct {
		name  string
		fit   compositionRootResource
		want  resource.DeleteResponse
		check check
	}{
		{
			"Delete removes every symbol and commits",
			newFit("go", nil, goSeeds...),
			resource.DeleteResponse{},
			func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
				assertWorkflow(t, ws, true)
				if _, ok := code.Order[defaultTarget+"/"+rootGoPath]; ok {
					t.Errorf("expected the file to be left empty, got %v", code.Order[defaultTarget+"/"+rootGoPath])
				}
			},
		},
		{
			"Failed verification commits nothing",
			newFit("go", errors.New("still referenced"), goSeeds...),
			withDeleteError(resource.DeleteResponse{}, "TDD Verification Failed", "still referenced"),
			func(t *testing.T, _ *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) { assertWorkflow(t, ws, false) },
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			have := resource.DeleteRequest{
				State: tfsdk.State{Raw: getObjectValue(t, rootGoID, rootName, defaultWirings, goFragments(t), false), Schema: getResourceSchema().Schema},
			}
			r := resource.DeleteResponse{}
			tc.fit.Delete(context.Background(), have, &r)
			if diff := cmp.Diff(tc.want, r); diff != "" {
				t.Errorf("Delete() mismatch (-want +got):\n%s", diff)
			}
			code, ws := memoryClients(t, tc.fit)
			tc.check(t, code, ws)
		})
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

func newFit(language string, verifyErr error, seeds ...seed) compositionRootResource {
	code := &cc.MemoryCodeClient{Fragments: map[string]cc.LineRange{}, Order: map[string][]string{}}
	for _, s := range seeds {
		p := defaultTarget + "/" + s.path
		code.Fragments[cc.Key(p, s.symbol)] = cc.LineRange{Start: s.start, End: s.end}
		code.Order[p] = append(code.Order[p], s.symbol)
	}
	return compositionRootResource{
		targetPath:      defaultTarget,
		language:        language,
		codeClient:      code,
		workspaceClient: &wc.MemoryWorkspaceClient{VerifyErr: verifyErr},
	}
}

func memoryClients(t *testing.T, r compositionRootResource) (*cc.MemoryCodeClient, *wc.MemoryWorkspaceClient) {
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

// getUseCasesValue builds the use_cases list; nil wirings are a null list.
func getUseCasesValue(wirings []wiring) tftypes.Value {
	listType := tftypes.List{ElementType: getWiringType()}
	if wirings == nil {
		return tftypes.NewValue(listType, nil)
	}
	elems := make([]tftypes.Value, 0, len(wirings))
	for _, w := range wirings {
		bindingsType := tftypes.Map{ElementType: tftypes.String}
		bindings := tftypes.NewValue(bindingsType, nil)
		if w.bindings != nil {
			values := make(map[string]tftypes.Value, len(w.bindings))
			for dep, adapter := range w.bindings {
				values[dep] = tftypes.NewValue(tftypes.String, adapter)
			}
			bindings = tftypes.NewValue(bindingsType, values)
		}
		elems = append(elems, tftypes.NewValue(getWiringType(), map[string]tftypes.Value{
			"name":     tftypes.NewValue(tftypes.String, w.name),
			"bindings": bindings,
		}))
	}
	return tftypes.NewValue(listType, elems)
}

// getObjectValue builds a resource object. In a plan, an empty id is unknown.
func getObjectValue(t *testing.T, id string, name string, wirings []wiring, fragments tftypes.Value, plan bool) tftypes.Value {
	return getEntryObjectValue(t, id, name, wirings, nil, fragments, plan)
}

// getEntryObjectValue is getObjectValue with an entry: {kind, use_case}, or nil for none. The
// bundle is unknown in a plan, as Create must compute it.
func getEntryObjectValue(t *testing.T, id string, name string, wirings []wiring, entry []string, fragments tftypes.Value, plan bool) tftypes.Value {
	t.Helper()
	idValue := tftypes.NewValue(tftypes.String, id)
	if plan && id == "" {
		idValue = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
	}
	bundle := getBundleValue(name, entry)
	if plan {
		bundle = tftypes.NewValue(getBundleType(), tftypes.UnknownValue)
	}
	return tftypes.NewValue(getAttributeTypes(), map[string]tftypes.Value{
		"id":           idValue,
		"name":         tftypes.NewValue(tftypes.String, name),
		"use_cases":    getUseCasesValue(wirings),
		"entry":        getEntryValue(entry),
		"bundle":       bundle,
		"dependencies": tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, nil),
		"fragments":    fragments,
		"drift":        driftValue(fragments, plan),
	})
}

// withAttribute returns the object v with attribute name set to value.
func withAttribute(t *testing.T, v tftypes.Value, name string, value tftypes.Value) tftypes.Value {
	t.Helper()
	values := map[string]tftypes.Value{}
	if err := v.As(&values); err != nil {
		t.Fatal(err)
	}
	values[name] = value
	return tftypes.NewValue(v.Type(), values)
}

// attribute returns attribute name of the object v.
func attribute(t *testing.T, v tftypes.Value, name string) tftypes.Value {
	t.Helper()
	values := map[string]tftypes.Value{}
	if err := v.As(&values); err != nil {
		t.Fatal(err)
	}
	return values[name]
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

func getCreateRequest(t *testing.T, name string, wirings []wiring) resource.CreateRequest {
	return resource.CreateRequest{
		Plan: tfsdk.Plan{Raw: getObjectValue(t, defaultID, name, wirings, getFragmentsValue(t, nil), true), Schema: getResourceSchema().Schema},
	}
}
func getCreateResponseContainer() resource.CreateResponse {
	return resource.CreateResponse{State: tfsdk.State{Schema: getResourceSchema().Schema}}
}

// getEntryCreateRequest plans the default composition root with an entry: {kind, use_case}.
func getEntryCreateRequest(t *testing.T, entry []string) resource.CreateRequest {
	return resource.CreateRequest{
		Plan: tfsdk.Plan{Raw: getEntryObjectValue(t, defaultID, rootName, defaultWirings, entry, getFragmentsValue(t, nil), true), Schema: getResourceSchema().Schema},
	}
}
func getCreateResponse(t *testing.T, id string, name string, wirings []wiring, fragments tftypes.Value) resource.CreateResponse {
	return resource.CreateResponse{
		State: tfsdk.State{Raw: getObjectValue(t, id, name, wirings, fragments, false), Schema: getResourceSchema().Schema},
	}
}
func withCreateError(r resource.CreateResponse, summary string, detail string) resource.CreateResponse {
	r.Diagnostics = diag.Diagnostics{diag.NewErrorDiagnostic(summary, detail)}
	return r
}

func getReadRequest(t *testing.T, wirings []wiring, fragments tftypes.Value) resource.ReadRequest {
	return resource.ReadRequest{
		State: tfsdk.State{Raw: getObjectValue(t, rootGoID, rootName, wirings, fragments, false), Schema: getResourceSchema().Schema},
	}
}

// getReadResponseContainer starts from the prior state, as the framework does.
func getReadResponseContainer(req resource.ReadRequest) resource.ReadResponse {
	return resource.ReadResponse{State: tfsdk.State{Raw: req.State.Raw.Copy(), Schema: req.State.Schema}}
}
func getReadResponse(t *testing.T, wirings []wiring, fragments tftypes.Value) resource.ReadResponse {
	return resource.ReadResponse{
		State: tfsdk.State{Raw: getObjectValue(t, rootGoID, rootName, wirings, fragments, false), Schema: getResourceSchema().Schema},
	}
}
func getRemovedReadResponse() resource.ReadResponse {
	return resource.ReadResponse{
		State: tfsdk.State{Raw: tftypes.NewValue(getAttributeTypes(), nil), Schema: getResourceSchema().Schema},
	}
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

func getWiringType() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"name":     tftypes.String,
		"bindings": tftypes.Map{ElementType: tftypes.String},
	}}
}

func getAttributeTypes() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"id":           tftypes.String,
		"name":         tftypes.String,
		"use_cases":    tftypes.List{ElementType: getWiringType()},
		"entry":        getEntryType(),
		"bundle":       getBundleType(),
		"dependencies": tftypes.Map{ElementType: tftypes.String},
		"fragments":    tftypes.List{ElementType: getFragmentType()},
		"drift":        tftypes.List{ElementType: tftypes.String},
	}}
}

func getResourceSchema() *resource.SchemaResponse {
	var testResource compositionRootResource
	r := &resource.SchemaResponse{}
	testResource.Schema(context.Background(), resource.SchemaRequest{}, r)
	return r
}

func getEntryType() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"kind":     tftypes.String,
		"use_case": tftypes.String,
		"auth":     tftypes.String,
		"sign_in":  tftypes.String,
	}}
}

// getEntryValue builds an entry from {kind, use_case}, {kind, use_case, auth} or
// {kind, use_case, auth, sign_in}, where "" is null; nil is null.
func getEntryValue(entry []string) tftypes.Value {
	if entry == nil {
		return tftypes.NewValue(getEntryType(), nil)
	}
	optional := func(i int) tftypes.Value {
		if len(entry) > i && entry[i] != "" {
			return tftypes.NewValue(tftypes.String, entry[i])
		}
		return tftypes.NewValue(tftypes.String, nil)
	}
	return tftypes.NewValue(getEntryType(), map[string]tftypes.Value{
		"kind":     tftypes.NewValue(tftypes.String, entry[0]),
		"use_case": tftypes.NewValue(tftypes.String, entry[1]),
		"auth":     optional(2),
		"sign_in":  optional(3),
	})
}
