// Copyright matttrach 2026

package arch_adapter

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/kinds"
)

var (
	kindPath   = path.Root("kind")
	configPath = path.Root("config")
)

// ValidateConfig checks the kind and its config at plan time, once they are known.
func (r *adapterResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var kind types.String
	var config types.Map
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, kindPath, &kind)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, configPath, &config)...)
	if resp.Diagnostics.HasError() || kind.IsUnknown() {
		return
	}
	if kind.IsNull() {
		if !config.IsNull() && !config.IsUnknown() {
			resp.Diagnostics.AddAttributeError(configPath, "Invalid Adapter Config", "config sets the settings of the adapter's kind, so it requires kind")
		}
		return
	}
	k, ok := kinds.Get(kind.ValueString())
	if !ok {
		resp.Diagnostics.AddAttributeError(kindPath, "Invalid Adapter Kind",
			fmt.Sprintf("kind %q is not one of: %s", kind.ValueString(), strings.Join(kinds.Names(), ", ")))
		return
	}
	if config.IsUnknown() {
		return
	}
	for _, v := range config.Elements() {
		if v.IsUnknown() {
			return
		}
	}
	if err := k.Validate(knownStrings(config)); err != nil {
		resp.Diagnostics.AddAttributeError(configPath, "Invalid Adapter Config", err.Error())
	}
}

// knownStrings returns the known, non-null entries of a map of strings.
func knownStrings(m types.Map) map[string]string {
	if m.IsNull() || m.IsUnknown() {
		return nil
	}
	values := map[string]string{}
	for key, v := range m.Elements() {
		if s, ok := v.(types.String); ok && !s.IsNull() && !s.IsUnknown() {
			values[key] = s.ValueString()
		}
	}
	return values
}

// environment is the adapter's environment variables, by the kind's key. It is unknown until the
// kind and the name are known, and null without a kind (or with one that doesn't exist, which
// ValidateConfig rejects).
func environment(data adapterResourceModel) types.Map {
	if data.Kind.IsUnknown() || data.Name.IsUnknown() {
		return types.MapUnknown(types.StringType)
	}
	k, ok := kinds.Get(data.Kind.ValueString())
	if data.Kind.IsNull() || !ok {
		return types.MapNull(types.StringType)
	}
	values := map[string]attr.Value{}
	for key, name := range k.Environment(data.Name.ValueString()) {
		values[key] = types.StringValue(name)
	}
	return types.MapValueMust(types.StringType, values)
}

// dependencies is the npm packages the adapter loads at run time, by name, with their versions. Like
// the environment, it is unknown until the kind is known and null without a kind.
func dependencies(data adapterResourceModel) types.Map {
	if data.Kind.IsUnknown() {
		return types.MapUnknown(types.StringType)
	}
	k, ok := kinds.Get(data.Kind.ValueString())
	if data.Kind.IsNull() || !ok {
		return types.MapNull(types.StringType)
	}
	values := map[string]attr.Value{}
	for name, version := range k.Dependencies {
		values[name] = types.StringValue(version)
	}
	return types.MapValueMust(types.StringType, values)
}

func kindLanguageError(language string) string {
	return fmt.Sprintf("kind is only supported for TypeScript targets, and the provider's language is %q. Set language = \"typescript\" in the provider block, or remove kind.", language)
}

// kindDescription documents the kind attribute and every kind.
func kindDescription() string {
	var b strings.Builder
	b.WriteString("Generates a working adapter of this kind, with a spec (`adapters/<Name>.spec.ts`) that tests it " +
		"offline, instead of a class that only extends `Unimplemented<Port>`. TypeScript only, and the target needs " +
		"Node's types (`install = true` on `arch_project`). The adapter overrides each of the kind's methods, so the " +
		"port must declare all of them, with the same signature (otherwise staging fails with TS2416 or TS4113); its " +
		"other methods still reject as not implemented. The kinds are:\n")
	for _, name := range kinds.Names() {
		k, _ := kinds.Get(name)
		fmt.Fprintf(&b, "  - `%s`: %s Methods: %s.", name, k.Description, methodList(k.Methods))
		if len(k.Settings) > 0 {
			var settings []string
			for _, s := range k.Settings {
				setting := fmt.Sprintf("`%s` (%s", s.Name, strings.TrimSuffix(s.Description, "."))
				if s.Default != "" {
					setting += fmt.Sprintf("; default `%s`", s.Default)
				}
				settings = append(settings, setting+")")
			}
			fmt.Fprintf(&b, " Settings: %s.", strings.Join(settings, ", "))
		}
		if len(k.Env) > 0 {
			var env []string
			for _, e := range k.Env {
				env = append(env, fmt.Sprintf("`%s` (%s)", e.Key, strings.TrimSuffix(e.Description, ".")))
			}
			fmt.Fprintf(&b, " Environment: %s.", strings.Join(env, ", "))
		}
		if len(k.Dependencies) > 0 {
			var deps []string
			for _, name := range slices.Sorted(maps.Keys(k.Dependencies)) {
				deps = append(deps, fmt.Sprintf("`%s` %s", name, k.Dependencies[name]))
			}
			fmt.Fprintf(&b, " Dependencies: %s.", strings.Join(deps, ", "))
		}
		if k.Browser {
			b.WriteString(" Runs in browsers, so a `browser` entry of `arch_composition_root` can use it.")
		}
		b.WriteString("\n")
	}
	return b.String()
}

// methodList renders methods as the port declares them, such as `Get(path string) -> optional string`.
func methodList(methods []ir.Method) string {
	var list []string
	for _, m := range methods {
		var params []string
		for _, p := range m.Params {
			params = append(params, p.Name+" "+p.Type.String())
		}
		sig := fmt.Sprintf("`%s(%s)", m.Name, strings.Join(params, ", "))
		if m.Returns != nil {
			ret := m.Returns.String()
			if m.ReturnsOptional {
				ret = "optional " + ret
			}
			sig += " -> " + ret
		}
		list = append(list, sig+"`")
	}
	return strings.Join(list, ", ")
}
