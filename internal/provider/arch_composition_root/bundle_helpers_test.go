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
// unless the entry is lambda_http.
func getBundleValue(name string, entry []string) tftypes.Value {
	return getInstallBundleValue(name, entry, "")
}

// getInstallBundleValue is getBundleValue with the packages the command installs next to the
// bundle, such as "a@1.0.0 b@2.0.0", or "" for none.
func getInstallBundleValue(name string, entry []string, packages string) tftypes.Value {
	if entry == nil || (entry[0] != "lambda_http" && entry[0] != "lambda_s3_event") {
		return tftypes.NewValue(getBundleType(), nil)
	}
	command := "npx --no esbuild app/" + name + ".ts --bundle --platform=node " +
		"--target=node24 --format=esm --main-fields=module,main --outfile=dist/" + name + "/index.mjs"
	if packages != "" {
		command += " && npm install --prefix dist/" + name + " --no-save --no-package-lock --omit=dev " +
			"--os=linux --cpu=arm64 --libc=glibc " + packages
	}
	return tftypes.NewValue(getBundleType(), map[string]tftypes.Value{
		"entry_point": tftypes.NewValue(tftypes.String, "app/"+name+".ts"),
		"out_file":    tftypes.NewValue(tftypes.String, "dist/"+name+"/index.mjs"),
		"handler":     tftypes.NewValue(tftypes.String, "index.handler"),
		"command":     tftypes.NewValue(tftypes.String, command),
	})
}
