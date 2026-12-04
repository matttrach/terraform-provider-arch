// Copyright matttrach 2026

package arch_edge_scenarios

import (
	"context"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/matttrach/terraform-provider-arch/internal/coordinator"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/lockid"
)

const (
	// refundLockID stands in for the spec_lock_id of the behavior spec being extended.
	refundLockID = "4830108c421502c65b8a3c1fa3c1e6add8726d543d97bbf6ef61cd97a1871869"
)

// scenario is the test-side shape of one element of the scenarios list.
type scenario struct {
	id    string
	given map[string]string
	when  map[string]string
	then  map[string]string
}

var unsettled = []scenario{{
	id:    "unsettled",
	given: map[string]string{"payment": "pending"},
	when:  map[string]string{"action": "refund"},
	then:  map[string]string{"error": "not_settled"},
}}

func TestEdgeScenariosDataSourceMetadata(t *testing.T) {
	t.Run("Metadata function", func(t *testing.T) {
		testCases := []struct {
			name string
			fit  edgeScenariosDataSource
			want datasource.MetadataResponse
		}{
			{"Basic test", edgeScenariosDataSource{}, datasource.MetadataResponse{TypeName: "arch_edge_scenarios"}},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				res := datasource.MetadataResponse{}
				tc.fit.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "arch"}, &res)
				if res != tc.want {
					t.Errorf("Metadata() is %v; want %v", res, tc.want)
				}
			})
		}
	})
}

func TestEdgeScenariosDataSourceSchema(t *testing.T) {
	t.Run("Schema function", func(t *testing.T) {
		testCases := []struct {
			name string
			fit  edgeScenariosDataSource
			want datasource.SchemaResponse
		}{
			{"Basic test", edgeScenariosDataSource{}, *getDataSourceSchema()},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				r := datasource.SchemaResponse{}
				tc.fit.Schema(context.Background(), datasource.SchemaRequest{}, &r)
				if diff := cmp.Diff(tc.want, r); diff != "" {
					t.Errorf("Schema() mismatch (-want +got):\n%s", diff)
				}
				for _, required := range []string{"spec_lock_id", "scenarios"} {
					if a, ok := r.Schema.Attributes[required]; !ok || !a.IsRequired() {
						t.Errorf("expected %s to be required", required)
					}
				}
				if a, ok := r.Schema.Attributes["edge_lock_id"].(schema.StringAttribute); !ok || !a.IsComputed() || a.IsOptional() {
					t.Errorf("expected edge_lock_id to be computed only")
				}
			})
		}
	})
}

func TestEdgeScenariosDataSourceRead(t *testing.T) {
	t.Run("Read function", func(t *testing.T) {
		unsettledIR := []ir.Scenario{{
			ID:    "unsettled",
			Given: map[string]string{"payment": "pending"},
			When:  map[string]string{"action": "refund"},
			Then:  map[string]string{"error": "not_settled"},
		}}
		bare := []scenario{{id: "bare", when: map[string]string{"a": "b"}, then: map[string]string{"c": "d"}}}
		bareIR := []ir.Scenario{{ID: "bare", When: map[string]string{"a": "b"}, Then: map[string]string{"c": "d"}}}
		testCases := []struct {
			name string
			fit  edgeScenariosDataSource
			have datasource.ReadRequest
			want datasource.ReadResponse
		}{
			{
				"Edge lock ID covers the spec lock ID and the scenarios",
				edgeScenariosDataSource{},
				getReadRequest(t, map[string]string{"spec_lock_id": refundLockID}, unsettled),
				getReadResponse(t, map[string]string{"spec_lock_id": refundLockID, "edge_lock_id": lockid.EdgeLockID(refundLockID, unsettledIR)}, unsettled),
			},
			{
				"A scenario without given hashes like an empty given",
				edgeScenariosDataSource{},
				getReadRequest(t, map[string]string{"spec_lock_id": refundLockID}, bare),
				getReadResponse(t, map[string]string{"spec_lock_id": refundLockID, "edge_lock_id": lockid.EdgeLockID(refundLockID, bareIR)}, bare),
			},
			{
				"Empty scenarios still produce an edge lock ID",
				edgeScenariosDataSource{},
				getReadRequest(t, map[string]string{"spec_lock_id": refundLockID}, []scenario{}),
				getReadResponse(t, map[string]string{"spec_lock_id": refundLockID, "edge_lock_id": lockid.EdgeLockID(refundLockID, nil)}, []scenario{}),
			},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				c := useCoordinator(t)
				r := getReadResponseContainer(tc.have)
				tc.fit.Read(context.Background(), tc.have, &r)
				if diff := cmp.Diff(tc.want, r); diff != "" {
					t.Errorf("Read() mismatch (-want +got):\n%s", diff)
				}
				if len(c.Specs) != 0 {
					t.Errorf("expected Read not to register specs, got %v", c.Specs)
				}
			})
		}
	})
	t.Run("Read rejects inconsistent scenarios", func(t *testing.T) {
		resolved := scenario{id: "resolved", given: unsettled[0].given, when: unsettled[0].when, then: map[string]string{"status": "refunded"}}
		testCases := []struct {
			name      string
			scenarios []scenario
			want      string
		}{
			{
				"Duplicate id",
				[]scenario{unsettled[0], {id: "unsettled", when: map[string]string{"action": "void"}, then: map[string]string{}}},
				`scenario id "unsettled" is used by more than one scenario`,
			},
			{
				"Contradiction",
				[]scenario{unsettled[0], resolved},
				`scenario "resolved" contradicts scenario "unsettled": they have the same given and when but a different then`,
			},
			{
				"Duplicate scenario",
				[]scenario{unsettled[0], {id: "again", given: unsettled[0].given, when: unsettled[0].when, then: unsettled[0].then}},
				`scenario "again" duplicates scenario "unsettled": they have the same given, when and then`,
			},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				req := getReadRequest(t, map[string]string{"spec_lock_id": refundLockID}, tc.scenarios)
				r := getReadResponseContainer(req)
				(&edgeScenariosDataSource{}).Read(context.Background(), req, &r)
				want := diag.Diagnostics{diag.NewAttributeErrorDiagnostic(path.Root("scenarios"), "Invalid Scenarios", tc.want)}
				if diff := cmp.Diff(want, r.Diagnostics); diff != "" {
					t.Errorf("Read() diagnostics mismatch (-want +got):\n%s", diff)
				}
			})
		}
	})
}

// *** Test Helper Functions *** //

// useCoordinator swaps in a fresh global coordinator for the test.
func useCoordinator(t *testing.T) *coordinator.FileCoordinator {
	t.Helper()
	prior := coordinator.Global
	coordinator.Global = coordinator.New()
	t.Cleanup(func() { coordinator.Global = prior })
	return coordinator.Global
}

// getObjectValue builds a data source object. A missing string key is null (an unset computed value in config).
func getObjectValue(data map[string]string, scenarios []scenario) tftypes.Value {
	values := map[string]tftypes.Value{
		"scenarios": getScenariosValue(scenarios),
	}
	for _, key := range []string{"spec_lock_id", "edge_lock_id"} {
		if value, ok := data[key]; ok {
			values[key] = tftypes.NewValue(tftypes.String, value)
		} else {
			values[key] = tftypes.NewValue(tftypes.String, nil)
		}
	}
	return tftypes.NewValue(getAttributeTypes(), values)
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

// getScenariosValue builds the scenarios list; nil means null.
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

func getReadRequest(t *testing.T, data map[string]string, scenarios []scenario) datasource.ReadRequest {
	t.Helper()
	return datasource.ReadRequest{
		Config: tfsdk.Config{Raw: getObjectValue(data, scenarios), Schema: getDataSourceSchema().Schema},
	}
}

// getReadResponseContainer starts from the config, as the framework does.
func getReadResponseContainer(req datasource.ReadRequest) datasource.ReadResponse {
	return datasource.ReadResponse{State: tfsdk.State{Raw: req.Config.Raw.Copy(), Schema: req.Config.Schema}}
}
func getReadResponse(t *testing.T, data map[string]string, scenarios []scenario) datasource.ReadResponse {
	t.Helper()
	return datasource.ReadResponse{
		State: tfsdk.State{Raw: getObjectValue(data, scenarios), Schema: getDataSourceSchema().Schema},
	}
}

func getScenarioType() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"id":    tftypes.String,
		"given": tftypes.Map{ElementType: tftypes.String},
		"when":  tftypes.Map{ElementType: tftypes.String},
		"then":  tftypes.Map{ElementType: tftypes.String},
	}}
}

func getAttributeTypes() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"spec_lock_id": tftypes.String,
		"scenarios":    tftypes.List{ElementType: getScenarioType()},
		"edge_lock_id": tftypes.String,
	}}
}

func getDataSourceSchema() *datasource.SchemaResponse {
	var testDataSource edgeScenariosDataSource
	r := &datasource.SchemaResponse{}
	testDataSource.Schema(context.Background(), datasource.SchemaRequest{}, r)
	return r
}
