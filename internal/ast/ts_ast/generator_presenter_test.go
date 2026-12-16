// Copyright matttrach 2026

package ts_ast_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ast/ts_ast"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

// presenterTSConfig checks the domain, the application and the presenters with the strictest
// options and Node's types, like a scaffolded project installs.
func presenterTSConfig(t *testing.T) string {
	t.Helper()
	return strings.NewReplacer(
		`"include": ["application/**/*.ts", "app/**/*.ts"]`, `"include": ["domain/**/*.ts", "application/**/*.ts", "presenters/**/*.ts", "test/**/*.ts"]`,
	).Replace(entryTSConfig(t))
}

func presenterField(t *testing.T, name, typ string, optional bool) ir.Field {
	t.Helper()
	ft, err := ir.ParseFieldType(typ)
	if err != nil {
		t.Fatal(err)
	}
	return ir.Field{Name: name, Type: ft, Optional: optional}
}

// sitePresenterConfig is a presenter like the bird photography site's, over an entity with a
// field of each kind a presenter decodes.
func sitePresenterConfig(t *testing.T) validator.PresenterConfig {
	t.Helper()
	photo := ir.Entity{Name: "Photo", Domain: "photos", Fields: []ir.Field{
		presenterField(t, "title", "string", false),
		presenterField(t, "species", "string", false),
		presenterField(t, "species_slug", "string", false),
		presenterField(t, "description", "string", true),
		presenterField(t, "keywords", "list(string)", false),
		presenterField(t, "width", "int", false),
		presenterField(t, "ratio", "double", true),
		presenterField(t, "public", "bool", false),
		presenterField(t, "taken_at", "time", true),
		presenterField(t, "tags", "map(string)", true),
		presenterField(t, "sizes", "list(int)", false),
	}}
	return validator.PresenterConfig{
		Name: "SitePresenter", UseCase: "ListPhotos", Output: "photos", Entity: photo, IDKey: "photo_id",
		SortBy: "photo.title",
		Source: &ir.PresenterSource{JSONFile: "photos.json", SiteURLEnv: "SITE_URL", SiteURL: "http://localhost:4321"},
		Views: []validator.ViewConfig{
			{Name: "home", Kind: "object", Fields: map[string]string{"canonical": "site + '/'"}},
			{
				Name: "species_tiles", GroupBy: "photo.species_slug", SortBy: "photo.species",
				Fields: map[string]string{"href": "'/birds/' + photo.species_slug + '/'", "name": "photo.species", "image_width": "photo.width"},
			},
			{
				Name: "species_pages", GroupBy: "photo.species_slug", SortBy: "photo.species",
				Params: map[string]string{"species": "photo.species_slug"},
				Fields: map[string]string{
					"title":     "photo.species",
					"canonical": "site + '/birds/' + photo.species_slug + '/'",
				},
				Items: map[string]string{
					"href":  "'/birds/' + photo.species_slug + '/' + photo.id + '/'",
					"label": "photo.title",
				},
			},
			{
				Name:   "photo_pages",
				Params: map[string]string{"species": "photo.species_slug", "photo": "photo.id"},
				Fields: map[string]string{
					"title":       "photo.title",
					"description": "photo.description",
					"canonical":   "site + '/birds/' + photo.species_slug + '/' + photo.id + '/'",
					"keywords":    "photo.keywords.join(', ')",
					"has_tags":    "size(photo.keywords) > 0",
					"ratio":       "photo.ratio * 2.0",
					"public":      "photo.public",
					"image_url":   "site + '/' + photo.id + '.webp'",
				},
				JSONLD: &validator.JSONLDConfig{Kind: "schema_org_image_object", Fields: map[string]string{
					"name":            "photo.title",
					"caption":         "photo.description != '' ? photo.description : photo.title",
					"content_url":     "site + '/' + photo.id + '.webp'",
					"encoding_format": "'image/webp'",
					"width":           "photo.width",
					"keywords":        "photo.keywords.join(', ')",
				}},
			},
			{Name: "titles", SortBy: "-photo.width", Fields: map[string]string{"title": "photo.title", "constant": "'x'"}},
			{Name: "sitemap_xml", Kind: "sitemap_xml", Sources: []ir.SitemapSource{
				{View: "home", Loc: "canonical"},
				{View: "species_pages", Loc: "canonical"},
				{View: "photo_pages", Loc: "canonical", Image: "image_url"},
			}},
			{Name: "robots_txt", Kind: "robots_txt", Fields: map[string]string{"sitemap": "site + '/sitemap.xml'"}},
		},
	}
}

// presenterTarget generates the entity, the use case's results, a presenter and its spec in a
// new target, and returns its root.
func presenterTarget(t *testing.T, p ir.Presenter) string {
	t.Helper()
	root := t.TempDir()
	writeTarget(t, root, map[string]string{
		"package.json":       `{"type": "module"}`,
		"tsconfig.json":      presenterTSConfig(t),
		"test/globals.ts":    "import { describe, it } from \"node:test\";\nObject.assign(globalThis, { describe, it });\n",
		"test/describe.d.ts": describeDTS,
		"presenters/.keep":   "",
	})
	if err := os.MkdirAll(filepath.Join(root, "domain", p.Entity.Domain), 0755); err != nil {
		t.Fatal(err)
	}
	if err := ts_ast.GenerateEntity(filepath.Join(root, "domain", p.Entity.Domain, p.Entity.Name+".ts"), p.Entity); err != nil {
		t.Fatalf("generate entity: %v", err)
	}
	records, err := ir.ParseFieldType("list(map(string))")
	if err != nil {
		t.Fatal(err)
	}
	uc := &ir.UseCase{Name: p.UseCase, Domain: p.Entity.Domain, Outputs: []ir.Output{{Name: p.Output, Type: records}}}
	if err := os.MkdirAll(filepath.Join(root, "application"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := ts_ast.GenerateUseCaseResults(filepath.Join(root, "application", p.UseCase+".ts"), uc); err != nil {
		t.Fatalf("generate use case results: %v", err)
	}
	if err := ts_ast.GeneratePresenter(filepath.Join(root, "presenters", p.Name+".ts"), p); err != nil {
		t.Fatalf("generate presenter: %v", err)
	}
	if err := ts_ast.GeneratePresenterTest(filepath.Join(root, "presenters", p.Name+".spec.ts"), p); err != nil {
		t.Fatalf("generate presenter test: %v", err)
	}
	return root
}

// runPresenterSpec runs the presenter's spec, returning its TAP output and whether it passed.
func runPresenterSpec(t *testing.T, root, name string) (string, bool) {
	t.Helper()
	cmd := exec.Command("node", "--experimental-transform-types", "--no-warnings", "--import", "./test/globals.ts",
		"--test-reporter=tap", "--test", "presenters/"+name+".spec.ts")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	return string(out), err == nil && strings.Contains(string(out), "# fail 0")
}

func TestGeneratePresenter(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	p, err := validator.CompilePresenter(sitePresenterConfig(t))
	if err != nil {
		t.Fatalf("CompilePresenter() error: %v", err)
	}
	root := presenterTarget(t, p)
	path := filepath.Join(root, "presenters", "SitePresenter.ts")
	specPath := filepath.Join(root, "presenters", "SitePresenter.spec.ts")
	src := readFile(t, path)

	t.Run("Generates the presenter", func(t *testing.T) {
		for _, want := range []string{
			`import { Photo } from "../domain/photos/Photo.ts";`,
			`import { readFileSync } from "node:fs";`,
			"export class SitePresenter {",
			"constructor(output: { readonly photos: readonly Readonly<Record<string, string>>[] }, site: string) {",
			"this.#photos = SitePresenter.sortBy(SitePresenter.decode(output.photos), (photo) => photo.title);",
			"const groups = SitePresenter.groupBy(this.#photos, (photo) => photo.speciesSlug);",
			"return SitePresenter.sortBy(groups, ({ first: photo }) => photo.species)",
			"items: items.map((photo) => ({",
			"keywords: photo.keywords.join(\", \")",
			"hasTags: photo.keywords.length > 0",
			"description: (photo.description ?? \"\")",
			"(photo.ratio ?? 0) * 2",
			"constant: \"x\"",
			"export const sitePresenter = {",
			"speciesPages: () => SitePresenter.fromSource().speciesPages(),",
			`process.env["SITE_URL"] ?? "http://localhost:4321"`,
		} {
			if !strings.Contains(src, want) {
				t.Errorf("missing %q in:\n%s", want, src)
			}
		}
	})

	t.Run("Type checks", func(t *testing.T) {
		diagnostics, err := ts_ast.TypeCheck(root, []string{"domain", "application", "presenters", "test"})
		if err != nil {
			t.Fatalf("type check: %v", err)
		}
		if len(diagnostics) > 0 {
			t.Errorf("expected no diagnostics, got:\n%s\n%s\n%s", strings.Join(diagnostics, "\n"), src, readFile(t, specPath))
		}
	})

	t.Run("The generated spec passes", func(t *testing.T) {
		out, ok := runPresenterSpec(t, root, "SitePresenter")
		if !ok || !strings.Contains(out, "# pass 14") {
			t.Errorf("expected 14 passing tests, got:\n%s\n%s\n%s", out, src, readFile(t, specPath))
		}
	})

	t.Run("fromSource reads the JSON file and the site URL", func(t *testing.T) {
		writeTarget(t, root, map[string]string{
			"photos.json": `{"photos": [{"photo_id": "p1", "title": "Lark", "species": "Lark", "species_slug": "lark", "keywords": "[\"lark\"]", "width": "640", "public": "true", "sizes": "[]"}]}`,
			"run.ts": "import { sitePresenter } from \"./presenters/SitePresenter.ts\";\n" +
				"console.log(JSON.stringify(sitePresenter.photoPages()));\n" +
				"console.log(await sitePresenter.robotsTxt().text());\n",
		})
		cmd := exec.Command("node", "--experimental-transform-types", "--no-warnings", "run.ts")
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "SITE_URL=https://birds.example/")
		out, err := cmd.CombinedOutput()
		for _, want := range []string{
			`"params":{"photo":"p1","species":"lark"}`,
			`"canonical":"https://birds.example/birds/lark/p1/"`,
			`"keywords":"lark"`,
			`Sitemap: https://birds.example/sitemap.xml`,
		} {
			if err != nil || !strings.Contains(string(out), want) {
				t.Errorf("missing %q, err=%v:\n%s", want, err, out)
			}
		}
	})

	// Each mutation breaks one thing the presenter does; the spec must catch every one.
	mutations := []struct{ name, from, to string }{
		{"No initial sort", "SitePresenter.sortBy(SitePresenter.decode(output.photos), (photo) => photo.title)", "SitePresenter.decode(output.photos)"},
		{"Unstable compare", "return a < b ? -1 : a > b ? 1 : 0;", "return a < b ? 1 : a > b ? -1 : 0;"},
		{"No grouping", "groups.get(k);", "undefined as { first: T; items: T[] } | undefined; groups.set(Symbol() as never, { first: item, items: [item] }); continue;"},
		{"No XML escaping", `"&#" + c.charCodeAt(0) + ";"`, "c"},
		{"No sitemap image", `const image = page.image ?`, `const image = false ?`},
		{"No sitemap newline", `"</urlset>\n"`, `"</urlset>"`},
		{"No Allow line", `Allow: /\n`, ``},
		{"No < escaping", `.replace(/</g, "\\u003c")`, ``},
		{"Empty JSON-LD values kept", `value !== undefined && value !== ""`, `value !== undefined`},
		{"Zero based label", `"#" + (index + 1)`, `"#" + index`},
		{"No optional default", `(photo.description ?? "")`, `photo.description`},
		{"No trailing slash trim", `site.replace(/\/+$/, "")`, `site`},
		{"Wrong content type", `"Content-Type": "application/xml"`, `"Content-Type": "text/xml"`},
	}
	// Each entity mutation breaks one rule of the fromRecord decode calls; the spec must catch those too.
	entityPath := filepath.Join(root, "domain", "photos", "Photo.ts")
	entitySrc := readFile(t, entityPath)
	entityMutations := []struct{ name, from, to string }{
		{"Numbers as strings", "Number.isSafeInteger(Number(raw)) ? Number(raw) : undefined;", "Number.isSafeInteger(Number(raw)) ? raw : undefined;"},
		{"Fractional ints", "/^[+-]?\\d+$/.test(raw) && Number.isSafeInteger(Number(raw))", "Number.isFinite(Number(raw))"},
		{"Lenient doubles", "/^[+-]?(\\d+\\.?\\d*|\\.\\d+)([eE][+-]?\\d+)?$/.test(raw) && ", ""},
		{"Lenient bools", `raw === "false" ? false : undefined`, `raw === "false" ? false : false`},
		{"Lenient times", "(isTime(raw) ? raw : undefined)", "raw"},
		{"Lists of anything", `Array.isArray(v) && v.every((v0) => typeof v0 === "string")`, "Array.isArray(v)"},
		{"Maps from arrays", "!Array.isArray(v) && Object.values(v)", "Object.values(v)"},
		{"Required as optional", `title: read("title", true, `, `title: read("title", false, `},
		{"Empty as present", `raw === null || raw === ""`, "raw === null"},
		{"Missing unnamed", `"missing " + missing.join(", ")`, `"missing"`},
		{"Invalid unnamed", `"invalid " + invalid.join(", ")`, `"invalid"`},
		{"Decoded anyway", "if (missing.length > 0 || invalid.length > 0) {", "if (false) {"},
	}
	mutate := func(name, file, original, from, to string) {
		t.Run("The spec catches: "+name, func(t *testing.T) {
			if !strings.Contains(original, from) {
				t.Fatalf("%s has no %q:\n%s", filepath.Base(file), from, original)
			}
			if err := os.WriteFile(file, []byte(strings.Replace(original, from, to, 1)), 0644); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := os.WriteFile(file, []byte(original), 0644); err != nil {
					t.Fatal(err)
				}
			}()
			if out, ok := runPresenterSpec(t, root, "SitePresenter"); ok {
				t.Errorf("expected the spec to fail, got:\n%s", out)
			}
		})
	}
	for _, m := range mutations {
		mutate(m.name, path, src, m.from, m.to)
	}
	for _, m := range entityMutations {
		mutate(m.name, entityPath, entitySrc, m.from, m.to)
	}

	t.Run("Removing the symbols empties the files", func(t *testing.T) {
		removed, empty, err := ts_ast.RemoveSymbol(specPath, p.Name)
		if err != nil || !removed || !empty {
			t.Errorf("spec: expected removed and empty, got removed=%v empty=%v err=%v", removed, empty, err)
		}
		if removed, _, err := ts_ast.RemoveSymbol(path, ir.PresenterConstName(p.Name)); err != nil || !removed {
			t.Errorf("const: expected removed, got removed=%v err=%v", removed, err)
		}
		removed, empty, err = ts_ast.RemoveSymbol(path, p.Name)
		if err != nil || !removed || !empty {
			t.Errorf("class: expected removed and empty, got removed=%v empty=%v err=%v", removed, empty, err)
		}
	})
}

func TestGeneratePresenterMinimal(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	// No source, no sort, no group, no documents: only the helpers it needs.
	cfg := validator.PresenterConfig{
		Name: "TitlePresenter", UseCase: "ListPhotos", Output: "photos",
		Entity: ir.Entity{Name: "Photo", Domain: "photos", Fields: []ir.Field{presenterField(t, "title", "string", false)}},
		Views:  []validator.ViewConfig{{Name: "titles", Fields: map[string]string{"title": "photo.title", "site": "site"}}},
	}
	p, err := validator.CompilePresenter(cfg)
	if err != nil {
		t.Fatalf("CompilePresenter() error: %v", err)
	}
	root := presenterTarget(t, p)
	src := readFile(t, filepath.Join(root, "presenters", "TitlePresenter.ts"))
	for _, unwanted := range []string{"readFileSync", "fromSource", "groupBy", "renderSitemapXml", "renderRobotsTxt", "renderImageObject", "export const"} {
		if strings.Contains(src, unwanted) {
			t.Errorf("unexpected %q in:\n%s", unwanted, src)
		}
	}
	diagnostics, err := ts_ast.TypeCheck(root, []string{"domain", "application", "presenters", "test"})
	if err != nil {
		t.Fatalf("type check: %v", err)
	}
	if len(diagnostics) > 0 {
		t.Errorf("expected no diagnostics, got:\n%s\n%s", strings.Join(diagnostics, "\n"), src)
	}
	if out, ok := runPresenterSpec(t, root, "TitlePresenter"); !ok || !strings.Contains(out, "# pass 4") {
		t.Errorf("expected 4 passing tests, got:\n%s\n%s", out, src)
	}
}

func TestGeneratePresenterValidates(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	// An entity with constraints: decode calls its fromRecord, which validates, and names the record that fails it.
	entity := constrained(t, ir.Entity{Name: "Photo", Domain: "photos", Fields: []ir.Field{
		presenterField(t, "title", "string", false),
		presenterField(t, "width", "int", false),
	}}, [3]string{"width_positive", "width > 0", "a photo needs a width"})
	cfg := validator.PresenterConfig{
		Name: "TitlePresenter", UseCase: "ListPhotos", Output: "photos", Entity: entity, IDKey: "photo_id",
		Views: []validator.ViewConfig{{Name: "titles", Fields: map[string]string{"title": "photo.title"}}},
	}
	p, err := validator.CompilePresenter(cfg)
	if err != nil {
		t.Fatalf("CompilePresenter() error: %v", err)
	}
	root := presenterTarget(t, p)
	path := filepath.Join(root, "presenters", "TitlePresenter.ts")
	src := readFile(t, path)
	if out, ok := runPresenterSpec(t, root, "TitlePresenter"); !ok {
		t.Fatalf("expected the spec to pass, got:\n%s\n%s", out, src)
	}
	writeTarget(t, root, map[string]string{
		"run.ts": "import { TitlePresenter } from \"./presenters/TitlePresenter.ts\";\n" +
			"try {\n" +
			"    new TitlePresenter({ photos: [{ photo_id: \"p1\", title: \"Lark\", width: \"0\" }] }, \"https://birds.example\");\n" +
			"    console.log(\"decoded\");\n" +
			"} catch (error) {\n" +
			"    console.log(error instanceof Error ? error.message : error);\n" +
			"}\n",
	})
	run := func() string {
		cmd := exec.Command("node", "--experimental-transform-types", "--no-warnings", "run.ts")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run: %v\n%s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	want := `TitlePresenter: record "p1" is not a valid Photo: a photo needs a width`
	if got := run(); got != want {
		t.Errorf("expected %q, got %q in:\n%s", want, got, src)
	}

	if !strings.Contains(src, "Photo.fromRecord(record, \"photo_id\")") {
		t.Errorf("expected decode to call Photo.fromRecord in:\n%s", src)
	}

	// Without fromRecord's validate call the record decodes, so the check above catches its removal.
	entityPath := filepath.Join(root, "domain", "photos", "Photo.ts")
	entitySrc := readFile(t, entityPath)
	if err := os.WriteFile(entityPath, []byte(strings.Replace(entitySrc, "entity.validate();", "", 1)), 0644); err != nil {
		t.Fatal(err)
	}
	if got := run(); got != "decoded" {
		t.Errorf("expected the record to decode without validate, got %q", got)
	}
}
