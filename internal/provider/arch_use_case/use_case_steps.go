// Copyright matttrach 2026

package arch_use_case

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

var (
	portsPath        = path.Root("ports")
	stepsPath        = path.Root("steps")
	resultPath       = path.Root("result")
	dependenciesPath = path.Root("dependencies")
)

// methodObjectType is the type of one method of an arch_port's methods attribute, so
// arch_port.<name>.methods can be passed to ports as is.
var methodObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"name": types.StringType,
	"params": types.ListType{ElemType: types.ObjectType{AttrTypes: map[string]attr.Type{
		"name": types.StringType,
		"type": types.StringType,
	}}},
	"returns":          types.StringType,
	"returns_optional": types.BoolType,
}}

type methodModel struct {
	Name            types.String `tfsdk:"name"`
	Params          types.List   `tfsdk:"params"`
	Returns         types.String `tfsdk:"returns"`
	ReturnsOptional types.Bool   `tfsdk:"returns_optional"`
}

type paramModel struct {
	Name types.String `tfsdk:"name"`
	Type types.String `tfsdk:"type"`
}

type stepModel struct {
	Name      types.String `tfsdk:"name"`
	When      types.String `tfsdk:"when"`
	Call      types.String `tfsdk:"call"`
	Args      types.Map    `tfsdk:"args"`
	IfMissing types.Object `tfsdk:"if_missing"`
	Fail      types.Object `tfsdk:"fail"`
	Check     types.String `tfsdk:"check"`
	Entity    types.String `tfsdk:"entity"`
}

type failureModel struct {
	Kind    types.String `tfsdk:"kind"`
	Message types.String `tfsdk:"message"`
}

func kinds() string {
	quoted := make([]string, 0, len(ir.FailureKinds))
	for _, k := range ir.FailureKinds {
		quoted = append(quoted, "`"+k+"`")
	}
	return strings.Join(quoted, ", ")
}

func failureAttribute(description string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		MarkdownDescription: description,
		Optional:            true,
		Attributes: map[string]schema.Attribute{
			"kind": schema.StringAttribute{
				MarkdownDescription: "The kind of failure, which callers branch on: one of " + kinds() + ".",
				Required:            true,
			},
			"message": schema.StringAttribute{
				MarkdownDescription: "The error message, a plain string.",
				Required:            true,
			},
		},
	}
}

func portsAttribute() schema.MapAttribute {
	return schema.MapAttribute{
		MarkdownDescription: "The methods of the ports the steps call, by port name, so the provider can check each call: " +
			"pass each port's methods as they are, e.g. `{ PhotoStore = arch_port.photo_store.methods }`.",
		ElementType: types.ListType{ElemType: methodObjectType},
		Optional:    true,
	}
}

func stepsAttribute() schema.ListNestedAttribute {
	return schema.ListNestedAttribute{
		MarkdownDescription: "The steps of the generated `Execute` (Go) or `execute` (TypeScript), run in order. A call step " +
			"calls the method of a dependency and binds its result, if any, to the step name; a fail step fails when its " +
			"condition holds; a check step decodes a `map(string)` record into an entity and fails with `invalid_input` " +
			"and the decoder's message when a field is missing or invalid or a constraint does not hold. Expressions are CEL over the contract inputs and the results of earlier steps: any value can " +
			"be passed whole by naming it alone, and string, int, double and bool values can be used in CEL. A whole " +
			"expression can also be a map literal with string literal keys and string values, such as " +
			"`{'photo_id': key, 'source': 'upload'}`, for a `map(string)` parameter. Fields of " +
			"entities can't be selected, and calls can't be conditional.",
		Optional: true,
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"name": schema.StringAttribute{
					MarkdownDescription: "The step name, in lower `snake_case`, unique and not the name of an input. Later " +
						"expressions refer to the result of a call step by this name.",
					Required: true,
				},
				"when": schema.StringAttribute{
					MarkdownDescription: "The condition of a fail step, a CEL expression returning a bool. Required with " +
						"`fail` and not allowed with `call`.",
					Optional: true,
				},
				"call": schema.StringAttribute{
					MarkdownDescription: "The dependency whose method the step calls. Its port must be in `ports`. " +
						"Exactly one of `call`, `fail` and `check` is set.",
					Optional: true,
				},
				"args": schema.MapAttribute{
					MarkdownDescription: "The arguments of the call, by parameter name: one expression per parameter of " +
						"the method, of the parameter's type.",
					ElementType: types.StringType,
					Optional:    true,
				},
				"if_missing": failureAttribute("How the step fails when the method returns no result. Required when " +
					"the method's result is optional (`returns_optional`), and not allowed otherwise."),
				"fail": failureAttribute("How the step fails when `when` holds."),
				"check": schema.StringAttribute{
					MarkdownDescription: "The record a check step decodes, an expression returning a `map(string)`, such as " +
						"the name of an earlier step's result. Requires `entity`; `when`, `args` and `if_missing` are not allowed.",
					Optional: true,
				},
				"entity": schema.StringAttribute{
					MarkdownDescription: "The entity a check step decodes the record into, by name. It must be in `entities`.",
					Optional:            true,
				},
			},
		},
	}
}

func resultAttribute() schema.MapAttribute {
	return schema.MapAttribute{
		MarkdownDescription: "The value of each contract output, by output name: an expression over the inputs and the " +
			"step results, of the output's type. It must cover every output. Setting `steps` or `result` generates " +
			"`Execute` (Go) or `execute` (TypeScript), a `<Name>Error` with a kind and a message, and, when the " +
			"contract has outputs, a `<Name>Output` holding them.",
		ElementType: types.StringType,
		Optional:    true,
	}
}

// executeConfig holds the attributes the generated Execute depends on.
type executeConfig struct {
	contract     types.Object
	dependencies types.Map
	ports        types.Map
	entities     types.Map
	steps        types.List
	result       types.Map
}

// set reports whether Execute is generated: steps or result is set.
func (c executeConfig) set() bool {
	return hasScenarios(c.steps) || (!c.result.IsNull() && !c.result.IsUnknown())
}

// known reports whether every attribute is fully known, so the steps can be compiled.
func (c executeConfig) known(ctx context.Context) bool {
	for _, v := range []attr.Value{c.contract, c.dependencies, c.ports, c.entities, c.steps, c.result} {
		if !fullyKnown(ctx, v) {
			return false
		}
	}
	return true
}

// executeConfigFromModel reads the execute attributes of a plan or state.
func executeConfigFromModel(ctx context.Context, data *useCaseResourceModel, diags *diag.Diagnostics) executeConfig {
	deps := make(map[string]attr.Value, len(data.Dependencies))
	for name, d := range data.Dependencies {
		obj, d2 := types.ObjectValueFrom(ctx, dependencyObjectType.AttrTypes, d)
		diags.Append(d2...)
		deps[name] = obj
	}
	depMap := types.MapNull(dependencyObjectType)
	if data.Dependencies != nil {
		m, d := types.MapValue(dependencyObjectType, deps)
		diags.Append(d...)
		depMap = m
	}
	return executeConfig{contract: data.Contract, dependencies: depMap, ports: data.Ports, entities: data.Entities, steps: data.Steps, result: data.Result}
}

var dependencyObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"port":   types.StringType,
	"method": types.StringType,
	"key":    types.StringType,
}}

// contractOutputTypes returns the type of each contract output. A null contract has no outputs.
func contractOutputTypes(ctx context.Context, contract types.Object, diags *diag.Diagnostics) map[string]string {
	if contract.IsNull() || contract.IsUnknown() {
		return nil
	}
	var m contractModel
	diags.Append(contract.As(ctx, &m, basetypes.ObjectAsOptions{})...)
	if diags.HasError() || m.Outputs.IsNull() || m.Outputs.IsUnknown() {
		return nil
	}
	var outputs map[string]struct {
		Type types.String `tfsdk:"type"`
	}
	diags.Append(m.Outputs.ElementsAs(ctx, &outputs, false)...)
	if diags.HasError() {
		return nil
	}
	outputTypes := make(map[string]string, len(outputs))
	for name, out := range outputs {
		outputTypes[name] = out.Type.ValueString()
	}
	return outputTypes
}

// hasOutputs reports whether a contract declares at least one output.
func hasOutputs(ctx context.Context, contract types.Object) bool {
	var diags diag.Diagnostics
	return len(contractOutputTypes(ctx, contract, &diags)) > 0
}

// parsePortMethods converts the methods of one port in ports to the IR.
func parsePortMethods(ctx context.Context, list types.List, at path.Path, diags *diag.Diagnostics) []ir.Method {
	if list.IsNull() {
		return nil
	}
	var models []methodModel
	diags.Append(list.ElementsAs(ctx, &models, false)...)
	if diags.HasError() {
		return nil
	}
	methods := make([]ir.Method, 0, len(models))
	for i, m := range models {
		mat := at.AtListIndex(i)
		method := ir.Method{Name: m.Name.ValueString(), ReturnsOptional: m.ReturnsOptional.ValueBool()}
		if !m.Params.IsNull() {
			var params []paramModel
			diags.Append(m.Params.ElementsAs(ctx, &params, false)...)
			for j, p := range params {
				ft, err := ir.ParseFieldType(p.Type.ValueString())
				if err != nil {
					diags.AddAttributeError(mat.AtName("params").AtListIndex(j).AtName("type"), "Invalid Parameter Type", err.Error())
					continue
				}
				method.Params = append(method.Params, ir.Param{Name: p.Name.ValueString(), Type: ft})
			}
		}
		if !m.Returns.IsNull() && m.Returns.ValueString() != "" {
			ft, err := ir.ParseFieldType(m.Returns.ValueString())
			if err != nil {
				diags.AddAttributeError(mat.AtName("returns"), "Invalid Result Type", err.Error())
				continue
			}
			method.Returns = &ft
		} else {
			method.ReturnsOptional = false
		}
		methods = append(methods, method)
	}
	return methods
}

// compiledExecute is what compileExecute returns for the IR.
type compiledExecute struct {
	execute bool
	outputs []ir.Output
	steps   []ir.Step
	results []ir.Expr
}

// compileExecute validates and compiles the steps and the result against the contract, the
// dependencies and the ports. It returns nothing when neither steps nor result is set.
func compileExecute(ctx context.Context, cfg executeConfig, diags *diag.Diagnostics) compiledExecute {
	if !cfg.set() {
		if !cfg.ports.IsNull() && !cfg.ports.IsUnknown() && len(cfg.ports.Elements()) > 0 {
			diags.AddAttributeWarning(portsPath, "Unused Ports", "ports is only used by steps; set steps or remove ports.")
		}
		if !cfg.entities.IsNull() && !cfg.entities.IsUnknown() && len(cfg.entities.Elements()) > 0 {
			diags.AddAttributeWarning(entitiesPath, "Unused Entities", "entities is only used by check steps; set steps or remove entities.")
		}
		return compiledExecute{}
	}
	inputTypes := contractInputTypes(ctx, cfg.contract, diags)
	outputTypes := contractOutputTypes(ctx, cfg.contract, diags)
	deps := map[string]dependencyModel{}
	if !cfg.dependencies.IsNull() {
		diags.Append(cfg.dependencies.ElementsAs(ctx, &deps, false)...)
	}
	portLists := map[string]types.List{}
	if !cfg.ports.IsNull() {
		diags.Append(cfg.ports.ElementsAs(ctx, &portLists, false)...)
	}
	var stepModels []stepModel
	if !cfg.steps.IsNull() {
		diags.Append(cfg.steps.ElementsAs(ctx, &stepModels, false)...)
	}
	resultExprs := map[string]string{}
	if !cfg.result.IsNull() {
		diags.Append(cfg.result.ElementsAs(ctx, &resultExprs, false)...)
	}
	if diags.HasError() {
		return compiledExecute{}
	}

	ports := make(map[string][]ir.Method, len(portLists))
	for name, list := range portLists {
		ports[name] = parsePortMethods(ctx, list, portsPath.AtMapKey(name), diags)
	}
	entities := parseEntities(ctx, cfg.entities, diags)
	outputs := make([]ir.Output, 0, len(outputTypes))
	for _, name := range slices.Sorted(maps.Keys(outputTypes)) {
		ft, err := validator.OutputType(outputTypes[name])
		if err != nil {
			diags.AddAttributeError(contractPath.AtName("outputs").AtMapKey(name), "Invalid Output Type", err.Error())
			continue
		}
		outputs = append(outputs, ir.Output{Name: name, Type: ft})
	}
	if diags.HasError() {
		return compiledExecute{}
	}

	vars := map[string]ir.ValueType{}
	compile := func(at path.Path, expr string, want ir.ValueType) (ir.Expr, bool) {
		env, err := validator.NewStepEnv(inputTypes, vars)
		if err != nil {
			diags.AddError("Failed to create the CEL validator", err.Error())
			return ir.Expr{}, false
		}
		var out ir.Expr
		if want == ir.TypeBool {
			out, err = env.CompileBool(expr)
		} else {
			out, err = env.Compile(expr)
		}
		if err != nil {
			diags.AddAttributeError(at, "Invalid Expression", err.Error())
			return ir.Expr{}, false
		}
		if out.Type != want {
			diags.AddAttributeError(at, "Invalid Expression", fmt.Sprintf("%q is a %s, but a %s is expected", expr, out.Type, want))
			return ir.Expr{}, false
		}
		return out, true
	}

	seen := map[string]bool{}
	steps := make([]ir.Step, 0, len(stepModels))
	for i, sm := range stepModels {
		at := stepsPath.AtListIndex(i)
		step, ok := compileStep(ctx, at, sm, inputTypes, seen, deps, ports, entities, compile, diags)
		if !ok {
			continue
		}
		steps = append(steps, step)
		if step.Call != "" && step.Method.HasResult() {
			vars[step.Name] = ir.TypeOf(*step.Method.Returns)
		}
	}
	if diags.HasError() {
		return compiledExecute{}
	}

	results := make([]ir.Expr, 0, len(outputs))
	for _, out := range outputs {
		expr, ok := resultExprs[out.Name]
		if !ok {
			diags.AddAttributeError(resultPath, "Missing Result", fmt.Sprintf("result must set the contract output %q", out.Name))
			continue
		}
		if e, ok := compile(resultPath.AtMapKey(out.Name), expr, ir.TypeOf(out.Type)); ok {
			results = append(results, e)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(resultExprs)) {
		if _, ok := outputTypes[name]; !ok {
			diags.AddAttributeError(resultPath.AtMapKey(name), "Unknown Output", fmt.Sprintf("the contract has no output %q", name))
		}
	}
	if diags.HasError() {
		return compiledExecute{}
	}
	return compiledExecute{execute: true, outputs: outputs, steps: steps, results: results}
}

type compileFunc func(at path.Path, expr string, want ir.ValueType) (ir.Expr, bool)

// compileStep validates and compiles one step; seen holds the names of the earlier steps.
func compileStep(ctx context.Context, at path.Path, sm stepModel, inputs map[string]string, seen map[string]bool,
	deps map[string]dependencyModel, ports map[string][]ir.Method, entities map[string]checkedEntity, compile compileFunc,
	diags *diag.Diagnostics) (ir.Step, bool) {
	name := sm.Name.ValueString()
	switch {
	case !ir.IsSnakeCase(name):
		diags.AddAttributeError(at.AtName("name"), "Invalid Step Name", fmt.Sprintf("step %q must be lower snake_case, starting with a letter", name))
		return ir.Step{}, false
	case seen[name]:
		diags.AddAttributeError(at.AtName("name"), "Invalid Step Name", fmt.Sprintf("step %q is declared twice", name))
		return ir.Step{}, false
	}
	if _, ok := inputs[name]; ok {
		diags.AddAttributeError(at.AtName("name"), "Invalid Step Name", fmt.Sprintf("step %q has the name of an input", name))
		return ir.Step{}, false
	}
	seen[name] = true
	step := ir.Step{Name: name}
	isCall, isFail, isCheck := !sm.Call.IsNull(), !sm.Fail.IsNull(), !sm.Check.IsNull()
	if n := len(slices.DeleteFunc([]bool{isCall, isFail, isCheck}, func(b bool) bool { return !b })); n != 1 {
		diags.AddAttributeError(at, "Invalid Step", fmt.Sprintf("step %q must set exactly one of call, fail and check", name))
		return ir.Step{}, false
	}
	if !isCheck && !sm.Entity.IsNull() {
		diags.AddAttributeError(at.AtName("entity"), "Invalid Step", fmt.Sprintf("step %q can't set entity: it is only for check steps", name))
		return ir.Step{}, false
	}
	if isCheck {
		check, ok := compileCheck(at, name, sm, entities, compile, diags)
		if !ok {
			return ir.Step{}, false
		}
		step.Check = check
		return step, true
	}

	if isFail {
		if sm.When.IsNull() {
			diags.AddAttributeError(at.AtName("when"), "Invalid Step", fmt.Sprintf("fail step %q needs a when condition", name))
			return ir.Step{}, false
		}
		if !sm.Args.IsNull() || !sm.IfMissing.IsNull() {
			diags.AddAttributeError(at, "Invalid Step", fmt.Sprintf("fail step %q can't set args or if_missing", name))
			return ir.Step{}, false
		}
		when, ok := compile(at.AtName("when"), sm.When.ValueString(), ir.TypeBool)
		if !ok {
			return ir.Step{}, false
		}
		f, ok := failure(ctx, at.AtName("fail"), sm.Fail, diags)
		if !ok {
			return ir.Step{}, false
		}
		step.When, step.Fail = &when, f
		return step, true
	}

	if !sm.When.IsNull() {
		diags.AddAttributeError(at.AtName("when"), "Invalid Step", fmt.Sprintf("call step %q can't be conditional: when is only for fail steps", name))
		return ir.Step{}, false
	}
	call := sm.Call.ValueString()
	dep, ok := deps[call]
	if !ok {
		diags.AddAttributeError(at.AtName("call"), "Unknown Dependency", fmt.Sprintf("step %q calls %q, which is not in dependencies", name, call))
		return ir.Step{}, false
	}
	methods, ok := ports[dep.Port.ValueString()]
	if !ok {
		diags.AddAttributeError(at.AtName("call"), "Unknown Port", fmt.Sprintf("step %q calls %q, whose port %s is not in ports", name, call, dep.Port.ValueString()))
		return ir.Step{}, false
	}
	idx := slices.IndexFunc(methods, func(m ir.Method) bool { return m.Name == dep.Method.ValueString() })
	if idx < 0 {
		diags.AddAttributeError(at.AtName("call"), "Unknown Method",
			fmt.Sprintf("step %q calls %q, whose method %s is not a method of %s", name, call, dep.Method.ValueString(), dep.Port.ValueString()))
		return ir.Step{}, false
	}
	step.Call, step.Method = call, methods[idx]

	args := map[string]string{}
	if !sm.Args.IsNull() {
		diags.Append(sm.Args.ElementsAs(ctx, &args, false)...)
	}
	for _, p := range step.Method.Params {
		expr, ok := args[p.Name]
		if !ok {
			diags.AddAttributeError(at.AtName("args"), "Missing Argument", fmt.Sprintf("step %q must pass the parameter %q of %s", name, p.Name, step.Method.Name))
			continue
		}
		if e, ok := compile(at.AtName("args").AtMapKey(p.Name), expr, ir.TypeOf(p.Type)); ok {
			step.Args = append(step.Args, e)
		}
	}
	for _, arg := range slices.Sorted(maps.Keys(args)) {
		if !slices.ContainsFunc(step.Method.Params, func(p ir.Param) bool { return p.Name == arg }) {
			diags.AddAttributeError(at.AtName("args").AtMapKey(arg), "Unknown Argument", fmt.Sprintf("%s has no parameter %q", step.Method.Name, arg))
		}
	}
	switch {
	case step.Method.ReturnsOptional && sm.IfMissing.IsNull():
		diags.AddAttributeError(at.AtName("if_missing"), "Missing if_missing",
			fmt.Sprintf("step %q must set if_missing: the result of %s is optional", name, step.Method.Name))
	case !step.Method.ReturnsOptional && !sm.IfMissing.IsNull():
		diags.AddAttributeError(at.AtName("if_missing"), "Invalid if_missing",
			fmt.Sprintf("step %q can't set if_missing: the result of %s is never absent", name, step.Method.Name))
	case !sm.IfMissing.IsNull():
		step.IfMissing, _ = failure(ctx, at.AtName("if_missing"), sm.IfMissing, diags)
	}
	return step, !diags.HasError()
}

// failure reads and checks a failure object.
func failure(ctx context.Context, at path.Path, obj types.Object, diags *diag.Diagnostics) (*ir.Failure, bool) {
	var m failureModel
	diags.Append(obj.As(ctx, &m, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return nil, false
	}
	f := ir.Failure{Kind: m.Kind.ValueString(), Message: m.Message.ValueString()}
	if !slices.Contains(ir.FailureKinds, f.Kind) {
		diags.AddAttributeError(at.AtName("kind"), "Invalid Failure Kind", fmt.Sprintf("kind %q must be one of %s", f.Kind, strings.Join(ir.FailureKinds, ", ")))
		return nil, false
	}
	if strings.TrimSpace(f.Message) == "" {
		diags.AddAttributeError(at.AtName("message"), "Invalid Failure Message", "message must not be empty")
		return nil, false
	}
	return &f, true
}
