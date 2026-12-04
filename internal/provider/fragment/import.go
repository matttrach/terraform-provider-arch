// Copyright matttrach 2026

package fragment

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/matttrach/terraform-provider-arch/internal/provider/names"
)

// SchemaVersion is the schema version of every resource that owns fragments.
// Version 1 added `fragments[*].sha256` and `drift`.
const SchemaVersion = 1

// Derive maps the parts of an import ID (the path segments of the primary fragment's file,
// the last being the file name, and its symbol) to the attributes that identify the resource,
// and to the ID of the primary fragment those attributes produce. ok is false when the parts
// cannot name a resource of this type.
type Derive func(parts []string, symbol string) (attrs map[string]string, primary string, ok bool)

// ImportState imports a resource by the ID of its primary fragment, `<relpath>#<Symbol>`, the
// same value as its `id`. The ID is accepted only if derive produces it back from the attributes it
// derives, so it must name the file the provider would generate for the symbol in the configured
// language. format describes the expected ID in the error otherwise. The other attributes are left
// null: Read adopts the code's current digests, and the first apply after the import fills them
// in from the configuration.
func ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse, format string, derive Derive) {
	id := slashes(req.ID)
	relpath, symbol, found := strings.Cut(id, "#")
	if found && names.IsExportedIdentifier(symbol) {
		attrs, primary, ok := derive(strings.Split(relpath, "/"), symbol)
		if ok && slashes(primary) == id {
			for attr, value := range attrs {
				resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(attr), value)...)
			}
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), primary)...)
			return
		}
	}
	resp.Diagnostics.AddError(
		"Unexpected Import Identifier",
		fmt.Sprintf("Expected the ID of the resource's primary fragment, %s, for the configured language; got %q.", format, req.ID),
	)
}

// slashes normalizes an ID's path separators, so IDs from Windows state import anywhere.
func slashes(id string) string {
	return strings.ReplaceAll(id, `\`, "/")
}

// UpgradeState returns the state upgraders of resource r. Version 0 (0.1.0) state lacks
// attributes that version 1 added; they are read as null and filled in by the next refresh.
func UpgradeState(ctx context.Context, r resource.Resource) map[int64]resource.StateUpgrader {
	var s resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &s)
	typ := s.Schema.Type().TerraformType(ctx)
	return map[int64]resource.StateUpgrader{
		0: {
			StateUpgrader: func(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
				if req.RawState == nil {
					resp.Diagnostics.AddError("State Upgrade Error", "the prior state is missing")
					return
				}
				raw, err := req.RawState.Unmarshal(typ)
				if err != nil {
					resp.Diagnostics.AddError("State Upgrade Error", fmt.Sprintf("reading version 0 state: %s", err))
					return
				}
				resp.State.Raw = raw
			},
		},
	}
}
