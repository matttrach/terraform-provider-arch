// Copyright (c) HashiCorp, Inc.

// Package fragment holds the `id` and `fragments` attributes shared by every
// resource that owns parts of files in the target repository. A fragment is a
// top-level symbol in a file; the symbol is its identity and its line numbers
// are computed data that Read refreshes.
package fragment

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
)

// Ref names a fragment a resource owns: a symbol in a file, relative to the target root.
type Ref struct {
	Path   string
	Symbol string
}

// ID is the stable `<relpath>#<Symbol>` identity of the fragment.
func (r Ref) ID() string {
	return r.Path + "#" + r.Symbol
}

// Model is one element of the `fragments` attribute.
type Model struct {
	Path      types.String `tfsdk:"path"`
	Symbol    types.String `tfsdk:"symbol"`
	StartLine types.Int64  `tfsdk:"start_line"`
	EndLine   types.Int64  `tfsdk:"end_line"`
}

// ObjectType is the element type of the `fragments` list.
var ObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"path":       types.StringType,
	"symbol":     types.StringType,
	"start_line": types.Int64Type,
	"end_line":   types.Int64Type,
}}

// IDAttribute is the computed `id`, naming the resource's primary fragment.
func IDAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: "The primary fragment this resource owns, as `<relpath>#<Symbol>`. Stable while the symbol exists.",
		Computed:            true,
		PlanModifiers: []planmodifier.String{
			stringplanmodifier.UseStateForUnknown(),
		},
	}
}

// ListAttribute is the computed `fragments` list.
func ListAttribute() schema.ListNestedAttribute {
	return schema.ListNestedAttribute{
		MarkdownDescription: "Every fragment of the target this resource owns. Line numbers are refreshed on read.",
		Computed:            true,
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"path": schema.StringAttribute{
					MarkdownDescription: "The file, relative to the target root.",
					Computed:            true,
				},
				"symbol": schema.StringAttribute{
					MarkdownDescription: "The top-level symbol that identifies the fragment.",
					Computed:            true,
				},
				"start_line": schema.Int64Attribute{
					MarkdownDescription: "The first line of the fragment (1-based, inclusive).",
					Computed:            true,
				},
				"end_line": schema.Int64Attribute{
					MarkdownDescription: "The last line of the fragment (1-based, inclusive).",
					Computed:            true,
				},
			},
		},
	}
}

// Locate finds each ref under root and returns the fragments as a list value.
// found is false when any ref is missing; the caller should then drop the resource from state.
func Locate(ctx context.Context, client code_client.CodeClient, root string, refs []Ref) (list types.List, found bool, diags diag.Diagnostics) {
	models := make([]Model, 0, len(refs))
	for _, ref := range refs {
		start, end, err := client.Locate(filepath.Join(root, ref.Path), ref.Symbol)
		if errors.Is(err, code_client.ErrSymbolNotFound) {
			return types.ListNull(ObjectType), false, diags
		}
		if err != nil {
			diags.AddError("Fragment Locate Error", fmt.Sprintf("%s: %s", ref.ID(), err))
			return types.ListNull(ObjectType), false, diags
		}
		models = append(models, Model{
			Path:      types.StringValue(ref.Path),
			Symbol:    types.StringValue(ref.Symbol),
			StartLine: types.Int64Value(int64(start)),
			EndLine:   types.Int64Value(int64(end)),
		})
	}
	list, d := types.ListValueFrom(ctx, ObjectType, models)
	diags.Append(d...)
	return list, !diags.HasError(), diags
}

// Remove deletes each ref under root. Missing fragments are skipped.
func Remove(client code_client.CodeClient, root string, refs []Ref) error {
	for _, ref := range refs {
		if err := client.Remove(filepath.Join(root, ref.Path), ref.Symbol); err != nil {
			return fmt.Errorf("%s: %w", ref.ID(), err)
		}
	}
	return nil
}
