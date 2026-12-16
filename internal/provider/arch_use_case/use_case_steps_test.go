// Copyright matttrach 2026

package arch_use_case

import (
	"context"
	"strconv"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	cc "github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
	wc "github.com/matttrach/terraform-provider-arch/internal/provider/workspace_client"
)

// testMethod is the test-side shape of one port method.
type testMethod struct {
	name     string
	params   [][2]string // name, type
	returns  string      // empty means no result
	optional bool
}

// testStep is the test-side shape of one step; empty strings and nil values are null.
type testStep struct {
	name      string
	when      string
	call      string
	args      map[string]string
	ifMissing *ir.Failure
	fail      *ir.Failure
	check     string
	entity    string
}

// testEntity is the test-side shape of one entity of the entities attribute; empty strings are null.
type testEntity struct {
	kind        string
	idKey       string
	fields      [][3]string // name, type, "optional" or ""
	constraints [][3]string // name, rule, message
}

// testExecute is the test-side shape of the attributes the generated Execute depends on.
type testExecute struct {
	inputs   map[string]string
	outputs  map[string]string
	deps     map[string]map[string]string
	ports    map[string][]testMethod // nil means null
	steps    []testStep              // nil means null
	result   map[string]string       // nil means null
	entities map[string]testEntity   // nil means null
}

// photoExecute is a valid configuration using a fail step, a call with if_missing and a call
// without arguments whose result is used in CEL.
func photoExecute() testExecute {
	return testExecute{
		inputs:  map[string]string{"photo_id": "string", "viewer": "string"},
		outputs: map[string]string{"photo": "Photo", "views": "int"},
		deps: map[string]map[string]string{
			"photos":  {"port": "PhotoStore", "method": "Get"},
			"counter": {"port": "PhotoStore", "method": "Count"},
		},
		ports: map[string][]testMethod{"PhotoStore": {
			{name: "Get", params: [][2]string{{"photo_id", "string"}}, returns: "Photo", optional: true},
			{name: "Count", returns: "int"},
		}},
		steps: []testStep{
			{name: "banned", when: `viewer == "banned"`, fail: &ir.Failure{Kind: ir.FailForbidden, Message: "viewer is banned"}},
			{name: "found", call: "photos", args: map[string]string{"photo_id": "photo_id"}, ifMissing: &ir.Failure{Kind: ir.FailNotFound, Message: "no such photo"}},
			{name: "count", call: "counter"},
		},
		result: map[string]string{"photo": "found", "views": "count + 1"},
	}
}

// objectElem is the element type of a collection of objects.
func objectElem(t tftypes.Type) tftypes.Object {
	obj, ok := elemType(t).(tftypes.Object)
	if !ok {
		panic("not a collection of objects")
	}
	return obj
}

func elemType(t tftypes.Type) tftypes.Type {
	switch c := t.(type) {
	case tftypes.List:
		return c.ElementType
	case tftypes.Map:
		return c.ElementType
	}
	panic("not a collection")
}

func nullableString(s string) tftypes.Value {
	if s == "" {
		return tftypes.NewValue(tftypes.String, nil)
	}
	return tftypes.NewValue(tftypes.String, s)
}

func getContractValueWithOutputs(inputs map[string]string, outputs map[string]string) tftypes.Value {
	contract := getContractValue(inputs)
	var attrs map[string]tftypes.Value
	if err := contract.As(&attrs); err != nil {
		panic(err)
	}
	values := make(map[string]tftypes.Value, len(outputs))
	for name, typ := range outputs {
		values[name] = tftypes.NewValue(getContractOutputType(), map[string]tftypes.Value{"type": tftypes.NewValue(tftypes.String, typ)})
	}
	attrs["outputs"] = tftypes.NewValue(tftypes.Map{ElementType: getContractOutputType()}, values)
	return tftypes.NewValue(getContractType(), attrs)
}

func getPortsValue(ports map[string][]testMethod) tftypes.Value {
	portsType := schemaAttrType("ports")
	if ports == nil {
		return tftypes.NewValue(portsType, nil)
	}
	listType := elemType(portsType)
	methodType := objectElem(listType)
	paramsType := methodType.AttributeTypes["params"]
	paramType := elemType(paramsType)
	values := make(map[string]tftypes.Value, len(ports))
	for port, methods := range ports {
		elems := make([]tftypes.Value, 0, len(methods))
		for _, m := range methods {
			params := make([]tftypes.Value, 0, len(m.params))
			for _, p := range m.params {
				params = append(params, tftypes.NewValue(paramType, map[string]tftypes.Value{
					"name": tftypes.NewValue(tftypes.String, p[0]),
					"type": tftypes.NewValue(tftypes.String, p[1]),
				}))
			}
			elems = append(elems, tftypes.NewValue(methodType, map[string]tftypes.Value{
				"name":             tftypes.NewValue(tftypes.String, m.name),
				"params":           tftypes.NewValue(paramsType, params),
				"returns":          nullableString(m.returns),
				"returns_optional": tftypes.NewValue(tftypes.Bool, m.optional),
			}))
		}
		values[port] = tftypes.NewValue(listType, elems)
	}
	return tftypes.NewValue(portsType, values)
}

func getFailureValue(typ tftypes.Type, f *ir.Failure) tftypes.Value {
	if f == nil {
		return tftypes.NewValue(typ, nil)
	}
	return tftypes.NewValue(typ, map[string]tftypes.Value{
		"kind":    tftypes.NewValue(tftypes.String, f.Kind),
		"message": tftypes.NewValue(tftypes.String, f.Message),
	})
}

func getStepsValue(steps []testStep) tftypes.Value {
	stepsType := schemaAttrType("steps")
	if steps == nil {
		return tftypes.NewValue(stepsType, nil)
	}
	stepType := objectElem(stepsType)
	elems := make([]tftypes.Value, 0, len(steps))
	for _, s := range steps {
		elems = append(elems, tftypes.NewValue(stepType, map[string]tftypes.Value{
			"name":       tftypes.NewValue(tftypes.String, s.name),
			"when":       nullableString(s.when),
			"call":       nullableString(s.call),
			"args":       getStringMapValue(s.args),
			"if_missing": getFailureValue(stepType.AttributeTypes["if_missing"], s.ifMissing),
			"fail":       getFailureValue(stepType.AttributeTypes["fail"], s.fail),
			"check":      nullableString(s.check),
			"entity":     nullableString(s.entity),
		}))
	}
	return tftypes.NewValue(stepsType, elems)
}

func getEntitiesValue(entities map[string]testEntity) tftypes.Value {
	entitiesType := schemaAttrType("entities")
	if entities == nil {
		return tftypes.NewValue(entitiesType, nil)
	}
	entityType := objectElem(entitiesType)
	fieldsType := entityType.AttributeTypes["fields"]
	constraintsType := entityType.AttributeTypes["constraints"]
	values := make(map[string]tftypes.Value, len(entities))
	for name, e := range entities {
		fields := make([]tftypes.Value, 0, len(e.fields))
		for _, f := range e.fields {
			fields = append(fields, tftypes.NewValue(objectElem(fieldsType), map[string]tftypes.Value{
				"name":     tftypes.NewValue(tftypes.String, f[0]),
				"type":     tftypes.NewValue(tftypes.String, f[1]),
				"optional": tftypes.NewValue(tftypes.Bool, f[2] == "optional"),
			}))
		}
		constraints := make([]tftypes.Value, 0, len(e.constraints))
		for _, c := range e.constraints {
			constraints = append(constraints, tftypes.NewValue(objectElem(constraintsType), map[string]tftypes.Value{
				"name":    tftypes.NewValue(tftypes.String, c[0]),
				"rule":    tftypes.NewValue(tftypes.String, c[1]),
				"message": nullableString(c[2]),
			}))
		}
		values[name] = tftypes.NewValue(entityType, map[string]tftypes.Value{
			"kind":        nullableString(e.kind),
			"id_key":      nullableString(e.idKey),
			"fields":      tftypes.NewValue(fieldsType, fields),
			"constraints": tftypes.NewValue(constraintsType, constraints),
		})
	}
	return tftypes.NewValue(entitiesType, values)
}

// executeOverrides returns the configuration attributes of e, for getConfigValue.
func executeOverrides(e testExecute) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"contract":     getContractValueWithOutputs(e.inputs, e.outputs),
		"dependencies": getDependenciesValue(e.deps),
		"ports":        getPortsValue(e.ports),
		"entities":     getEntitiesValue(e.entities),
		"steps":        getStepsValue(e.steps),
		"result":       getStringMapValue(e.result),
	}
}

func validateExecute(t *testing.T, e testExecute) diag.Diagnostics {
	t.Helper()
	config := tfsdk.Config{Raw: getConfigValue(t, useCaseInput{inputs: e.inputs}, nil, executeOverrides(e)), Schema: getResourceSchema().Schema}
	resp := &resource.ValidateConfigResponse{}
	r := &useCaseResource{}
	r.ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: config}, resp)
	return resp.Diagnostics
}

func compileTestExecute(t *testing.T, e testExecute) (compiledExecute, diag.Diagnostics) {
	t.Helper()
	ctx := context.Background()
	config := tfsdk.Config{Raw: getConfigValue(t, useCaseInput{inputs: e.inputs}, nil, executeOverrides(e)), Schema: getResourceSchema().Schema}
	var diags diag.Diagnostics
	var cfg executeConfig
	diags.Append(config.GetAttribute(ctx, contractPath, &cfg.contract)...)
	diags.Append(config.GetAttribute(ctx, dependenciesPath, &cfg.dependencies)...)
	diags.Append(config.GetAttribute(ctx, portsPath, &cfg.ports)...)
	diags.Append(config.GetAttribute(ctx, entitiesPath, &cfg.entities)...)
	diags.Append(config.GetAttribute(ctx, stepsPath, &cfg.steps)...)
	diags.Append(config.GetAttribute(ctx, resultPath, &cfg.result)...)
	if diags.HasError() {
		t.Fatalf("reading the config: %v", diags)
	}
	out := compileExecute(ctx, cfg, &diags)
	return out, diags
}

func TestCompileExecute(t *testing.T) {
	out, diags := compileTestExecute(t, photoExecute())
	if diags.HasError() || len(diags) != 0 {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	if !out.execute {
		t.Fatal("expected execute")
	}
	var outputs, steps, results []string
	for _, o := range out.outputs {
		outputs = append(outputs, o.Name+":"+o.Type.String())
	}
	for _, s := range out.steps {
		desc := s.Name + ":"
		switch {
		case s.Fail != nil:
			desc += "fail " + s.Fail.Kind + " when " + string(s.When.Type)
		default:
			desc += "call " + s.Call + "." + s.Method.Name
			for _, a := range s.Args {
				desc += " " + string(a.Type)
			}
			if s.IfMissing != nil {
				desc += " if_missing " + s.IfMissing.Kind
			}
		}
		steps = append(steps, desc)
	}
	for _, r := range out.results {
		results = append(results, string(r.Type))
	}
	want := []string{"photo:Photo", "views:int"}
	if diff := cmp.Diff(want, outputs); diff != "" {
		t.Errorf("outputs mismatch (-want +got):\n%s", diff)
	}
	want = []string{
		"banned:fail forbidden when bool",
		"found:call photos.Get string if_missing not_found",
		"count:call counter.Count",
	}
	if diff := cmp.Diff(want, steps); diff != "" {
		t.Errorf("steps mismatch (-want +got):\n%s", diff)
	}
	want = []string{"Photo", "int"}
	if diff := cmp.Diff(want, results); diff != "" {
		t.Errorf("results mismatch (-want +got):\n%s", diff)
	}
}

func TestCompileExecuteUnset(t *testing.T) {
	e := photoExecute()
	e.steps, e.result = nil, nil
	out, diags := compileTestExecute(t, e)
	if out.execute {
		t.Error("expected no execute without steps or result")
	}
	if len(diags) != 1 || diags[0].Severity() != diag.SeverityWarning || diags[0].Summary() != "Unused Ports" {
		t.Errorf("expected an Unused Ports warning, got %v", diags)
	}
}

func TestCompileExecuteResultOnly(t *testing.T) {
	e := testExecute{inputs: map[string]string{"name": "string"}, outputs: map[string]string{"greeting": "string"}, result: map[string]string{"greeting": `"hello " + name`}}
	out, diags := compileTestExecute(t, e)
	if len(diags) != 0 || !out.execute || len(out.steps) != 0 || len(out.results) != 1 {
		t.Errorf("expected execute with one result and no steps, got %+v, %v", out, diags)
	}
}

func TestUseCaseValidateConfigExecute(t *testing.T) {
	step := func(i int, attr string) path.Path {
		p := stepsPath.AtListIndex(i)
		if attr != "" {
			p = p.AtName(attr)
		}
		return p
	}
	forbidden := &ir.Failure{Kind: ir.FailForbidden, Message: "no"}
	testCases := []struct {
		name    string
		mutate  func(e *testExecute)
		path    path.Path
		summary string
		want    string
	}{
		{"bad step name", func(e *testExecute) { e.steps[0].name = "Banned" }, step(0, "name"), "Invalid Step Name", "snake_case"},
		{"duplicate step name", func(e *testExecute) { e.steps[2].name = "found" }, step(2, "name"), "Invalid Step Name", "declared twice"},
		{"step named like an input", func(e *testExecute) { e.steps[0].name = "viewer" }, step(0, "name"), "Invalid Step Name", "name of an input"},
		{"neither call nor fail", func(e *testExecute) { e.steps[0].fail = nil }, step(0, ""), "Invalid Step", "exactly one of call, fail and check"},
		{"both call and fail", func(e *testExecute) { e.steps[2].fail = forbidden }, step(2, ""), "Invalid Step", "exactly one of call, fail and check"},
		{"fail without when", func(e *testExecute) { e.steps[0].when = "" }, step(0, "when"), "Invalid Step", "needs a when"},
		{"fail with args", func(e *testExecute) { e.steps[0].args = map[string]string{"x": "1"} }, step(0, ""), "Invalid Step", "can't set args"},
		{"when on a call", func(e *testExecute) { e.steps[2].when = "true" }, step(2, "when"), "Invalid Step", "can't be conditional"},
		{"when is not a bool", func(e *testExecute) { e.steps[0].when = "viewer" }, step(0, "when"), "Invalid Expression", ""},
		{"when does not compile", func(e *testExecute) { e.steps[0].when = "nope ==" }, step(0, "when"), "Invalid Expression", ""},
		{"unknown dependency", func(e *testExecute) { e.steps[2].call = "missing" }, step(2, "call"), "Unknown Dependency", "not in dependencies"},
		{"port not in ports", func(e *testExecute) { e.deps["counter"]["port"] = "Other" }, step(2, "call"), "Unknown Port", "not in ports"},
		{"unknown method", func(e *testExecute) { e.deps["counter"]["method"] = "Total" }, step(2, "call"), "Unknown Method", "Total is not a method of PhotoStore"},
		{"missing argument", func(e *testExecute) { e.steps[1].args = nil }, step(1, "args"), "Missing Argument", `parameter "photo_id"`},
		{"unknown argument", func(e *testExecute) { e.steps[2].args = map[string]string{"x": "1"} }, step(2, "args").AtMapKey("x"), "Unknown Argument", `no parameter "x"`},
		{"argument of the wrong type", func(e *testExecute) { e.steps[1].args["photo_id"] = "1" }, step(1, "args").AtMapKey("photo_id"), "Invalid Expression", "but a string is expected"},
		{"later step used before it is bound", func(e *testExecute) { e.steps[1].args["photo_id"] = "string(count)" }, step(1, "args").AtMapKey("photo_id"), "Invalid Expression", ""},
		{"if_missing missing", func(e *testExecute) { e.steps[1].ifMissing = nil }, step(1, "if_missing"), "Missing if_missing", "optional"},
		{"if_missing not allowed", func(e *testExecute) { e.steps[2].ifMissing = forbidden }, step(2, "if_missing"), "Invalid if_missing", "never absent"},
		{"bad failure kind", func(e *testExecute) { e.steps[0].fail = &ir.Failure{Kind: "teapot", Message: "no"} }, step(0, "fail").AtName("kind"), "Invalid Failure Kind", "must be one of"},
		{"empty failure message", func(e *testExecute) { e.steps[0].fail = &ir.Failure{Kind: ir.FailForbidden, Message: " "} }, step(0, "fail").AtName("message"), "Invalid Failure Message", "must not be empty"},
		{"missing result", func(e *testExecute) { delete(e.result, "views") }, resultPath, "Missing Result", `output "views"`},
		{"unknown result", func(e *testExecute) { e.result["extra"] = "1" }, resultPath.AtMapKey("extra"), "Unknown Output", `no output "extra"`},
		{"result of the wrong type", func(e *testExecute) { e.result["views"] = "viewer" }, resultPath.AtMapKey("views"), "Invalid Expression", "but a int is expected"},
		{"invalid output type", func(e *testExecute) { e.outputs["views"] = "bogus type" }, contractPath.AtName("outputs").AtMapKey("views"), "Invalid Output Type", ""},
		{"invalid parameter type", func(e *testExecute) { e.ports["PhotoStore"][0].params[0][1] = "bogus type" }, portsPath.AtMapKey("PhotoStore").AtListIndex(0).AtName("params").AtListIndex(0).AtName("type"), "Invalid Parameter Type", ""},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			e := photoExecute()
			tc.mutate(&e)
			assertSingleError(t, validateExecute(t, e), tc.path, tc.summary, tc.want)
		})
	}
	t.Run("valid", func(t *testing.T) {
		if diags := validateExecute(t, photoExecute()); len(diags) != 0 {
			t.Errorf("unexpected diagnostics: %v", diags)
		}
	})
	t.Run("unknown steps are not compiled", func(t *testing.T) {
		e := photoExecute()
		e.steps[0].when = "nope =="
		overrides := executeOverrides(e)
		overrides["result"] = tftypes.NewValue(schemaAttrType("result"), tftypes.UnknownValue)
		config := tfsdk.Config{Raw: getConfigValue(t, useCaseInput{inputs: e.inputs}, nil, overrides), Schema: getResourceSchema().Schema}
		resp := &resource.ValidateConfigResponse{}
		(&useCaseResource{}).ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: config}, resp)
		if len(resp.Diagnostics) != 0 {
			t.Errorf("unexpected diagnostics: %v", resp.Diagnostics)
		}
	})
}

func TestUseCaseResourceCreateWithExecute(t *testing.T) {
	plan := map[string]string{"id": defaultID, "name": ucName, "spec_lock_id": "abc123", "domain": ucDomain}
	goState := map[string]string{"id": ucGoID, "name": ucName, "spec_lock_id": "abc123", "domain": ucDomain}
	tsState := map[string]string{"id": ucTSID, "name": ucName, "spec_lock_id": "abc123", "domain": ucDomain}
	refund := testExecute{
		inputs:  map[string]string{"amount": "int", "reason": "string"},
		outputs: map[string]string{"refunded": "int"},
		steps:   []testStep{{name: "zero", when: "amount == 0", fail: &ir.Failure{Kind: ir.FailInvalidInput, Message: "nothing to refund"}}},
		result:  map[string]string{"refunded": "amount"},
	}
	noOutputs := refund
	noOutputs.outputs, noOutputs.result = nil, nil
	in := func(e testExecute) useCaseInput {
		return useCaseInput{inputs: e.inputs, execute: executeOverrides(e)}
	}
	assertExecute := func(path string, outputs int) check {
		return func(t *testing.T, code *cc.MemoryCodeClient, ws *wc.MemoryWorkspaceClient) {
			assertWorkflow(t, ws, true)
			uc := code.UseCases[defaultTarget+"/"+path]
			if !uc.Execute || len(uc.Steps) != 1 || len(uc.Outputs) != outputs || len(uc.Results) != outputs {
				t.Errorf("expected Execute with one step and %d outputs, got %+v", outputs, uc)
			}
		}
	}
	testCases := []struct {
		name  string
		fit   useCaseResource
		e     testExecute
		want  resource.CreateResponse
		check check
	}{
		{
			"Go use case with steps and a result owns its output and error types",
			newFit("go", nil),
			refund,
			getCreateResponseFull(t, goState, nil, in(refund), getFragmentsValue(t, []map[string]string{
				{"path": ucGoPath, "symbol": ucName, "start_line": "3", "end_line": "12"},
				{"path": ucGoPath, "symbol": ucGoCtor, "start_line": "14", "end_line": "23"},
				{"path": ucGoPath, "symbol": ucInputSymbol, "start_line": "25", "end_line": "34"},
				{"path": ucGoPath, "symbol": ucName + "Output", "start_line": "36", "end_line": "45"},
				{"path": ucGoPath, "symbol": ucName + "Error", "start_line": "47", "end_line": "56"},
			})),
			assertExecute(ucGoPath, 1),
		},
		{
			"Typescript use case with steps and a result owns its output and error types",
			newFit("typescript", nil),
			refund,
			getCreateResponseFull(t, tsState, nil, in(refund), getFragmentsValue(t, []map[string]string{
				{"path": ucTSPath, "symbol": ucName, "start_line": "3", "end_line": "12"},
				{"path": ucTSPath, "symbol": ucInputSymbol, "start_line": "14", "end_line": "23"},
				{"path": ucTSPath, "symbol": ucName + "Output", "start_line": "25", "end_line": "34"},
				{"path": ucTSPath, "symbol": ucName + "Error", "start_line": "36", "end_line": "45"},
			})),
			assertExecute(ucTSPath, 1),
		},
		{
			"A contract without outputs owns an error type but no output type",
			newFit("go", nil),
			noOutputs,
			getCreateResponseFull(t, goState, nil, in(noOutputs), getFragmentsValue(t, []map[string]string{
				{"path": ucGoPath, "symbol": ucName, "start_line": "3", "end_line": "12"},
				{"path": ucGoPath, "symbol": ucGoCtor, "start_line": "14", "end_line": "23"},
				{"path": ucGoPath, "symbol": ucInputSymbol, "start_line": "25", "end_line": "34"},
				{"path": ucGoPath, "symbol": ucName + "Error", "start_line": "36", "end_line": "45"},
			})),
			assertExecute(ucGoPath, 0),
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			r := getCreateResponseContainer()
			req := resource.CreateRequest{Plan: tfsdk.Plan{
				Raw:    getObjectValueFull(t, plan, nil, nil, in(tc.e), getFragmentsValue(t, nil), true),
				Schema: getResourceSchema().Schema,
			}}
			tc.fit.Create(context.Background(), req, &r)
			if diff := cmp.Diff(tc.want, r); diff != "" {
				t.Errorf("Create() mismatch (-want +got):\n%s", diff)
			}
			code, ws := memoryClients(t, tc.fit)
			tc.check(t, code, ws)
		})
	}
}

// checkExecute is a valid configuration with check steps: one on a step result decoded into an
// entity whose id is under photo_id, one on a map literal decoded into a value object.
func checkExecute() testExecute {
	return testExecute{
		inputs:  map[string]string{"key": "string"},
		outputs: map[string]string{"photo": "map(string)"},
		deps:    map[string]map[string]string{"images": {"port": "Images", "method": "Describe"}},
		ports: map[string][]testMethod{"Images": {
			{name: "Describe", params: [][2]string{{"key", "string"}}, returns: "map(string)"},
		}},
		entities: map[string]testEntity{
			"Photo": {idKey: "photo_id", fields: [][3]string{{"title", "string", ""}, {"width", "int", "optional"}},
				constraints: [][3]string{{"titled", "size(title) > 0", ""}}},
			"Upload": {kind: "value_object", fields: [][3]string{{"key", "string", ""}}},
		},
		steps: []testStep{
			{name: "metadata", call: "images", args: map[string]string{"key": "key"}},
			{name: "valid_metadata", check: "metadata", entity: "Photo"},
			{name: "valid_upload", check: "{'key': key}", entity: "Upload"},
		},
		result: map[string]string{"photo": "metadata"},
	}
}

func TestCompileExecuteChecks(t *testing.T) {
	out, diags := compileTestExecute(t, checkExecute())
	if len(diags) != 0 {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	var got []string
	for _, s := range out.steps {
		if c := s.Check; c != nil {
			got = append(got, s.Name+":"+string(c.Value.Op)+":"+c.Entity.Name+":"+c.IDKey+":"+c.Label+":"+
				strconv.Itoa(len(c.Entity.Fields))+":"+strconv.Itoa(len(c.Entity.Constraints))+":"+strconv.FormatBool(c.Entity.ValueObject))
		}
	}
	want := []string{
		"valid_metadata:var:Photo:photo_id:metadata:2:1:false",
		"valid_upload:map:Upload::valid_upload:1:0:true",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("checks mismatch (-want +got):\n%s", diff)
	}
}

func TestUseCaseValidateConfigChecks(t *testing.T) {
	step := func(i int, attr string) path.Path {
		p := stepsPath.AtListIndex(i)
		if attr != "" {
			p = p.AtName(attr)
		}
		return p
	}
	photo := entitiesPath.AtMapKey("Photo")
	testCases := []struct {
		name    string
		mutate  func(e *testExecute)
		path    path.Path
		summary string
		want    string
	}{
		{"check and call", func(e *testExecute) { e.steps[1].call = "images" }, step(1, ""), "Invalid Step", "exactly one of call, fail and check"},
		{"entity on a fail step", func(e *testExecute) {
			e.steps = append(e.steps, testStep{name: "empty", when: "key == ''", fail: &ir.Failure{Kind: ir.FailInvalidInput, Message: "no key"}, entity: "Photo"})
		}, step(3, "entity"), "Invalid Step", "only for check steps"},
		{"check with args", func(e *testExecute) { e.steps[1].args = map[string]string{"x": "1"} }, step(1, ""), "Invalid Step", "can't set when, args or if_missing"},
		{"check without entity", func(e *testExecute) { e.steps[1].entity = "" }, step(1, "entity"), "Invalid Step", "needs an entity"},
		{"unknown entity", func(e *testExecute) { e.steps[1].entity = "Album" }, step(1, "entity"), "Unknown Entity", "not in entities"},
		{"check of a string", func(e *testExecute) { e.steps[1].check = "key" }, step(1, "check"), "Invalid Expression", "but a map(string) is expected"},
		{"bad entity name", func(e *testExecute) { e.entities["photo"] = e.entities["Photo"] }, entitiesPath.AtMapKey("photo"), "Invalid Entity Name", "exported identifier"},
		{"id_key on a value object", func(e *testExecute) {
			u := e.entities["Upload"]
			u.idKey = "id"
			e.entities["Upload"] = u
		}, entitiesPath.AtMapKey("Upload").AtName("id_key"), "Invalid Entity", "can't set id_key"},
		{"bad field type", func(e *testExecute) { e.entities["Photo"].fields[0][1] = "text" }, photo.AtName("fields").AtListIndex(0).AtName("type"), "Invalid Field Type", ""},
		{"field named id", func(e *testExecute) { e.entities["Photo"].fields[0][0] = "id" }, photo.AtName("fields"), "Invalid Entity Fields", ""},
		{"bad constraint rule", func(e *testExecute) { e.entities["Photo"].constraints[0][1] = "size(nope) > 0" }, photo.AtName("constraints").AtListIndex(0).AtName("rule"), "Invalid Constraint Rule", "titled"},
		{"duplicate constraint", func(e *testExecute) {
			p := e.entities["Photo"]
			p.constraints = append(p.constraints, p.constraints[0])
			e.entities["Photo"] = p
		}, photo.AtName("constraints"), "Invalid Entity Constraints", ""},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			e := checkExecute()
			tc.mutate(&e)
			assertSingleError(t, validateExecute(t, e), tc.path, tc.summary, tc.want)
		})
	}
	t.Run("valid", func(t *testing.T) {
		if diags := validateExecute(t, checkExecute()); len(diags) != 0 {
			t.Errorf("unexpected diagnostics: %v", diags)
		}
	})
	t.Run("unused entities warn", func(t *testing.T) {
		e := checkExecute()
		e.steps, e.result = nil, nil
		_, diags := compileTestExecute(t, e)
		var summaries []string
		for _, d := range diags {
			summaries = append(summaries, d.Summary())
		}
		if diff := cmp.Diff([]string{"Unused Ports", "Unused Entities"}, summaries); diff != "" {
			t.Errorf("warnings mismatch (-want +got):\n%s", diff)
		}
	})
}
