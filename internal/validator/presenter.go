// Copyright matttrach 2026

package validator

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/types"
	"github.com/google/cel-go/common/types/ref"
	"github.com/google/cel-go/common/types/traits"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// The overloads of the join function presenter expressions can call on a list(string) field.
const (
	overloadJoin       = "list_join"
	overloadJoinString = "list_join_string"
)

// presenterSite is the CEL variable holding the site's URL, without a trailing slash.
const presenterSite = "site"

// fixtureSite is the site URL a presenter's generated spec uses. The spec passes it with a
// trailing slash, which the presenter removes.
const fixtureSite = "https://example.test"

// PresenterConfig is the configuration of an arch_presenter.
type PresenterConfig struct {
	Name    string
	UseCase string
	Output  string
	// Entity is the entity each record is decoded into, with its fields.
	Entity ir.Entity
	// IDKey is the record key holding the id; "" means id.
	IDKey  string
	SortBy string
	Source *ir.PresenterSource
	Views  []ViewConfig
}

// ViewConfig is the configuration of one view of an arch_presenter.
type ViewConfig struct {
	Name    string
	Kind    string // "" means list
	GroupBy string
	SortBy  string
	Params  map[string]string
	Fields  map[string]string
	Items   map[string]string
	JSONLD  *JSONLDConfig
	Sources []ir.SitemapSource
}

// JSONLDConfig is the structured data of a view's rows.
type JSONLDConfig struct {
	Kind   string
	Fields map[string]string
}

var (
	pascalCase = regexp.MustCompile(`^[A-Z][A-Za-z0-9]*$`)
	routeParam = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	envVarName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// reservedVars are words a presenter's entity variable can't be, in CEL or TypeScript.
var reservedVars = map[string]bool{
	"as": true, "break": true, "case": true, "catch": true, "class": true, "const": true,
	"continue": true, "debugger": true, "default": true, "delete": true, "do": true, "else": true,
	"enum": true, "export": true, "extends": true, "false": true, "finally": true, "for": true,
	"function": true, "if": true, "implements": true, "import": true, "in": true,
	"instanceof": true, "interface": true, "let": true, "loop": true, "namespace": true,
	"new": true, "null": true, "package": true, "private": true, "protected": true,
	"public": true, "return": true, "static": true, "super": true, "switch": true, "this": true,
	"throw": true, "true": true, "try": true, "typeof": true, "var": true, "void": true,
	"while": true, "with": true, "yield": true, "site": true, "record": true, "records": true,
	"group": true, "items": true, "row": true, "output": true,
}

// presenterEnv compiles and evaluates the CEL expressions of a presenter: over the site's URL,
// and, for the views of entities, over the entity's id and the fields CEL can use, declared as
// qualified variables such as photo.title.
type presenterEnv struct {
	env   *cel.Env
	types map[string]ir.ValueType
}

func newPresenterEnv(declared map[string]ir.ValueType) (*presenterEnv, error) {
	opts := []cel.EnvOption{
		cel.Function("join",
			cel.MemberOverload(overloadJoin, []*cel.Type{cel.ListType(cel.StringType)}, cel.StringType,
				cel.UnaryBinding(func(list ref.Val) ref.Val { return joinStrings(list, "") })),
			cel.MemberOverload(overloadJoinString, []*cel.Type{cel.ListType(cel.StringType), cel.StringType}, cel.StringType,
				cel.BinaryBinding(joinWith)),
		),
	}
	for _, name := range sortedKeys(declared) {
		t := celType(declared[name])
		if declared[name] == ir.TypeStringList {
			t = cel.ListType(cel.StringType)
		}
		opts = append(opts, cel.Variable(name, t))
	}
	env, err := cel.NewEnv(opts...)
	if err != nil {
		return nil, fmt.Errorf("failed to create CEL env: %w", err)
	}
	return &presenterEnv{env: env, types: declared}, nil
}

// joinWith joins a list of strings with a separator.
func joinWith(list, sep ref.Val) ref.Val {
	s, ok := sep.(types.String)
	if !ok {
		return types.NewErr("join: the separator is not a string")
	}
	return joinStrings(list, string(s))
}

func joinStrings(list ref.Val, sep string) ref.Val {
	lister, ok := list.(traits.Lister)
	if !ok {
		return types.NewErr("join: not a list")
	}
	var parts []string
	for it := lister.Iterator(); it.HasNext() == types.True; {
		s, ok := it.Next().(types.String)
		if !ok {
			return types.NewErr("join: not a list of strings")
		}
		parts = append(parts, string(s))
	}
	return types.String(strings.Join(parts, sep))
}

// compile type-checks a presenter expression, which must return a string, int, double or bool,
// and translates it.
func (e *presenterEnv) compile(expr string) (ir.Expr, error) {
	ast, err := e.check(expr)
	if err != nil {
		return ir.Expr{}, err
	}
	native := ast.NativeRep()
	out, err := (&translator{ast: native, inputs: e.types}).expr(native.Expr())
	if err != nil {
		return ir.Expr{}, fmt.Errorf("%s", strings.ReplaceAll(err.Error(), "in invariants", "in presenter expressions"))
	}
	return out, nil
}

func (e *presenterEnv) check(expr string) (*cel.Ast, error) {
	if strings.TrimSpace(expr) == "" {
		return nil, fmt.Errorf("CEL expression is empty")
	}
	ast, issues := e.env.Compile(expr)
	if issues != nil && issues.Err() != nil {
		return nil, fmt.Errorf("failed to compile CEL expression: %w", issues.Err())
	}
	switch ast.OutputType().Kind() {
	case types.StringKind, types.IntKind, types.DoubleKind, types.BoolKind:
		return ast, nil
	}
	return nil, fmt.Errorf("CEL expression must return a string, int, double or bool, not %s", ast.OutputType())
}

// eval evaluates a presenter expression for the values, which hold every declared variable.
func (e *presenterEnv) eval(expr string, values map[string]any) (any, error) {
	ast, err := e.check(expr)
	if err != nil {
		return nil, err
	}
	prg, err := e.env.Program(ast)
	if err != nil {
		return nil, fmt.Errorf("failed to create CEL program: %w", err)
	}
	out, _, err := prg.Eval(values)
	if err != nil {
		return nil, fmt.Errorf("failed to evaluate CEL expression: %w", err)
	}
	return out.Value(), nil
}

// PresenterFieldType returns the value type of an entity field in a presenter's expressions:
// string, int, double and bool fields keep theirs, list(string) fields are TypeStringList, and
// false is returned for the fields expressions can't use.
func PresenterFieldType(t ir.FieldType) (ir.ValueType, bool) {
	switch t.Kind {
	case ir.KindString, ir.KindInt, ir.KindDouble, ir.KindBool:
		return ir.ValueType(t.Kind), true
	case ir.KindList:
		if t.Elem.Kind == ir.KindString {
			return ir.TypeStringList, true
		}
	}
	return "", false
}

// presenterVars returns the variables of a presenter's entity expressions: the site, the id and
// every field expressions can use.
func presenterVars(entity ir.Entity) map[string]ir.ValueType {
	v := ir.PresenterVar(entity.Name)
	vars := map[string]ir.ValueType{presenterSite: ir.TypeString, v + ".id": ir.TypeString}
	for _, f := range entity.Fields {
		if t, ok := PresenterFieldType(f.Type); ok {
			vars[v+"."+f.Name] = t
		}
	}
	return vars
}

// CompilePresenter validates an arch_presenter's configuration and compiles its expressions,
// then runs them over a fixture of records, so the generated spec can check that the generated
// TypeScript returns what the CEL means.
func CompilePresenter(cfg PresenterConfig) (ir.Presenter, error) {
	p := ir.Presenter{Name: cfg.Name, UseCase: cfg.UseCase, Output: cfg.Output, Entity: cfg.Entity, IDKey: cfg.IDKey, Source: cfg.Source}
	if p.IDKey == "" {
		p.IDKey = "id"
	}
	if err := validatePresenterNames(cfg); err != nil {
		return ir.Presenter{}, err
	}
	entityEnv, err := newPresenterEnv(presenterVars(cfg.Entity))
	if err != nil {
		return ir.Presenter{}, err
	}
	siteEnv, err := newPresenterEnv(map[string]ir.ValueType{presenterSite: ir.TypeString})
	if err != nil {
		return ir.Presenter{}, err
	}
	if cfg.SortBy != "" {
		e, err := entityEnv.compile(cfg.SortBy)
		if err != nil {
			return ir.Presenter{}, fmt.Errorf("sort_by: %w", err)
		}
		p.SortBy = &ir.ViewField{Name: "sort_by", CEL: cfg.SortBy, Expr: e}
	}

	if len(cfg.Views) == 0 {
		return ir.Presenter{}, fmt.Errorf("presenter %s has no views", cfg.Name)
	}
	seen := map[string]string{}
	for _, vc := range cfg.Views {
		if !ir.IsSnakeCase(vc.Name) {
			return ir.Presenter{}, fmt.Errorf("view %q must be snake_case, such as photo_pages", vc.Name)
		}
		method := ir.TSName(vc.Name)
		if other, ok := seen[method]; ok {
			return ir.Presenter{}, fmt.Errorf("views %q and %q both become the method %s", other, vc.Name, method)
		}
		if method == "constructor" {
			return ir.Presenter{}, fmt.Errorf("view %q collides with the TypeScript constructor", vc.Name)
		}
		seen[method] = vc.Name
		view, err := compileView(vc, entityEnv, siteEnv, p.Views)
		if err != nil {
			return ir.Presenter{}, fmt.Errorf("view %s: %w", vc.Name, err)
		}
		p.Views = append(p.Views, view)
	}

	fixture, err := presenterFixture(p, entityEnv, siteEnv)
	if err != nil {
		return ir.Presenter{}, err
	}
	p.Fixture = fixture
	return p, nil
}

func validatePresenterNames(cfg PresenterConfig) error {
	if !pascalCase.MatchString(cfg.Name) {
		return fmt.Errorf("presenter name %q must be PascalCase, such as SitePresenter", cfg.Name)
	}
	if !pascalCase.MatchString(cfg.UseCase) {
		return fmt.Errorf("use_case %q must be the PascalCase name of a use case, such as ListPhotos", cfg.UseCase)
	}
	if !ir.IsSnakeCase(cfg.Output) {
		return fmt.Errorf("output %q must be the snake_case name of a use case output, such as photos", cfg.Output)
	}
	if !pascalCase.MatchString(cfg.Entity.Name) {
		return fmt.Errorf("entity name %q must be PascalCase, such as Photo", cfg.Entity.Name)
	}
	if cfg.Entity.Name == cfg.Name {
		return fmt.Errorf("the presenter and its entity can't both be named %s", cfg.Name)
	}
	if cfg.Entity.ValueObject {
		return fmt.Errorf("entity %s is a value object; a presenter needs an entity with an id", cfg.Entity.Name)
	}
	if !ir.IsSnakeCase(cfg.Entity.Domain) {
		return fmt.Errorf("entity domain %q must be snake_case, such as photos", cfg.Entity.Domain)
	}
	if v := ir.PresenterVar(cfg.Entity.Name); reservedVars[v] {
		return fmt.Errorf("entity %s can't be presented: its variable %s is a reserved word", cfg.Entity.Name, v)
	}
	if err := ir.ValidateFields(cfg.Entity.Name, cfg.Entity.Fields); err != nil {
		return fmt.Errorf("entity %s: %w", cfg.Entity.Name, err)
	}
	if cfg.IDKey != "" && strings.TrimSpace(cfg.IDKey) != cfg.IDKey {
		return fmt.Errorf("entity id key %q must not have leading or trailing spaces", cfg.IDKey)
	}
	if s := cfg.Source; s != nil {
		if s.JSONFile == "" {
			return fmt.Errorf("source json_file must not be empty")
		}
		if !envVarName.MatchString(s.SiteURLEnv) {
			return fmt.Errorf("source site_url_env %q must be an environment variable name, such as SITE_URL", s.SiteURLEnv)
		}
	}
	return nil
}

func compileView(vc ViewConfig, entityEnv, siteEnv *presenterEnv, earlier []ir.View) (ir.View, error) {
	view := ir.View{Name: vc.Name, Kind: vc.Kind}
	if view.Kind == "" {
		view.Kind = ir.ViewList
	}
	if !slices.Contains(ir.ViewKinds, view.Kind) {
		return ir.View{}, fmt.Errorf("kind %q is not a view kind; the kinds are: %s", view.Kind, strings.Join(ir.ViewKinds, ", "))
	}

	// unset lists the attributes the kind doesn't take that are set.
	unset := func(allowed ...string) error {
		set := map[string]bool{
			"group_by": vc.GroupBy != "", "sort_by": vc.SortBy != "", "params": len(vc.Params) > 0,
			"fields": len(vc.Fields) > 0, "items": len(vc.Items) > 0, "json_ld": vc.JSONLD != nil,
			"sources": len(vc.Sources) > 0,
		}
		for _, attr := range []string{"group_by", "sort_by", "params", "fields", "items", "json_ld", "sources"} {
			if set[attr] && !slices.Contains(allowed, attr) {
				return fmt.Errorf("a %s view does not take %s", view.Kind, attr)
			}
		}
		return nil
	}

	var err error
	switch view.Kind {
	case ir.ViewList:
		if err := unset("group_by", "sort_by", "params", "fields", "items", "json_ld"); err != nil {
			return ir.View{}, err
		}
		if len(vc.Fields) == 0 && len(vc.Items) == 0 {
			return ir.View{}, fmt.Errorf("a list view needs fields or items")
		}
		if len(vc.Items) > 0 && vc.GroupBy == "" {
			return ir.View{}, fmt.Errorf("items need a group_by: each row of a grouped view holds the items of its group")
		}
		if vc.GroupBy != "" {
			e, err := entityEnv.compile(vc.GroupBy)
			if err != nil {
				return ir.View{}, fmt.Errorf("group_by: %w", err)
			}
			view.GroupBy = &ir.ViewField{Name: "group_by", CEL: vc.GroupBy, Expr: e}
		}
		if vc.SortBy != "" {
			e, err := entityEnv.compile(vc.SortBy)
			if err != nil {
				return ir.View{}, fmt.Errorf("sort_by: %w", err)
			}
			view.SortBy = &ir.ViewField{Name: "sort_by", CEL: vc.SortBy, Expr: e}
		}
		for _, name := range sortedStrings(vc.Params) {
			if !routeParam.MatchString(name) {
				return ir.View{}, fmt.Errorf("param %q must be a route parameter name, such as species", name)
			}
		}
		if view.Params, err = compileFields(entityEnv, "param", vc.Params, false, ir.TypeString); err != nil {
			return ir.View{}, err
		}
		if view.Fields, err = compileFields(entityEnv, "field", vc.Fields, true); err != nil {
			return ir.View{}, err
		}
		if view.Items, err = compileFields(entityEnv, "item", vc.Items, true); err != nil {
			return ir.View{}, err
		}
		if vc.JSONLD != nil {
			if view.JSONLD, err = compileJSONLD(entityEnv, *vc.JSONLD); err != nil {
				return ir.View{}, err
			}
		}
	case ir.ViewObject:
		if err := unset("fields"); err != nil {
			return ir.View{}, err
		}
		if len(vc.Fields) == 0 {
			return ir.View{}, fmt.Errorf("an object view needs fields")
		}
		if view.Fields, err = compileFields(siteEnv, "field", vc.Fields, true); err != nil {
			return ir.View{}, err
		}
	case ir.ViewRobotsTxt:
		if err := unset("fields"); err != nil {
			return ir.View{}, err
		}
		if _, ok := vc.Fields["sitemap"]; !ok || len(vc.Fields) != 1 {
			return ir.View{}, fmt.Errorf("a robots_txt view takes one field, sitemap: the URL of the sitemap")
		}
		if view.Fields, err = compileFields(siteEnv, "field", vc.Fields, true, ir.TypeString); err != nil {
			return ir.View{}, err
		}
	case ir.ViewSitemapXML:
		if err := unset("sources"); err != nil {
			return ir.View{}, err
		}
		if len(vc.Sources) == 0 {
			return ir.View{}, fmt.Errorf("a sitemap_xml view needs sources: the views whose rows it lists")
		}
		for _, src := range vc.Sources {
			if err := checkSitemapSource(src, earlier); err != nil {
				return ir.View{}, err
			}
		}
		view.Sources = vc.Sources
	}
	return view, nil
}

// checkSitemapSource checks that a sitemap source names an earlier list or object view, and
// string fields of it.
func checkSitemapSource(src ir.SitemapSource, earlier []ir.View) error {
	for _, v := range earlier {
		if v.Name != src.View {
			continue
		}
		if v.Kind != ir.ViewList && v.Kind != ir.ViewObject {
			return fmt.Errorf("source view %s is a %s view; a sitemap lists the rows of list and object views", v.Name, v.Kind)
		}
		for _, name := range []string{src.Loc, src.Image} {
			if name == "" && name == src.Image {
				continue
			}
			i := slices.IndexFunc(v.Fields, func(f ir.ViewField) bool { return f.Name == name })
			if i < 0 {
				return fmt.Errorf("source view %s has no field %q", v.Name, name)
			}
			if v.Fields[i].Expr.Type != ir.TypeString {
				return fmt.Errorf("source view %s field %s must be a string URL, not %s", v.Name, name, v.Fields[i].Expr.Type)
			}
		}
		return nil
	}
	return fmt.Errorf("source view %q is not a view declared before the sitemap", src.View)
}

// compileFields compiles named expressions, sorted by name. With props, the names become the
// properties of a row, so they must be snake_case and can't take the names rows use themselves.
// With want, every expression must have one of those types.
func compileFields(env *presenterEnv, what string, exprs map[string]string, props bool, want ...ir.ValueType) ([]ir.ViewField, error) {
	var fields []ir.ViewField
	seen := map[string]string{}
	for _, name := range sortedStrings(exprs) {
		if props {
			if !ir.IsSnakeCase(name) {
				return nil, fmt.Errorf("%s %q must be snake_case, such as image_src", what, name)
			}
			if name == "items" || name == "json_ld" {
				return nil, fmt.Errorf("%s %q is reserved: rows hold the items and the json_ld of a view under that name", what, name)
			}
			if other, ok := seen[ir.TSName(name)]; ok {
				return nil, fmt.Errorf("%ss %q and %q both become %s", what, other, name, ir.TSName(name))
			}
			seen[ir.TSName(name)] = name
		}
		e, err := env.compile(exprs[name])
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", what, name, err)
		}
		if len(want) > 0 && !slices.Contains(want, e.Type) {
			return nil, fmt.Errorf("%s %s must be a %s, not %s", what, name, want[0], e.Type)
		}
		fields = append(fields, ir.ViewField{Name: name, CEL: exprs[name], Expr: e})
	}
	return fields, nil
}

func compileJSONLD(env *presenterEnv, cfg JSONLDConfig) (*ir.ViewJSONLD, error) {
	if !slices.Contains(ir.JSONLDKinds, cfg.Kind) {
		return nil, fmt.Errorf("json_ld kind %q is not supported; the kinds are: %s", cfg.Kind, strings.Join(ir.JSONLDKinds, ", "))
	}
	if len(cfg.Fields) == 0 {
		return nil, fmt.Errorf("json_ld needs fields")
	}
	for name := range cfg.Fields {
		if !slices.Contains(ir.ImageObjectFields, name) {
			return nil, fmt.Errorf("json_ld field %q is not a field of %s; the fields are: %s", name, cfg.Kind, strings.Join(ir.ImageObjectFields, ", "))
		}
	}
	fields, err := compileFields(env, "json_ld field", cfg.Fields, false)
	if err != nil {
		return nil, err
	}
	for _, f := range fields {
		numeric := f.Name == "width" || f.Name == "height"
		if numeric && f.Expr.Type != ir.TypeInt && f.Expr.Type != ir.TypeDouble {
			return nil, fmt.Errorf("json_ld field %s must be an int or a double, not %s", f.Name, f.Expr.Type)
		}
		if !numeric && f.Expr.Type != ir.TypeString {
			return nil, fmt.Errorf("json_ld field %s must be a string, not %s", f.Name, f.Expr.Type)
		}
	}
	return &ir.ViewJSONLD{Kind: cfg.Kind, Fields: fields}, nil
}

func sortedStrings(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// FixtureRecords returns the records of a presenter's generated spec: three records with a
// distinct id each, whose string fields hold <field>-b, <field>-a and <field>-b, so that sorting
// moves the second record first and grouping puts the first and the third together. The second
// record leaves out the optional fields.
func FixtureRecords(entity ir.Entity, idKey string) []map[string]string {
	records := make([]map[string]string, 3)
	for i := range records {
		records[i] = map[string]string{idKey: fmt.Sprintf("%s-%d", entity.Name, i+1)}
	}
	for _, f := range entity.Fields {
		for i, rec := range records {
			if f.Optional && i == 1 {
				continue
			}
			rec[f.Name] = fixtureValue(f, i)
		}
	}
	return records
}

func fixtureValue(f ir.Field, i int) string {
	switch f.Type.Kind {
	case ir.KindString:
		return f.Name + "-" + []string{"b", "a", "b"}[i]
	case ir.KindInt:
		return []string{"20", "10", "30"}[i]
	case ir.KindDouble:
		return []string{"2.5", "1.5", "3.5"}[i]
	case ir.KindBool:
		return []string{"true", "false", "true"}[i]
	case ir.KindTime:
		return fmt.Sprintf("2026-01-0%dT00:00:00.000Z", i+1)
	case ir.KindList:
		if f.Type.Elem.Kind == ir.KindString {
			return []string{`["` + f.Name + `-1","` + f.Name + `-2"]`, `[]`, `["` + f.Name + `-3"]`}[i]
		}
		return "[]"
	case ir.KindMap:
		return "{}"
	}
	return "{}"
}

// DecodeRecord decodes a valid record into the values of a presenter's entity variables, as the
// generated presenter does: decimal numbers, bools as "true", and lists of strings from their
// JSON. It only gives the fixture's expectations, whose records are valid, so it doesn't check
// them: the generated presenter throws for a record missing a required value or with a value
// that doesn't parse. A missing optional field holds its zero value, since the expressions read
// it as such.
func DecodeRecord(entity ir.Entity, idKey string, record map[string]string) map[string]any {
	v := ir.PresenterVar(entity.Name)
	values := map[string]any{v + ".id": record[idKey]}
	for _, f := range entity.Fields {
		t, ok := PresenterFieldType(f.Type)
		if !ok {
			continue
		}
		s, set := record[f.Name]
		switch t {
		case ir.TypeInt:
			values[v+"."+f.Name] = int64(decodeNumber(s))
		case ir.TypeDouble:
			values[v+"."+f.Name] = decodeNumber(s)
		case ir.TypeBool:
			values[v+"."+f.Name] = s == "true"
		case ir.TypeStringList:
			list := []string{}
			var parsed []any
			if set && json.Unmarshal([]byte(s), &parsed) == nil {
				for _, item := range parsed {
					if s, ok := item.(string); ok {
						list = append(list, s)
					}
				}
			}
			values[v+"."+f.Name] = list
		default:
			values[v+"."+f.Name] = s
		}
	}
	return values
}

// decodeNumber parses a record's decimal number as the generated presenter does: surrounding
// spaces are ignored, and what isn't a finite number is 0. Ints are then truncated toward zero.
func decodeNumber(s string) float64 {
	n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
		return 0
	}
	return n
}

// presenterFixture runs the presenter's expressions over the fixture records.
func presenterFixture(p ir.Presenter, entityEnv, siteEnv *presenterEnv) (ir.PresenterFixture, error) {
	fx := ir.PresenterFixture{Site: fixtureSite, Records: FixtureRecords(p.Entity, p.IDKey)}
	entities := make([]map[string]any, 0, len(fx.Records))
	for _, rec := range fx.Records {
		values := DecodeRecord(p.Entity, p.IDKey, rec)
		values[presenterSite] = fixtureSite
		entities = append(entities, values)
	}
	ev := &fixtureEval{entityEnv: entityEnv, siteEnv: siteEnv}
	if p.SortBy != nil {
		sorted, err := ev.sortBy(entities, p.SortBy)
		if err != nil {
			return ir.PresenterFixture{}, fmt.Errorf("sort_by: %w", err)
		}
		entities = sorted
	}

	results := map[string]ir.ViewCase{}
	for _, view := range p.Views {
		c := ir.ViewCase{View: view.Name}
		var err error
		switch view.Kind {
		case ir.ViewList:
			c.Rows, err = ev.rows(view, entities)
		case ir.ViewObject:
			c.Object, err = ev.values(siteEnv, view.Fields, map[string]any{presenterSite: fixtureSite})
		case ir.ViewRobotsTxt:
			var values []ir.NamedValue
			values, err = ev.values(siteEnv, view.Fields, map[string]any{presenterSite: fixtureSite})
			if err == nil {
				c.Robots, _ = values[0].Value.(string)
			}
		case ir.ViewSitemapXML:
			c.Sitemap = sitemapEntries(view, results)
		}
		if err != nil {
			return ir.PresenterFixture{}, fmt.Errorf("view %s: %w", view.Name, err)
		}
		results[view.Name] = c
		fx.Views = append(fx.Views, c)
	}
	return fx, nil
}

// sitemapEntries lists the pages of a sitemap view's sources, from their expected rows.
func sitemapEntries(view ir.View, results map[string]ir.ViewCase) []ir.SitemapEntry {
	var entries []ir.SitemapEntry
	for _, src := range view.Sources {
		c := results[src.View]
		rows := make([][]ir.NamedValue, 0, len(c.Rows))
		for _, r := range c.Rows {
			rows = append(rows, r.Fields)
		}
		if c.Object != nil {
			rows = append(rows, c.Object)
		}
		for _, fields := range rows {
			e := ir.SitemapEntry{}
			for _, f := range fields {
				s, _ := f.Value.(string)
				if f.Name == src.Loc {
					e.Loc = s
				}
				if src.Image != "" && f.Name == src.Image {
					e.Image = s
				}
			}
			entries = append(entries, e)
		}
	}
	return entries
}

// fixtureEval evaluates a presenter's expressions in Go, with the semantics the generated
// TypeScript has.
type fixtureEval struct {
	entityEnv, siteEnv *presenterEnv
}

func (ev *fixtureEval) values(env *presenterEnv, fields []ir.ViewField, values map[string]any) ([]ir.NamedValue, error) {
	out := make([]ir.NamedValue, 0, len(fields))
	for _, f := range fields {
		v, err := env.eval(f.CEL, values)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Name, err)
		}
		out = append(out, ir.NamedValue{Name: f.Name, Value: v})
	}
	return out, nil
}

// sortBy sorts items stably by the value of key for each, in the order compareValues gives.
func (ev *fixtureEval) sortBy(items []map[string]any, key *ir.ViewField) ([]map[string]any, error) {
	keys := make([]any, len(items))
	for i, item := range items {
		k, err := ev.entityEnv.eval(key.CEL, item)
		if err != nil {
			return nil, err
		}
		keys[i] = k
	}
	order := make([]int, len(items))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return compareValues(keys[order[a]], keys[order[b]]) < 0 })
	sorted := make([]map[string]any, len(items))
	for i, o := range order {
		sorted[i] = items[o]
	}
	return sorted, nil
}

func (ev *fixtureEval) rows(view ir.View, entities []map[string]any) ([]ir.ViewRow, error) {
	type group struct {
		first map[string]any
		items []map[string]any
	}
	var groups []*group
	if view.GroupBy == nil {
		for _, e := range entities {
			groups = append(groups, &group{first: e, items: []map[string]any{e}})
		}
	} else {
		byKey := map[any]*group{}
		for _, e := range entities {
			k, err := ev.entityEnv.eval(view.GroupBy.CEL, e)
			if err != nil {
				return nil, fmt.Errorf("group_by: %w", err)
			}
			if g, ok := byKey[k]; ok {
				g.items = append(g.items, e)
				continue
			}
			g := &group{first: e, items: []map[string]any{e}}
			byKey[k] = g
			groups = append(groups, g)
		}
	}
	if view.SortBy != nil {
		keys := make([]any, len(groups))
		for i, g := range groups {
			k, err := ev.entityEnv.eval(view.SortBy.CEL, g.first)
			if err != nil {
				return nil, fmt.Errorf("sort_by: %w", err)
			}
			keys[i] = k
		}
		order := make([]int, len(groups))
		for i := range order {
			order[i] = i
		}
		sort.SliceStable(order, func(a, b int) bool { return compareValues(keys[order[a]], keys[order[b]]) < 0 })
		sorted := make([]*group, len(groups))
		for i, o := range order {
			sorted[i] = groups[o]
		}
		groups = sorted
	}

	rows := make([]ir.ViewRow, 0, len(groups))
	for _, g := range groups {
		var row ir.ViewRow
		var err error
		if row.Params, err = ev.values(ev.entityEnv, view.Params, g.first); err != nil {
			return nil, err
		}
		if row.Fields, err = ev.values(ev.entityEnv, view.Fields, g.first); err != nil {
			return nil, err
		}
		if len(view.Items) > 0 {
			row.Items = [][]ir.NamedValue{}
			for _, item := range g.items {
				values, err := ev.values(ev.entityEnv, view.Items, item)
				if err != nil {
					return nil, err
				}
				row.Items = append(row.Items, values)
			}
		}
		if view.JSONLD != nil {
			if row.JSONLD, err = ev.values(ev.entityEnv, view.JSONLD.Fields, g.first); err != nil {
				return nil, err
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// compareValues orders two values of the same scalar type, as the generated compare does: by
// < and >, so strings by code units, false before true. Values of different types are equal.
func compareValues(a, b any) int {
	switch a := a.(type) {
	case string:
		if b, ok := b.(string); ok {
			// JavaScript compares strings by UTF-16 code units, which differs from Go's byte
			// order for characters beyond the Basic Multilingual Plane.
			return slices.Compare(utf16.Encode([]rune(a)), utf16.Encode([]rune(b)))
		}
	case int64:
		if b, ok := b.(int64); ok {
			return cmpOrdered(a, b)
		}
	case float64:
		if b, ok := b.(float64); ok {
			return cmpOrdered(a, b)
		}
	case bool:
		if b, ok := b.(bool); ok {
			switch {
			case a == b:
				return 0
			case !a:
				return -1
			}
			return 1
		}
	}
	return 0
}

func cmpOrdered[T int64 | float64](a, b T) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
