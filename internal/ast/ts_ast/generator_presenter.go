// Copyright matttrach 2026

package ts_ast

import (
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// sitemapXMLHeader opens a sitemap with the image extension, which renderSitemapXml writes.
const sitemapXMLHeader = `<?xml version="1.0" encoding="UTF-8"?>\n` +
	`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:image="http://www.google.com/schemas/sitemap-image/1.1">\n`

// GeneratePresenter adds the exported class of a presenter, presenters/<Name>.ts: its constructor
// takes the use case output and the site's URL, decodes each record of the output into the
// entity, throwing for a record that isn't a valid one, and sorts the entities; each view is a method returning the view model of a template, or
// the Response of an endpoint. With a source, a static fromSource reads the output from its JSON
// file once, and an exported object, named like the class with a lower case first letter, holds
// one function per view that calls it on fromSource(), so templates can export a view as is.
// The entity is imported from the domain. The symbols are added without checking for existing
// ones, so callers remove them first.
func GeneratePresenter(filepath string, p ir.Presenter) error {
	src, err := renderPresenter(p)
	if err != nil {
		return err
	}
	imports := []valueImport{{Name: p.Entity.Name, ModuleSpecifier: "../domain/" + p.Entity.Domain + "/" + p.Entity.Name + ".ts"}}
	if p.Source != nil {
		imports = append(imports, valueImport{Name: "readFileSync", ModuleSpecifier: "node:fs"})
	}
	return appendStatements(filepath, src, imports)
}

// GeneratePresenterTest adds a describe("<Name>") block that runs the presenter over the fixture
// records and expects, for each view, what CEL gave; checks that decode rejects records missing
// required values or with values that don't parse; checks that the use case's output type is
// what the presenter takes; and checks the hand-written renderers against fixed documents. The
// presenter is imported from ./<Name>.ts, and the use case output type, type-only, from the
// application. The block is added without checking for an existing one, so callers remove the
// symbol first.
func GeneratePresenterTest(filepath string, p ir.Presenter) error {
	return appendWithImports(filepath, renderPresenterTest(p),
		[]valueImport{{Name: p.Name, ModuleSpecifier: "./" + p.Name + ".ts"}},
		[]valueImport{{Name: ir.OutputName(p.UseCase), ModuleSpecifier: "../application/" + p.UseCase}})
}

// presenterRenderer renders a presenter's expressions over its entity variable and this.site.
type presenterRenderer struct {
	p ir.Presenter
	v string // the entity variable
	r tsRenderer
}

func newPresenterRenderer(p ir.Presenter) *presenterRenderer {
	v := ir.PresenterVar(p.Entity.Name)
	inputs := map[string]string{"site": "this.site", v + ".id": v + ".id"}
	for _, f := range p.Entity.Fields {
		src := v + "." + ir.TSName(f.Name)
		if f.Optional {
			src = "(" + src + " ?? " + presenterZero(f.Type) + ")"
		}
		inputs[v+"."+f.Name] = src
	}
	return &presenterRenderer{p: p, v: v, r: tsRenderer{inputs: inputs}}
}

// presenterZero is the value an optional field reads as when it is unset.
func presenterZero(t ir.FieldType) string {
	switch t.Kind {
	case ir.KindInt, ir.KindDouble:
		return "0"
	case ir.KindBool:
		return "false"
	case ir.KindList:
		return "[]"
	}
	return `""`
}

func (pr *presenterRenderer) expr(e ir.Expr) string {
	s, _ := pr.r.expr(e)
	return s
}

// uses reports whether any of the fields reads the entity.
func (pr *presenterRenderer) uses(fields ...ir.ViewField) bool {
	for _, f := range fields {
		if exprUses(f.Expr, pr.v+".") {
			return true
		}
	}
	return false
}

func exprUses(e ir.Expr, prefix string) bool {
	if name, ok := e.Value.(string); ok && e.Op == ir.OpInput && strings.HasPrefix(name, prefix) {
		return true
	}
	for _, arg := range e.Args {
		if exprUses(arg, prefix) {
			return true
		}
	}
	return false
}

// param is the parameter of a callback over an entity: the entity variable, or, when the fields
// don't read it, the same name with an underscore, which no unused parameter check reports.
func (pr *presenterRenderer) param(fields ...ir.ViewField) string {
	if pr.uses(fields...) {
		return pr.v
	}
	return "_" + pr.v
}

// entries renders fields as the entries of an object literal, keyed by their lower camelCase names.
func (pr *presenterRenderer) entries(fields []ir.ViewField) []string {
	entries := make([]string, 0, len(fields))
	for _, f := range fields {
		entries = append(entries, ir.TSName(f.Name)+": "+pr.expr(f.Expr))
	}
	return entries
}

// tsBlock renders an object literal with one entry per line, closed at indent.
func tsBlock(entries []string, indent string) string {
	if len(entries) == 0 {
		return "{}"
	}
	var b strings.Builder
	b.WriteString("{\n")
	for _, e := range entries {
		b.WriteString(indent + "    " + e + ",\n")
	}
	b.WriteString(indent + "}")
	return b.String()
}

// docCEL renders a CEL expression on one line, safe inside a comment.
func docCEL(cel string) string {
	return strings.ReplaceAll(strings.Join(strings.Fields(cel), " "), "*/", `*\/`)
}

func renderPresenter(p ir.Presenter) (string, error) {
	pr := newPresenterRenderer(p)
	name := p.Name
	records := "#" + ir.TSName(p.Output)
	var b strings.Builder

	fmt.Fprintf(&b, "/**\n * %s presents the %s output of %s: it decodes each record into a %s", name, p.Output, p.UseCase, p.Entity.Name)
	if p.SortBy != nil {
		fmt.Fprintf(&b, ",\n * sorts them by %s,", docCEL(p.SortBy.CEL))
	}
	b.WriteString(" and returns the view model of each view.\n */\n")
	fmt.Fprintf(&b, "export class %s {\n", name)
	b.WriteString("    /** site is the site's URL, without a trailing slash. */\n    readonly site: string;\n")
	fmt.Fprintf(&b, "    readonly %s: %s[];\n", records, p.Entity.Name)
	if p.Source != nil {
		fmt.Fprintf(&b, "    static #fromSource: %s | undefined;\n", name)
	}
	fmt.Fprintf(&b, "\n    constructor(output: { readonly %s: readonly Readonly<Record<string, string>>[] }, site: string) {\n", ir.TSName(p.Output))
	b.WriteString("        this.site = site.replace(/\\/+$/, \"\");\n")
	decoded := fmt.Sprintf("%s.decode(output.%s)", name, ir.TSName(p.Output))
	if p.SortBy != nil {
		decoded = fmt.Sprintf("%s.sortBy(%s, (%s) => %s)", name, decoded, pr.param(*p.SortBy), pr.expr(p.SortBy.Expr))
	}
	fmt.Fprintf(&b, "        this.%s = %s;\n    }\n", records, decoded)

	if p.Source != nil {
		s := p.Source
		fmt.Fprintf(&b, "\n    /**\n     * fromSource returns the presenter of the %s in %s, which it reads once, for the site at\n", p.Output, s.JSONFile)
		fmt.Fprintf(&b, "     * $%s, or %s when it is not set.\n     */\n", s.SiteURLEnv, s.SiteURL)
		fmt.Fprintf(&b, "    static fromSource(): %s {\n        if (%s.#fromSource === undefined) {\n", name, name)
		fmt.Fprintf(&b, "            const json: unknown = JSON.parse(readFileSync(%s, \"utf8\"));\n", tsString(s.JSONFile))
		fmt.Fprintf(&b, "            const records = json !== null && typeof json === \"object\" ? (json as Record<string, unknown>)[%s] : undefined;\n", tsString(p.Output))
		fmt.Fprintf(&b, "            if (!Array.isArray(records)) {\n                throw new Error(%s);\n            }\n", tsString(s.JSONFile+" has no "+p.Output+" list"))
		fmt.Fprintf(&b, "            %s.#fromSource = new %s({ %s: records as Record<string, string>[] }, process.env[%s] ?? %s);\n",
			name, name, ir.TSName(p.Output), tsString(s.SiteURLEnv), tsString(s.SiteURL))
		fmt.Fprintf(&b, "        }\n        return %s.#fromSource;\n    }\n", name)
	}

	for _, view := range p.Views {
		b.WriteString("\n")
		b.WriteString(pr.view(view, records))
	}
	b.WriteString(presenterHelpers(p))
	b.WriteString("}\n")

	if p.Source != nil {
		fmt.Fprintf(&b, "\n/** %s holds one function per view of %s.fromSource(), for templates to export or loop over. */\n", ir.PresenterConstName(name), name)
		fmt.Fprintf(&b, "export const %s = {\n", ir.PresenterConstName(name))
		for _, view := range p.Views {
			fmt.Fprintf(&b, "    %s: () => %s.fromSource().%s(),\n", ir.TSName(view.Name), name, ir.TSName(view.Name))
		}
		b.WriteString("};\n")
	}
	if pr.r.err != nil {
		return "", pr.r.err
	}
	return b.String(), nil
}

// view renders the method of a view.
func (pr *presenterRenderer) view(view ir.View, records string) string {
	name, v := pr.p.Name, pr.v
	method := ir.TSName(view.Name)
	var b strings.Builder
	switch view.Kind {
	case ir.ViewObject:
		fmt.Fprintf(&b, "    /** %s returns the %s view. */\n    %s() {\n        return %s;\n    }\n", method, view.Name, method, tsBlock(pr.entries(view.Fields), "        "))
	case ir.ViewRobotsTxt:
		fmt.Fprintf(&b, "    /** %s returns robots.txt, which allows every page and points to the sitemap. */\n", method)
		fmt.Fprintf(&b, "    %s(): Response {\n        return new Response(%s.renderRobotsTxt(%s), { headers: { \"Content-Type\": \"text/plain\" } });\n    }\n",
			method, name, pr.expr(view.Fields[0].Expr))
	case ir.ViewSitemapXML:
		fmt.Fprintf(&b, "    /** %s returns the sitemap of the pages of %s. */\n", method, sourceList(view.Sources))
		fmt.Fprintf(&b, "    %s(): Response {\n        return new Response(%s.renderSitemapXml([\n", method, name)
		for _, src := range view.Sources {
			source := pr.find(src.View)
			entry := "loc: row." + ir.TSName(src.Loc)
			if src.Image != "" {
				entry += ", image: row." + ir.TSName(src.Image)
			}
			switch {
			case source.Kind == ir.ViewObject:
				fmt.Fprintf(&b, "            ...[this.%s()].map((row) => ({ %s })),\n", ir.TSName(src.View), entry)
			case len(source.Params) > 0:
				fmt.Fprintf(&b, "            ...this.%s().map(({ props: row }) => ({ %s })),\n", ir.TSName(src.View), entry)
			default:
				fmt.Fprintf(&b, "            ...this.%s().map((row) => ({ %s })),\n", ir.TSName(src.View), entry)
			}
		}
		b.WriteString("        ]), { headers: { \"Content-Type\": \"application/xml\" } });\n    }\n")
	default: // ir.ViewList
		fmt.Fprintf(&b, "    /** %s returns the rows of the %s view: one per %s", method, view.Name, v)
		if view.GroupBy != nil {
			fmt.Fprintf(&b, " group of %s", docCEL(view.GroupBy.CEL))
		}
		if view.SortBy != nil {
			fmt.Fprintf(&b, ", sorted by %s", docCEL(view.SortBy.CEL))
		}
		b.WriteString(". */\n")
		fmt.Fprintf(&b, "    %s() {\n", method)

		rowFields := append(append(append([]ir.ViewField{}, view.Params...), view.Fields...), jsonLDFields(view)...)
		const indent = "        "
		propsIndent := indent
		if len(view.Params) > 0 {
			propsIndent += "    "
		}
		props := pr.entries(view.Fields)
		if len(view.Items) > 0 {
			props = append(props, fmt.Sprintf("items: items.map((%s) => (%s))", pr.param(view.Items...), tsBlock(pr.entries(view.Items), propsIndent+"    ")))
		}
		if view.JSONLD != nil {
			props = append(props, fmt.Sprintf("jsonLd: %s.renderImageObject(%s)", name, tsBlock(pr.entries(view.JSONLD.Fields), propsIndent+"    ")))
		}
		row := tsBlock(props, propsIndent)
		if len(view.Params) > 0 {
			row = tsBlock([]string{"params: " + tsBlock(pr.entries(view.Params), indent+"    "), "props: " + row}, indent)
		}

		var rows, callback string
		if view.GroupBy == nil {
			rows = "this." + records
			if view.SortBy != nil {
				rows = fmt.Sprintf("%s.sortBy(%s, (%s) => %s)", name, rows, pr.param(*view.SortBy), pr.expr(view.SortBy.Expr))
			}
			callback = "(" + pr.param(rowFields...) + ")"
		} else {
			fmt.Fprintf(&b, "        const groups = %s.groupBy(this.%s, (%s) => %s);\n", name, records, pr.param(*view.GroupBy), pr.expr(view.GroupBy.Expr))
			rows = "groups"
			if view.SortBy != nil {
				first := "()"
				if pr.uses(*view.SortBy) {
					first = "({ first: " + v + " })"
				}
				rows = fmt.Sprintf("%s.sortBy(groups, %s => %s)", name, first, pr.expr(view.SortBy.Expr))
			}
			var parts []string
			if pr.uses(rowFields...) {
				parts = append(parts, "first: "+v)
			}
			if len(view.Items) > 0 {
				parts = append(parts, "items")
			}
			callback = "()"
			if len(parts) > 0 {
				callback = "({ " + strings.Join(parts, ", ") + " })"
			}
		}
		fmt.Fprintf(&b, "        return %s.map(%s => (%s));\n    }\n", rows, callback, row)
	}
	return b.String()
}

func jsonLDFields(view ir.View) []ir.ViewField {
	if view.JSONLD == nil {
		return nil
	}
	return view.JSONLD.Fields
}

func (pr *presenterRenderer) find(name string) ir.View {
	for _, v := range pr.p.Views {
		if v.Name == name {
			return v
		}
	}
	return ir.View{}
}

func sourceList(sources []ir.SitemapSource) string {
	names := make([]string, 0, len(sources))
	for _, s := range sources {
		names = append(names, s.View)
	}
	return strings.Join(names, ", ")
}

// presenterHelpers renders the static helpers the presenter's constructor and views call. The
// renderers of documents are hand-written, and checked by the generated spec against fixed
// documents.
func presenterHelpers(p ir.Presenter) string {
	name := p.Name
	var b strings.Builder
	b.WriteString(`
    /** compare orders two keys by < and >: strings by UTF-16 code units, numbers, false before true. */
    static compare(a: string | number | boolean, b: string | number | boolean): number {
        return a < b ? -1 : a > b ? 1 : 0;
    }

    /** sortBy returns the items sorted by key; items with the same key keep their order. */
    static sortBy<T>(items: readonly T[], key: (item: T) => string | number | boolean): T[] {
        return [...items].sort((a, b) => ` + name + `.compare(key(a), key(b)));
    }
`)
	grouped := false
	for _, v := range p.Views {
		grouped = grouped || v.GroupBy != nil
	}
	if grouped {
		b.WriteString(`
    /** groupBy groups the items by key, in the order the groups first appear, each with its first item. */
    static groupBy<T>(items: readonly T[], key: (item: T) => string | number | boolean): { first: T; items: T[] }[] {
        const groups = new Map<string | number | boolean, { first: T; items: T[] }>();
        for (const item of items) {
            const k = key(item);
            const group = groups.get(k);
            if (group === undefined) {
                groups.set(k, { first: item, items: [item] });
            } else {
                group.items.push(item);
            }
        }
        return [...groups.values()];
    }
`)
	}

	b.WriteString(renderDecode(p))

	if p.HasView(ir.ViewSitemapXML) {
		b.WriteString(`
    /** escapeXml escapes the characters XML reserves. */
    static escapeXml(text: string): string {
        return text.replace(/[<>&'"]/g, (c) => "&#" + c.charCodeAt(0) + ";");
    }

    /** renderSitemapXml renders a sitemap of the pages, with the image of each page that has one. */
    static renderSitemapXml(pages: readonly { readonly loc: string; readonly image?: string | undefined }[]): string {
        const urls = pages.map((page) => {
            const image = page.image ? "<image:image><image:loc>" + ` + name + `.escapeXml(page.image) + "</image:loc></image:image>" : "";
            return "  <url><loc>" + ` + name + `.escapeXml(page.loc) + "</loc>" + image + "</url>\n";
        });
        return ` + tsString(strings.ReplaceAll(sitemapXMLHeader, `\n`, "\n")) + ` + urls.join("") + "</urlset>\n";
    }
`)
	}
	if p.HasView(ir.ViewRobotsTxt) {
		b.WriteString(`
    /** renderRobotsTxt renders a robots.txt that allows every page and points to the sitemap. */
    static renderRobotsTxt(sitemap: string): string {
        return "User-agent: *\nAllow: /\n\nSitemap: " + sitemap + "\n";
    }
`)
	}
	if p.HasJSONLD(ir.JSONLDImageObject) {
		b.WriteString(`
    /**
     * renderImageObject renders schema.org ImageObject structured data as JSON, leaving out the
     * fields that are unset or empty, and escaping < so a value can't close the script element.
     */
    static renderImageObject(fields: {
`)
		for _, f := range ir.ImageObjectFields {
			t := "string"
			if f == "width" || f == "height" {
				t = "number"
			}
			fmt.Fprintf(&b, "        readonly %s?: %s | undefined;\n", ir.TSName(f), t)
		}
		b.WriteString(`    }): string {
        const object: Record<string, unknown> = { "@context": "https://schema.org", "@type": "ImageObject" };
        for (const [key, value] of Object.entries({
`)
		for _, f := range ir.ImageObjectFields {
			fmt.Fprintf(&b, "            %s: fields.%s,\n", ir.TSName(f), ir.TSName(f))
		}
		b.WriteString(`        })) {
            if (value !== undefined && value !== "") {
                object[key] = value;
            }
        }
        return JSON.stringify(object).replace(/</g, "\\u003c");
    }
`)
	}
	return b.String()
}

// decodeKind is the kind of value decode parses a field's string as.
func decodeKind(t ir.FieldType) string {
	switch {
	case t.Kind == ir.KindInt:
		return "int"
	case t.Kind == ir.KindDouble:
		return "double"
	case t.Kind == ir.KindBool:
		return "bool"
	case t.Kind == ir.KindTime:
		return "time"
	case t.Kind == ir.KindList && t.Elem.Kind == ir.KindString:
		return "strings"
	case t.Kind == ir.KindList:
		return "list"
	case t.Kind == ir.KindMap || t.Kind == ir.KindRef:
		return "map"
	}
	return "string"
}

// decodeKinds lists the kinds decode can parse, in the order the parser handles them.
var decodeKinds = []string{"string", "int", "double", "bool", "time", "strings", "list", "map"}

// renderDecode renders the static decode, which checks each record and turns it into an entity
// with the entity's fromJSON, and the parsers it calls. Only the kinds the entity's fields have
// are parsed.
func renderDecode(p ir.Presenter) string {
	name := p.Name
	entity := p.Entity.Name
	used := map[string]bool{"string": true}
	entries := []string{fmt.Sprintf("id: %s.value(record, %s, \"string\", true, problems)", name, tsString(p.IDKey))}
	for _, f := range p.Entity.Fields {
		kind := decodeKind(f.Type)
		used[kind] = true
		entries = append(entries, fmt.Sprintf("%s: %s.value(record, %s, %s, %t, problems)", f.Name, name, tsString(f.Name), tsString(kind), !f.Optional))
	}
	var kinds []string
	for _, k := range decodeKinds {
		if used[k] {
			kinds = append(kinds, tsString(k))
		}
	}
	kindType := strings.Join(kinds, " | ")

	var b strings.Builder
	fmt.Fprintf(&b, `
    /**
     * decode decodes each record into a %s: decimal numbers, bools from "true" or "false", times
     * from ISO strings, and lists and maps from their JSON. It throws for a record that is not a
     * valid %s, naming the record and every required value that is missing or empty and every
     * value that doesn't parse, or why the %s's validate, if it has one, fails.
     */
    static decode(records: readonly Readonly<Record<string, string>>[]): %s[] {
        return records.map((record, index) => {
            const problems = { missing: [] as string[], invalid: [] as string[] };
            const json = {
`, entity, entity, entity, entity)
	for _, e := range entries {
		fmt.Fprintf(&b, "                %s,\n", e)
	}
	fmt.Fprintf(&b, `            };
            const errors: string[] = [];
            if (problems.missing.length > 0) {
                errors.push("missing " + problems.missing.join(", "));
            }
            if (problems.invalid.length > 0) {
                errors.push("invalid " + problems.invalid.join(", "));
            }
            if (errors.length === 0) {
                try {
                    const entity = %s.fromJSON(json);
                    if ("validate" in entity && typeof entity.validate === "function") {
                        entity.validate();
                    }
                    return entity;
                } catch (error) {
                    errors.push(error instanceof Error ? error.message : String(error));
                }
            }
            const id = record[%s];
            const label = typeof id === "string" && id !== "" ? JSON.stringify(id) : "#" + (index + 1);
            throw new Error(%s + label + %s + errors.join("; "));
        });
    }

    /**
     * value reads a record's value for a field of a kind. An unset or empty value is undefined,
     * and adds the key to problems.missing when the field is required; a value that doesn't parse
     * is undefined, and adds the key to problems.invalid.
     */
    static value(
        record: Readonly<Record<string, string>>,
        key: string,
        kind: %s,
        required: boolean,
        problems: { missing: string[]; invalid: string[] },
    ): unknown {
        const raw: unknown = record[key];
        if (raw === undefined || raw === null || raw === "") {
            if (required) {
                problems.missing.push(key);
            }
            return undefined;
        }
        const value = typeof raw === "string" ? %s.parse(raw, kind) : undefined;
        if (value === undefined) {
            problems.invalid.push(key);
        }
        return value;
    }

    /** parse parses a string as a kind of value, or returns undefined when it doesn't parse. */
    static parse(raw: string, kind: %s): unknown {
        switch (kind) {
`, entity, tsString(p.IDKey), tsString(name+": record "), tsString(" is not a valid "+entity+": "), kindType, name, kindType)
	b.WriteString(`            case "string":
                return raw;
`)
	if used["int"] {
		b.WriteString(`            case "int":
                return /^[+-]?\d+$/.test(raw) ? Number(raw) : undefined;
`)
	}
	if used["double"] {
		b.WriteString(`            case "double": {
                const n = Number(raw);
                return /^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$/.test(raw) && Number.isFinite(n) ? n : undefined;
            }
`)
	}
	if used["bool"] {
		b.WriteString(`            case "bool":
                return raw === "true" ? true : raw === "false" ? false : undefined;
`)
	}
	if used["time"] {
		b.WriteString(`            case "time":
                return Number.isNaN(Date.parse(raw)) ? undefined : raw;
`)
	}
	if used["strings"] {
		fmt.Fprintf(&b, `            case "strings": {
                const json = %s.json(raw);
                return Array.isArray(json) && json.every((item) => typeof item === "string") ? json : undefined;
            }
`, name)
	}
	if used["list"] {
		fmt.Fprintf(&b, `            case "list": {
                const json = %s.json(raw);
                return Array.isArray(json) ? json : undefined;
            }
`, name)
	}
	if used["map"] {
		fmt.Fprintf(&b, `            case "map": {
                const json = %s.json(raw);
                return json !== null && typeof json === "object" && !Array.isArray(json) ? json : undefined;
            }
`, name)
	}
	b.WriteString("        }\n    }\n")
	if used["strings"] || used["list"] || used["map"] {
		b.WriteString(`
    /** json parses JSON, or returns undefined when it isn't JSON. */
    static json(raw: string): unknown {
        try {
            return JSON.parse(raw) as unknown;
        } catch {
            return undefined;
        }
    }
`)
	}
	return b.String()
}

// badValue is a value of a field's kind that decode rejects.
func badValue(kind string) string {
	switch kind {
	case "int":
		return "1.5"
	case "double":
		return "0x10"
	case "bool":
		return "yes"
	case "time":
		return "not a time"
	case "strings":
		return `["a",1]`
	case "list":
		return "{}"
	case "map":
		return "[]"
	}
	return ""
}

// presenterDecodeTests checks decode rejects records that aren't valid entities: one missing
// its id and every required value (left out or empty), and one whose first required string is
// missing and whose other values don't parse.
func presenterDecodeTests(p ir.Presenter) string {
	name := p.Name
	entity := p.Entity.Name
	var b strings.Builder

	missingRec := map[string]string{}
	maps.Copy(missingRec, p.Fixture.Records[0])
	delete(missingRec, p.IDKey)
	missing := []string{p.IDKey}
	n := 0
	for _, f := range p.Entity.Fields {
		if f.Optional {
			continue
		}
		if n%2 == 0 {
			delete(missingRec, f.Name)
		} else {
			missingRec[f.Name] = ""
		}
		n++
		missing = append(missing, f.Name)
	}
	fmt.Fprintf(&b, "\n    it(%s, () => {\n", tsString("rejects a record missing required values"))
	fmt.Fprintf(&b, "        throws(() => new %s({ %s: [records[0]!, %s] }, %s), %s);\n    });\n",
		name, ir.TSName(p.Output), fixtureRecord(p, missingRec), tsString(p.Fixture.Site),
		tsString(name+": record #2 is not a valid "+entity+": missing "+strings.Join(missing, ", ")))

	invalidRec := map[string]string{}
	maps.Copy(invalidRec, p.Fixture.Records[0])
	var invalid []string
	dropped := ""
	for _, f := range p.Entity.Fields {
		kind := decodeKind(f.Type)
		if kind == "string" {
			if dropped == "" && !f.Optional {
				dropped = f.Name
				delete(invalidRec, f.Name)
			}
			continue
		}
		invalidRec[f.Name] = badValue(kind)
		invalid = append(invalid, f.Name)
	}
	if len(invalid) == 0 {
		return b.String()
	}
	want := name + ": record " + strconv.Quote(p.Fixture.Records[0][p.IDKey]) + " is not a valid " + entity + ": "
	if dropped != "" {
		want += "missing " + dropped + "; "
	}
	want += "invalid " + strings.Join(invalid, ", ")
	fmt.Fprintf(&b, "\n    it(%s, () => {\n", tsString("rejects a record whose values don't parse"))
	fmt.Fprintf(&b, "        throws(() => new %s({ %s: [%s] }, %s), %s);\n    });\n",
		name, ir.TSName(p.Output), fixtureRecord(p, invalidRec), tsString(p.Fixture.Site), tsString(want))
	return b.String()
}

// fixtureRecord renders a record as an object literal, its id first and then its fields in the
// entity's order.
func fixtureRecord(p ir.Presenter, rec map[string]string) string {
	keys := make([]string, 0, len(rec))
	if _, ok := rec[p.IDKey]; ok {
		keys = append(keys, p.IDKey)
	}
	for _, f := range p.Entity.Fields {
		if _, ok := rec[f.Name]; ok && f.Name != p.IDKey {
			keys = append(keys, f.Name)
		}
	}
	entries := make([]string, 0, len(keys))
	for _, k := range keys {
		entries = append(entries, tsString(k)+": "+tsString(rec[k]))
	}
	return "{ " + strings.Join(entries, ", ") + " }"
}

// renderPresenterTest renders the describe block of a presenter's spec.
func renderPresenterTest(p ir.Presenter) string {
	name := p.Name
	fx := p.Fixture
	var b strings.Builder
	fmt.Fprintf(&b, "describe(%s, () => {\n", tsString(name))
	b.WriteString(`    // same throws unless actual and expected have the same JSON form.
    function same(actual: unknown, expected: unknown): void {
        const a = JSON.stringify(actual);
        const e = JSON.stringify(expected);
        if (a !== e) {
            throw new Error("expected " + e + ", got " + a);
        }
    }

    // throws throws unless fn throws an error with the message.
    function throws(fn: () => unknown, message: string): void {
        try {
            fn();
        } catch (error) {
            same(error instanceof Error ? error.message : error, message);
            return;
        }
        throw new Error("expected an error: " + message);
    }

`)
	b.WriteString("    const records: Record<string, string>[] = [\n")
	for _, rec := range fx.Records {
		fmt.Fprintf(&b, "        %s,\n", fixtureRecord(p, rec))
	}
	b.WriteString("    ];\n")
	fmt.Fprintf(&b, "    const presenter = new %s({ %s: records }, %s);\n", name, ir.TSName(p.Output), tsString(fx.Site+"/"))

	fmt.Fprintf(&b, "\n    it(%s, () => {\n", tsString("takes the "+p.Output+" output of "+p.UseCase))
	fmt.Fprintf(&b, "        const output: Pick<%s, %s> = { %s: records };\n", ir.OutputName(p.UseCase), tsString(ir.TSName(p.Output)), ir.TSName(p.Output))
	fmt.Fprintf(&b, "        same(new %s(output, %s).site, %s);\n    });\n", name, tsString(fx.Site), tsString(fx.Site))

	for i, view := range p.Views {
		c := fx.Views[i]
		method := ir.TSName(view.Name)
		switch view.Kind {
		case ir.ViewObject:
			fmt.Fprintf(&b, "\n    it(%s, () => {\n        same(presenter.%s(), %s);\n    });\n",
				tsString("returns the "+view.Name+" view"), method, namedObject(c.Object))
		case ir.ViewRobotsTxt:
			fmt.Fprintf(&b, "\n    it(%s, async () => {\n        const response = presenter.%s();\n", tsString("returns the "+view.Name+" view"), method)
			b.WriteString("        same(response.headers.get(\"Content-Type\"), \"text/plain\");\n")
			fmt.Fprintf(&b, "        same(await response.text(), %s.renderRobotsTxt(%s));\n    });\n", name, tsString(c.Robots))
		case ir.ViewSitemapXML:
			fmt.Fprintf(&b, "\n    it(%s, async () => {\n        const response = presenter.%s();\n", tsString("returns the "+view.Name+" view"), method)
			b.WriteString("        same(response.headers.get(\"Content-Type\"), \"application/xml\");\n")
			fmt.Fprintf(&b, "        same(await response.text(), %s.renderSitemapXml([\n", name)
			for _, e := range c.Sitemap {
				if e.Image != "" {
					fmt.Fprintf(&b, "            { loc: %s, image: %s },\n", tsString(e.Loc), tsString(e.Image))
				} else {
					fmt.Fprintf(&b, "            { loc: %s },\n", tsString(e.Loc))
				}
			}
			b.WriteString("        ]));\n    });\n")
		default:
			fmt.Fprintf(&b, "\n    it(%s, () => {\n        same(presenter.%s(), [\n", tsString("returns the "+view.Name+" view"), method)
			for _, row := range c.Rows {
				var extra []string
				if len(view.Items) > 0 {
					items := make([]string, 0, len(row.Items))
					for _, item := range row.Items {
						items = append(items, namedObject(item))
					}
					extra = append(extra, "items: ["+strings.Join(items, ", ")+"]")
				}
				if view.JSONLD != nil {
					extra = append(extra, "jsonLd: "+name+".renderImageObject("+namedObject(row.JSONLD)+")")
				}
				obj := namedObject(row.Fields, extra...)
				if len(view.Params) > 0 {
					obj = "{ params: " + namedObject(row.Params) + ", props: " + obj + " }"
				}
				fmt.Fprintf(&b, "            %s,\n", obj)
			}
			b.WriteString("        ]);\n    });\n")
		}
	}
	b.WriteString(presenterDecodeTests(p))
	b.WriteString(presenterGoldenTests(p))
	b.WriteString("});\n")
	return b.String()
}

// namedObject renders values as an object literal, keyed by their lower camelCase names.
func namedObject(values []ir.NamedValue, extra ...string) string {
	entries := make([]string, 0, len(values)+len(extra))
	for _, v := range values {
		entries = append(entries, ir.TSName(v.Name)+": "+tsLiteral(v.Value))
	}
	entries = append(entries, extra...)
	if len(entries) == 0 {
		return "{}"
	}
	return "{ " + strings.Join(entries, ", ") + " }"
}

// presenterGoldenTests checks the hand-written helpers the presenter has against fixed results.
func presenterGoldenTests(p ir.Presenter) string {
	name := p.Name
	var b strings.Builder
	fmt.Fprintf(&b, `
    it("sorts stably by code units, numbers and bools", () => {
        same(%s.sortBy(["b", "a", "B", "á"], (s) => s), ["B", "a", "b", "á"]);
        same(%s.sortBy([10, 9, 100], (n) => n), [9, 10, 100]);
        same(%s.sortBy([{ k: true, i: 1 }, { k: false, i: 2 }, { k: true, i: 3 }], (o) => o.k).map((o) => o.i), [2, 1, 3]);
    });
`, name, name, name)
	if p.HasView(ir.ViewSitemapXML) {
		want := sitemapXMLHeader +
			`  <url><loc>https://example.test/?a=1&#38;b=&#60;&#39;&#34;&#62;</loc></url>\n` +
			`  <url><loc>https://example.test/p/</loc><image:image><image:loc>https://example.test/p.webp?a&#38;b</image:loc></image:image></url>\n` +
			`  <url><loc>https://example.test/q/</loc></url>\n` +
			`</urlset>\n`
		fmt.Fprintf(&b, `
    it("renders a sitemap", () => {
        same(%s.renderSitemapXml([
            { loc: "https://example.test/?a=1&b=<'\">" },
            { loc: "https://example.test/p/", image: "https://example.test/p.webp?a&b" },
            { loc: "https://example.test/q/", image: "" },
        ]), %s);
    });
`, name, tsString(strings.ReplaceAll(want, `\n`, "\n")))
	}
	if p.HasView(ir.ViewRobotsTxt) {
		fmt.Fprintf(&b, `
    it("renders robots.txt", () => {
        same(%s.renderRobotsTxt("https://example.test/sitemap.xml"), "User-agent: *\nAllow: /\n\nSitemap: https://example.test/sitemap.xml\n");
    });
`, name)
	}
	if p.HasJSONLD(ir.JSONLDImageObject) {
		fmt.Fprintf(&b, `
    it("renders an ImageObject", () => {
        same(%s.renderImageObject({ dateCreated: "2026-01-01", keywords: "", width: 640, name: "A </script> lark", height: 480, url: "https://example.test/p/" }),
            '{"@context":"https://schema.org","@type":"ImageObject","name":"A \\u003c/script> lark","url":"https://example.test/p/","width":640,"height":480,"dateCreated":"2026-01-01"}');
    });
`, name)
	}
	return b.String()
}
