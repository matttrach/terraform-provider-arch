// Copyright matttrach 2026

package ir

import "strings"

// View kinds of a presenter. A list view returns one row per entity, or per group of entities
// with a group_by; an object view returns one object; the other kinds return a rendered document.
const (
	ViewList       = "list"
	ViewObject     = "object"
	ViewSitemapXML = "sitemap_xml"
	ViewRobotsTxt  = "robots_txt"
)

// ViewKinds lists the view kinds, in the order the documentation gives them.
var ViewKinds = []string{ViewList, ViewObject, ViewSitemapXML, ViewRobotsTxt}

// JSONLDImageObject is the json_ld kind that renders a schema.org ImageObject.
const JSONLDImageObject = "schema_org_image_object"

// JSONLDKinds lists the json_ld kinds.
var JSONLDKinds = []string{JSONLDImageObject}

// ImageObjectFields lists the fields of a schema_org_image_object, in the order the JSON-LD
// renders them, after @context and @type.
var ImageObjectFields = []string{
	"name", "caption", "description", "content_url", "thumbnail_url", "url",
	"encoding_format", "width", "height", "keywords", "date_created",
}

// Presenter maps the output of a use case to the view models of a user interface: it decodes
// each record of a list(map(string)) output into an entity, sorts the entities, and renders one
// method per view from CEL expressions over each entity and the site's URL. TypeScript only.
type Presenter struct {
	Name    string
	UseCase string
	// Output is the use case output holding the records, snake_case.
	Output string
	// Entity is the entity each record is decoded into; it is imported from its domain.
	Entity Entity
	// IDKey is the record key holding the entity's id.
	IDKey string
	// SortBy orders the entities; nil keeps the output's order.
	SortBy *ViewField
	// Source is set when the presenter loads the output from a JSON file at build time.
	Source *PresenterSource
	// Views are the presenter's views, in configuration order.
	Views []View
	// Fixture holds the records the generated spec runs the presenter over, and what each view
	// is expected to return for them.
	Fixture PresenterFixture
}

// PresenterSource is where a presenter loads the use case output from at build time: a JSON file
// holding the output, as a cli entry prints it, and the site's URL from an environment variable.
type PresenterSource struct {
	JSONFile   string
	SiteURLEnv string
	// SiteURL is the site's URL when the environment variable is not set.
	SiteURL string
}

// View is one view of a presenter.
type View struct {
	Name string // snake_case; the method is its lower camelCase name
	Kind string // one of ViewKinds
	// GroupBy groups a list view's entities by its value: one row per group, in the order the
	// groups first appear. nil gives one row per entity.
	GroupBy *ViewField
	// SortBy orders a list view's rows; nil keeps the entities' order.
	SortBy *ViewField
	// Params are a list view's route parameters, sorted by name; each row then holds them in
	// params and its fields in props, as Astro's getStaticPaths takes them.
	Params []ViewField
	// Fields are the view's fields, sorted by name. A row's field is named in lower camelCase.
	Fields []ViewField
	// Items are the fields of the items of a grouped list view, one item per entity of the group,
	// sorted by name.
	Items []ViewField
	// JSONLD is the structured data each row of a list view renders, in its jsonLd field.
	JSONLD *ViewJSONLD
	// Sources are the views a sitemap_xml view lists the pages of, in order.
	Sources []SitemapSource
}

// ViewField is one named CEL expression of a view.
type ViewField struct {
	Name string // as configured
	CEL  string
	Expr Expr
}

// ViewJSONLD is the structured data of a view's rows: its kind and fields, sorted by name.
type ViewJSONLD struct {
	Kind   string
	Fields []ViewField
}

// SitemapSource is a view whose rows a sitemap lists: Loc names the field holding each page's
// URL, and Image, when set, the field holding the URL of the page's image.
type SitemapSource struct {
	View  string
	Loc   string
	Image string
}

// PresenterFixture holds the records a presenter's generated spec decodes, the site URL it uses,
// and the result each view is expected to have, in view order.
type PresenterFixture struct {
	Site    string
	Records []map[string]string
	Views   []ViewCase
}

// ViewCase is what a view is expected to return for the fixture: Rows for a list view, Object
// for an object view, Sitemap for a sitemap_xml view, and Robots (the sitemap's URL) for a
// robots_txt view. Values are strings, int64s, float64s or bools.
type ViewCase struct {
	View    string
	Rows    []ViewRow
	Object  []NamedValue
	Sitemap []SitemapEntry
	Robots  string
}

// ViewRow is one expected row of a list view, each part in the order of its view's expressions.
type ViewRow struct {
	Params []NamedValue
	Fields []NamedValue
	Items  [][]NamedValue
	JSONLD []NamedValue
}

// NamedValue is the value of one view expression.
type NamedValue struct {
	Name  string
	Value any
}

// SitemapEntry is one page of a sitemap, and the URL of its image, if any.
type SitemapEntry struct {
	Loc   string
	Image string
}

// PresenterVar is the name of the variable holding an entity in a presenter's CEL expressions,
// and in the generated TypeScript: the entity's name with a lower case first letter.
func PresenterVar(entity string) string {
	if entity == "" {
		return ""
	}
	return strings.ToLower(entity[:1]) + entity[1:]
}

// PresenterConstName is the name of the object a presenter with a source exports, whose methods
// load the source and call the view of the same name: the presenter's name with a lower case
// first letter.
func PresenterConstName(presenter string) string {
	return PresenterVar(presenter)
}

// HasView reports whether the presenter has a view of the kind.
func (p Presenter) HasView(kind string) bool {
	for _, v := range p.Views {
		if v.Kind == kind {
			return true
		}
	}
	return false
}

// HasJSONLD reports whether one of the presenter's views renders structured data of the kind.
func (p Presenter) HasJSONLD(kind string) bool {
	for _, v := range p.Views {
		if v.JSONLD != nil && v.JSONLD.Kind == kind {
			return true
		}
	}
	return false
}
