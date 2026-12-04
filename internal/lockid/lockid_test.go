// Copyright matttrach 2026

package lockid

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// sum is the expected lock ID of a hand-written canonical form.
func sum(canonical string) string {
	h := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(h[:])
}

func int64Ptr(v int64) *int64 { return &v }

// baseSpec returns a fresh, fully populated spec, so each case can mutate its own copy.
func baseSpec() Spec {
	return Spec{
		Domain:  "refunds",
		UseCase: "IssueRefund",
		SecurityPolicy: SecurityPolicy{
			Authentication: "jwt",
			RequiredRoles:  []string{"refund_agent"},
			TenantScoped:   true,
			AuditLog:       true,
		},
		Contract: Contract{
			Inputs: map[string]Input{
				"payment_id": {Type: "uuid", Required: true, MaxLen: int64Ptr(36)},
			},
			Outputs: map[string]Output{
				"status": {Type: "string"},
			},
		},
		Scenarios: []ir.Scenario{{
			ID:    "happy",
			Given: map[string]string{"payment": "settled"},
			When:  map[string]string{"action": "refund"},
			Then:  map[string]string{"status": "refunded"},
		}},
	}
}

func TestSpecLockID(t *testing.T) {
	t.Run("Pins the canonical form", func(t *testing.T) {
		want := sum(`{"domain":"refunds","use_case":"IssueRefund",` +
			`"security_policy":{"authentication":"jwt","required_roles":["refund_agent"],"tenant_scoped":true,"rate_limit_rps":null,"audit_log":true},` +
			`"contract":{"inputs":{"payment_id":{"type":"uuid","required":true,"sensitive":false,"max_len":36}},"outputs":{"status":{"type":"string"}}},` +
			`"scenarios":[{"id":"happy","given":{"payment":"settled"},"when":{"action":"refund"},"then":{"status":"refunded"}}]}`)
		if got := SpecLockID(baseSpec()); got != want {
			t.Errorf("Spec() = %s; want %s", got, want)
		}
	})

	t.Run("Pins the canonical form of sorted security policy rules", func(t *testing.T) {
		want := sum(`{"domain":"refunds","use_case":"IssueRefund",` +
			`"security_policy":{"authentication":"jwt","required_roles":["refund_agent"],"tenant_scoped":true,"rate_limit_rps":null,"audit_log":true,` +
			`"rules":["audit_log","tenant_scoped"]},` +
			`"contract":{"inputs":{"payment_id":{"type":"uuid","required":true,"sensitive":false,"max_len":36}},"outputs":{"status":{"type":"string"}}},` +
			`"scenarios":[{"id":"happy","given":{"payment":"settled"},"when":{"action":"refund"},"then":{"status":"refunded"}}]}`)
		spec := baseSpec()
		spec.SecurityPolicy.Rules = []string{"tenant_scoped", "audit_log"}
		if got := SpecLockID(spec); got != want {
			t.Errorf("Spec() = %s; want %s", got, want)
		}
	})

	t.Run("Pins the canonical form of invariants", func(t *testing.T) {
		want := sum(`{"domain":"refunds","use_case":"IssueRefund",` +
			`"security_policy":{"authentication":"jwt","required_roles":["refund_agent"],"tenant_scoped":true,"rate_limit_rps":null,"audit_log":true},` +
			`"contract":{"inputs":{"payment_id":{"type":"uuid","required":true,"sensitive":false,"max_len":36}},"outputs":{"status":{"type":"string"}}},` +
			`"scenarios":[{"id":"happy","given":{"payment":"settled"},"when":{"action":"refund"},"then":{"status":"refunded"}}],` +
			`"invariants":{"id_set":"payment_id != \"\"","id_short":"size(payment_id) \u003c= 36"}}`)
		spec := baseSpec()
		spec.Invariants = map[string]string{"id_short": "size(payment_id) <= 36", "id_set": `payment_id != ""`}
		if got := SpecLockID(spec); got != want {
			t.Errorf("Spec() = %s; want %s", got, want)
		}
	})

	t.Run("Every part of the spec changes the lock ID", func(t *testing.T) {
		base := SpecLockID(baseSpec())
		testCases := []struct {
			name   string
			mutate func(s *Spec)
		}{
			{"domain", func(s *Spec) { s.Domain = "payments" }},
			{"use case", func(s *Spec) { s.UseCase = "VoidRefund" }},
			{"authentication", func(s *Spec) { s.SecurityPolicy.Authentication = "mtls" }},
			{"an added role", func(s *Spec) { s.SecurityPolicy.RequiredRoles = append(s.SecurityPolicy.RequiredRoles, "admin") }},
			{"no roles", func(s *Spec) { s.SecurityPolicy.RequiredRoles = nil }},
			{"tenant scoping", func(s *Spec) { s.SecurityPolicy.TenantScoped = false }},
			{"a rate limit", func(s *Spec) { s.SecurityPolicy.RateLimitRPS = int64Ptr(10) }},
			{"a rate limit of zero", func(s *Spec) { s.SecurityPolicy.RateLimitRPS = int64Ptr(0) }},
			{"audit logging", func(s *Spec) { s.SecurityPolicy.AuditLog = false }},
			{"a security policy rule", func(s *Spec) { s.SecurityPolicy.Rules = []string{"audit_log"} }},
			{"an invariant", func(s *Spec) { s.Invariants = map[string]string{"id_set": `payment_id != ""`} }},
			{"an input type", func(s *Spec) {
				s.Contract.Inputs["payment_id"] = Input{Type: "string", Required: true, MaxLen: int64Ptr(36)}
			}},
			{"an optional input", func(s *Spec) { s.Contract.Inputs["payment_id"] = Input{Type: "uuid", MaxLen: int64Ptr(36)} }},
			{"a sensitive input", func(s *Spec) {
				s.Contract.Inputs["payment_id"] = Input{Type: "uuid", Required: true, Sensitive: true, MaxLen: int64Ptr(36)}
			}},
			{"an input without max_len", func(s *Spec) { s.Contract.Inputs["payment_id"] = Input{Type: "uuid", Required: true} }},
			{"an added input", func(s *Spec) { s.Contract.Inputs["reason"] = Input{Type: "string"} }},
			{"an output type", func(s *Spec) { s.Contract.Outputs["status"] = Output{Type: "enum"} }},
			{"an added output", func(s *Spec) { s.Contract.Outputs["refund_id"] = Output{Type: "uuid"} }},
			{"a scenario id", func(s *Spec) { s.Scenarios[0].ID = "sad" }},
			{"a scenario given", func(s *Spec) { s.Scenarios[0].Given["payment"] = "pending" }},
			{"a scenario when", func(s *Spec) { s.Scenarios[0].When["action"] = "void" }},
			{"a scenario then", func(s *Spec) { s.Scenarios[0].Then["status"] = "rejected" }},
			{"no scenarios", func(s *Spec) { s.Scenarios = nil }},
			{"scenario order", func(s *Spec) {
				s.Scenarios = append(s.Scenarios, ir.Scenario{ID: "second", When: map[string]string{"a": "b"}, Then: map[string]string{"c": "d"}})
				s.Scenarios[0], s.Scenarios[1] = s.Scenarios[1], s.Scenarios[0]
			}},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				spec := baseSpec()
				tc.mutate(&spec)
				if got := SpecLockID(spec); got == base {
					t.Errorf("expected changing %s to change the lock ID %s", tc.name, base)
				}
			})
		}
	})

	t.Run("Equivalent specs share a lock ID", func(t *testing.T) {
		testCases := []struct {
			name string
			a, b func(s *Spec)
		}{
			{
				"unset and empty roles",
				func(s *Spec) { s.SecurityPolicy.RequiredRoles = nil },
				func(s *Spec) { s.SecurityPolicy.RequiredRoles = []string{} },
			},
			{
				"role order",
				func(s *Spec) { s.SecurityPolicy.RequiredRoles = []string{"admin", "refund_agent"} },
				func(s *Spec) { s.SecurityPolicy.RequiredRoles = []string{"refund_agent", "admin"} },
			},
			{
				"unset and empty rules",
				func(s *Spec) { s.SecurityPolicy.Rules = nil },
				func(s *Spec) { s.SecurityPolicy.Rules = []string{} },
			},
			{
				"rule order",
				func(s *Spec) { s.SecurityPolicy.Rules = []string{"audit_log", "tenant_scoped"} },
				func(s *Spec) { s.SecurityPolicy.Rules = []string{"tenant_scoped", "audit_log"} },
			},
			{
				"unset and empty invariants",
				func(s *Spec) { s.Invariants = nil },
				func(s *Spec) { s.Invariants = map[string]string{} },
			},
			{
				"unset and empty given",
				func(s *Spec) { s.Scenarios[0].Given = nil },
				func(s *Spec) { s.Scenarios[0].Given = map[string]string{} },
			},
			{
				"unset and empty scenarios",
				func(s *Spec) { s.Scenarios = nil },
				func(s *Spec) { s.Scenarios = []ir.Scenario{} },
			},
			{
				"unset and empty inputs and outputs",
				func(s *Spec) { s.Contract = Contract{} },
				func(s *Spec) { s.Contract = Contract{Inputs: map[string]Input{}, Outputs: map[string]Output{}} },
			},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				a, b := baseSpec(), baseSpec()
				tc.a(&a)
				tc.b(&b)
				if SpecLockID(a) != SpecLockID(b) {
					t.Errorf("expected %s to share a lock ID", tc.name)
				}
			})
		}
	})

	t.Run("Does not modify its input", func(t *testing.T) {
		spec := baseSpec()
		spec.SecurityPolicy.RequiredRoles = []string{"b", "a"}
		spec.SecurityPolicy.Rules = []string{"tenant_scoped", "audit_log"}
		SpecLockID(spec)
		if spec.SecurityPolicy.RequiredRoles[0] != "b" {
			t.Errorf("expected Spec to leave the roles unsorted, got %v", spec.SecurityPolicy.RequiredRoles)
		}
		if spec.SecurityPolicy.Rules[0] != "tenant_scoped" {
			t.Errorf("expected Spec to leave the rules unsorted, got %v", spec.SecurityPolicy.Rules)
		}
	})
}

func TestEdgeLockID(t *testing.T) {
	unsettled := []ir.Scenario{{
		ID:    "unsettled",
		Given: map[string]string{"payment": "pending"},
		When:  map[string]string{"action": "refund"},
		Then:  map[string]string{"error": "not_settled"},
	}}

	t.Run("Pins the canonical form", func(t *testing.T) {
		want := sum(`{"spec_lock_id":"abc",` +
			`"scenarios":[{"id":"unsettled","given":{"payment":"pending"},"when":{"action":"refund"},"then":{"error":"not_settled"}}]}`)
		if got := EdgeLockID("abc", unsettled); got != want {
			t.Errorf("EdgeLockID() = %s; want %s", got, want)
		}
	})

	t.Run("The spec lock ID and the scenarios change the lock ID", func(t *testing.T) {
		base := EdgeLockID("abc", unsettled)
		changed := []struct {
			name string
			got  string
		}{
			{"spec lock ID", EdgeLockID("abd", unsettled)},
			{"no scenarios", EdgeLockID("abc", nil)},
			{"a scenario then", EdgeLockID("abc", []ir.Scenario{{
				ID:    "unsettled",
				Given: map[string]string{"payment": "pending"},
				When:  map[string]string{"action": "refund"},
				Then:  map[string]string{"error": "pending"},
			}})},
		}
		for _, tc := range changed {
			if tc.got == base {
				t.Errorf("expected changing the %s to change the edge lock ID %s", tc.name, base)
			}
		}
	})

	t.Run("Unset and empty scenarios share a lock ID", func(t *testing.T) {
		if EdgeLockID("abc", nil) != EdgeLockID("abc", []ir.Scenario{}) {
			t.Errorf("expected unset and empty scenarios to share an edge lock ID")
		}
	})
}
