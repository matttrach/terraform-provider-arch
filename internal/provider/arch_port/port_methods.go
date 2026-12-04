// Copyright matttrach 2026

package arch_port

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

var methodsPath = path.Root("methods")

type methodModel struct {
	Name            types.String `tfsdk:"name"`
	Params          types.List   `tfsdk:"params"`
	Returns         types.String `tfsdk:"returns"`
	ReturnsOptional types.Bool   `tfsdk:"returns_optional"`
}

type paramModel struct {
	Name types.String `tfsdk:"name"`
	Type types.String `tfsdk:"type"`
}

const typeSyntax = "`string`, `int`, `double`, `bool`, `time`, `list(<type>)`, `map(<type>)` (string keys), or the " +
	"name of an entity in the same domain, such as `Photo`. Interpolate the entity's name " +
	"(`${arch_entity.photo.name}`) so it is created first."

func methodsAttribute() schema.Attribute {
	return schema.ListNestedAttribute{
		MarkdownDescription: "The port's methods, in order. In Go each takes a `context.Context` first and returns an " +
			"`error` last; in TypeScript each is `async` (returns a `Promise`) and its name is lower camelCase. " +
			"A port with methods also gets an in-memory `Fake<Name>` test double in the `<domain>test` package. " +
			"Changing the methods regenerates the port, its `Unimplemented<Name>` and its fake; adapters keep " +
			"compiling because they embed (Go) or extend (TypeScript) `Unimplemented<Name>`.",
		Optional: true,
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"name": schema.StringAttribute{
					MarkdownDescription: "The method name, an exported identifier such as `FindByID`.",
					Required:            true,
				},
				"params": schema.ListNestedAttribute{
					MarkdownDescription: "The method's parameters, in order, after the Go `context.Context`.",
					Optional:            true,
					NestedObject: schema.NestedAttributeObject{
						Attributes: map[string]schema.Attribute{
							"name": schema.StringAttribute{
								MarkdownDescription: "The parameter name in lower `snake_case`; it is generated in lower camelCase.",
								Required:            true,
							},
							"type": schema.StringAttribute{
								MarkdownDescription: "The parameter type: " + typeSyntax,
								Required:            true,
							},
						},
					},
				},
				"returns": schema.StringAttribute{
					MarkdownDescription: "The result type, besides the Go `error`: " + typeSyntax + " Omit it for a method " +
						"that returns nothing else.",
					Optional: true,
				},
				"returns_optional": schema.BoolAttribute{
					MarkdownDescription: "Whether the result may be absent, such as a lookup that finds nothing: a pointer " +
						"(or a nil collection) in Go and `T | undefined` in TypeScript. Requires `returns`. Defaults to `false`.",
					Optional: true,
					Computed: true,
					Default:  booldefault.StaticBool(false),
				},
			},
		},
	}
}

// hasMethods reports whether list holds at least one method. Unknown counts as none.
func hasMethods(list types.List) bool {
	return !list.IsNull() && !list.IsUnknown() && len(list.Elements()) > 0
}

// parseMethods converts the configured methods to the IR and validates them. Unknown methods yield
// no methods and no error, so validation waits for apply.
func parseMethods(ctx context.Context, list types.List) (methods []ir.Method, diags diag.Diagnostics) {
	if list.IsNull() || !fullyKnown(ctx, list) {
		return nil, nil
	}
	var models []methodModel
	diags.Append(list.ElementsAs(ctx, &models, false)...)
	if diags.HasError() {
		return nil, diags
	}
	for i, m := range models {
		at := methodsPath.AtListIndex(i)
		method := ir.Method{Name: m.Name.ValueString(), ReturnsOptional: m.ReturnsOptional.ValueBool()}
		if !m.Params.IsNull() {
			var params []paramModel
			diags.Append(m.Params.ElementsAs(ctx, &params, false)...)
			if diags.HasError() {
				return nil, diags
			}
			for j, p := range params {
				ft, err := ir.ParseFieldType(p.Type.ValueString())
				if err != nil {
					diags.AddAttributeError(at.AtName("params").AtListIndex(j).AtName("type"), "Invalid Parameter Type", err.Error())
					continue
				}
				method.Params = append(method.Params, ir.Param{Name: p.Name.ValueString(), Type: ft})
			}
		}
		if !m.Returns.IsNull() {
			ft, err := ir.ParseFieldType(m.Returns.ValueString())
			if err != nil {
				diags.AddAttributeError(at.AtName("returns"), "Invalid Result Type", err.Error())
				continue
			}
			method.Returns = &ft
		} else if method.ReturnsOptional {
			diags.AddAttributeError(at.AtName("returns_optional"), "Invalid Port Method",
				"returns_optional requires returns: a method without a result has nothing to leave absent")
			continue
		}
		methods = append(methods, method)
	}
	if diags.HasError() {
		return nil, diags
	}
	if err := ir.ValidateMethods(methods); err != nil {
		diags.AddAttributeError(methodsPath, "Invalid Port Methods", err.Error())
		return nil, diags
	}
	return methods, diags
}

// ValidateConfig checks the methods at plan time once they are known.
func (r *portResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var methods types.List
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, methodsPath, &methods)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, diags := parseMethods(ctx, methods)
	resp.Diagnostics.Append(diags...)
}

// fullyKnown reports whether v and everything inside it is known.
func fullyKnown(ctx context.Context, v attr.Value) bool {
	tv, err := v.ToTerraformValue(ctx)
	return err == nil && tv.IsFullyKnown()
}
