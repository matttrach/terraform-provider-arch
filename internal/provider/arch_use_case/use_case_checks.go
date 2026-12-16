// Copyright matttrach 2026

package arch_use_case

import (
	"context"
	"fmt"
	"maps"
	"slices"

	schemavalidator "github.com/hashicorp/terraform-plugin-framework/schema/validator"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/provider/names"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

var entitiesPath = path.Root("entities")

const (
	checkKindEntity      = "entity"
	checkKindValueObject = "value_object"
	defaultIDKey         = "id"
)

// entityModel is one entity of the entities attribute: the attributes of an arch_entity a check
// step decodes records into.
type entityModel struct {
	Kind        types.String `tfsdk:"kind"`
	IDKey       types.String `tfsdk:"id_key"`
	Fields      types.List   `tfsdk:"fields"`
	Constraints types.List   `tfsdk:"constraints"`
}

type entityFieldModel struct {
	Name     types.String `tfsdk:"name"`
	Type     types.String `tfsdk:"type"`
	Optional types.Bool   `tfsdk:"optional"`
}

type entityConstraintModel struct {
	Name    types.String `tfsdk:"name"`
	Rule    types.String `tfsdk:"rule"`
	Message types.String `tfsdk:"message"`
}

// checkedEntity is an entity of the entities attribute, compiled.
type checkedEntity struct {
	entity ir.Entity
	idKey  string // "" for a value object
}

func entitiesAttribute() schema.MapNestedAttribute {
	return schema.MapNestedAttribute{
		MarkdownDescription: "The entities the check steps decode records into, by entity name, so the provider can " +
			"check each record in the scenarios: pass the attributes of each `arch_entity` in the use case's domain, " +
			"e.g. `{ Photo = { fields = arch_entity.photo.fields, constraints = arch_entity.photo.constraints } }`.",
		Optional: true,
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"kind": schema.StringAttribute{
					MarkdownDescription: "The entity's kind, `entity` or `value_object`. Defaults to `entity`.",
					Optional:            true,
					Validators:          []schemavalidator.String{names.OneOf(checkKindEntity, checkKindValueObject)},
				},
				"id_key": schema.StringAttribute{
					MarkdownDescription: "The record key holding an entity's id. Defaults to `id`; not allowed for a value object.",
					Optional:            true,
				},
				"fields": schema.ListNestedAttribute{
					MarkdownDescription: "The entity's fields, as in `arch_entity`.",
					Optional:            true,
					NestedObject: schema.NestedAttributeObject{
						Attributes: map[string]schema.Attribute{
							"name":     schema.StringAttribute{MarkdownDescription: "The field name.", Required: true},
							"type":     schema.StringAttribute{MarkdownDescription: "The field type.", Required: true},
							"optional": schema.BoolAttribute{MarkdownDescription: "Whether the field may be unset.", Optional: true},
						},
					},
				},
				"constraints": schema.ListNestedAttribute{
					MarkdownDescription: "The entity's constraints, as in `arch_entity`.",
					Optional:            true,
					NestedObject: schema.NestedAttributeObject{
						Attributes: map[string]schema.Attribute{
							"name":    schema.StringAttribute{MarkdownDescription: "The constraint name.", Required: true},
							"rule":    schema.StringAttribute{MarkdownDescription: "The CEL rule.", Required: true},
							"message": schema.StringAttribute{MarkdownDescription: "The error message.", Optional: true},
						},
					},
				},
			},
		},
	}
}

// parseEntities compiles the entities attribute, checking each entity's fields and constraints
// as arch_entity does.
func parseEntities(ctx context.Context, m types.Map, diags *diag.Diagnostics) map[string]checkedEntity {
	if m.IsNull() {
		return nil
	}
	var models map[string]entityModel
	diags.Append(m.ElementsAs(ctx, &models, false)...)
	if diags.HasError() {
		return nil
	}
	entities := make(map[string]checkedEntity, len(models))
	for _, name := range slices.Sorted(maps.Keys(models)) {
		if e, ok := parseEntity(ctx, entitiesPath.AtMapKey(name), name, models[name], diags); ok {
			entities[name] = e
		}
	}
	return entities
}

func parseEntity(ctx context.Context, at path.Path, name string, m entityModel, diags *diag.Diagnostics) (checkedEntity, bool) {
	if !names.IsExportedIdentifier(name) {
		diags.AddAttributeError(at, "Invalid Entity Name", fmt.Sprintf("entity %q must be an exported identifier", name))
		return checkedEntity{}, false
	}
	entity := ir.Entity{Name: name, ValueObject: m.Kind.ValueString() == checkKindValueObject}
	idKey := ""
	switch {
	case entity.ValueObject && !m.IDKey.IsNull():
		diags.AddAttributeError(at.AtName("id_key"), "Invalid Entity", fmt.Sprintf("value object %q has no id, so it can't set id_key", name))
		return checkedEntity{}, false
	case !entity.ValueObject:
		idKey = defaultIDKey
		if !m.IDKey.IsNull() {
			idKey = m.IDKey.ValueString()
		}
		if idKey == "" {
			diags.AddAttributeError(at.AtName("id_key"), "Invalid Entity", fmt.Sprintf("entity %q needs a non-empty id_key", name))
			return checkedEntity{}, false
		}
	}
	if !m.Fields.IsNull() {
		var fields []entityFieldModel
		diags.Append(m.Fields.ElementsAs(ctx, &fields, false)...)
		for i, f := range fields {
			ft, err := ir.ParseFieldType(f.Type.ValueString())
			if err != nil {
				diags.AddAttributeError(at.AtName("fields").AtListIndex(i).AtName("type"), "Invalid Field Type", err.Error())
				continue
			}
			entity.Fields = append(entity.Fields, ir.Field{Name: f.Name.ValueString(), Type: ft, Optional: f.Optional.ValueBool()})
		}
		if diags.HasError() {
			return checkedEntity{}, false
		}
		if err := ir.ValidateFields(name, entity.Fields); err != nil {
			diags.AddAttributeError(at.AtName("fields"), "Invalid Entity Fields", err.Error())
			return checkedEntity{}, false
		}
	}
	if !m.Constraints.IsNull() {
		var models []entityConstraintModel
		diags.Append(m.Constraints.ElementsAs(ctx, &models, false)...)
		if diags.HasError() {
			return checkedEntity{}, false
		}
		constraintNames := make([]string, 0, len(models))
		for _, c := range models {
			constraintNames = append(constraintNames, c.Name.ValueString())
		}
		if err := ir.ValidateConstraintNames(constraintNames); err != nil {
			diags.AddAttributeError(at.AtName("constraints"), "Invalid Entity Constraints", err.Error())
			return checkedEntity{}, false
		}
		env, err := validator.NewConstraintEnv(entity)
		if err != nil {
			diags.AddAttributeError(at.AtName("constraints"), "Invalid Entity Constraints", err.Error())
			return checkedEntity{}, false
		}
		for i, c := range models {
			expr, err := env.Compile(c.Rule.ValueString())
			if err != nil {
				diags.AddAttributeError(at.AtName("constraints").AtListIndex(i).AtName("rule"), "Invalid Constraint Rule",
					"constraint "+c.Name.ValueString()+": "+err.Error())
				continue
			}
			entity.Constraints = append(entity.Constraints, ir.Constraint{
				Name: c.Name.ValueString(), CEL: c.Rule.ValueString(), Message: c.Message.ValueString(), Expr: expr,
			})
		}
		if diags.HasError() {
			return checkedEntity{}, false
		}
	}
	return checkedEntity{entity: entity, idKey: idKey}, true
}

// compileCheck validates and compiles a check step: the record it checks, a map(string), and the
// entity in entities it must decode into.
func compileCheck(at path.Path, name string, sm stepModel, entities map[string]checkedEntity, compile compileFunc, diags *diag.Diagnostics) (*ir.Check, bool) {
	if !sm.When.IsNull() || !sm.Args.IsNull() || !sm.IfMissing.IsNull() {
		diags.AddAttributeError(at, "Invalid Step", fmt.Sprintf("check step %q can't set when, args or if_missing", name))
		return nil, false
	}
	if sm.Entity.IsNull() {
		diags.AddAttributeError(at.AtName("entity"), "Invalid Step", fmt.Sprintf("check step %q needs an entity", name))
		return nil, false
	}
	entityName := sm.Entity.ValueString()
	e, ok := entities[entityName]
	if !ok {
		diags.AddAttributeError(at.AtName("entity"), "Unknown Entity", fmt.Sprintf("step %q checks %q, which is not in entities", name, entityName))
		return nil, false
	}
	value, ok := compile(at.AtName("check"), sm.Check.ValueString(), ir.TypeStringMap)
	if !ok {
		return nil, false
	}
	label := name
	if value.Op == ir.OpVar || value.Op == ir.OpInput {
		label, _ = value.Value.(string)
	}
	return &ir.Check{Value: value, Entity: e.entity, IDKey: e.idKey, Label: label}, true
}
