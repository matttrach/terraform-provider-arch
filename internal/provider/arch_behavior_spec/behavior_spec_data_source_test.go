// Copyright (c) HashiCorp, Inc.

package arch_behavior_spec

import (
	"context"
	"io"
	"os"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/matttrach/terraform-provider-arch/internal/coordinator"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

const (
	// refundLockID is sha256("refunds:IssueRefund").
	refundLockID = "4830108c421502c65b8a3c1fa3c1e6add8726d543d97bbf6ef61cd97a1871869"
)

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

// check inspects the coordinator after the call.
type check func(t *testing.T, c *coordinator.FileCoordinator)

func TestBehaviorSpecDataSourceMetadata(t *testing.T) {
	t.Run("Metadata function", func(t *testing.T) {
		testCases := []struct {
			name string
			fit  behaviorSpecDataSource
			want datasource.MetadataResponse
		}{
			{"Basic test", behaviorSpecDataSource{}, datasource.MetadataResponse{TypeName: "arch_behavior_spec"}},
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

func TestBehaviorSpecDataSourceSchema(t *testing.T) {
	t.Run("Schema function", func(t *testing.T) {
		testCases := []struct {
			name string
			fit  behaviorSpecDataSource
			want datasource.SchemaResponse
		}{
			{"Basic test", behaviorSpecDataSource{}, *getDataSourceSchema()},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				r := datasource.SchemaResponse{}
				tc.fit.Schema(context.Background(), datasource.SchemaRequest{}, &r)
				if diff := cmp.Diff(tc.want, r); diff != "" {
					t.Errorf("Schema() mismatch (-want +got):\n%s", diff)
				}
				for _, required := range []string{"domain", "use_case", "security_policy", "contract"} {
					if a, ok := r.Schema.Attributes[required]; !ok || !a.IsRequired() {
						t.Errorf("expected %s to be required", required)
					}
				}
				if a, ok := r.Schema.Attributes["scenarios"]; !ok || !a.IsOptional() {
					t.Errorf("expected scenarios to be optional")
				}
				if a, ok := r.Schema.Attributes["spec_lock_id"].(schema.StringAttribute); !ok || !a.IsComputed() || a.IsOptional() {
					t.Errorf("expected spec_lock_id to be computed only")
				}
			})
		}
	})
}

func TestBehaviorSpecDataSourceRead(t *testing.T) {
	t.Run("Read function", func(t *testing.T) {
		config := map[string]string{"domain": "refunds", "use_case": "IssueRefund"}
		state := map[string]string{"domain": "refunds", "use_case": "IssueRefund", "spec_lock_id": refundLockID}
		testCases := []struct {
			name  string
			fit   behaviorSpecDataSource
			have  datasource.ReadRequest
			want  datasource.ReadResponse
			check check
		}{
			{
				"Scenarios are registered under the spec_lock_id",
				behaviorSpecDataSource{},
				getReadRequest(t, config, happyPath),
				getReadResponse(t, state, happyPath),
				func(t *testing.T, c *coordinator.FileCoordinator) {
					assertSpec(t, c, refundLockID, []ir.Scenario{{
						ID:    "happy",
						Given: map[string]string{"payment": "settled"},
						When:  map[string]string{"action": "refund"},
						Then:  map[string]string{"status": "refunded"},
					}})
				},
			},
			{
				"A scenario without given registers an empty given",
				behaviorSpecDataSource{},
				getReadRequest(t, config, []scenario{{id: "bare", when: map[string]string{"a": "b"}, then: map[string]string{"c": "d"}}}),
				getReadResponse(t, state, []scenario{{id: "bare", when: map[string]string{"a": "b"}, then: map[string]string{"c": "d"}}}),
				func(t *testing.T, c *coordinator.FileCoordinator) {
					assertSpec(t, c, refundLockID, []ir.Scenario{{
						ID:    "bare",
						Given: map[string]string{},
						When:  map[string]string{"a": "b"},
						Then:  map[string]string{"c": "d"},
					}})
				},
			},
			{
				"No scenarios registers an empty spec",
				behaviorSpecDataSource{},
				getReadRequest(t, config, nil),
				getReadResponse(t, state, nil),
				func(t *testing.T, c *coordinator.FileCoordinator) { assertSpec(t, c, refundLockID, nil) },
			},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				c := useCoordinator(t)
				r := getReadResponseContainer(tc.have)
				out := captureStdout(t, func() { tc.fit.Read(context.Background(), tc.have, &r) })
				if diff := cmp.Diff(tc.want, r); diff != "" {
					t.Errorf("Read() mismatch (-want +got):\n%s", diff)
				}
				if out != "" {
					t.Errorf("Read() wrote to stdout: %q", out)
				}
				tc.check(t, c)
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

func assertSpec(t *testing.T, c *coordinator.FileCoordinator, lockID string, want []ir.Scenario) {
	t.Helper()
	got, ok := c.GetSpec(lockID)
	if !ok {
		t.Fatalf("expected a spec registered under %s, got %v", lockID, c.Specs)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("registered spec mismatch (-want +got):\n%s", diff)
	}
}

// captureStdout returns everything fn writes to os.Stdout.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	prior := os.Stdout
	os.Stdout = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	defer func() {
		os.Stdout = prior
	}()
	fn()
	if err := w.Close(); err != nil {
		t.Fatalf("close pipe: %v", err)
	}
	return <-done
}

// getObjectValue builds a data source object. A missing string key is null (an unset computed value in config).
func getObjectValue(data map[string]string, scenarios []scenario) tftypes.Value {
	values := map[string]tftypes.Value{
		"security_policy": getSecurityPolicyValue(),
		"contract":        getContractValue(),
		"scenarios":       getScenariosValue(scenarios),
	}
	for _, key := range []string{"domain", "use_case", "spec_lock_id"} {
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

// getSecurityPolicyValue is a fixed policy; Read passes it through unchanged.
func getSecurityPolicyValue() tftypes.Value {
	return tftypes.NewValue(getSecurityPolicyType(), map[string]tftypes.Value{
		"authentication": tftypes.NewValue(tftypes.String, "jwt"),
		"required_roles": tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, []tftypes.Value{
			tftypes.NewValue(tftypes.String, "refund_agent"),
		}),
		"tenant_scoped":  tftypes.NewValue(tftypes.Bool, true),
		"rate_limit_rps": tftypes.NewValue(tftypes.Number, nil),
		"audit_log":      tftypes.NewValue(tftypes.Bool, true),
	})
}

// getContractValue is a fixed contract; Read passes it through unchanged.
func getContractValue() tftypes.Value {
	return tftypes.NewValue(getContractType(), map[string]tftypes.Value{
		"inputs": tftypes.NewValue(tftypes.Map{ElementType: getInputType()}, map[string]tftypes.Value{
			"payment_id": tftypes.NewValue(getInputType(), map[string]tftypes.Value{
				"type":      tftypes.NewValue(tftypes.String, "string"),
				"required":  tftypes.NewValue(tftypes.Bool, true),
				"sensitive": tftypes.NewValue(tftypes.Bool, nil),
				"max_len":   tftypes.NewValue(tftypes.Number, int64(36)),
			}),
		}),
		"outputs": tftypes.NewValue(tftypes.Map{ElementType: getOutputType()}, map[string]tftypes.Value{
			"status": tftypes.NewValue(getOutputType(), map[string]tftypes.Value{
				"type": tftypes.NewValue(tftypes.String, "string"),
			}),
		}),
	})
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

func getSecurityPolicyType() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"authentication": tftypes.String,
		"required_roles": tftypes.List{ElementType: tftypes.String},
		"tenant_scoped":  tftypes.Bool,
		"rate_limit_rps": tftypes.Number,
		"audit_log":      tftypes.Bool,
	}}
}

func getInputType() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"type":      tftypes.String,
		"required":  tftypes.Bool,
		"sensitive": tftypes.Bool,
		"max_len":   tftypes.Number,
	}}
}

func getOutputType() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"type": tftypes.String,
	}}
}

func getContractType() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"inputs":  tftypes.Map{ElementType: getInputType()},
		"outputs": tftypes.Map{ElementType: getOutputType()},
	}}
}

func getAttributeTypes() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"domain":          tftypes.String,
		"use_case":        tftypes.String,
		"security_policy": getSecurityPolicyType(),
		"contract":        getContractType(),
		"scenarios":       tftypes.List{ElementType: getScenarioType()},
		"spec_lock_id":    tftypes.String,
	}}
}

func getDataSourceSchema() *datasource.SchemaResponse {
	var testDataSource behaviorSpecDataSource
	r := &datasource.SchemaResponse{}
	testDataSource.Schema(context.Background(), datasource.SchemaRequest{}, r)
	return r
}
