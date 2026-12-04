// Copyright matttrach 2026

// Package fragment holds the `id`, `fragments` and `drift` attributes shared by every
// resource that owns parts of files in the target repository. A fragment is a
// top-level symbol in a file; the symbol is its identity and its line numbers
// are computed data that Read refreshes. Each fragment also records the SHA-256 of
// its lines as generated, so Read can tell when it was edited outside Terraform.
package fragment

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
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
	Sha256    types.String `tfsdk:"sha256"`
}

func (m Model) id() string {
	return Ref{Path: m.Path.ValueString(), Symbol: m.Symbol.ValueString()}.ID()
}

// ObjectType is the element type of the `fragments` list.
var ObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"path":       types.StringType,
	"symbol":     types.StringType,
	"start_line": types.Int64Type,
	"end_line":   types.Int64Type,
	"sha256":     types.StringType,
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
				"sha256": schema.StringAttribute{
					MarkdownDescription: "The hex SHA-256 of the fragment's lines as generated (carriage returns removed). " +
						"Read compares it with the file to detect edits made outside Terraform.",
					Computed: true,
				},
			},
		},
	}
}

// DriftAttribute is the computed `drift` list: the IDs of the fragments that were edited
// outside Terraform since the last apply. A non-empty list makes the next plan regenerate them.
func DriftAttribute() schema.ListAttribute {
	return schema.ListAttribute{
		MarkdownDescription: "The fragments (as `<relpath>#<Symbol>`) whose code no longer matches what was generated, " +
			"because it was edited outside Terraform. When it is not empty, the next plan updates the resource " +
			"and apply regenerates them.",
		ElementType: types.StringType,
		Computed:    true,
		PlanModifiers: []planmodifier.List{
			listplanmodifier.UseStateForUnknown(),
		},
	}
}

// NoDrift is the `drift` value of a resource whose fragments match what was generated.
func NoDrift() types.List {
	return types.ListValueMust(types.StringType, []attr.Value{})
}

// Locate finds each ref under root and returns the fragments, with their digests, as a list value.
// found is false when any ref is missing; the caller should then drop the resource from state.
func Locate(ctx context.Context, client code_client.CodeClient, root string, refs []Ref) (list types.List, found bool, diags diag.Diagnostics) {
	models, found, diags := inspect(client, root, refs)
	if !found {
		return types.ListNull(ObjectType), false, diags
	}
	list, d := types.ListValueFrom(ctx, ObjectType, models)
	diags.Append(d...)
	return list, !diags.HasError(), diags
}

// Refresh is Locate for Read: it compares each fragment's digest with the one recorded in
// prior (the `fragments` in state). A fragment that changed keeps its recorded digest and its ID
// is listed in drift, so the drift persists until apply regenerates it. A fragment with no
// recorded digest (state written before digests existed, or an import) records the current one.
func Refresh(ctx context.Context, client code_client.CodeClient, root string, refs []Ref, prior types.List) (list types.List, drift types.List, found bool, diags diag.Diagnostics) {
	models, found, diags := inspect(client, root, refs)
	if !found {
		return types.ListNull(ObjectType), NoDrift(), false, diags
	}

	recorded := map[string]string{}
	if !prior.IsNull() && !prior.IsUnknown() {
		var priorModels []Model
		diags.Append(prior.ElementsAs(ctx, &priorModels, false)...)
		for _, m := range priorModels {
			if !m.Sha256.IsNull() && !m.Sha256.IsUnknown() && m.Sha256.ValueString() != "" {
				recorded[m.id()] = m.Sha256.ValueString()
			}
		}
	}

	drifted := []string{}
	for i, m := range models {
		want, ok := recorded[m.id()]
		if ok && want != m.Sha256.ValueString() {
			models[i].Sha256 = types.StringValue(want)
			drifted = append(drifted, m.id())
		}
	}

	list, d := types.ListValueFrom(ctx, ObjectType, models)
	diags.Append(d...)
	drift, d = types.ListValueFrom(ctx, types.StringType, drifted)
	diags.Append(d...)
	return list, drift, !diags.HasError(), diags
}

// ModifyPlan turns drift recorded by Read into a planned update: the resource's `fragments`
// become unknown and its `drift` is planned empty, so apply regenerates the code. It also warns
// which fragments will be overwritten. Creates and destroys are left alone.
func ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var drift types.List
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("drift"), &drift)...)
	if resp.Diagnostics.HasError() || drift.IsNull() || drift.IsUnknown() || len(drift.Elements()) == 0 {
		return
	}
	var ids []string
	resp.Diagnostics.Append(drift.ElementsAs(ctx, &ids, false)...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("fragments"), types.ListUnknown(ObjectType))...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("drift"), NoDrift())...)
	resp.Diagnostics.AddWarning(
		"Generated Code Was Edited",
		fmt.Sprintf("These fragments no longer match the generated code: %s. Apply regenerates them, "+
			"overwriting the edits. Change the configuration instead of editing generated code.", strings.Join(ids, ", ")),
	)
}

// inspect finds each ref under root. found is false when any ref is missing.
func inspect(client code_client.CodeClient, root string, refs []Ref) ([]Model, bool, diag.Diagnostics) {
	var diags diag.Diagnostics
	models := make([]Model, 0, len(refs))
	for _, ref := range refs {
		start, end, digest, err := client.Inspect(filepath.Join(root, ref.Path), ref.Symbol)
		if errors.Is(err, code_client.ErrSymbolNotFound) {
			return nil, false, diags
		}
		if err != nil {
			diags.AddError("Fragment Locate Error", fmt.Sprintf("%s: %s", ref.ID(), err))
			return nil, false, diags
		}
		models = append(models, Model{
			Path:      types.StringValue(ref.Path),
			Symbol:    types.StringValue(ref.Symbol),
			StartLine: types.Int64Value(int64(start)),
			EndLine:   types.Int64Value(int64(end)),
			Sha256:    types.StringValue(digest),
		})
	}
	return models, true, diags
}

// Remove deletes each ref under root. Missing fragments are skipped.
func Remove(client code_client.CodeClient, root string, refs []Ref) error {
	for _, ref := range refs {
		file := filepath.Join(root, ref.Path)
		if err := client.Remove(file, ref.Symbol); err != nil {
			return fmt.Errorf("%s: %w", ref.ID(), err)
		}
		pruneEmptyDirs(root, filepath.Dir(file))
	}
	return nil
}

// pruneEmptyDirs removes dir and its parents, up to but not including root, while they are
// empty, so removing the last file of a domain doesn't leave its directories behind.
func pruneEmptyDirs(root string, dir string) {
	root = filepath.Clean(root)
	for dir = filepath.Clean(dir); dir != root && strings.HasPrefix(dir, root+string(filepath.Separator)); dir = filepath.Dir(dir) {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) > 0 {
			return
		}
		if err := os.Remove(dir); err != nil {
			return
		}
	}
}
