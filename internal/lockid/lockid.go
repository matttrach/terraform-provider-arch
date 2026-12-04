// Copyright matttrach 2026

// Package lockid computes the SHA-256 lock IDs that tie generated code to its behavior specification.
//
// A lock ID is the SHA-256 of a canonical JSON form of everything the specification declares, so
// changing any part of it changes the lock ID. Specs that mean the same thing share a lock ID: an
// unset list or map hashes like an empty one, and required roles and security policy rules are
// sorted because they are sets. Invariants are a map, whose keys JSON writes in sorted order.
// Scenario order is kept, because it decides the order of the generated tests.
package lockid

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// SecurityPolicy is the security policy of a behavior spec.
type SecurityPolicy struct {
	Authentication string
	RequiredRoles  []string
	TenantScoped   bool
	// RateLimitRPS is nil when no rate limit is set.
	RateLimitRPS *int64
	AuditLog     bool
	// Rules are CEL expressions the policy must satisfy.
	Rules []string
}

// Input is one input of a behavior spec contract.
type Input struct {
	Type      string
	Required  bool
	Sensitive bool
	// MaxLen is nil when the input has no length limit.
	MaxLen *int64
}

// Output is one output of a behavior spec contract.
type Output struct {
	Type string
}

// Contract is the input/output contract of a behavior spec.
type Contract struct {
	Inputs  map[string]Input
	Outputs map[string]Output
}

// Spec is everything a behavior spec declares.
type Spec struct {
	Domain         string
	UseCase        string
	SecurityPolicy SecurityPolicy
	Contract       Contract
	Scenarios      []ir.Scenario
	// Invariants maps each domain invariant's name to its CEL expression.
	Invariants map[string]string
}

// The canonical types fix the JSON field names and order that are hashed. Changing them changes
// every lock ID.
type canonicalSpec struct {
	Domain         string              `json:"domain"`
	UseCase        string              `json:"use_case"`
	SecurityPolicy canonicalPolicy     `json:"security_policy"`
	Contract       canonicalContract   `json:"contract"`
	Scenarios      []canonicalScenario `json:"scenarios"`
	// Invariants is omitted when empty, so specs without invariants keep the lock IDs they had
	// before invariants existed.
	Invariants map[string]string `json:"invariants,omitempty"`
}

type canonicalPolicy struct {
	Authentication string   `json:"authentication"`
	RequiredRoles  []string `json:"required_roles"`
	TenantScoped   bool     `json:"tenant_scoped"`
	RateLimitRPS   *int64   `json:"rate_limit_rps"`
	AuditLog       bool     `json:"audit_log"`
	// Rules is omitted when empty, so specs without rules keep the lock IDs they had before rules existed.
	Rules []string `json:"rules,omitempty"`
}

type canonicalContract struct {
	Inputs  map[string]canonicalInput  `json:"inputs"`
	Outputs map[string]canonicalOutput `json:"outputs"`
}

type canonicalInput struct {
	Type      string `json:"type"`
	Required  bool   `json:"required"`
	Sensitive bool   `json:"sensitive"`
	MaxLen    *int64 `json:"max_len"`
}

type canonicalOutput struct {
	Type string `json:"type"`
}

type canonicalScenario struct {
	ID    string            `json:"id"`
	Given map[string]string `json:"given"`
	When  map[string]string `json:"when"`
	Then  map[string]string `json:"then"`
}

type canonicalEdge struct {
	SpecLockID string              `json:"spec_lock_id"`
	Scenarios  []canonicalScenario `json:"scenarios"`
}

// SpecLockID returns the spec_lock_id of a behavior spec.
func SpecLockID(s Spec) string {
	roles := slices.Clone(s.SecurityPolicy.RequiredRoles)
	if roles == nil {
		roles = []string{}
	}
	slices.Sort(roles)
	// Every rule must hold, so their order means nothing.
	rules := slices.Clone(s.SecurityPolicy.Rules)
	slices.Sort(rules)

	// The conversions stop compiling if Input or Output gains a field the canonical form lacks.
	inputs := make(map[string]canonicalInput, len(s.Contract.Inputs))
	for name, in := range s.Contract.Inputs {
		inputs[name] = canonicalInput(in)
	}
	outputs := make(map[string]canonicalOutput, len(s.Contract.Outputs))
	for name, out := range s.Contract.Outputs {
		outputs[name] = canonicalOutput(out)
	}

	return hash(canonicalSpec{
		Domain:  s.Domain,
		UseCase: s.UseCase,
		SecurityPolicy: canonicalPolicy{
			Authentication: s.SecurityPolicy.Authentication,
			RequiredRoles:  roles,
			TenantScoped:   s.SecurityPolicy.TenantScoped,
			RateLimitRPS:   s.SecurityPolicy.RateLimitRPS,
			AuditLog:       s.SecurityPolicy.AuditLog,
			Rules:          rules,
		},
		Contract:   canonicalContract{Inputs: inputs, Outputs: outputs},
		Scenarios:  canonicalScenarios(s.Scenarios),
		Invariants: s.Invariants,
	})
}

// EdgeLockID returns the edge_lock_id of edge scenarios that extend the spec with the given lock ID.
func EdgeLockID(specLockID string, scenarios []ir.Scenario) string {
	return hash(canonicalEdge{SpecLockID: specLockID, Scenarios: canonicalScenarios(scenarios)})
}

// canonicalScenarios keeps the scenario order and turns unset maps into empty ones.
func canonicalScenarios(scenarios []ir.Scenario) []canonicalScenario {
	out := make([]canonicalScenario, 0, len(scenarios))
	for _, s := range scenarios {
		out = append(out, canonicalScenario{
			ID:    s.ID,
			Given: nonNil(s.Given),
			When:  nonNil(s.When),
			Then:  nonNil(s.Then),
		})
	}
	return out
}

func nonNil(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

// hash returns the hex SHA-256 of v's JSON. encoding/json writes map keys in sorted order, so the
// JSON is canonical.
func hash(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		// Unreachable: the canonical types hold only strings, bools, int64s, slices and string-keyed maps.
		panic(fmt.Sprintf("lockid: marshal canonical form: %v", err))
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
