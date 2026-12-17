// Copyright matttrach 2026

package arch_adapter

import (
	"context"
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/matttrach/terraform-provider-arch/internal/catalog"
	cc "github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
)

const (
	adapterTSPath = "adapters/PaymentReaderSQL.ts"
	adapterTSID   = adapterTSPath + "#PaymentReaderSQL"
	specTSPath    = "adapters/PaymentReaderSQL.spec.ts"
)

// kindData is the configured adapter with the http_json kind and the given config entries.
func kindData(id string, config map[string]string) map[string]string {
	data := adapterData(id)
	data["kind"] = "http_json"
	for key, value := range config {
		data["config."+key] = value
	}
	return data
}

// kindFragments are the fragments of a kind adapter: the class and its spec.
func kindFragments(t *testing.T) tftypes.Value {
	return getFragmentsValue(t, []map[string]string{
		{"path": adapterTSPath, "symbol": "PaymentReaderSQL", "start_line": "3", "end_line": "12"},
		{"path": specTSPath, "symbol": "PaymentReaderSQL", "start_line": "3", "end_line": "12"},
	})
}

func TestAdapterResourceSchemaKind(t *testing.T) {
	s := getResourceSchema().Schema
	if a, ok := s.Attributes["kind"].(schema.StringAttribute); !ok || !a.IsOptional() || a.IsComputed() {
		t.Errorf("expected kind to be an optional string")
	}
	if a, ok := s.Attributes["config"].(schema.MapAttribute); !ok || !a.IsOptional() || a.IsComputed() {
		t.Errorf("expected config to be an optional map")
	}
	if a, ok := s.Attributes["environment"].(schema.MapAttribute); !ok || !a.IsComputed() || a.IsOptional() {
		t.Errorf("expected environment to be a computed map")
	}
	if a, ok := s.Attributes["dependencies"].(schema.MapAttribute); !ok || !a.IsComputed() || a.IsOptional() {
		t.Errorf("expected dependencies to be a computed map")
	}
}

func TestAdapterResourceModifyPlanDependencies(t *testing.T) {
	stringMap := tftypes.Map{ElementType: tftypes.String}
	testCases := []struct {
		name string
		data map[string]string
		want types.Map
	}{
		{"No kind has no dependencies", adapterData(defaultID), types.MapNull(types.StringType)},
		{"An unknown kind has unknown dependencies", withKind(adapterData(defaultID), ""), types.MapUnknown(types.StringType)},
		{"A kind without dependencies has none", kindData(defaultID, nil), types.MapValueMust(types.StringType, map[string]attr.Value{})},
		{"aws_s3_image_transform depends on sharp", withKind(kindData(defaultID, nil), "aws_s3_image_transform"),
			types.MapValueMust(types.StringType, map[string]attr.Value{"sharp": types.StringValue(catalog.Sharp)})},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			r := newFit("typescript", nil)
			raw := withAttribute(t, getObjectValue(t, tc.data, getFragmentsValue(t, nil), true), "dependencies",
				tftypes.NewValue(stringMap, tftypes.UnknownValue))
			s := getResourceSchema().Schema
			resp := resource.ModifyPlanResponse{Plan: tfsdk.Plan{Raw: raw.Copy(), Schema: s}}
			r.ModifyPlan(context.Background(), resource.ModifyPlanRequest{
				Config: tfsdk.Config{Raw: raw, Schema: s},
				Plan:   tfsdk.Plan{Raw: raw, Schema: s},
				State:  tfsdk.State{Raw: tftypes.NewValue(getAttributeTypes(), nil), Schema: s},
			}, &resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("ModifyPlan() errors: %v", resp.Diagnostics)
			}
			var got types.Map
			resp.Diagnostics.Append(resp.Plan.GetAttribute(context.Background(), path.Root("dependencies"), &got)...)
			if !got.Equal(tc.want) {
				t.Errorf("expected dependencies %v, got %v", tc.want, got)
			}
		})
	}
}

func TestAdapterResourceValidateConfig(t *testing.T) {
	unknownConfig := func(t *testing.T) tftypes.Value {
		raw := getObjectValue(t, kindData(defaultID, nil), getFragmentsValue(t, nil), true)
		return withAttribute(t, raw, "config", tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, map[string]tftypes.Value{
			"timeout_ms": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		}))
	}
	testCases := []struct {
		name string
		raw  func(t *testing.T) tftypes.Value
		errs []string
	}{
		{"No kind is valid", plan(adapterData(defaultID)), nil},
		{"A kind without config is valid", plan(kindData(defaultID, nil)), nil},
		{"A kind with valid config is valid", plan(kindData(defaultID, map[string]string{"timeout_ms": "5000"})), nil},
		{"An unknown kind waits for apply", plan(withKind(adapterData(defaultID), "")), nil},
		{"An unknown config value waits for apply", unknownConfig, nil},
		{"A kind that doesn't exist is reported", plan(withKind(adapterData(defaultID), "smtp")), []string{"Invalid Adapter Kind"}},
		{"Config without a kind is reported", plan(map[string]string{"id": defaultID, "name": "PaymentReaderSQL", "domain": "refunds",
			"port": "PaymentReader", "type": "sql", "config.timeout_ms": "5"}), []string{"Invalid Adapter Config"}},
		{"A setting the kind lacks is reported", plan(kindData(defaultID, map[string]string{"retries": "3"})), []string{"Invalid Adapter Config"}},
		{"A bad setting value is reported", plan(kindData(defaultID, map[string]string{"timeout_ms": "0"})), []string{"Invalid Adapter Config"}},
		{"aws_s3_presign with valid config is valid", plan(withKind(kindData(defaultID, map[string]string{
			"content_types": "image/jpeg, image/png", "max_bytes": "1048576", "expires_seconds": "300", "key_prefix": "originals/"}), "aws_s3_presign")), nil},
		{"aws_s3_presign rejects a bad content type", plan(withKind(kindData(defaultID, map[string]string{"content_types": "jpeg"}), "aws_s3_presign")),
			[]string{"Invalid Adapter Config"}},
		{"aws_s3_presign rejects a leading slash in key_prefix", plan(withKind(kindData(defaultID, map[string]string{"key_prefix": "/uploads/"}), "aws_s3_presign")),
			[]string{"Invalid Adapter Config"}},
		{"aws_cognito_auth accepts access tokens", plan(withKind(kindData(defaultID, map[string]string{"token_use": "access"}), "aws_cognito_auth")), nil},
		{"aws_cognito_auth rejects refresh tokens", plan(withKind(kindData(defaultID, map[string]string{"token_use": "refresh"}), "aws_cognito_auth")),
			[]string{"Invalid Adapter Config"}},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var r adapterResource
			resp := resource.ValidateConfigResponse{}
			r.ValidateConfig(context.Background(), resource.ValidateConfigRequest{
				Config: tfsdk.Config{Raw: tc.raw(t), Schema: getResourceSchema().Schema},
			}, &resp)
			var got []string
			for _, d := range resp.Diagnostics.Errors() {
				got = append(got, d.Summary())
			}
			if diff := cmp.Diff(tc.errs, got); diff != "" {
				t.Errorf("ValidateConfig() errors mismatch (-want +got):\n%s\n%v", diff, resp.Diagnostics)
			}
		})
	}
}

func TestAdapterResourceModifyPlanEnvironment(t *testing.T) {
	stringMap := tftypes.Map{ElementType: tftypes.String}
	testCases := []struct {
		name     string
		language string
		data     map[string]string
		want     types.Map
		errs     []string
	}{
		{"No kind has no environment", "typescript", adapterData(defaultID), types.MapNull(types.StringType), nil},
		{"An unknown kind has an unknown environment", "typescript", withKind(adapterData(defaultID), ""), types.MapUnknown(types.StringType), nil},
		{"A kind names its variables after the adapter", "typescript", kindData(defaultID, nil),
			types.MapValueMust(types.StringType, map[string]attr.Value{"base_url": types.StringValue("PAYMENT_READER_SQL_BASE_URL")}), nil},
		{"A kind is rejected for Go", "go", kindData(defaultID, nil), types.MapNull(types.StringType), []string{"Unsupported Language"}},
		{"aws_s3_presign names its bucket variable after the adapter", "typescript", withKind(kindData(defaultID, nil), "aws_s3_presign"),
			types.MapValueMust(types.StringType, map[string]attr.Value{"bucket": types.StringValue("PAYMENT_READER_SQL_BUCKET")}), nil},
		{"aws_cognito_auth names its variables after the adapter", "typescript", withKind(kindData(defaultID, nil), "aws_cognito_auth"),
			types.MapValueMust(types.StringType, map[string]attr.Value{
				"user_pool_id": types.StringValue("PAYMENT_READER_SQL_USER_POOL_ID"),
				"client_id":    types.StringValue("PAYMENT_READER_SQL_CLIENT_ID"),
			}), nil},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			r := newFit(tc.language, nil)
			raw := withAttribute(t, getObjectValue(t, tc.data, getFragmentsValue(t, nil), true), "environment",
				tftypes.NewValue(stringMap, tftypes.UnknownValue))
			s := getResourceSchema().Schema
			resp := resource.ModifyPlanResponse{Plan: tfsdk.Plan{Raw: raw.Copy(), Schema: s}}
			r.ModifyPlan(context.Background(), resource.ModifyPlanRequest{
				Config: tfsdk.Config{Raw: raw, Schema: s},
				Plan:   tfsdk.Plan{Raw: raw, Schema: s},
				State:  tfsdk.State{Raw: tftypes.NewValue(getAttributeTypes(), nil), Schema: s},
			}, &resp)
			var errs []string
			for _, d := range resp.Diagnostics.Errors() {
				errs = append(errs, d.Summary())
			}
			if diff := cmp.Diff(tc.errs, errs); diff != "" {
				t.Fatalf("ModifyPlan() errors mismatch (-want +got):\n%s\n%v", diff, resp.Diagnostics)
			}
			if tc.errs != nil {
				return
			}
			var got types.Map
			resp.Diagnostics.Append(resp.Plan.GetAttribute(context.Background(), path.Root("environment"), &got)...)
			if !got.Equal(tc.want) {
				t.Errorf("expected environment %v, got %v", tc.want, got)
			}
		})
	}
}

func TestAdapterResourceCreateKind(t *testing.T) {
	t.Run("A kind writes the adapter and its spec", func(t *testing.T) {
		fit := newFit("typescript", nil)
		r := getCreateResponseContainer()
		fit.Create(context.Background(), getCreateRequest(t, kindData(defaultID, map[string]string{"timeout_ms": "5000"})), &r)
		want := getCreateResponse(t, kindData(adapterTSID, map[string]string{"timeout_ms": "5000"}), kindFragments(t))
		if diff := cmp.Diff(want, r); diff != "" {
			t.Errorf("Create() mismatch (-want +got):\n%s", diff)
		}
		code, ws := memoryClients(t, fit)
		assertWorkflow(t, ws, true)
		adapter := code.Adapters[defaultTarget+"/"+adapterTSPath]
		if adapter.Kind != "http_json" || adapter.Config["timeout_ms"] != "5000" {
			t.Errorf("expected the adapter to be written with its kind and config, got %+v", adapter)
		}
		if got := code.AdapterTests[defaultTarget+"/"+specTSPath]; got.Kind != "http_json" {
			t.Errorf("expected the spec to be written, got %+v", got)
		}
	})

	t.Run("A kind is rejected for Go before staging", func(t *testing.T) {
		fit := newFit("go", nil)
		r := getCreateResponseContainer()
		fit.Create(context.Background(), getCreateRequest(t, kindData(defaultID, nil)), &r)
		if !r.Diagnostics.HasError() || r.Diagnostics.Errors()[0].Summary() != "Unsupported Language" {
			t.Fatalf("expected a configuration error, got %v", r.Diagnostics)
		}
		if _, ws := memoryClients(t, fit); len(ws.Opened) != 0 {
			t.Errorf("expected no staging workspace, got %v", ws.Opened)
		}
	})
}

func TestAdapterResourceUpdateRemovesKind(t *testing.T) {
	fit := newFit("typescript", nil, seed{adapterTSPath, "PaymentReaderSQL", 3, 12}, seed{specTSPath, "PaymentReaderSQL", 3, 12})
	r := getUpdateResponseContainer()
	fit.Update(context.Background(), getUpdateRequest(t,
		kindData(adapterTSID, nil), kindFragments(t),
		adapterData(adapterTSID), getFragmentsValue(t, nil)), &r)
	want := getUpdateResponse(t, adapterData(adapterTSID),
		getFragmentsValue(t, []map[string]string{{"path": adapterTSPath, "symbol": "PaymentReaderSQL", "start_line": "3", "end_line": "12"}}))
	if diff := cmp.Diff(want, r); diff != "" {
		t.Errorf("Update() mismatch (-want +got):\n%s", diff)
	}
	code, _ := memoryClients(t, fit)
	if _, _, err := code.Locate(defaultTarget+"/"+specTSPath, "PaymentReaderSQL"); !errors.Is(err, cc.ErrSymbolNotFound) {
		t.Errorf("expected the spec to be removed, got %v", err)
	}
}

func TestAdapterResourceReadKind(t *testing.T) {
	fit := newFit("typescript", nil, seed{adapterTSPath, "PaymentReaderSQL", 3, 12}, seed{specTSPath, "PaymentReaderSQL", 3, 12})
	state := kindData(adapterTSID, nil)
	req := getReadRequest(t, state, kindFragments(t))
	r := getReadResponseContainer(req)
	fit.Read(context.Background(), req, &r)
	if diff := cmp.Diff(getReadResponse(t, state, kindFragments(t)), r); diff != "" {
		t.Errorf("Read() mismatch (-want +got):\n%s", diff)
	}
}

func TestAdapterResourceDeleteKind(t *testing.T) {
	fit := newFit("typescript", nil, seed{adapterTSPath, "PaymentReaderSQL", 3, 12}, seed{specTSPath, "PaymentReaderSQL", 3, 12})
	r := getDeleteResponseContainer()
	fit.Delete(context.Background(), getDeleteRequest(t, kindData(adapterTSID, nil), kindFragments(t)), &r)
	if r.Diagnostics.HasError() {
		t.Fatal(r.Diagnostics)
	}
	code, ws := memoryClients(t, fit)
	assertWorkflow(t, ws, true)
	if len(code.Order) != 0 {
		t.Errorf("expected every fragment to be removed, got %v", code.Order)
	}
}

// *** Test Helper Functions *** //

// plan returns a builder of the planned object for data.
func plan(data map[string]string) func(t *testing.T) tftypes.Value {
	return func(t *testing.T) tftypes.Value { return getObjectValue(t, data, getFragmentsValue(t, nil), true) }
}

// withKind sets the adapter's kind; "" is unknown in a plan.
func withKind(data map[string]string, kind string) map[string]string {
	data["kind"] = kind
	return data
}

// withAttribute replaces one attribute of an object.
func withAttribute(t *testing.T, raw tftypes.Value, name string, value tftypes.Value) tftypes.Value {
	t.Helper()
	values := map[string]tftypes.Value{}
	if err := raw.As(&values); err != nil {
		t.Fatal(err)
	}
	values[name] = value
	return tftypes.NewValue(raw.Type(), values)
}
