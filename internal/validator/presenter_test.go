// Copyright matttrach 2026

package validator_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

func field(t *testing.T, name, typ string, optional bool) ir.Field {
	t.Helper()
	ft, err := ir.ParseFieldType(typ)
	if err != nil {
		t.Fatalf("ParseFieldType(%q) error: %v", typ, err)
	}
	return ir.Field{Name: name, Type: ft, Optional: optional}
}

// testPhoto is an entity with one field of each kind a presenter decodes.
func testPhoto(t *testing.T) ir.Entity {
	t.Helper()
	return ir.Entity{Name: "Photo", Domain: "photos", Fields: []ir.Field{
		field(t, "title", "string", false),
		field(t, "species", "string", false),
		field(t, "description", "string", true),
		field(t, "width", "int", false),
		field(t, "ratio", "double", false),
		field(t, "public", "bool", false),
		field(t, "keywords", "list(string)", false),
		field(t, "taken_at", "time", true),
		field(t, "tags", "map(string)", true),
	}}
}

// testPresenter is a configuration with a view of each kind.
func testPresenter(t *testing.T) validator.PresenterConfig {
	t.Helper()
	return validator.PresenterConfig{
		Name: "SitePresenter", UseCase: "ListPhotos", Output: "photos",
		Entity: testPhoto(t), IDKey: "photo_id", SortBy: "photo.title",
		Source: &ir.PresenterSource{JSONFile: "photos.json", SiteURLEnv: "SITE_URL", SiteURL: "http://localhost:4321"},
		Views: []validator.ViewConfig{
			{Name: "home", Kind: "object", Fields: map[string]string{"canonical": "site + '/'"}},
			{
				Name: "species_pages", GroupBy: "photo.species", SortBy: "photo.species",
				Params: map[string]string{"species": "photo.species"},
				Fields: map[string]string{"canonical": "site + '/' + photo.species + '/'", "count_hint": "size(photo.keywords)"},
				Items:  map[string]string{"href": "'/' + photo.id + '/'", "width": "photo.width"},
			},
			{
				Name:   "photo_pages",
				Params: map[string]string{"photo": "photo.id"},
				Fields: map[string]string{
					"canonical":   "site + '/' + photo.id + '/'",
					"keywords":    "photo.keywords.join(', ')",
					"description": "photo.description != '' ? photo.description : photo.title",
					"ratio":       "photo.ratio",
					"public":      "photo.public",
					"image_url":   "site + '/' + photo.id + '.webp'",
				},
				JSONLD: &validator.JSONLDConfig{Kind: "schema_org_image_object", Fields: map[string]string{
					"name": "photo.title", "width": "photo.width", "keywords": "photo.keywords.join()",
				}},
			},
			{Name: "sitemap_xml", Kind: "sitemap_xml", Sources: []ir.SitemapSource{
				{View: "home", Loc: "canonical"},
				{View: "photo_pages", Loc: "canonical", Image: "image_url"},
			}},
			{Name: "robots_txt", Kind: "robots_txt", Fields: map[string]string{"sitemap": "site + '/sitemap.xml'"}},
		},
	}
}

func TestCompilePresenter(t *testing.T) {
	p, err := validator.CompilePresenter(testPresenter(t))
	if err != nil {
		t.Fatalf("CompilePresenter() error: %v", err)
	}
	if p.IDKey != "photo_id" || p.SortBy == nil || p.SortBy.CEL != "photo.title" {
		t.Errorf("CompilePresenter() IDKey %q, SortBy %+v", p.IDKey, p.SortBy)
	}
	if len(p.Views) != 5 {
		t.Fatalf("CompilePresenter() returned %d views, want 5", len(p.Views))
	}
	if got := p.Views[0].Kind; got != ir.ViewObject {
		t.Errorf("home kind = %q, want object", got)
	}
	species := p.Views[1]
	if species.Kind != ir.ViewList {
		t.Errorf("species_pages kind = %q, want list", species.Kind)
	}
	var names []string
	for _, f := range species.Fields {
		names = append(names, f.Name)
	}
	if diff := cmp.Diff([]string{"canonical", "count_hint"}, names); diff != "" {
		t.Errorf("species_pages fields (-want +got):\n%s", diff)
	}
	countHint := species.Fields[1].Expr
	want := node(ir.OpSize, ir.TypeInt, input("photo.keywords", ir.TypeStringList))
	if diff := cmp.Diff(want, countHint); diff != "" {
		t.Errorf("size(photo.keywords) (-want +got):\n%s", diff)
	}
	keywords := p.Views[2].Fields[3]
	if keywords.Name != "keywords" {
		t.Fatalf("photo_pages field 3 = %s, want keywords", keywords.Name)
	}
	want = node(ir.OpJoin, ir.TypeString, input("photo.keywords", ir.TypeStringList), lit(", ", ir.TypeString))
	if diff := cmp.Diff(want, keywords.Expr); diff != "" {
		t.Errorf("photo.keywords.join(', ') (-want +got):\n%s", diff)
	}
	jl := p.Views[2].JSONLD
	if jl == nil || jl.Kind != ir.JSONLDImageObject || len(jl.Fields) != 3 {
		t.Fatalf("photo_pages json_ld = %+v", jl)
	}
	want = node(ir.OpJoin, ir.TypeString, input("photo.keywords", ir.TypeStringList), lit("", ir.TypeString))
	if diff := cmp.Diff(want, jl.Fields[0].Expr); diff != "" {
		t.Errorf("photo.keywords.join() (-want +got):\n%s", diff)
	}
	if !p.HasView(ir.ViewSitemapXML) || !p.HasView(ir.ViewRobotsTxt) || !p.HasJSONLD(ir.JSONLDImageObject) {
		t.Errorf("HasView/HasJSONLD report a missing kind")
	}
}

func TestCompilePresenterFixture(t *testing.T) {
	p, err := validator.CompilePresenter(testPresenter(t))
	if err != nil {
		t.Fatalf("CompilePresenter() error: %v", err)
	}
	fx := p.Fixture
	if fx.Site != "https://example.test" || len(fx.Records) != 3 || len(fx.Views) != 5 {
		t.Fatalf("fixture = site %q, %d records, %d views", fx.Site, len(fx.Records), len(fx.Views))
	}
	nv := func(name string, v any) ir.NamedValue { return ir.NamedValue{Name: name, Value: v} }

	if diff := cmp.Diff([]ir.NamedValue{nv("canonical", "https://example.test/")}, fx.Views[0].Object); diff != "" {
		t.Errorf("home (-want +got):\n%s", diff)
	}

	// Records 1 and 3 share species-b; record 2 has species-a, so its group sorts first. Within a
	// group, entities keep the presenter's order: by title, record 2 (title-a) first, then 1, 3.
	wantSpecies := []ir.ViewRow{
		{
			Params: []ir.NamedValue{nv("species", "species-a")},
			Fields: []ir.NamedValue{nv("canonical", "https://example.test/species-a/"), nv("count_hint", int64(0))},
			Items:  [][]ir.NamedValue{{nv("href", "/Photo-2/"), nv("width", int64(10))}},
		},
		{
			Params: []ir.NamedValue{nv("species", "species-b")},
			Fields: []ir.NamedValue{nv("canonical", "https://example.test/species-b/"), nv("count_hint", int64(2))},
			Items: [][]ir.NamedValue{
				{nv("href", "/Photo-1/"), nv("width", int64(20))},
				{nv("href", "/Photo-3/"), nv("width", int64(30))},
			},
		},
	}
	if diff := cmp.Diff(wantSpecies, fx.Views[1].Rows); diff != "" {
		t.Errorf("species_pages (-want +got):\n%s", diff)
	}

	rows := fx.Views[2].Rows
	if len(rows) != 3 {
		t.Fatalf("photo_pages has %d rows, want 3", len(rows))
	}
	// Record 2 leaves out the optional description, which reads as "".
	wantFirst := ir.ViewRow{
		Params: []ir.NamedValue{nv("photo", "Photo-2")},
		Fields: []ir.NamedValue{
			nv("canonical", "https://example.test/Photo-2/"),
			nv("description", "title-a"),
			nv("image_url", "https://example.test/Photo-2.webp"),
			nv("keywords", ""),
			nv("public", false),
			nv("ratio", 1.5),
		},
		JSONLD: []ir.NamedValue{nv("keywords", ""), nv("name", "title-a"), nv("width", int64(10))},
	}
	if diff := cmp.Diff(wantFirst, rows[0]); diff != "" {
		t.Errorf("photo_pages[0] (-want +got):\n%s", diff)
	}
	if got := rows[1].Fields[3].Value; got != "keywords-1, keywords-2" {
		t.Errorf("photo_pages[1] keywords = %v", got)
	}
	if got := rows[1].Fields[1].Value; got != "description-b" {
		t.Errorf("photo_pages[1] description = %v", got)
	}

	wantSitemap := []ir.SitemapEntry{
		{Loc: "https://example.test/"},
		{Loc: "https://example.test/Photo-2/", Image: "https://example.test/Photo-2.webp"},
		{Loc: "https://example.test/Photo-1/", Image: "https://example.test/Photo-1.webp"},
		{Loc: "https://example.test/Photo-3/", Image: "https://example.test/Photo-3.webp"},
	}
	if diff := cmp.Diff(wantSitemap, fx.Views[3].Sitemap); diff != "" {
		t.Errorf("sitemap_xml (-want +got):\n%s", diff)
	}
	if got := fx.Views[4].Robots; got != "https://example.test/sitemap.xml" {
		t.Errorf("robots_txt = %q", got)
	}
}

func TestCompilePresenterSortOrders(t *testing.T) {
	testCases := []struct {
		sortBy string
		want   []string
	}{
		{"photo.title", []string{"Photo-2", "Photo-1", "Photo-3"}},
		{"photo.width", []string{"Photo-2", "Photo-1", "Photo-3"}},
		{"-photo.width", []string{"Photo-3", "Photo-1", "Photo-2"}},
		{"photo.ratio", []string{"Photo-2", "Photo-1", "Photo-3"}},
		{"photo.public", []string{"Photo-2", "Photo-1", "Photo-3"}},
		{"photo.species", []string{"Photo-2", "Photo-1", "Photo-3"}},
		{"photo.id", []string{"Photo-1", "Photo-2", "Photo-3"}},
		{"'same'", []string{"Photo-1", "Photo-2", "Photo-3"}},
	}
	for _, tc := range testCases {
		t.Run(tc.sortBy, func(t *testing.T) {
			cfg := testPresenter(t)
			cfg.SortBy = tc.sortBy
			cfg.Views = []validator.ViewConfig{{Name: "all", Fields: map[string]string{"id": "photo.id"}}}
			p, err := validator.CompilePresenter(cfg)
			if err != nil {
				t.Fatalf("CompilePresenter() error: %v", err)
			}
			var got []string
			for _, r := range p.Fixture.Views[0].Rows {
				got = append(got, fmt.Sprint(r.Fields[0].Value))
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("order (-want +got):\n%s", diff)
			}
		})
	}
}

func TestCompilePresenterErrors(t *testing.T) {
	testCases := []struct {
		name   string
		mutate func(*validator.PresenterConfig)
		want   string
	}{
		{"name", func(c *validator.PresenterConfig) { c.Name = "site_presenter" }, "must be PascalCase"},
		{"use case", func(c *validator.PresenterConfig) { c.UseCase = "list" }, "use_case"},
		{"output", func(c *validator.PresenterConfig) { c.Output = "Photos" }, "output"},
		{"entity name", func(c *validator.PresenterConfig) { c.Entity.Name = "photo" }, "entity name"},
		{"same name", func(c *validator.PresenterConfig) { c.Entity.Name = "SitePresenter" }, "can't both be named"},
		{"value object", func(c *validator.PresenterConfig) { c.Entity.ValueObject = true }, "value object"},
		{"domain", func(c *validator.PresenterConfig) { c.Entity.Domain = "Photos" }, "domain"},
		{"reserved var", func(c *validator.PresenterConfig) { c.Entity.Name = "Site" }, "reserved word"},
		{"id key", func(c *validator.PresenterConfig) { c.IDKey = " id" }, "spaces"},
		{"json file", func(c *validator.PresenterConfig) { c.Source.JSONFile = "" }, "json_file"},
		{"env var", func(c *validator.PresenterConfig) { c.Source.SiteURLEnv = "SITE-URL" }, "site_url_env"},
		{"sort by", func(c *validator.PresenterConfig) { c.SortBy = "photo.tags" }, "sort_by"},
		{"no views", func(c *validator.PresenterConfig) { c.Views = nil }, "no views"},
		{"view name", func(c *validator.PresenterConfig) { c.Views[0].Name = "Home" }, "snake_case"},
		{"view clash", func(c *validator.PresenterConfig) { c.Views[1].Name = "home" }, "both become the method"},
		{"constructor", func(c *validator.PresenterConfig) { c.Views[0].Name = "constructor" }, "constructor"},
		{"kind", func(c *validator.PresenterConfig) { c.Views[0].Kind = "html" }, "not a view kind"},
		{"object group", func(c *validator.PresenterConfig) { c.Views[0].GroupBy = "site" }, "does not take group_by"},
		{"object entity", func(c *validator.PresenterConfig) { c.Views[0].Fields["x"] = "photo.title" }, "undeclared reference"},
		{"list empty", func(c *validator.PresenterConfig) { c.Views[2].Fields = nil; c.Views[2].JSONLD = nil }, "needs fields or items"},
		{"items ungrouped", func(c *validator.PresenterConfig) { c.Views[2].Items = map[string]string{"x": "photo.id"} }, "need a group_by"},
		{"param name", func(c *validator.PresenterConfig) { c.Views[2].Params["a-b"] = "photo.id" }, "route parameter"},
		{"param type", func(c *validator.PresenterConfig) { c.Views[2].Params["photo"] = "photo.width" }, "must be a string"},
		{"field name", func(c *validator.PresenterConfig) { c.Views[2].Fields["imageUrl"] = "site" }, "snake_case"},
		{"reserved field", func(c *validator.PresenterConfig) { c.Views[2].Fields["items"] = "site" }, "reserved"},
		{"field clash", func(c *validator.PresenterConfig) {
			c.Views[2].Fields["image_url2"] = "site"
			c.Views[2].Fields["image_url_2"] = "site"
		}, "both become"},
		{"field list", func(c *validator.PresenterConfig) { c.Views[2].Fields["keywords"] = "photo.keywords" }, "must return"},
		{"list op", func(c *validator.PresenterConfig) { c.Views[2].Fields["x"] = "photo.keywords == photo.keywords" }, "lists are only supported"},
		{"list in", func(c *validator.PresenterConfig) { c.Views[2].Fields["x"] = "'a' in photo.keywords" }, "list literals"},
		{"map field", func(c *validator.PresenterConfig) { c.Views[2].Fields["x"] = "photo.tags" }, "undeclared reference"},
		{"empty expr", func(c *validator.PresenterConfig) { c.Views[2].Fields["x"] = " " }, "empty"},
		{"json_ld kind", func(c *validator.PresenterConfig) { c.Views[2].JSONLD.Kind = "person" }, "json_ld kind"},
		{"json_ld field", func(c *validator.PresenterConfig) { c.Views[2].JSONLD.Fields["author"] = "photo.title" }, "not a field of"},
		{"json_ld width", func(c *validator.PresenterConfig) { c.Views[2].JSONLD.Fields["width"] = "photo.title" }, "int or a double"},
		{"json_ld string", func(c *validator.PresenterConfig) { c.Views[2].JSONLD.Fields["name"] = "photo.width" }, "must be a string"},
		{"json_ld empty", func(c *validator.PresenterConfig) { c.Views[2].JSONLD.Fields = nil }, "needs fields"},
		{"robots fields", func(c *validator.PresenterConfig) { c.Views[4].Fields["x"] = "site" }, "one field, sitemap"},
		{"robots type", func(c *validator.PresenterConfig) { c.Views[4].Fields["sitemap"] = "size(site)" }, "must be a string"},
		{"sitemap empty", func(c *validator.PresenterConfig) { c.Views[3].Sources = nil }, "needs sources"},
		{"sitemap fields", func(c *validator.PresenterConfig) { c.Views[3].Fields = map[string]string{"x": "site"} }, "does not take fields"},
		{"sitemap later", func(c *validator.PresenterConfig) { c.Views[3].Sources[0].View = "robots_txt" }, "declared before"},
		{"sitemap kind", func(c *validator.PresenterConfig) {
			c.Views = append(c.Views, validator.ViewConfig{Name: "more", Kind: "sitemap_xml", Sources: []ir.SitemapSource{{View: "robots_txt", Loc: "sitemap"}}})
		}, "a sitemap lists"},
		{"sitemap loc", func(c *validator.PresenterConfig) { c.Views[3].Sources[0].Loc = "nope" }, "no field \"nope\""},
		{"sitemap image", func(c *validator.PresenterConfig) { c.Views[3].Sources[1].Image = "public" }, "string URL"},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testPresenter(t)
			tc.mutate(&cfg)
			_, err := validator.CompilePresenter(cfg)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("CompilePresenter() error = %v, want one containing %q", err, tc.want)
			}
		})
	}
}

func TestFixtureRecords(t *testing.T) {
	records := validator.FixtureRecords(testPhoto(t), "photo_id")
	want := []map[string]string{
		{
			"photo_id": "Photo-1", "title": "title-b", "species": "species-b", "description": "description-b",
			"width": "20", "ratio": "2.5", "public": "true", "keywords": `["keywords-1","keywords-2"]`,
			"taken_at": "2026-01-01T00:00:00.000Z", "tags": "{}",
		},
		{
			"photo_id": "Photo-2", "title": "title-a", "species": "species-a",
			"width": "10", "ratio": "1.5", "public": "false", "keywords": `[]`,
		},
		{
			"photo_id": "Photo-3", "title": "title-b", "species": "species-b", "description": "description-b",
			"width": "30", "ratio": "3.5", "public": "true", "keywords": `["keywords-3"]`,
			"taken_at": "2026-01-03T00:00:00.000Z", "tags": "{}",
		},
	}
	if diff := cmp.Diff(want, records); diff != "" {
		t.Errorf("FixtureRecords() (-want +got):\n%s", diff)
	}
}

func TestDecodeRecord(t *testing.T) {
	got := validator.DecodeRecord(testPhoto(t), "id", map[string]string{
		"id": "p1", "width": "12.9", "ratio": "x", "public": "TRUE", "keywords": `["a", 1, "b"]`,
	})
	want := map[string]any{
		"photo.id": "p1", "photo.title": "", "photo.species": "", "photo.description": "",
		"photo.width": int64(12), "photo.ratio": float64(0), "photo.public": false,
		"photo.keywords": []string{"a", "b"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("DecodeRecord() (-want +got):\n%s", diff)
	}
}

func TestPresenterFieldType(t *testing.T) {
	testCases := []struct {
		typ  string
		want ir.ValueType
		ok   bool
	}{
		{"string", ir.TypeString, true},
		{"int", ir.TypeInt, true},
		{"double", ir.TypeDouble, true},
		{"bool", ir.TypeBool, true},
		{"list(string)", ir.TypeStringList, true},
		{"list(int)", "", false},
		{"map(string)", "", false},
		{"time", "", false},
	}
	for _, tc := range testCases {
		t.Run(tc.typ, func(t *testing.T) {
			ft, err := ir.ParseFieldType(tc.typ)
			if err != nil {
				t.Fatalf("ParseFieldType() error: %v", err)
			}
			got, ok := validator.PresenterFieldType(ft)
			if got != tc.want || ok != tc.ok {
				t.Errorf("PresenterFieldType(%s) = %q, %v; want %q, %v", tc.typ, got, ok, tc.want, tc.ok)
			}
		})
	}
}
