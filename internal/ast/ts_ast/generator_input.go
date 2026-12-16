// Copyright matttrach 2026

package ts_ast

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// valueImport is a named value import added beside generated statements.
type valueImport struct {
	Name            string `json:"name"`
	ModuleSpecifier string `json:"moduleSpecifier"`
}

// appendStatements adds generated top-level statements to the end of the file, creating it when
// it is missing, and adds the value imports they need.
func appendStatements(filepath string, statements string, imports []valueImport) error {
	return appendWithImports(filepath, statements, imports, nil)
}

// appendWithImports is appendStatements with type-only imports as well, for types such as
// interfaces that do not exist at runtime.
func appendWithImports(filepath string, statements string, imports []valueImport, typeImports []valueImport) error {
	if imports == nil {
		imports = []valueImport{}
	}
	if typeImports == nil {
		typeImports = []valueImport{}
	}
	return callSidecar("AppendStatements", map[string]interface{}{
		"filePath":     filepath,
		"statements":   statements,
		"valueImports": imports,
		"typeImports":  typeImports,
	}, nil)
}

// GenerateUseCaseInput adds the exported <Name>Input class of a use case: one readonly property
// per input, in uc.Inputs order, set by a constructor that takes them as one object; one predicate
// method per invariant; and, when there are invariants, a validate method that throws an Error for
// the first invariant that does not hold. The class is added without checking for an existing one,
// so callers remove the symbol first.
func GenerateUseCaseInput(filepath string, uc *ir.UseCase) error {
	src, err := renderUseCaseInput(uc)
	if err != nil {
		return err
	}
	return appendStatements(filepath, src, nil)
}

// GenerateUseCaseInputTest adds a describe("<Name>Input") block with one test per invariant case.
// Each test builds the <Name>Input from the case's values, checks that each predicate returns the
// result CEL gave, and that validate throws exactly when an invariant does not hold. The class is
// imported from ./<Name>.ts. The block is added without checking for an existing one, so callers
// remove the symbol first.
func GenerateUseCaseInputTest(filepath string, uc *ir.UseCase) error {
	name := uc.Name + "Input"
	return appendStatements(filepath, renderUseCaseInputTest(uc), []valueImport{{Name: name, ModuleSpecifier: "./" + uc.Name + ".ts"}})
}

func renderUseCaseInput(uc *ir.UseCase) (string, error) {
	name := uc.Name + "Input"
	r := &tsRenderer{}
	var b strings.Builder
	fmt.Fprintf(&b, "/** %s holds the inputs of %s. */\nexport class %s {\n", name, uc.Name, name)
	for _, in := range uc.Inputs {
		fmt.Fprintf(&b, "    readonly %s: %s;\n", ir.TSName(in.Name), tsType(in.Type))
	}

	var members []string
	if len(uc.Inputs) > 0 {
		var m strings.Builder
		params := make([]string, 0, len(uc.Inputs))
		for _, in := range uc.Inputs {
			params = append(params, ir.TSName(in.Name)+": "+tsType(in.Type))
		}
		fmt.Fprintf(&m, "    constructor(init: { %s }) {\n", strings.Join(params, "; "))
		for _, in := range uc.Inputs {
			fmt.Fprintf(&m, "        this.%s = init.%s;\n", ir.TSName(in.Name), ir.TSName(in.Name))
		}
		m.WriteString("    }\n")
		members = append(members, m.String())
	}
	for _, inv := range uc.Invariants {
		expr, _ := r.expr(inv.Expr)
		method := ir.TSName(inv.Name)
		cel := strings.ReplaceAll(strings.Join(strings.Fields(inv.CEL), " "), "*/", `*\/`)
		members = append(members, fmt.Sprintf("    /** %s reports whether the invariant %s holds: %s */\n    %s(): boolean {\n        return %s;\n    }\n",
			method, inv.Name, cel, method, expr))
	}
	if len(uc.Invariants) > 0 {
		var m strings.Builder
		m.WriteString("    /** validate throws an Error for the first invariant, in name order, that does not hold. */\n    validate(): void {\n")
		for _, inv := range uc.Invariants {
			fmt.Fprintf(&m, "        if (!this.%s()) {\n            throw new Error(%s);\n        }\n",
				ir.TSName(inv.Name), tsString("invariant "+inv.Name+" does not hold"))
		}
		m.WriteString("    }\n")
		members = append(members, m.String())
	}

	if len(uc.Inputs) > 0 && len(members) > 0 {
		b.WriteString("\n")
	}
	b.WriteString(strings.Join(members, "\n"))
	b.WriteString("}\n")
	if r.err != nil {
		return "", r.err
	}
	return b.String(), nil
}

func renderUseCaseInputTest(uc *ir.UseCase) string {
	name := uc.Name + "Input"
	var b strings.Builder
	fmt.Fprintf(&b, "describe(%s, () => {\n", tsString(name))
	for _, c := range uc.InvariantCases {
		fmt.Fprintf(&b, "    it(%s, () => {\n", tsString(c.Scenario))
		if len(uc.Inputs) == 0 {
			fmt.Fprintf(&b, "        const input = new %s();\n", name)
		} else {
			fields := make([]string, 0, len(uc.Inputs))
			for _, in := range uc.Inputs {
				v, ok := c.Values[in.Name]
				if !ok {
					v = zeroValue(in.Type)
				}
				fields = append(fields, ir.TSName(in.Name)+": "+tsLiteral(v))
			}
			fmt.Fprintf(&b, "        const input = new %s({ %s });\n", name, strings.Join(fields, ", "))
		}
		valid := true
		for _, inv := range uc.Invariants {
			method := ir.TSName(inv.Name)
			if c.Holds[inv.Name] {
				fmt.Fprintf(&b, "        if (!input.%s()) {\n            throw new Error(%s);\n        }\n",
					method, tsString("expected invariant "+inv.Name+" to hold"))
			} else {
				valid = false
				fmt.Fprintf(&b, "        if (input.%s()) {\n            throw new Error(%s);\n        }\n",
					method, tsString("expected invariant "+inv.Name+" not to hold"))
			}
		}
		b.WriteString("        let failed = false;\n        try {\n            input.validate();\n        } catch {\n            failed = true;\n        }\n")
		if valid {
			b.WriteString("        if (failed) {\n            throw new Error(\"expected validate to succeed\");\n        }\n")
		} else {
			b.WriteString("        if (!failed) {\n            throw new Error(\"expected validate to fail\");\n        }\n")
		}
		b.WriteString("    });\n")
	}
	b.WriteString("});\n")
	return b.String()
}

func tsType(t ir.ValueType) string {
	switch t {
	case ir.TypeInt, ir.TypeDouble:
		return "number"
	case ir.TypeBool:
		return "boolean"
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

// tsString renders s as a double-quoted string literal.
func tsString(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	// Encoding a string can't fail.
	_ = enc.Encode(s)
	return strings.TrimSuffix(buf.String(), "\n")
}

// tsLiteral renders a bool, int64, float64 or string as a TypeScript literal.
func tsLiteral(v any) string {
	switch v := v.(type) {
	case bool:
		return strconv.FormatBool(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case float64:
		return strconv.FormatFloat(v, 'g', -1, 64)
	case string:
		return tsString(v)
	case map[string]string:
		// A scenario's record; the parentheses keep it an object as an arrow function's body.
		entries := make([]string, 0, len(v))
		for _, k := range slices.Sorted(maps.Keys(v)) {
			entries = append(entries, tsString(k)+": "+tsString(v[k]))
		}
		if len(entries) == 0 {
			return "({})"
		}
		return "({ " + strings.Join(entries, ", ") + " })"
	}
	// Unreachable: invariant values and literals only have the types above.
	return fmt.Sprintf("%v", v)
}

// TypeScript operator precedences, from loosest to tightest, as numbered by MDN.
const (
	tsPrecCond     = 2
	tsPrecOr       = 3
	tsPrecAnd      = 4
	tsPrecEquality = 8
	tsPrecRelation = 9
	tsPrecAdd      = 11
	tsPrecMul      = 12
	tsPrecUnary    = 14
	tsPrecPrimary  = 17
)

var tsBinaryOps = map[ir.Op]struct {
	token string
	prec  int
}{
	ir.OpOr:  {"||", tsPrecOr},
	ir.OpAnd: {"&&", tsPrecAnd},
	ir.OpEq:  {"===", tsPrecEquality},
	ir.OpNe:  {"!==", tsPrecEquality},
	ir.OpLt:  {"<", tsPrecRelation},
	ir.OpLe:  {"<=", tsPrecRelation},
	ir.OpGt:  {">", tsPrecRelation},
	ir.OpGe:  {">=", tsPrecRelation},
	ir.OpAdd: {"+", tsPrecAdd},
	ir.OpSub: {"-", tsPrecAdd},
	ir.OpMul: {"*", tsPrecMul},
}

var tsStringMethods = map[ir.Op]string{
	ir.OpStartsWith: "startsWith",
	ir.OpEndsWith:   "endsWith",
	ir.OpContains:   "includes",
}

// tsRenderer renders invariant expressions as TypeScript over this, and step expressions over
// the execute method's input and step variables.
type tsRenderer struct {
	// recv holds the inputs: "this" when empty.
	recv string
	// inputs, when set, maps each input to its TypeScript source instead, as presenters render
	// their entity's fields; an input it doesn't hold is an error.
	inputs map[string]string
	// vars maps each step bound so far to the variable holding its result.
	vars map[string]string
	// err is set when an expression holds an operation the renderer doesn't know, or a step
	// that isn't bound.
	err error
}

// expr returns the TypeScript source of e and its precedence.
func (r *tsRenderer) expr(e ir.Expr) (string, int) {
	if op, ok := tsBinaryOps[e.Op]; ok {
		left, leftPrec := r.expr(e.Args[0])
		if leftPrec < op.prec {
			left = "(" + left + ")"
		}
		right, rightPrec := r.expr(e.Args[1])
		// The operators are left-associative, so a right operand of equal precedence needs
		// parentheses, unless both are the same associative && or ||.
		associative := (e.Op == ir.OpAnd || e.Op == ir.OpOr) && e.Args[1].Op == e.Op
		if rightPrec < op.prec || (rightPrec == op.prec && !associative) {
			right = "(" + right + ")"
		}
		return left + " " + op.token + " " + right, op.prec
	}
	if method, ok := tsStringMethods[e.Op]; ok {
		s, prec := r.expr(e.Args[0])
		if prec < tsPrecPrimary {
			s = "(" + s + ")"
		}
		sub, _ := r.expr(e.Args[1])
		return s + "." + method + "(" + sub + ")", tsPrecPrimary
	}

	switch e.Op {
	case ir.OpLiteral:
		s := tsLiteral(e.Value)
		if strings.HasPrefix(s, "-") {
			return s, tsPrecUnary
		}
		return s, tsPrecPrimary
	case ir.OpInput:
		name, _ := e.Value.(string)
		if r.inputs != nil {
			src, ok := r.inputs[name]
			if !ok {
				r.err = fmt.Errorf("input %q is not declared", name)
				return "undefined", tsPrecPrimary
			}
			return src, tsPrecPrimary
		}
		recv := r.recv
		if recv == "" {
			recv = "this"
		}
		return recv + "." + ir.TSName(name), tsPrecPrimary
	case ir.OpVar:
		name, _ := e.Value.(string)
		v, ok := r.vars[name]
		if !ok {
			r.err = fmt.Errorf("step %q is used before it returns a value", name)
			return "undefined", tsPrecPrimary
		}
		return v, tsPrecPrimary
	case ir.OpNot, ir.OpNeg:
		token := "!"
		if e.Op == ir.OpNeg {
			token = "-"
		}
		operand, prec := r.expr(e.Args[0])
		// "--" is the decrement operator, so a negated negative needs parentheses.
		if prec < tsPrecUnary || (token == "-" && strings.HasPrefix(operand, "-")) {
			operand = "(" + operand + ")"
		}
		return token + operand, tsPrecUnary
	case ir.OpCond:
		parts := make([]string, 3)
		for i, arg := range e.Args {
			s, prec := r.expr(arg)
			if prec <= tsPrecCond {
				s = "(" + s + ")"
			}
			parts[i] = s
		}
		return parts[0] + " ? " + parts[1] + " : " + parts[2], tsPrecCond
	case ir.OpSize:
		s, prec := r.expr(e.Args[0])
		if e.Args[0].Type == ir.TypeStringList {
			if prec < tsPrecPrimary {
				s = "(" + s + ")"
			}
			return s + ".length", tsPrecPrimary
		}
		// Spreading a string iterates its code points, which is what CEL's size counts.
		return "[..." + s + "].length", tsPrecPrimary
	case ir.OpJoin:
		list, prec := r.expr(e.Args[0])
		if prec < tsPrecPrimary {
			list = "(" + list + ")"
		}
		sep, _ := r.expr(e.Args[1])
		return list + ".join(" + sep + ")", tsPrecPrimary
	case ir.OpIn:
		elem, _ := r.expr(e.Args[0])
		items := make([]string, 0, len(e.Args)-1)
		for _, arg := range e.Args[1:] {
			item, _ := r.expr(arg)
			items = append(items, item)
		}
		return "[" + strings.Join(items, ", ") + "].includes(" + elem + ")", tsPrecPrimary
	case ir.OpMap:
		entries := make([]string, 0, len(e.Args)/2)
		for i := 0; i+1 < len(e.Args); i += 2 {
			key, _ := r.expr(e.Args[i])
			value, _ := r.expr(e.Args[i+1])
			entries = append(entries, key+": "+value)
		}
		return "{ " + strings.Join(entries, ", ") + " }", tsPrecPrimary
	}
	// Unreachable: the validator only produces the operations above.
	r.err = fmt.Errorf("unsupported invariant operation %q", e.Op)
	return "false", tsPrecPrimary
}
