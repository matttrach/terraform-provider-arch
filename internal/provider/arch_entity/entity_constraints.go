// Copyright matttrach 2026

package arch_entity

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	schemavalidator "github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/provider/names"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

const (
	kindEntity      = "entity"
	kindValueObject = "value_object"
)

var (
	kindPath        = path.Root("kind")
	constraintsPath = path.Root("constraints")
)

type constraintModel struct {
	Name    types.String `tfsdk:"name"`
	Rule    types.String `tfsdk:"rule"`
	Message types.String `tfsdk:"message"`
}

func kindAttribute() schema.Attribute {
	return schema.StringAttribute{
		MarkdownDescription: "`entity` (the default) for an entity, which has an `id`, or `value_object` for a value object, " +
			"which has no `id`, is immutable and is compared by value: Go gets an `Equal` method and a `New<Name>` that " +
			"returns the value and an error; TypeScript gets readonly properties, a frozen instance and an `equals` method. " +
			"Changing the kind regenerates the code.",
		Optional:   true,
		Computed:   true,
		Default:    stringdefault.StaticString(kindEntity),
		Validators: []schemavalidator.String{names.OneOf(kindEntity, kindValueObject)},
	}
}

func constraintsAttribute() schema.Attribute {
	return schema.ListNestedAttribute{
		MarkdownDescription: "Rules every valid value satisfies, checked in order. An entity gets a `Validate` (Go) or " +
			"`validate` (TypeScript) method that returns or throws a `<Name>ValidationError` for the first rule that does " +
			"not hold; a value object is validated by its constructor. The record decoder checks them after parsing.",
		Optional: true,
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"name": schema.StringAttribute{
					MarkdownDescription: "The constraint name in lower `snake_case`, reported as the error's constraint.",
					Required:            true,
				},
				"rule": schema.StringAttribute{
					MarkdownDescription: "A CEL expression that returns a bool. It can use the entity's `id` and its " +
						"required `string`, `int`, `double` and `bool` fields, by their snake_case names, such as " +
						"`size(species) > 0 && width > 0`. Optional, `time`, collection and entity fields are not available.",
					Required: true,
				},
				"message": schema.StringAttribute{
					MarkdownDescription: "The error message when the rule does not hold. Defaults to " +
						"`<Name> constraint <name> does not hold`.",
					Optional: true,
				},
			},
		},
	}
}

// isValueObject reports whether the kind is value_object; a null or unknown kind is an entity.
func isValueObject(kind types.String) bool {
	return kind.ValueString() == kindValueObject
}

// hasConstraints reports whether the configuration declares at least one constraint, so the
// entity owns a validation error type.
func hasConstraints(list types.List) bool {
	return !list.IsNull() && !list.IsUnknown() && len(list.Elements()) > 0
}

// parseConstraints converts the configured constraints to the IR, compiling each rule against the
// entity's fields. Unknown constraints yield none and no error, so validation waits for apply.
func parseConstraints(ctx context.Context, entity ir.Entity, list types.List) (constraints []ir.Constraint, diags diag.Diagnostics) {
	if list.IsNull() || !fullyKnown(ctx, list) {
		return nil, nil
	}
	var models []constraintModel
	diags.Append(list.ElementsAs(ctx, &models, false)...)
	if diags.HasError() {
		return nil, diags
	}
	constraintNames := make([]string, 0, len(models))
	for _, m := range models {
		constraintNames = append(constraintNames, m.Name.ValueString())
	}
	if err := ir.ValidateConstraintNames(constraintNames); err != nil {
		diags.AddAttributeError(constraintsPath, "Invalid Entity Constraints", err.Error())
		return nil, diags
	}
	env, err := validator.NewConstraintEnv(entity)
	if err != nil {
		diags.AddAttributeError(constraintsPath, "Invalid Entity Constraints", err.Error())
		return nil, diags
	}
	for i, m := range models {
		expr, err := env.Compile(m.Rule.ValueString())
		if err != nil {
			diags.AddAttributeError(constraintsPath.AtListIndex(i).AtName("rule"), "Invalid Constraint Rule",
				"constraint "+m.Name.ValueString()+": "+err.Error())
			continue
		}
		constraints = append(constraints, ir.Constraint{
			Name: m.Name.ValueString(), CEL: m.Rule.ValueString(), Message: m.Message.ValueString(), Expr: expr,
		})
	}
	if diags.HasError() {
		return nil, diags
	}
	return constraints, diags
}
