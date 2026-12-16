// Copyright matttrach 2026

package go_ast

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

func mustField(t *testing.T, name, typ string, optional bool) ir.Field {
	t.Helper()
	ft, err := ir.ParseFieldType(typ)
	if err != nil {
		t.Fatal(err)
	}
	return ir.Field{Name: name, Type: ft, Optional: optional}
}

// typeCheck type-checks Go files of one package with the standard library importer.
func typeCheck(t *testing.T, files map[string][]byte) {
	t.Helper()
	fset := token.NewFileSet()
	var parsed []*ast.File
	for name, src := range files {
		f, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatalf("parse %s: %v\n%s", name, err, src)
		}
		parsed = append(parsed, f)
	}
	conf := types.Config{Importer: importer.ForCompiler(fset, "source", nil)}
	if _, err := conf.Check("catalog", fset, parsed, nil); err != nil {
		t.Fatalf("type check: %v", err)
	}
}

func generateEntity(t *testing.T, entity ir.Entity) []byte {
	t.Helper()
	e, err := NewFile("catalog")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.GenerateEntity(entity); err != nil {
		t.Fatal(err)
	}
	out, err := e.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestGenerateEntityWithoutFields(t *testing.T) {
	got := string(generateEntity(t, ir.Entity{Name: "Album", Domain: "catalog"}))
	want := "package catalog\n\n" +
		"import \"strings\"\n\n" +
		"// Album is an entity of the catalog domain.\n" +
		"type Album struct {\n" +
		"\tID string `json:\"id\"`\n" +
		"}\n\n" +
		"// NewAlbum builds the Album entity from its id and required fields.\n" +
		"func NewAlbum(id string) *Album {\n" +
		"\treturn &Album{\n" +
		"\t\tID: id,\n" +
		"\t}\n" +
		"}\n\n" +
		"// AlbumFromRecord decodes"
	if !strings.HasPrefix(got, want) || !strings.Contains(got, "func AlbumFromRecord(record map[string]string, idKey string) (*Album, error) {") ||
		!strings.Contains(got, "type AlbumRecordError struct {") {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestGenerateEntityWithFields(t *testing.T) {
	photo := ir.Entity{Name: "Photo", Domain: "catalog", Fields: []ir.Field{
		mustField(t, "title", "string", false),
		mustField(t, "taken_at", "time", false),
		mustField(t, "width", "int", false),
		mustField(t, "rating", "double", true),
		mustField(t, "public", "bool", false),
		mustField(t, "caption", "string", true),
		mustField(t, "tags", "list(string)", true),
		mustField(t, "exif", "map(string)", false),
		mustField(t, "type", "string", false),
		mustField(t, "album", "Album", true),
		mustField(t, "related", "list(Photo)", false),
		mustField(t, "edited_at", "time", true),
	}}
	got := string(generateEntity(t, photo))

	for _, want := range []string{
		"\t\"time\"\n",
		"\tID       string            `json:\"id\"`",
		"\tTitle    string            `json:\"title\"`",
		"\tTakenAt  time.Time         `json:\"taken_at\"`",
		"\tWidth    int64             `json:\"width\"`",
		"\tRating   *float64          `json:\"rating,omitempty\"`",
		"\tPublic   bool              `json:\"public\"`",
		"\tCaption  *string           `json:\"caption,omitempty\"`",
		"\tTags     []string          `json:\"tags,omitempty\"`",
		"\tExif     map[string]string `json:\"exif\"`",
		"\tAlbum    *Album            `json:\"album,omitempty\"`",
		"\tRelated  []Photo           `json:\"related\"`",
		"\tEditedAt *time.Time        `json:\"edited_at,omitempty\"`",
		"func NewPhoto(id string, title string, takenAt time.Time, width int64, public_ bool, exif map[string]string, type_ string, related []Photo) *Photo {",
		"\t\tType:    type_,",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}

	album := generateEntity(t, ir.Entity{Name: "Album", Domain: "catalog"})
	typeCheck(t, map[string][]byte{"Photo.go": []byte(got), "Album.go": album})
}

func TestGenerateEntityRegenerates(t *testing.T) {
	e, err := NewFile("catalog")
	if err != nil {
		t.Fatal(err)
	}
	with := ir.Entity{Name: "Photo", Domain: "catalog", Fields: []ir.Field{mustField(t, "taken_at", "time", false)}}
	if err := e.GenerateEntity(with); err != nil {
		t.Fatal(err)
	}
	e.RemoveSymbol("Photo")
	e.RemoveSymbol("NewPhoto")
	e.RemoveSymbol("PhotoFromRecord")
	e.RemoveSymbol("PhotoRecordError")
	if err := e.GenerateEntity(ir.Entity{Name: "Photo", Domain: "catalog"}); err != nil {
		t.Fatal(err)
	}
	out, err := e.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "\"time\"") {
		t.Errorf("the unused time import should be pruned:\n%s", out)
	}
	if strings.Count(string(out), "type Photo struct") != 1 || strings.Count(string(out), "func NewPhoto(") != 1 {
		t.Errorf("expected one struct and one constructor:\n%s", out)
	}
	typeCheck(t, map[string][]byte{"Photo.go": out})
}
