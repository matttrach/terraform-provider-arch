// Copyright matttrach 2026

package go_ast

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/dave/dst"
	"github.com/dave/dst/decorator"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// GenerateUseCaseInput synthesizes the <Name>Input struct of a use case: one field per input, in
// uc.Inputs order, one predicate method per invariant, and, when there are invariants, a Validate
// method that returns an error for the first invariant that does not hold. The struct and its
// methods are one symbol. The standard library packages the invariants use are imported.
func (e *Editor) GenerateUseCaseInput(uc *ir.UseCase) error {
	name := uc.Name + "Input"
	r := &goRenderer{recv: "in", imports: make(map[string]bool)}
	var b strings.Builder
	fmt.Fprintf(&b, "// %s holds the inputs of %s.\ntype %s struct {\n", name, uc.Name, name)
	for _, in := range uc.Inputs {
		fmt.Fprintf(&b, "\t%s %s\n", ir.GoName(in.Name), goType(in.Type))
	}
	b.WriteString("}\n")

	for _, inv := range uc.Invariants {
		expr, _ := r.expr(inv.Expr)
		method := ir.GoName(inv.Name)
		fmt.Fprintf(&b, "\n// %s reports whether the invariant %s holds: %s\nfunc (in %s) %s() bool {\n\treturn %s\n}\n",
			method, inv.Name, strings.Join(strings.Fields(inv.CEL), " "), name, method, expr)
	}

	if len(uc.Invariants) > 0 {
		r.imports["errors"] = true
		fmt.Fprintf(&b, "\n// Validate returns an error for the first invariant, in name order, that does not hold.\n"+
			"func (in %s) Validate() error {\n", name)
		for _, inv := range uc.Invariants {
			fmt.Fprintf(&b, "\tif !in.%s() {\n\t\treturn errors.New(%s)\n\t}\n",
				ir.GoName(inv.Name), strconv.Quote("invariant "+inv.Name+" does not hold"))
		}
		b.WriteString("\treturn nil\n}\n")
	}
	if r.err != nil {
		return r.err
	}
	return e.appendSource(b.String(), r.imports)
}

// GenerateUseCaseInputTest synthesizes Test<Name>Input, which runs one subtest per invariant case.
// Each subtest builds the <Name>Input from the case's values, checks that each predicate returns
// the result CEL gave, and that Validate fails exactly when an invariant does not hold. The test
// lives outside the application package, which is imported from <modulePath>/application.
func (e *Editor) GenerateUseCaseInputTest(uc *ir.UseCase, modulePath string) error {
	name := uc.Name + "Input"
	var b strings.Builder
	fmt.Fprintf(&b, "// Test%s checks that each invariant gives the result CEL gives for each scenario's inputs.\n"+
		"func Test%s(t *testing.T) {\n", name, name)
	for _, c := range uc.InvariantCases {
		fmt.Fprintf(&b, "\tt.Run(%s, func(t *testing.T) {\n\t\tin := application.%s{\n", strconv.Quote(c.Scenario), name)
		for _, in := range uc.Inputs {
			v, ok := c.Values[in.Name]
			if !ok {
				v = zeroValue(in.Type)
			}
			fmt.Fprintf(&b, "\t\t\t%s: %s,\n", ir.GoName(in.Name), goLiteral(v))
		}
		b.WriteString("\t\t}\n")
		valid := true
		for _, inv := range uc.Invariants {
			method := ir.GoName(inv.Name)
			if c.Holds[inv.Name] {
				fmt.Fprintf(&b, "\t\tif !in.%s() {\n\t\t\tt.Error(%s)\n\t\t}\n", method, strconv.Quote("expected invariant "+inv.Name+" to hold"))
			} else {
				valid = false
				fmt.Fprintf(&b, "\t\tif in.%s() {\n\t\t\tt.Error(%s)\n\t\t}\n", method, strconv.Quote("expected invariant "+inv.Name+" not to hold"))
			}
		}
		if valid {
			b.WriteString("\t\tif err := in.Validate(); err != nil {\n\t\t\tt.Errorf(\"expected Validate to succeed, got %v\", err)\n\t\t}\n")
		} else {
			b.WriteString("\t\tif err := in.Validate(); err == nil {\n\t\t\tt.Error(\"expected Validate to fail\")\n\t\t}\n")
		}
		b.WriteString("\t})\n")
	}
	b.WriteString("}\n")
	return e.appendSource(b.String(), map[string]bool{modulePath + "/application": true, "testing": true})
}

// appendSource parses generated declarations, appends them to the file, and imports the packages.
func (e *Editor) appendSource(src string, imports map[string]bool) error {
	f, err := decorator.Parse("package generated\n\n" + src)
	if err != nil {
		// Unreachable unless a generator has a bug.
		return fmt.Errorf("generated invalid Go: %w\n%s", err, src)
	}
	for _, imp := range slices.Sorted(maps.Keys(imports)) {
		e.EnsureImport(imp, "")
	}
	for _, decl := range f.Decls {
		decl.Decorations().Before = dst.EmptyLine
		e.File.Decls = append(e.File.Decls, decl)
	}
	return nil
}

func goType(t ir.ValueType) string {
	switch t {
	case ir.TypeInt:
		return "int64"
	case ir.TypeDouble:
		return "float64"
	case ir.TypeBool:
		return "bool"
	default:
		return "string"
	}
}

func zeroValue(t ir.ValueType) any {
	switch t {
	case ir.TypeInt:
		return int64(0)
	case ir.TypeDouble:
		return 0.0
	case ir.TypeBool:
		return false
	default:
		return ""
	}
}

// goLiteral renders a bool, int64, float64 or string as a Go literal. Doubles keep a decimal point
// or an exponent, so they read as floats.
func goLiteral(v any) string {
	switch v := v.(type) {
	case bool:
		return strconv.FormatBool(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case float64:
		s := strconv.FormatFloat(v, 'g', -1, 64)
		if !strings.ContainsAny(s, ".e") {
			s += ".0"
		}
		return s
	case string:
		return strconv.Quote(v)
	case map[string]string:
		// A scenario's record.
		entries := make([]string, 0, len(v))
		for _, k := range slices.Sorted(maps.Keys(v)) {
			entries = append(entries, strconv.Quote(k)+": "+strconv.Quote(v[k]))
		}
		return "map[string]string{" + strings.Join(entries, ", ") + "}"
	}
	// Unreachable: invariant values and literals only have the types above.
	return fmt.Sprintf("%#v", v)
}

// Go operator precedences, from loosest to tightest.
const (
	goPrecOr = iota + 1
	goPrecAnd
	goPrecCmp
	goPrecAdd
	goPrecMul
	goPrecUnary
	goPrecPrimary
)

var goBinaryOps = map[ir.Op]struct {
	token string
	prec  int
}{
	ir.OpOr:  {"||", goPrecOr},
	ir.OpAnd: {"&&", goPrecAnd},
	ir.OpEq:  {"==", goPrecCmp},
	ir.OpNe:  {"!=", goPrecCmp},
	ir.OpLt:  {"<", goPrecCmp},
	ir.OpLe:  {"<=", goPrecCmp},
	ir.OpGt:  {">", goPrecCmp},
	ir.OpGe:  {">=", goPrecCmp},
	ir.OpAdd: {"+", goPrecAdd},
	ir.OpSub: {"-", goPrecAdd},
	ir.OpMul: {"*", goPrecMul},
}

var goStringFuncs = map[ir.Op]string{
	ir.OpStartsWith: "strings.HasPrefix",
	ir.OpEndsWith:   "strings.HasSuffix",
	ir.OpContains:   "strings.Contains",
}

// goRenderer renders invariant expressions as Go over the receiver in, and records the packages
// they use.
type goRenderer struct {
	// recv names the receiver whose fields the expressions read: in for use case inputs.
	recv    string
	imports map[string]bool
	// vars holds the Go expression of each step result, by step name.
	vars map[string]string
	// err is set when an expression holds an operation the renderer doesn't know.
	err error
}

// expr returns the Go source of e and its precedence.
func (r *goRenderer) expr(e ir.Expr) (string, int) {
	if op, ok := goBinaryOps[e.Op]; ok {
		left, leftPrec := r.expr(e.Args[0])
		if leftPrec < op.prec {
			left = "(" + left + ")"
		}
		right, rightPrec := r.expr(e.Args[1])
		// Go operators are left-associative, so a right operand of equal precedence needs
		// parentheses, unless both are the same associative && or ||.
		associative := (e.Op == ir.OpAnd || e.Op == ir.OpOr) && e.Args[1].Op == e.Op
		if rightPrec < op.prec || (rightPrec == op.prec && !associative) {
			right = "(" + right + ")"
		}
		return left + " " + op.token + " " + right, op.prec
	}
	if fn, ok := goStringFuncs[e.Op]; ok {
		r.imports["strings"] = true
		s, _ := r.expr(e.Args[0])
		sub, _ := r.expr(e.Args[1])
		return fn + "(" + s + ", " + sub + ")", goPrecPrimary
	}

	switch e.Op {
	case ir.OpLiteral:
		s := goLiteral(e.Value)
		if strings.HasPrefix(s, "-") {
			return s, goPrecUnary
		}
		return s, goPrecPrimary
	case ir.OpInput:
		name, _ := e.Value.(string)
		return r.recv + "." + ir.GoName(name), goPrecPrimary
	case ir.OpVar:
		name, _ := e.Value.(string)
		v, ok := r.vars[name]
		if !ok {
			// Unreachable: the provider only lets expressions use earlier steps' results.
			r.err = fmt.Errorf("step %q has no result here", name)
			return "nil", goPrecPrimary
		}
		if strings.HasPrefix(v, "*") {
			return v, goPrecUnary
		}
		return v, goPrecPrimary
	case ir.OpNot, ir.OpNeg:
		token := "!"
		if e.Op == ir.OpNeg {
			token = "-"
		}
		operand, prec := r.expr(e.Args[0])
		// "--" is the decrement operator, so a negated negative needs parentheses.
		if prec < goPrecUnary || (token == "-" && strings.HasPrefix(operand, "-")) {
			operand = "(" + operand + ")"
		}
		return token + operand, goPrecUnary
	case ir.OpCond:
		cond, _ := r.expr(e.Args[0])
		then, _ := r.expr(e.Args[1])
		otherwise, _ := r.expr(e.Args[2])
		return fmt.Sprintf("func() %s {\n\tif %s {\n\t\treturn %s\n\t}\n\treturn %s\n}()",
			goType(e.Type), cond, then, otherwise), goPrecPrimary
	case ir.OpSize:
		r.imports["unicode/utf8"] = true
		s, _ := r.expr(e.Args[0])
		return "int64(utf8.RuneCountInString(" + s + "))", goPrecPrimary
	case ir.OpIn:
		r.imports["slices"] = true
		elem, _ := r.expr(e.Args[0])
		items := make([]string, 0, len(e.Args)-1)
		for _, arg := range e.Args[1:] {
			item, _ := r.expr(arg)
			items = append(items, item)
		}
		return "slices.Contains([]" + goType(e.Args[0].Type) + "{" + strings.Join(items, ", ") + "}, " + elem + ")", goPrecPrimary
	case ir.OpMap:
		entries := make([]string, 0, len(e.Args)/2)
		for i := 0; i+1 < len(e.Args); i += 2 {
			key, _ := r.expr(e.Args[i])
			value, _ := r.expr(e.Args[i+1])
			entries = append(entries, key+": "+value)
		}
		return "map[string]string{" + strings.Join(entries, ", ") + "}", goPrecPrimary
	}
	// Unreachable: the validator only produces the operations above.
	r.err = fmt.Errorf("unsupported invariant operation %q", e.Op)
	return "false", goPrecPrimary
}
