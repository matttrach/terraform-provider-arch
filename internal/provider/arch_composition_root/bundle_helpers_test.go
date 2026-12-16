// Copyright matttrach 2026

package arch_composition_root

import (
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func getBundleType() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"entry_point": tftypes.String,
		"out_file":    tftypes.String,
		"handler":     tftypes.String,
		"command":     tftypes.String,
	}}
}

// getBundleValue is the bundle of the composition root name with entry {kind, use_case}: null
// without an entry.
func getBundleValue(name string, entry []string) tftypes.Value {
	return getInstallBundleValue(name, entry, "")
}

// getInstallBundleValue is getBundleValue with the packages the command installs next to the
// bundle, such as "a@1.0.0 b@2.0.0", or "" for none. A cli bundle installs none and has no
// handler, and a browser bundle is for browsers.
func getInstallBundleValue(name string, entry []string, packages string) tftypes.Value {
	if entry == nil {
		return tftypes.NewValue(getBundleType(), nil)
	}
	if entry[0] == "browser" {
		return tftypes.NewValue(getBundleType(), map[string]tftypes.Value{
			"entry_point": tftypes.NewValue(tftypes.String, "app/"+name+".ts"),
			"out_file":    tftypes.NewValue(tftypes.String, "dist/"+name+"/"+name+".mjs"),
			"handler":     tftypes.NewValue(tftypes.String, nil),
			"command": tftypes.NewValue(tftypes.String, "npx --no esbuild app/"+name+".ts --bundle --platform=browser "+
				"--format=esm --target=es2022 --outfile=dist/"+name+"/"+name+".mjs"),
		})
	}
	command := "npx --no esbuild app/" + name + ".ts --bundle --platform=node " +
		"--target=node24 --format=esm --main-fields=module,main --outfile=dist/" + name + "/index.mjs"
	handler := tftypes.NewValue(tftypes.String, "index.handler")
	if entry[0] == "cli" {
		handler = tftypes.NewValue(tftypes.String, nil)
	} else if packages != "" {
		command += " && npm install --prefix dist/" + name + " --no-save --no-package-lock --omit=dev " +
			"--os=linux --cpu=arm64 --libc=glibc " + packages
	}
	return tftypes.NewValue(getBundleType(), map[string]tftypes.Value{
		"entry_point": tftypes.NewValue(tftypes.String, "app/"+name+".ts"),
		"out_file":    tftypes.NewValue(tftypes.String, "dist/"+name+"/index.mjs"),
		"handler":     handler,
		"command":     tftypes.NewValue(tftypes.String, command),
	})
}
