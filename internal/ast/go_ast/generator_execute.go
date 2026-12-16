// Copyright matttrach 2026

package go_ast

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// GenerateUseCaseResults synthesizes the types a use case's Execute returns: <Name>Output, one
// field per output in uc.Outputs order, when there are outputs, and <Name>Error, with its Error
// method. Each is a separate symbol. Entities are qualified with the domain package, which
// GenerateUseCase imports.
func (e *Editor) GenerateUseCaseResults(uc *ir.UseCase) error {
	var b strings.Builder
	imports := map[string]bool{}
	if len(uc.Outputs) > 0 {
		name := ir.OutputName(uc.Name)
		fmt.Fprintf(&b, "// %s holds the outputs of %s.\ntype %s struct {\n", name, uc.Name, name)
		for _, out := range uc.Outputs {
			fmt.Fprintf(&b, "\t%s %s\n", ir.GoName(out.Name), goQualifiedType(out.Type, uc.Domain))
			if out.Type.Uses(ir.KindTime) {
				imports["time"] = true
			}
		}
		b.WriteString("}\n\n")
	}
	name := ir.ErrorName(uc.Name)
	fmt.Fprintf(&b, "// %s is the error Execute returns when %s fails on purpose. Kind is %s.\n", name, uc.Name, kindList())
	fmt.Fprintf(&b, "type %s struct {\n\tKind    string\n\tMessage string\n}\n\n", name)
	fmt.Fprintf(&b, "// Error returns the kind and the message.\nfunc (e *%s) Error() string {\n\treturn e.Kind + \": \" + e.Message\n}\n", name)
	return e.appendSource(b.String(), imports)
}

// kindList renders the failure kinds as prose: a, b or c.
func kindList() string {
	kinds := ir.FailureKinds
	return strings.Join(kinds[:len(kinds)-1], ", ") + " or " + kinds[len(kinds)-1]
}

// outputsUseRefs reports whether an output's type refers to an entity of the domain.
func outputsUseRefs(uc *ir.UseCase) bool {
	for _, out := range uc.Outputs {
		if len(out.Type.Refs()) > 0 {
			return true
		}
	}
	return false
}

// goShadowed are the packages the generated Execute may use, which a step variable would shadow.
var goShadowed = map[string]bool{"strings": true, "slices": true, "utf8": true}

// goStepVar is the Go variable holding a step's result.
func goStepVar(uc *ir.UseCase, step string) string {
	name := ir.StepVarName(step)
	if goShadowed[name] || name == uc.Domain {
		return name + "_"
	}
	return name
}

// referencedSteps returns the steps whose results the use case uses later.
func referencedSteps(uc *ir.UseCase) map[string]bool {
	refs := map[string]bool{}
	var walk func(e ir.Expr)
	walk = func(e ir.Expr) {
		if e.Op == ir.OpVar {
			name, _ := e.Value.(string)
			refs[name] = true
		}
		for _, arg := range e.Args {
			walk(arg)
		}
	}
	for _, s := range uc.Steps {
		for _, arg := range s.Args {
			walk(arg)
		}
		if s.When != nil {
			walk(*s.When)
		}
		if s.Check != nil {
			walk(s.Check.Value)
		}
	}
	for _, r := range uc.Results {
		walk(r)
	}
	return refs
}

// renderExecute renders the Execute method of a use case and the packages it uses. It validates
// the input when there are invariants, runs the steps in order and returns the outputs. A fail
// step, an absent optional result with if_missing, an invalid input and a record that does not
// decode into the entity of a check step return a *<Name>Error; the errors of dependencies are
// returned as they are.
func renderExecute(uc *ir.UseCase) (string, map[string]bool, error) {
	r := &goRenderer{recv: "in", imports: map[string]bool{"context": true}, vars: map[string]string{}}
	errName := ir.ErrorName(uc.Name)
	zero := ""
	results := "error"
	if len(uc.Outputs) > 0 {
		zero = ir.OutputName(uc.Name) + "{}, "
		results = "(" + ir.OutputName(uc.Name) + ", error)"
	}
	params := "ctx context.Context"
	if len(uc.Inputs) > 0 || len(uc.Invariants) > 0 {
		params += ", in " + uc.Name + "Input"
	}
	fail := func(f ir.Failure) string {
		return fmt.Sprintf("return %s&%s{Kind: %s, Message: %s}", zero, errName, strconv.Quote(f.Kind), strconv.Quote(f.Message))
	}

	var b strings.Builder
	fmt.Fprintf(&b, "// Execute runs %s: it validates the input, then runs the steps in order. It returns a\n", uc.Name)
	fmt.Fprintf(&b, "// *%s when %s fails on purpose, and the errors of its dependencies as they are.\n", errName, uc.Name)
	fmt.Fprintf(&b, "func (uc *%s) Execute(%s) %s {\n", uc.Name, params, results)
	if len(uc.Invariants) > 0 {
		fmt.Fprintf(&b, "\tif err := in.Validate(); err != nil {\n\t\treturn %s&%s{Kind: %s, Message: err.Error()}\n\t}\n",
			zero, errName, strconv.Quote(ir.FailInvalidInput))
	}
	refs := referencedSteps(uc)
	for _, s := range uc.Steps {
		if s.Fail != nil {
			cond, _ := r.expr(*s.When)
			fmt.Fprintf(&b, "\tif %s {\n\t\t%s\n\t}\n", cond, fail(*s.Fail))
			continue
		}
		if c := s.Check; c != nil {
			record, _ := r.expr(c.Value)
			args := record
			if c.IDKey != "" {
				args += ", " + strconv.Quote(c.IDKey)
			}
			fmt.Fprintf(&b, "\tif _, err := %s.%s(%s); err != nil {\n", uc.Domain, ir.FromRecordName(c.Entity.Name), args)
			fmt.Fprintf(&b, "\t\treturn %s&%s{Kind: %s, Message: %s + err.Error()}\n\t}\n",
				zero, errName, strconv.Quote(ir.FailInvalidInput), strconv.Quote(ir.CheckMessage(c.Label, c.Entity.Name, "")))
			continue
		}
		args := []string{"ctx"}
		for _, arg := range s.Args {
			a, _ := r.expr(arg)
			args = append(args, a)
		}
		call := fmt.Sprintf("uc.%s.%s(%s)", s.Call, s.Method.Name, strings.Join(args, ", "))
		v := goStepVar(uc, s.Name)
		switch {
		case !s.Method.HasResult():
			fmt.Fprintf(&b, "\tif err := %s; err != nil {\n\t\treturn %serr\n\t}\n", call, zero)
		case !refs[s.Name] && s.IfMissing == nil:
			fmt.Fprintf(&b, "\tif _, err := %s; err != nil {\n\t\treturn %serr\n\t}\n", call, zero)
		default:
			fmt.Fprintf(&b, "\t%s, err := %s\n\tif err != nil {\n\t\treturn %serr\n\t}\n", v, call, zero)
			if s.IfMissing != nil {
				fmt.Fprintf(&b, "\tif %s == nil {\n\t\t%s\n\t}\n", v, fail(*s.IfMissing))
			}
			if s.Method.ReturnsOptional && !s.Method.Returns.Collection() {
				// An optional scalar or entity is a pointer, checked above.
				r.vars[s.Name] = "*" + v
			} else {
				r.vars[s.Name] = v
			}
		}
	}
	if len(uc.Outputs) == 0 {
		b.WriteString("\treturn nil\n}\n")
	} else {
		fmt.Fprintf(&b, "\treturn %s{\n", ir.OutputName(uc.Name))
		for i, out := range uc.Outputs {
			v, _ := r.expr(uc.Results[i])
			fmt.Fprintf(&b, "\t\t%s: %s,\n", ir.GoName(out.Name), v)
		}
		b.WriteString("\t}, nil\n}\n")
	}
	if r.err != nil {
		return "", nil, r.err
	}
	return b.String(), r.imports, nil
}
