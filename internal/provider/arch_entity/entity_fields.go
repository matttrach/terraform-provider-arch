// Copyright matttrach 2026

package arch_entity

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

var fieldsPath = path.Root("fields")

type fieldModel struct {
	Name     types.String `tfsdk:"name"`
	Type     types.String `tfsdk:"type"`
	Optional types.Bool   `tfsdk:"optional"`
}

func fieldsAttribute() schema.Attribute {
	return schema.ListNestedAttribute{
		MarkdownDescription: "The entity's fields besides its `id`, in order. Go gets one struct field each, tagged " +
			"with its JSON name, and a `New<Name>` constructor taking the id and the required fields; TypeScript gets " +
			"one class property each, a constructor, `toJSON` and `fromJSON`. Both get a record decoder, `<Name>FromRecord` " +
			"(Go) or `fromRecord` (TypeScript), that reads the fields from a `map(string)` record and reports the missing " +
			"and invalid ones in a `<Name>RecordError`. Changing the fields regenerates the entity.",
		Optional: true,
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"name": schema.StringAttribute{
					MarkdownDescription: "The field name in lower `snake_case`, also its JSON key. It may not be `id`.",
					Required:            true,
				},
				"type": schema.StringAttribute{
					MarkdownDescription: "The field type: `string`, `int`, `double`, `bool`, `time`, `list(<type>)`, " +
						"`map(<type>)` (string keys), or the name of another entity in the same domain, such as `Photo`. " +
						"Interpolate the other entity's name (`\"list(${arch_entity.photo.name})\"`) so it is created first.",
					Required: true,
				},
				"optional": schema.BoolAttribute{
					MarkdownDescription: "Whether the field may be unset. Optional fields are left out of the constructor's " +
						"required parameters and out of the JSON when empty. Defaults to `false`.",
					Optional: true,
					Computed: true,
					Default:  booldefault.StaticBool(false),
				},
			},
		},
	}
}

// parseFields converts the configured fields to the IR and validates them. Unknown fields yield
// no fields and no error, so validation waits for apply.
func parseFields(ctx context.Context, entity string, list types.List) (fields []ir.Field, diags diag.Diagnostics) {
	if list.IsNull() {
		return nil, nil
	}
	if !fullyKnown(ctx, list) {
		return nil, nil
	}
	var models []fieldModel
	diags.Append(list.ElementsAs(ctx, &models, false)...)
	if diags.HasError() {
		return nil, diags
	}
	for i, m := range models {
		ft, err := ir.ParseFieldType(m.Type.ValueString())
		if err != nil {
			diags.AddAttributeError(fieldsPath.AtListIndex(i).AtName("type"), "Invalid Field Type", err.Error())
			continue
		}
		fields = append(fields, ir.Field{Name: m.Name.ValueString(), Type: ft, Optional: m.Optional.ValueBool()})
	}
	if diags.HasError() {
		return nil, diags
	}
	if err := ir.ValidateFields(entity, fields); err != nil {
		diags.AddAttributeError(fieldsPath, "Invalid Entity Fields", err.Error())
		return nil, diags
	}
	return fields, diags
}

// ValidateConfig checks the fields at plan time once they and the entity name are known, and the
// constraints once the fields and the kind are known too.
func (r *entityResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var name, kind types.String
	var fields, constraints types.List
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("name"), &name)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, kindPath, &kind)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, fieldsPath, &fields)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, constraintsPath, &constraints)...)
	if resp.Diagnostics.HasError() || name.IsUnknown() {
		return
	}
	parsed, diags := parseFields(ctx, name.ValueString(), fields)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() || kind.IsUnknown() || !fullyKnown(ctx, fields) {
		return
	}
	entity := ir.Entity{Name: name.ValueString(), ValueObject: isValueObject(kind), Fields: parsed}
	_, diags = parseConstraints(ctx, entity, constraints)
	resp.Diagnostics.Append(diags...)
}

// fullyKnown reports whether v and everything inside it is known.
func fullyKnown(ctx context.Context, v attr.Value) bool {
	tv, err := v.ToTerraformValue(ctx)
	return err == nil && tv.IsFullyKnown()
}
