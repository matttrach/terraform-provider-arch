// Copyright matttrach 2026

package arch_entity

import (
	"context"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	cc "github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
)

var photoFields = []field{{"species", "string", false}, {"width", "int", false}, {"caption", "string", true}}

func TestEntityResourceValidateConstraints(t *testing.T) {
	data := map[string]string{"id": defaultID, "name": "Photo", "domain": "catalog"}
	testCases := []struct {
		name        string
		kind        string
		fields      []field
		constraints []constraint
		errs        []string
	}{
		{"Rules over required scalars and id are valid", kindEntity, photoFields,
			[]constraint{{"species_set", "size(species) > 0", ""}, {"width_positive", `width > 0 && id != ""`, "needs a width"}}, nil},
		{"A rule over an optional field is reported", kindEntity, photoFields,
			[]constraint{{"caption_set", "size(caption) > 0", ""}}, []string{"Invalid Constraint Rule"}},
		{"A value object has no id", kindValueObject, photoFields,
			[]constraint{{"id_set", `id != ""`, ""}}, []string{"Invalid Constraint Rule"}},
		{"A rule must return a bool", kindEntity, photoFields,
			[]constraint{{"width", "width", ""}}, []string{"Invalid Constraint Rule"}},
		{"A duplicate name is reported", kindEntity, photoFields,
			[]constraint{{"a", "width > 0", ""}, {"a", "width > 1", ""}}, []string{"Invalid Entity Constraints"}},
		{"A bad name is reported", kindEntity, photoFields,
			[]constraint{{"WidthPositive", "width > 0", ""}}, []string{"Invalid Entity Constraints"}},
		{"Unknown fields wait for apply", kindEntity, []field{{"width", "", false}},
			[]constraint{{"width_positive", "width > 0", ""}}, nil},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			raw := withConstraints(withFields(getObjectValue(t, data, getFragmentsValue(t, nil), true), tc.fields), tc.kind, tc.constraints)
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

func TestEntityResourceCreateWithConstraints(t *testing.T) {
	data := map[string]string{"id": defaultID, "name": "Photo", "domain": "catalog"}
	photoPath := defaultTarget + "/domain/catalog/Photo.go"

	t.Run("An entity owns its validation error", func(t *testing.T) {
		fit := newFit("go", nil)
		plan := withConstraints(withFields(getObjectValue(t, data, getFragmentsValue(t, nil), true), photoFields), kindEntity,
			[]constraint{{"species_set", "size(species) > 0", ""}})
		resp := getCreateResponseContainer()
		fit.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Raw: plan, Schema: getResourceSchema().Schema}}, &resp)
		if resp.Diagnostics.HasError() {
			t.Fatal(resp.Diagnostics)
		}
		code, _ := memoryClients(t, fit)
		if diff := cmp.Diff([]string{"Photo", "NewPhoto", "PhotoFromRecord", "PhotoRecordError", "PhotoValidationError"}, code.Order[photoPath]); diff != "" {
			t.Errorf("written symbols mismatch (-want +got):\n%s", diff)
		}
		got := code.Entities[photoPath]
		if len(got.Constraints) != 1 || got.Constraints[0].Name != "species_set" || got.ValueObject {
			t.Errorf("unexpected entity written: %+v", got)
		}
		var fragments []map[string]tftypes.Value
		var state map[string]tftypes.Value
		if err := resp.State.Raw.As(&state); err != nil {
			t.Fatal(err)
		}
		var list []tftypes.Value
		if err := state["fragments"].As(&list); err != nil {
			t.Fatal(err)
		}
		for _, v := range list {
			var m map[string]tftypes.Value
			if err := v.As(&m); err != nil {
				t.Fatal(err)
			}
			fragments = append(fragments, m)
		}
		if len(fragments) != 5 {
			t.Errorf("expected 5 fragments, got %d", len(fragments))
		}
	})

	t.Run("Dropping the constraints drops the validation error", func(t *testing.T) {
		fit := newFit("go", nil,
			seed{"domain/catalog/Photo.go", "Photo", 3, 12},
			seed{"domain/catalog/Photo.go", "NewPhoto", 14, 23},
			seed{"domain/catalog/Photo.go", "PhotoFromRecord", 25, 34},
			seed{"domain/catalog/Photo.go", "PhotoRecordError", 36, 45},
			seed{"domain/catalog/Photo.go", "PhotoValidationError", 47, 56},
		)
		plan := withFields(getObjectValue(t, data, getFragmentsValue(t, nil), true), photoFields)
		resp := getUpdateResponseContainer()
		fit.Update(context.Background(), resource.UpdateRequest{Plan: tfsdk.Plan{Raw: plan, Schema: getResourceSchema().Schema}}, &resp)
		if resp.Diagnostics.HasError() {
			t.Fatal(resp.Diagnostics)
		}
		code, _ := memoryClients(t, fit)
		if _, ok := code.Fragments[cc.Key(photoPath, "PhotoValidationError")]; ok {
			t.Errorf("expected PhotoValidationError to be removed, got %v", code.Order[photoPath])
		}
	})

	t.Run("A value object is written as one", func(t *testing.T) {
		fit := newFit("typescript", nil)
		plan := withConstraints(withFields(getObjectValue(t, data, getFragmentsValue(t, nil), true), photoFields), kindValueObject, nil)
		resp := getCreateResponseContainer()
		fit.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Raw: plan, Schema: getResourceSchema().Schema}}, &resp)
		if resp.Diagnostics.HasError() {
			t.Fatal(resp.Diagnostics)
		}
		code, _ := memoryClients(t, fit)
		if got := code.Entities[defaultTarget+"/domain/catalog/Photo.ts"]; !got.ValueObject {
			t.Errorf("expected a value object, got %+v", got)
		}
	})
}
