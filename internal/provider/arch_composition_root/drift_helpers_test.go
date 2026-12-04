// Copyright matttrach 2026

package arch_composition_root

import (
	"path/filepath"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	cc "github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
)

// fragmentDigest is the sha256 of a fragment: f["sha256"] when set, otherwise the digest the
// memory code client reports for an untampered fragment under defaultTarget.
func fragmentDigest(f map[string]string) string {
	if digest, ok := f["sha256"]; ok {
		return digest
	}
	key := cc.Key(filepath.Join(defaultTarget, f["path"]), f["symbol"])
	return cc.Digest([]byte(key), 1, 1)
}

// driftValue is the drift that goes with fragments: unknown in a plan where the fragments are
// unknown, and empty otherwise.
func driftValue(fragments tftypes.Value, plan bool) tftypes.Value {
	listType := tftypes.List{ElementType: tftypes.String}
	if plan && !fragments.IsKnown() {
		return tftypes.NewValue(listType, tftypes.UnknownValue)
	}
	return tftypes.NewValue(listType, []tftypes.Value{})
}
