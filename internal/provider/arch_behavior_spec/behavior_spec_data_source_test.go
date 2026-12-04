// Copyright matttrach 2026

package arch_behavior_spec

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/matttrach/terraform-provider-arch/internal/coordinator"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/lockid"
)

// policyRule is the security policy rule of the fixture config. The fixture policy satisfies it.
const policyRule = `!tenant_scoped || audit_log`

// specLockID is the lock ID Read must produce for the fixture config with these scenarios. It
// mirrors every field of getSecurityPolicyValue and getContractValue, so a field that Read leaves
// out of the hash changes the result.
func specLockID(scenarios []ir.Scenario) string {
	rateLimit, maxLen := int64(5), int64(36)
	return lockid.SpecLockID(lockid.Spec{
		Domain:  "refunds",
		UseCase: "IssueRefund",
		SecurityPolicy: lockid.SecurityPolicy{
			Authentication: "jwt",
			RequiredRoles:  []string{"refund_agent"},
			TenantScoped:   true,
			RateLimitRPS:   &rateLimit,
			AuditLog:       true,
			Rules:          []string{policyRule},
		},
		Contract: lockid.Contract{
			Inputs:  map[string]lockid.Input{"payment_id": {Type: "string", Required: true, Sensitive: true, MaxLen: &maxLen}},
			Outputs: map[string]lockid.Output{"status": {Type: "string"}},
		},
		Scenarios: scenarios,
	})
}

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
				policy, _ := r.Schema.Attributes["security_policy"].(schema.SingleNestedAttribute)
				if a, ok := policy.Attributes["rules"].(schema.ListAttribute); !ok || !a.IsOptional() || !a.ElementType.Equal(types.StringType) {
					t.Errorf("expected security_policy.rules to be an optional list of strings")
				}
				if a, ok := r.Schema.Attributes["invariants"].(schema.MapAttribute); !ok || !a.IsOptional() || !a.ElementType.Equal(types.StringType) {
					t.Errorf("expected invariants to be an optional map of strings")
				}
			})
		}
	})
}

func TestBehaviorSpecDataSourceRead(t *testing.T) {
	t.Run("Read function", func(t *testing.T) {
		config := map[string]string{"domain": "refunds", "use_case": "IssueRefund"}
		happyIR := []ir.Scenario{{
			ID:    "happy",
			Given: map[string]string{"payment": "settled"},
			When:  map[string]string{"action": "refund"},
			Then:  map[string]string{"status": "refunded"},
		}}
		bare := []scenario{{id: "bare", when: map[string]string{"a": "b"}, then: map[string]string{"c": "d"}}}
		bareIR := []ir.Scenario{{
			ID:    "bare",
			Given: map[string]string{},
			When:  map[string]string{"a": "b"},
			Then:  map[string]string{"c": "d"},
		}}
		// state is the config plus the lock ID of the whole spec.
		state := func(scenarios []ir.Scenario) map[string]string {
			return map[string]string{"domain": "refunds", "use_case": "IssueRefund", "spec_lock_id": specLockID(scenarios)}
		}
		testCases := []struct {
			name  string
			fit   behaviorSpecDataSource
			have  datasource.ReadRequest
			want  datasource.ReadResponse
			check check
		}{
			{
				"Scenarios are registered under the spec_lock_id of the whole spec",
				behaviorSpecDataSource{},
				getReadRequest(t, config, happyPath),
				getReadResponse(t, state(happyIR), happyPath),
				func(t *testing.T, c *coordinator.FileCoordinator) { assertSpec(t, c, specLockID(happyIR), happyIR) },
			},
			{
				"A scenario without given registers an empty given",
				behaviorSpecDataSource{},
				getReadRequest(t, config, bare),
				getReadResponse(t, state(bareIR), bare),
				func(t *testing.T, c *coordinator.FileCoordinator) { assertSpec(t, c, specLockID(bareIR), bareIR) },
			},
			{
				"No scenarios registers an empty spec",
				behaviorSpecDataSource{},
				getReadRequest(t, config, nil),
				getReadResponse(t, state(nil), nil),
				func(t *testing.T, c *coordinator.FileCoordinator) { assertSpec(t, c, specLockID(nil), nil) },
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

	t.Run("Unset optional attributes hash like their defaults", func(t *testing.T) {
		useCoordinator(t)
		config := map[string]string{"domain": "refunds", "use_case": "IssueRefund"}
		policy := tftypes.NewValue(getSecurityPolicyType(), map[string]tftypes.Value{
			"authentication": tftypes.NewValue(tftypes.String, "jwt"),
			"required_roles": tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil),
			"tenant_scoped":  tftypes.NewValue(tftypes.Bool, false),
			"rate_limit_rps": tftypes.NewValue(tftypes.Number, nil),
			"audit_log":      tftypes.NewValue(tftypes.Bool, false),
			"rules":          tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil),
		})
		contract := tftypes.NewValue(getContractType(), map[string]tftypes.Value{
			"inputs": tftypes.NewValue(tftypes.Map{ElementType: getInputType()}, map[string]tftypes.Value{
				"payment_id": tftypes.NewValue(getInputType(), map[string]tftypes.Value{
					"type":      tftypes.NewValue(tftypes.String, "uuid"),
					"required":  tftypes.NewValue(tftypes.Bool, false),
					"sensitive": tftypes.NewValue(tftypes.Bool, nil),
					"max_len":   tftypes.NewValue(tftypes.Number, nil),
				}),
			}),
			"outputs": tftypes.NewValue(tftypes.Map{ElementType: getOutputType()}, map[string]tftypes.Value{}),
		})
		req := datasource.ReadRequest{
			Config: tfsdk.Config{Raw: getObjectValueWith(config, nil, policy, contract), Schema: getDataSourceSchema().Schema},
		}
		want := lockid.SpecLockID(lockid.Spec{
			Domain:         "refunds",
			UseCase:        "IssueRefund",
			SecurityPolicy: lockid.SecurityPolicy{Authentication: "jwt"},
			Contract:       lockid.Contract{Inputs: map[string]lockid.Input{"payment_id": {Type: "uuid"}}},
		})
		r := getReadResponseContainer(req)
		ds := behaviorSpecDataSource{}
		ds.Read(context.Background(), req, &r)
		if r.Diagnostics.HasError() {
			t.Fatalf("Read() diagnostics: %v", r.Diagnostics)
		}
		var got string
		r.Diagnostics.Append(r.State.GetAttribute(context.Background(), path.Root("spec_lock_id"), &got)...)
		if got != want {
			t.Errorf("spec_lock_id = %s; want %s", got, want)
		}
	})

	t.Run("A security policy rule that does not hold fails the read", func(t *testing.T) {
		testCases := []struct {
			name   string
			rules  []string
			index  int
			detail string
		}{
			{"a false rule", []string{policyRule, `authentication == "none"`}, 1, `Rule "authentication == \"none\"" evaluates to false for this security policy.`},
			{"a rule that fails to evaluate", []string{`required_roles[3] == "admin"`}, 0, "index out of bounds"},
			{"an invalid rule", []string{"rate_limit_rps"}, 0, "must return a bool, not int"},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				c := useCoordinator(t)
				policy := getSecurityPolicyValueWith(getRulesValue(tc.rules...))
				req := datasource.ReadRequest{
					Config: tfsdk.Config{
						Raw:    getObjectValueWith(map[string]string{"domain": "refunds", "use_case": "IssueRefund"}, happyPath, policy, getContractValue()),
						Schema: getDataSourceSchema().Schema,
					},
				}
				r := getReadResponseContainer(req)
				ds := behaviorSpecDataSource{}
				ds.Read(context.Background(), req, &r)
				if r.Diagnostics.ErrorsCount() != 1 {
					t.Fatalf("expected one error, got %v", r.Diagnostics)
				}
				d := r.Diagnostics.Errors()[0]
				wantPath := path.Root("security_policy").AtName("rules").AtListIndex(tc.index)
				if withPath, ok := d.(diag.DiagnosticWithPath); !ok || !withPath.Path().Equal(wantPath) {
					t.Errorf("expected the error at %s, got %v", wantPath, d)
				}
				if !strings.Contains(d.Detail(), tc.detail) {
					t.Errorf("expected the detail to contain %q, got %q", tc.detail, d.Detail())
				}
				if len(c.Specs) != 0 {
					t.Errorf("expected no spec registered, got %v", c.Specs)
				}
			})
		}
	})

	t.Run("Invariants are hashed and evaluated, but a false invariant does not fail the read", func(t *testing.T) {
		c := useCoordinator(t)
		invariants := map[string]string{"amount_positive": "amount > 0", "id_set": `payment_id != ""`}
		// zero leaves payment_id unset and sets amount to 0, so neither invariant holds.
		scenarios := []scenario{{id: "zero", when: map[string]string{"amount": "0", "reason": "not an input"}, then: map[string]string{"status": "rejected"}}}
		req := datasource.ReadRequest{
			Config: tfsdk.Config{
				Raw: getObjectValueFull(map[string]string{"domain": "refunds", "use_case": "IssueRefund"}, scenarios,
					getSecurityPolicyValueWith(getRulesValue()), getInvariantContractValue(), getStringMapValue(invariants)),
				Schema: getDataSourceSchema().Schema,
			},
		}
		scenariosIR := []ir.Scenario{{
			ID:    "zero",
			Given: map[string]string{},
			When:  map[string]string{"amount": "0", "reason": "not an input"},
			Then:  map[string]string{"status": "rejected"},
		}}
		rateLimit := int64(5)
		want := lockid.SpecLockID(lockid.Spec{
			Domain:  "refunds",
			UseCase: "IssueRefund",
			SecurityPolicy: lockid.SecurityPolicy{
				Authentication: "jwt",
				RequiredRoles:  []string{"refund_agent"},
				TenantScoped:   true,
				RateLimitRPS:   &rateLimit,
				AuditLog:       true,
			},
			Contract:   invariantContract,
			Scenarios:  scenariosIR,
			Invariants: invariants,
		})
		r := getReadResponseContainer(req)
		ds := behaviorSpecDataSource{}
		ds.Read(context.Background(), req, &r)
		if r.Diagnostics.HasError() {
			t.Fatalf("Read() diagnostics: %v", r.Diagnostics)
		}
		var got string
		r.Diagnostics.Append(r.State.GetAttribute(context.Background(), path.Root("spec_lock_id"), &got)...)
		if got != want {
			t.Errorf("spec_lock_id = %s; want %s", got, want)
		}
		assertSpec(t, c, want, scenariosIR)
	})

	t.Run("An invariant that can't be evaluated fails the read", func(t *testing.T) {
		testCases := []struct {
			name       string
			invariants map[string]string
			when       map[string]string
			path       path.Path
			detail     string
		}{
			{
				"a when value that is not an int",
				map[string]string{"amount_positive": "amount > 0"},
				map[string]string{"amount": "abc"},
				path.Root("scenarios").AtListIndex(0).AtName("when"),
				`Scenario "overflows": input amount: "abc" is not an int`,
			},
			{
				"an invariant that fails to evaluate",
				map[string]string{"amount_positive": "amount > 0", "huge": "amount * 9223372036854775807 > 0"},
				map[string]string{"amount": "2"},
				path.Root("invariants").AtMapKey("huge"),
				`Scenario "overflows": `,
			},
			{
				"an invalid invariant",
				map[string]string{"uses_tags": "size(tags) > 0"},
				map[string]string{"amount": "2"},
				path.Root("invariants").AtMapKey("uses_tags"),
				"undeclared reference to 'tags'",
			},
			{
				"an invariant name that is not snake_case",
				map[string]string{"AmountPositive": "amount > 0"},
				map[string]string{"amount": "2"},
				path.Root("invariants").AtMapKey("AmountPositive"),
				"must be snake_case",
			},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				c := useCoordinator(t)
				scenarios := []scenario{{id: "overflows", when: tc.when, then: map[string]string{"status": "rejected"}}}
				req := datasource.ReadRequest{
					Config: tfsdk.Config{
						Raw: getObjectValueFull(map[string]string{"domain": "refunds", "use_case": "IssueRefund"}, scenarios,
							getSecurityPolicyValue(), getInvariantContractValue(), getStringMapValue(tc.invariants)),
						Schema: getDataSourceSchema().Schema,
					},
				}
				r := getReadResponseContainer(req)
				ds := behaviorSpecDataSource{}
				ds.Read(context.Background(), req, &r)
				if r.Diagnostics.ErrorsCount() != 1 {
					t.Fatalf("expected one error, got %v", r.Diagnostics)
				}
				d := r.Diagnostics.Errors()[0]
				if withPath, ok := d.(diag.DiagnosticWithPath); !ok || !withPath.Path().Equal(tc.path) {
					t.Errorf("expected the error at %s, got %v", tc.path, d)
				}
				if !strings.Contains(d.Detail(), tc.detail) {
					t.Errorf("expected the detail to contain %q, got %q", tc.detail, d.Detail())
				}
				if len(c.Specs) != 0 {
					t.Errorf("expected no spec registered, got %v", c.Specs)
				}
			})
		}
	})
}

func TestBehaviorSpecDataSourceValidateConfigInvariants(t *testing.T) {
	invariantsPath := path.Root("invariants")
	stringMap := tftypes.Map{ElementType: tftypes.String}
	testCases := []struct {
		name       string
		contract   tftypes.Value
		invariants tftypes.Value
		// want maps the name of each invalid invariant to part of its error detail.
		want map[string]string
	}{
		{
			"valid invariants",
			getInvariantContractValue(),
			getStringMapValue(map[string]string{"amount_positive": "amount > 0", "id_set": `payment_id != ""`}),
			nil,
		},
		{"no invariants", getInvariantContractValue(), tftypes.NewValue(stringMap, nil), nil},
		{"unknown invariants", getInvariantContractValue(), tftypes.NewValue(stringMap, tftypes.UnknownValue), nil},
		{
			"an unknown invariant",
			getInvariantContractValue(),
			tftypes.NewValue(stringMap, map[string]tftypes.Value{"amount_positive": tftypes.NewValue(tftypes.String, tftypes.UnknownValue)}),
			nil,
		},
		{
			"invalid invariants",
			getInvariantContractValue(),
			getStringMapValue(map[string]string{
				"AmountPositive": "amount > 0",
				"not_bool":       "amount",
				"uses_tags":      "size(tags) > 0",
				"divides":        "amount / 2 > 0",
				"empty":          "",
			}),
			map[string]string{
				"AmountPositive": "must be snake_case",
				"not_bool":       "must return a bool, not int",
				"uses_tags":      "undeclared reference to 'tags'",
				"divides":        "the / operator is not supported",
				"empty":          "empty",
			},
		},
		{
			"an unknown contract only checks names",
			tftypes.NewValue(getContractType(), tftypes.UnknownValue),
			getStringMapValue(map[string]string{"AmountPositive": "nonsense", "uses_unknown": "nonsense"}),
			map[string]string{"AmountPositive": "must be snake_case"},
		},
		{
			"an unknown input type only checks names",
			getInvariantContractValueWith(tftypes.NewValue(tftypes.String, tftypes.UnknownValue)),
			getStringMapValue(map[string]string{"amount_positive": "amount > 0"}),
			nil,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			req := datasource.ValidateConfigRequest{
				Config: tfsdk.Config{
					Raw: getObjectValueFull(map[string]string{"domain": "refunds", "use_case": "IssueRefund"}, nil,
						getSecurityPolicyValue(), tc.contract, tc.invariants),
					Schema: getDataSourceSchema().Schema,
				},
			}
			r := datasource.ValidateConfigResponse{}
			ds := behaviorSpecDataSource{}
			ds.ValidateConfig(context.Background(), req, &r)
			if r.Diagnostics.ErrorsCount() != len(tc.want) {
				t.Fatalf("expected %d errors, got %v", len(tc.want), r.Diagnostics)
			}
			for _, d := range r.Diagnostics.Errors() {
				withPath, ok := d.(diag.DiagnosticWithPath)
				if !ok {
					t.Fatalf("expected an attribute error, got %v", d)
				}
				matched := false
				for name, detail := range tc.want {
					if withPath.Path().Equal(invariantsPath.AtMapKey(name)) {
						matched = true
						if !strings.Contains(d.Detail(), detail) {
							t.Errorf("expected the error at invariant %s to contain %q, got %q", name, detail, d.Detail())
						}
					}
				}
				if !matched {
					t.Errorf("unexpected error at %s: %v", withPath.Path(), d)
				}
			}
		})
	}
}

func TestBehaviorSpecDataSourceValidateConfig(t *testing.T) {
	rulesPath := path.Root("security_policy").AtName("rules")
	stringList := tftypes.List{ElementType: tftypes.String}
	testCases := []struct {
		name   string
		policy tftypes.Value
		// want maps the list index of each invalid rule to part of its error detail.
		want map[int]string
	}{
		{"valid rules", getSecurityPolicyValueWith(getRulesValue(policyRule, `size(required_roles) > 0`)), nil},
		{"no rules", getSecurityPolicyValueWith(tftypes.NewValue(stringList, nil)), nil},
		{"unknown rules", getSecurityPolicyValueWith(tftypes.NewValue(stringList, tftypes.UnknownValue)), nil},
		{
			"an unknown rule",
			getSecurityPolicyValueWith(tftypes.NewValue(stringList, []tftypes.Value{tftypes.NewValue(tftypes.String, tftypes.UnknownValue)})),
			nil,
		},
		{"an unknown security policy", tftypes.NewValue(getSecurityPolicyType(), tftypes.UnknownValue), nil},
		{
			"invalid rules",
			getSecurityPolicyValueWith(getRulesValue(policyRule, "mfa_required", "rate_limit_rps", "")),
			map[int]string{1: "undeclared reference to 'mfa_required'", 2: "must return a bool, not int", 3: "empty"},
		},
		{
			"a null rule",
			getSecurityPolicyValueWith(tftypes.NewValue(stringList, []tftypes.Value{tftypes.NewValue(tftypes.String, nil)})),
			map[int]string{0: "empty"},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			req := datasource.ValidateConfigRequest{
				Config: tfsdk.Config{
					Raw:    getObjectValueWith(map[string]string{"domain": "refunds", "use_case": "IssueRefund"}, nil, tc.policy, getContractValue()),
					Schema: getDataSourceSchema().Schema,
				},
			}
			r := datasource.ValidateConfigResponse{}
			ds := behaviorSpecDataSource{}
			ds.ValidateConfig(context.Background(), req, &r)
			if r.Diagnostics.ErrorsCount() != len(tc.want) {
				t.Fatalf("expected %d errors, got %v", len(tc.want), r.Diagnostics)
			}
			for _, d := range r.Diagnostics.Errors() {
				withPath, ok := d.(diag.DiagnosticWithPath)
				if !ok {
					t.Fatalf("expected an attribute error, got %v", d)
				}
				matched := false
				for index, detail := range tc.want {
					if withPath.Path().Equal(rulesPath.AtListIndex(index)) {
						matched = true
						if !strings.Contains(d.Detail(), detail) {
							t.Errorf("expected the error at rule %d to contain %q, got %q", index, detail, d.Detail())
						}
					}
				}
				if !matched {
					t.Errorf("unexpected error at %s: %v", withPath.Path(), d)
				}
			}
		})
	}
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
	return getObjectValueWith(data, scenarios, getSecurityPolicyValue(), getContractValue())
}

// getObjectValueWith is getObjectValue with a custom security policy and contract.
func getObjectValueWith(data map[string]string, scenarios []scenario, policy, contract tftypes.Value) tftypes.Value {
	return getObjectValueFull(data, scenarios, policy, contract, getStringMapValue(nil))
}

// getObjectValueFull is getObjectValueWith with custom invariants.
func getObjectValueFull(data map[string]string, scenarios []scenario, policy, contract, invariants tftypes.Value) tftypes.Value {
	values := map[string]tftypes.Value{
		"security_policy": policy,
		"contract":        contract,
		"scenarios":       getScenariosValue(scenarios),
		"invariants":      invariants,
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

// getSecurityPolicyValue is a fixed policy that sets every attribute, so the lock ID test covers each one.
func getSecurityPolicyValue() tftypes.Value {
	return getSecurityPolicyValueWith(getRulesValue(policyRule))
}

// getSecurityPolicyValueWith is getSecurityPolicyValue with custom rules.
func getSecurityPolicyValueWith(rules tftypes.Value) tftypes.Value {
	return tftypes.NewValue(getSecurityPolicyType(), map[string]tftypes.Value{
		"authentication": tftypes.NewValue(tftypes.String, "jwt"),
		"required_roles": tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, []tftypes.Value{
			tftypes.NewValue(tftypes.String, "refund_agent"),
		}),
		"tenant_scoped":  tftypes.NewValue(tftypes.Bool, true),
		"rate_limit_rps": tftypes.NewValue(tftypes.Number, int64(5)),
		"audit_log":      tftypes.NewValue(tftypes.Bool, true),
		"rules":          rules,
	})
}

// getRulesValue builds a known rules list.
func getRulesValue(rules ...string) tftypes.Value {
	elems := make([]tftypes.Value, 0, len(rules))
	for _, rule := range rules {
		elems = append(elems, tftypes.NewValue(tftypes.String, rule))
	}
	return tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, elems)
}

// getContractValue is a fixed contract that sets every attribute, so the lock ID test covers each one.
func getContractValue() tftypes.Value {
	return tftypes.NewValue(getContractType(), map[string]tftypes.Value{
		"inputs": tftypes.NewValue(tftypes.Map{ElementType: getInputType()}, map[string]tftypes.Value{
			"payment_id": tftypes.NewValue(getInputType(), map[string]tftypes.Value{
				"type":      tftypes.NewValue(tftypes.String, "string"),
				"required":  tftypes.NewValue(tftypes.Bool, true),
				"sensitive": tftypes.NewValue(tftypes.Bool, true),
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

// getInputValue builds a required contract input of the given type.
func getInputValue(typ tftypes.Value) tftypes.Value {
	return tftypes.NewValue(getInputType(), map[string]tftypes.Value{
		"type":      typ,
		"required":  tftypes.NewValue(tftypes.Bool, true),
		"sensitive": tftypes.NewValue(tftypes.Bool, nil),
		"max_len":   tftypes.NewValue(tftypes.Number, nil),
	})
}

// getInvariantContractValue is a contract whose inputs cover the types invariants can use, plus
// one (tags) that they can't.
func getInvariantContractValue() tftypes.Value {
	return getInvariantContractValueWith(tftypes.NewValue(tftypes.String, "int"))
}

// getInvariantContractValueWith is getInvariantContractValue with a custom type for amount.
func getInvariantContractValueWith(amountType tftypes.Value) tftypes.Value {
	return tftypes.NewValue(getContractType(), map[string]tftypes.Value{
		"inputs": tftypes.NewValue(tftypes.Map{ElementType: getInputType()}, map[string]tftypes.Value{
			"amount":     getInputValue(amountType),
			"payment_id": getInputValue(tftypes.NewValue(tftypes.String, "uuid")),
			"tags":       getInputValue(tftypes.NewValue(tftypes.String, "list")),
		}),
		"outputs": tftypes.NewValue(tftypes.Map{ElementType: getOutputType()}, map[string]tftypes.Value{}),
	})
}

// invariantContract is the lockid form of getInvariantContractValue.
var invariantContract = lockid.Contract{Inputs: map[string]lockid.Input{
	"amount":     {Type: "int", Required: true},
	"payment_id": {Type: "uuid", Required: true},
	"tags":       {Type: "list", Required: true},
}}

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
		"rules":          tftypes.List{ElementType: tftypes.String},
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
		"invariants":      tftypes.Map{ElementType: tftypes.String},
		"spec_lock_id":    tftypes.String,
	}}
}

func getDataSourceSchema() *datasource.SchemaResponse {
	var testDataSource behaviorSpecDataSource
	r := &datasource.SchemaResponse{}
	testDataSource.Schema(context.Background(), datasource.SchemaRequest{}, r)
	return r
}
