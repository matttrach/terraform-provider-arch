// Copyright matttrach 2026

package arch_use_case

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

// compileScenarioCases compiles each scenario for the generated Execute, so its test can run it:
// the when keys must be contract inputs; the given keys name call steps, and say what their
// dependencies return; and the then keys are expect_success, expect_error or scalar outputs. It
// runs the check steps on the records the scenario gives, so a scenario whose record does not
// decode must expect the failure, and its test checks the message. It returns nothing without
// Execute or scenarios. invariants and cases are those compileInvariants returns.
func compileScenarioCases(ctx context.Context, contract types.Object, exec compiledExecute, invariants []ir.Invariant,
	cases []ir.InvariantCase, scenarios scenarioList, diags *diag.Diagnostics) []ir.ScenarioCase {
	if !exec.execute || len(scenarios.all) == 0 {
		return nil
	}
	inputTypes := contractInputTypes(ctx, contract, diags)
	env, err := validator.NewInvariantEnv(inputTypes)
	if err != nil {
		diags.AddError("Failed to create the CEL validator", err.Error())
		return nil
	}
	sc := scenarioCompiler{
		inputs:     inputTypes,
		steps:      map[string]ir.Step{},
		checks:     map[string]ir.Step{},
		order:      exec.steps,
		outputs:    map[string]ir.Output{},
		invariants: map[string]bool{},
		holds:      map[string]map[string]bool{},
		values:     env.Values,
		diags:      diags,
	}
	for _, s := range exec.steps {
		if s.Call != "" {
			sc.steps[s.Name] = s
		}
		if s.Check != nil {
			sc.checks[s.Name] = s
		}
	}
	for _, out := range exec.outputs {
		sc.outputs[out.Name] = out
	}
	for _, inv := range invariants {
		sc.invariants[inv.Name] = true
	}
	for _, c := range cases {
		sc.holds[c.Scenario] = c.Holds
	}

	out := make([]ir.ScenarioCase, 0, len(scenarios.all))
	for i, s := range scenarios.all {
		if c, ok := sc.compile(scenarios.path(i), s); ok {
			out = append(out, c)
		}
	}
	if diags.HasError() {
		return nil
	}
	return out
}

// scenarioCompiler holds what compileScenarioCases checks each scenario against.
type scenarioCompiler struct {
	inputs     map[string]string
	steps      map[string]ir.Step // the call steps, by name
	checks     map[string]ir.Step // the check steps, by name
	order      []ir.Step          // every step, in order
	outputs    map[string]ir.Output
	invariants map[string]bool
	holds      map[string]map[string]bool // whether each invariant holds, by scenario
	values     func(map[string]string) (map[string]any, error)
	diags      *diag.Diagnostics
}

// compile compiles one scenario, at the attribute path at.
func (sc scenarioCompiler) compile(at path.Path, s ir.Scenario) (ir.ScenarioCase, bool) {
	c := ir.ScenarioCase{Scenario: s.ID, Stubs: map[string]ir.Stub{}, Outputs: map[string]any{}}
	ok := true
	bad := func(p path.Path, format string, args ...any) {
		sc.diags.AddAttributeError(p, "Invalid Scenario", fmt.Sprintf("Scenario %q: ", s.ID)+fmt.Sprintf(format, args...))
		ok = false
	}

	for _, k := range slices.Sorted(maps.Keys(s.When)) {
		if _, found := sc.inputs[k]; !found {
			bad(at.AtName("when").AtMapKey(k), "%q is not a contract input: with steps, when holds the inputs Execute is called with", k)
		}
	}
	values, err := sc.values(s.When)
	if err != nil {
		bad(at.AtName("when"), "%s", err)
	}
	c.Values = values

	for _, k := range slices.Sorted(maps.Keys(s.Given)) {
		p := at.AtName("given").AtMapKey(k)
		step, found := sc.steps[k]
		if !found {
			bad(p, "%q is not a call step: with steps, given says what the dependency of a call step returns, by step name", k)
			continue
		}
		stub, err := parseStub(step, s.Given[k])
		if err != nil {
			bad(p, "%s", err)
			continue
		}
		c.Stubs[k] = stub
	}
	checks := sc.runChecks(s.ID, c.Values, c.Stubs)

	_, success := s.Then[ir.ThenExpectSuccess]
	_, failure := s.Then[ir.ThenExpectError]
	if success && failure {
		bad(at.AtName("then"), "set %s or %s, not both", ir.ThenExpectSuccess, ir.ThenExpectError)
	}
	for _, k := range slices.Sorted(maps.Keys(s.Then)) {
		p := at.AtName("then").AtMapKey(k)
		v := s.Then[k]
		switch k {
		case ir.ThenExpectSuccess:
			if v != "true" {
				bad(p, "%s must be \"true\"", ir.ThenExpectSuccess)
			}
		case ir.ThenExpectError:
			if err := sc.expectError(&c, s.ID, v, checks); err != nil {
				bad(p, "%s", err)
			}
		default:
			out, found := sc.outputs[k]
			if !found {
				bad(p, "%q is not %s, %s or a contract output", k, ir.ThenExpectSuccess, ir.ThenExpectError)
				continue
			}
			if failure {
				bad(p, "output %q can only be expected when Execute succeeds, but %s is set", k, ir.ThenExpectError)
				continue
			}
			t := ir.TypeOf(out.Type)
			if !t.Scalar() {
				bad(p, "output %q is a %s, which can't be compared to a value: only string, int, double and bool outputs can", k, t)
				continue
			}
			value, err := validator.ParseValue(t, v)
			if err != nil {
				bad(p, "output %s: %s", k, err)
				continue
			}
			c.Outputs[k] = value
		}
	}
	if checks.failed != "" && s.Then[ir.ThenExpectError] != checks.failed && s.Then[ir.ThenExpectError] != ir.FailInvalidInput {
		bad(at.AtName("then"), "%s, so Execute fails with %s: set %s = %q", checks.message, ir.FailInvalidInput, ir.ThenExpectError, checks.failed)
	}
	if !failure {
		for _, name := range slices.Sorted(maps.Keys(sc.holds[s.ID])) {
			if !sc.holds[s.ID][name] {
				bad(at.AtName("then"), "the invariant %s does not hold for the when values, so Execute fails with %s: set %s = %q",
					name, ir.FailInvalidInput, ir.ThenExpectError, name)
				break
			}
		}
	}
	return c, ok
}

// expectError sets the outcome expect_error = v says on c: a failure kind; an invariant name,
// which fails with invalid_input when it does not hold; a check step, which fails with
// invalid_input when its record does not decode; or a call step given an error, which Execute
// returns as is. When a check step is known to fail, the message is expected too.
func (sc scenarioCompiler) expectError(c *ir.ScenarioCase, scenario, v string, checks checkRun) error {
	switch {
	case slices.Contains(ir.FailureKinds, v):
		c.ExpectKind = v
		if v == ir.FailInvalidInput && checks.failed != "" {
			c.ExpectMessage = checks.message
		}
	case sc.checks[v].Check != nil:
		switch checks.status[v] {
		case checkPassed:
			return fmt.Errorf("the record of check step %s is a valid %s for the given values, so Execute does not fail with it", v, sc.checks[v].Check.Entity.Name)
		case checkSkipped:
			return fmt.Errorf("for the given values Execute stops before check step %s, so it does not fail with it", v)
		case checkFailed:
			c.ExpectMessage = checks.message
		}
		c.ExpectKind = ir.FailInvalidInput
	case sc.invariants[v]:
		if sc.holds[scenario][v] {
			return fmt.Errorf("the invariant %s holds for the when values, so Execute does not fail with it", v)
		}
		c.ExpectKind = ir.FailInvalidInput
	case c.Stubs[v].Error:
		c.ExpectStep = v
	default:
		return fmt.Errorf("%s %q must be a failure kind (%s), an invariant, a check step, or a call step given %q", ir.ThenExpectError, v, kinds(), ir.GivenError)
	}
	return nil
}

// parseStub parses what a scenario gives a call step: present, absent, error, a scalar result,
// or a JSON object of strings for a map(string) result.
func parseStub(step ir.Step, v string) (ir.Stub, error) {
	switch v {
	case ir.GivenPresent:
		return ir.Stub{}, nil
	case ir.GivenError:
		return ir.Stub{Error: true}, nil
	case ir.GivenAbsent:
		if !step.Method.ReturnsOptional {
			return ir.Stub{}, fmt.Errorf("step %s can't be %s: the result of %s is not optional", step.Name, ir.GivenAbsent, step.Method.Name)
		}
		return ir.Stub{Absent: true}, nil
	}
	if !step.Method.HasResult() {
		return ir.Stub{}, fmt.Errorf("%s returns no result, so step %s can only be %s or %s", step.Method.Name, step.Name, ir.GivenPresent, ir.GivenError)
	}
	t := ir.TypeOf(*step.Method.Returns)
	if t == ir.TypeStringMap {
		var record map[string]string
		if err := json.Unmarshal([]byte(v), &record); err != nil || record == nil {
			return ir.Stub{}, fmt.Errorf("step %s must be %s, %s, %s or a JSON object of strings, the record %s returns",
				step.Name, ir.GivenPresent, ir.GivenAbsent, ir.GivenError, step.Method.Name)
		}
		return ir.Stub{Value: record}, nil
	}
	if !t.Scalar() {
		return ir.Stub{}, fmt.Errorf("step %s must be %s, %s or %s: the result of %s, a %s, can't be given as a value",
			step.Name, ir.GivenPresent, ir.GivenAbsent, ir.GivenError, step.Method.Name, t)
	}
	value, err := validator.ParseValue(t, v)
	if err != nil {
		return ir.Stub{}, fmt.Errorf("step %s: %s, nor %s, %s or %s", step.Name, err, ir.GivenPresent, ir.GivenAbsent, ir.GivenError)
	}
	return ir.Stub{Value: value}, nil
}

// The outcomes of a check step in a scenario that runChecks knows; a check step it can't run has
// none.
const (
	checkPassed  = "passed"
	checkFailed  = "failed"
	checkSkipped = "skipped" // Execute stops before the step
)

// checkRun is what runChecks finds: the outcome of each check step it knows, and the check step
// whose record does not decode, with the message Execute fails with, if any.
type checkRun struct {
	status  map[string]string
	failed  string
	message string
}

// runChecks runs the steps of a scenario as far as it can tell what they do, deciding each
// check step on the record the scenario gives. Execute stops at an invariant that does not hold,
// at a call step given an error or absent, and at the first check step whose record does not
// decode. A fail step depends on its condition and a check step on a record built from step
// results, so the check steps from there on are not known.
func (sc scenarioCompiler) runChecks(scenario string, values map[string]any, stubs map[string]ir.Stub) checkRun {
	run := checkRun{status: map[string]string{}}
	stopped, unknown := false, false
	for _, holds := range sc.holds[scenario] {
		stopped = stopped || !holds
	}
	for _, s := range sc.order {
		switch {
		case s.Check != nil && stopped:
			run.status[s.Name] = checkSkipped
		case s.Check != nil && !unknown:
			record, ok := checkRecord(s.Check.Value, values, stubs)
			if !ok {
				unknown = true
				continue
			}
			if err := validator.CheckRecord(s.Check.Entity, s.Check.IDKey, record); err != nil {
				run.status[s.Name] = checkFailed
				run.failed = s.Name
				run.message = ir.CheckMessage(s.Check.Label, s.Check.Entity.Name, err.Error())
				stopped = true
				continue
			}
			run.status[s.Name] = checkPassed
		case stopped || unknown || s.Check != nil:
		case s.Fail != nil:
			unknown = true
		case stubs[s.Name].Error || stubs[s.Name].Absent:
			stopped = true
		}
	}
	return run
}

// checkRecord evaluates the record of a check step: the result of a call step, as the scenario
// gives it (a present record is empty), or a map literal of string literals and inputs. It
// reports false for any other record.
func checkRecord(e ir.Expr, values map[string]any, stubs map[string]ir.Stub) (map[string]string, bool) {
	switch e.Op {
	case ir.OpVar:
		name, _ := e.Value.(string)
		stub := stubs[name]
		if stub.Value == nil {
			return map[string]string{}, true
		}
		record, ok := stub.Value.(map[string]string)
		return record, ok
	case ir.OpMap:
		record := make(map[string]string, len(e.Args)/2)
		for i := 0; i+1 < len(e.Args); i += 2 {
			key, _ := e.Args[i].Value.(string)
			v := e.Args[i+1]
			var value any
			switch v.Op {
			case ir.OpLiteral:
				value = v.Value
			case ir.OpInput:
				name, _ := v.Value.(string)
				value = values[name]
			}
			s, ok := value.(string)
			if !ok {
				return nil, false
			}
			record[key] = s
		}
		return record, true
	}
	return nil, false
}
