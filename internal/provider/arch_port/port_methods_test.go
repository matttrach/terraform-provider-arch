// Copyright matttrach 2026

package arch_port

import (
	"context"
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	cc "github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
)

const portFakeGoPath = "domain/refunds/refundstest/FakePaymentReader.go"

func TestPortResourceValidateConfig(t *testing.T) {
	data := map[string]string{"id": defaultID, "name": "PaymentReader", "domain": "refunds"}
	testCases := []struct {
		name    string
		methods []method
		errs    []string
	}{
		{"No methods are valid", nil, nil},
		{"Typed methods are valid", []method{
			{name: "FindByID", params: [][2]string{{"id", "string"}}, returns: "Payment", returnsOptional: true},
			{name: "List", returns: "list(Payment)"},
			{name: "Save", params: [][2]string{{"payment", "Payment"}, {"at", "time"}}},
		}, nil},
		{"An unknown type waits for apply", []method{{name: "List", returns: "?"}}, nil},
		{"A bad parameter type is reported on the parameter", []method{{name: "Find", params: [][2]string{{"id", "uuid"}}}},
			[]string{"Invalid Parameter Type"}},
		{"A bad result type is reported on the result", []method{{name: "Find", returns: "text"}}, []string{"Invalid Result Type"}},
		{"returns_optional without returns is reported", []method{{name: "Save", returnsOptional: true}}, []string{"Invalid Port Method"}},
		{"A duplicate method is reported", []method{{name: "Save"}, {name: "Save"}}, []string{"Invalid Port Methods"}},
		{"An unexported method name is reported", []method{{name: "save"}}, []string{"Invalid Port Methods"}},
		{"A camelCase parameter is reported", []method{{name: "Find", params: [][2]string{{"photoId", "string"}}}},
			[]string{"Invalid Port Methods"}},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			raw := withMethods(getObjectValue(t, data, getFragmentsValue(t, nil), true), tc.methods)
			var r portResource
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

func TestPortResourceCreateWithMethods(t *testing.T) {
	data := map[string]string{"id": defaultID, "name": "PaymentReader", "domain": "refunds"}
	methods := []method{
		{name: "FindByID", params: [][2]string{{"id", "string"}}, returns: "Payment", returnsOptional: true},
		{name: "Save", params: [][2]string{{"payment", "Payment"}}},
	}
	for _, tc := range []struct {
		language string
		port     string
		fake     string
	}{
		{"go", portGoPath, portFakeGoPath},
		{"typescript", "domain/refunds/PaymentReader.ts", "domain/refunds/refundstest/FakePaymentReader.ts"},
	} {
		t.Run(tc.language, func(t *testing.T) {
			fit := newFit(tc.language, nil)
			req := resource.CreateRequest{Plan: tfsdk.Plan{
				Raw:    withMethods(getObjectValue(t, data, getFragmentsValue(t, nil), true), methods),
				Schema: getResourceSchema().Schema,
			}}
			resp := getCreateResponseContainer()
			fit.Create(context.Background(), req, &resp)
			if resp.Diagnostics.HasError() {
				t.Fatal(resp.Diagnostics)
			}
			want := withMethods(getObjectValue(t, map[string]string{"id": tc.port + "#PaymentReader", "name": "PaymentReader", "domain": "refunds"},
				getFragmentsValue(t, []map[string]string{
					{"path": tc.port, "symbol": "PaymentReader", "start_line": "3", "end_line": "12"},
					{"path": tc.port, "symbol": "UnimplementedPaymentReader", "start_line": "14", "end_line": "23"},
					{"path": tc.fake, "symbol": "FakePaymentReader", "start_line": "3", "end_line": "12"},
				}), false), methods)
			if diff := cmp.Diff(want, resp.State.Raw); diff != "" {
				t.Errorf("Create() state mismatch (-want +got):\n%s", diff)
			}
			code, _ := memoryClients(t, fit)
			written := code.Ports[defaultTarget+"/"+tc.port]
			var got []string
			for _, m := range written.Methods {
				sig := m.Name + "("
				for i, p := range m.Params {
					if i > 0 {
						sig += ","
					}
					sig += p.Name + " " + p.Type.String()
				}
				sig += ")"
				if m.Returns != nil {
					sig += " " + m.Returns.String()
				}
				if m.ReturnsOptional {
					sig += "?"
				}
				got = append(got, sig)
			}
			if diff := cmp.Diff([]string{"FindByID(id string) Payment?", "Save(payment Payment)"}, got); diff != "" {
				t.Errorf("written methods mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestPortResourceUpdateDropsMethods(t *testing.T) {
	state := map[string]string{"id": portGoID, "name": "PaymentReader", "domain": "refunds"}
	priorFragments := getFragmentsValue(t, []map[string]string{
		{"path": portGoPath, "symbol": "PaymentReader", "start_line": "3", "end_line": "12"},
		{"path": portGoPath, "symbol": "UnimplementedPaymentReader", "start_line": "14", "end_line": "23"},
		{"path": portFakeGoPath, "symbol": "FakePaymentReader", "start_line": "3", "end_line": "12"},
	})
	fit := newFit("go", nil,
		seed{portGoPath, "PaymentReader", 3, 12},
		seed{portGoPath, "UnimplementedPaymentReader", 14, 23},
		seed{portFakeGoPath, "FakePaymentReader", 3, 12},
	)
	req := resource.UpdateRequest{
		State: tfsdk.State{
			Raw:    withMethods(getObjectValue(t, state, priorFragments, false), []method{{name: "Save"}}),
			Schema: getResourceSchema().Schema,
		},
		Plan: tfsdk.Plan{Raw: getObjectValue(t, state, getFragmentsValue(t, nil), true), Schema: getResourceSchema().Schema},
	}
	resp := getUpdateResponseContainer()
	fit.Update(context.Background(), req, &resp)
	if diff := cmp.Diff(getUpdateResponse(t, state, portFragments(t, portGoPath)), resp); diff != "" {
		t.Errorf("Update() mismatch (-want +got):\n%s", diff)
	}
	code, _ := memoryClients(t, fit)
	if _, _, err := code.Locate(defaultTarget+"/"+portFakeGoPath, "FakePaymentReader"); !errors.Is(err, cc.ErrSymbolNotFound) {
		t.Errorf("expected the fake to be removed, got %v", err)
	}
}

func TestPortResourceDeleteWithMethods(t *testing.T) {
	state := map[string]string{"id": portGoID, "name": "PaymentReader", "domain": "refunds"}
	fragments := getFragmentsValue(t, []map[string]string{
		{"path": portGoPath, "symbol": "PaymentReader", "start_line": "3", "end_line": "12"},
		{"path": portGoPath, "symbol": "UnimplementedPaymentReader", "start_line": "14", "end_line": "23"},
		{"path": portFakeGoPath, "symbol": "FakePaymentReader", "start_line": "3", "end_line": "12"},
	})
	fit := newFit("go", nil,
		seed{portGoPath, "PaymentReader", 3, 12},
		seed{portGoPath, "UnimplementedPaymentReader", 14, 23},
		seed{portFakeGoPath, "FakePaymentReader", 3, 12},
	)
	req := resource.DeleteRequest{State: tfsdk.State{
		Raw:    withMethods(getObjectValue(t, state, fragments, false), []method{{name: "Save"}}),
		Schema: getResourceSchema().Schema,
	}}
	resp := getDeleteResponseContainer()
	fit.Delete(context.Background(), req, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	code, _ := memoryClients(t, fit)
	for _, p := range []string{portGoPath, portFakeGoPath} {
		if _, ok := code.Order[defaultTarget+"/"+p]; ok {
			t.Errorf("expected %s to be left empty", p)
		}
	}
}
