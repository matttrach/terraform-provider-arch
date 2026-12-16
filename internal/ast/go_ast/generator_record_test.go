// Copyright matttrach 2026

package go_ast_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

// recordEntity has a field of every kind, refers to a value object and has constraints, so its
// fromRecord uses every parser.
func recordEntity(t *testing.T) (ir.Entity, ir.Entity) {
	camera := withConstraints(t, ir.Entity{Name: "Camera", Domain: "catalog", ValueObject: true, Fields: []ir.Field{
		constraintField(t, "make", "string", false),
		constraintField(t, "lens", "string", true),
	}}, [3]string{"make_set", `make != ""`, ""})
	photo := withConstraints(t, ir.Entity{Name: "Photo", Domain: "catalog", Fields: []ir.Field{
		constraintField(t, "title", "string", false),
		constraintField(t, "width", "int", false),
		constraintField(t, "ratio", "double", true),
		constraintField(t, "public", "bool", true),
		constraintField(t, "taken_at", "time", true),
		constraintField(t, "keywords", "list(string)", true),
		constraintField(t, "sizes", "map(int)", true),
		constraintField(t, "seen", "list(time)", true),
		constraintField(t, "scores", "map(list(double))", true),
		constraintField(t, "camera", "Camera", true),
		constraintField(t, "flags", "list(bool)", true),
	}}, [3]string{"width_positive", "width > 0", ""}, [3]string{"id_prefixed", `id.startsWith("p")`, "the id needs a p"})
	return photo, camera
}

// recordSamples returns records that exercise every rule of the record decoders, each valid
// sample plus one change.
func recordSamples() []map[string]string {
	valid := map[string]string{"pk": "p1", "title": "Robin", "width": "10"}
	changes := [][]string{
		{},
		{"ratio", "-1.5e3", "public", "false", "taken_at", "2024-02-29T23:59:59.123456789+05:30", "keywords", `["a","b"]`,
			"sizes", `{"s":1,"m":2.0}`, "seen", `["2026-01-01T00:00:00Z"]`, "scores", `{"a":[1.5,2]}`, "camera", `{"make":"x"}`, "flags", `[true]`},
		{"ratio", "", "keywords", ""},
		{"pk", "", "title", "<unset>"},
		{"width", "1.5"}, {"width", "9007199254740992"}, {"width", "-9007199254740991"}, {"width", "+12"}, {"width", " 1"},
		{"ratio", "0x10"}, {"ratio", "Infinity"}, {"ratio", "1e400"}, {"ratio", ".5"}, {"ratio", "5."}, {"ratio", "1_0"},
		{"public", "yes"}, {"public", "True"},
		{"taken_at", "2026-01-01T00:00:00"}, {"taken_at", "2026-02-29T00:00:00Z"}, {"taken_at", "2026-01-01t00:00:00z"},
		{"taken_at", "2026-04-31T00:00:00Z"}, {"taken_at", "1900-02-29T00:00:00Z"}, {"taken_at", "2000-02-29T00:00:00-01:00"},
		{"taken_at", "2026-01-01T24:00:00Z"}, {"taken_at", "2026-01-01T00:00:00.1234567890Z"},
		{"keywords", `["a",1]`}, {"keywords", `null`}, {"keywords", `[`}, {"keywords", `{}`},
		{"sizes", `{"s":1.5}`}, {"sizes", `{"s":null}`}, {"sizes", `[]`}, {"sizes", `{"s":1e300}`},
		{"seen", `["yesterday"]`}, {"seen", `[1]`},
		{"scores", `{"a":[1,"2"]}`}, {"scores", `{"a":1}`},
		{"camera", `[]`}, {"camera", `"x"`}, {"camera", `{}`},
		{"flags", `[1]`},
		{"title", "", "width", "x", "public", "1"},
		{"width", "0", "pk", "q1"},
		{"pk", "q1"},
	}
	records := make([]map[string]string, 0, len(changes))
	for _, kv := range changes {
		r := map[string]string{}
		for k, v := range valid {
			r[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			if kv[i+1] == "<unset>" {
				delete(r, kv[i])
			} else {
				r[kv[i]] = kv[i+1]
			}
		}
		records = append(records, r)
	}
	return records
}

// recordRun decodes each record of records.json with PhotoFromRecord and writes the error
// messages, "" for a record that decodes, to messages.json.
const recordRun = `package catalog

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
)

func TestRecords(t *testing.T) {
	data, err := os.ReadFile("records.json")
	if err != nil {
		t.Fatal(err)
	}
	var records []map[string]string
	if err := json.Unmarshal(data, &records); err != nil {
		t.Fatal(err)
	}
	messages := make([]string, 0, len(records))
	for _, record := range records {
		photo, err := PhotoFromRecord(record, "pk")
		var rerr *PhotoRecordError
		switch {
		case err == nil && (photo == nil || photo.ID != record["pk"]):
			messages = append(messages, "not a Photo")
		case err == nil:
			messages = append(messages, "")
		case errors.As(err, &rerr) && photo != nil:
			messages = append(messages, "a Photo with an error")
		default:
			messages = append(messages, err.Error())
		}
	}
	out, _ := json.Marshal(messages)
	if err := os.WriteFile("messages.json", out, 0o600); err != nil {
		t.Fatal(err)
	}
	if v, err := CameraFromRecord(map[string]string{"make": "x", "lens": "50mm"}); err != nil || v.Make != "x" || v.Lens == nil || *v.Lens != "50mm" {
		t.Errorf("CameraFromRecord = %v, %v", v, err)
	}
	if _, err := CameraFromRecord(map[string]string{"make": "x", "lens": "", "other": "y"}); err != nil {
		t.Errorf("an empty optional field is left out: %v", err)
	}
	if _, err := CameraFromRecord(map[string]string{}); err == nil || err.Error() != "missing make" {
		t.Errorf("CameraFromRecord({}) = %v", err)
	}
	if _, err := EmptyFromRecord(nil); err != nil {
		t.Errorf("EmptyFromRecord = %v", err)
	}
	if tag, err := TagFromRecord(map[string]string{"id": "t1"}, "id"); err != nil || tag.ID != "t1" {
		t.Errorf("TagFromRecord = %v, %v", tag, err)
	}
}
`

func TestGenerateEntityFromRecord(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not on the PATH")
	}
	photo, camera := recordEntity(t)
	src := string(generateDomain(t, photo, camera,
		ir.Entity{Name: "Tag", Domain: "catalog"},
		ir.Entity{Name: "Empty", Domain: "catalog", ValueObject: true}))
	for _, want := range []string{
		"func PhotoFromRecord(record map[string]string, idKey string) (*Photo, error) {",
		"func CameraFromRecord(record map[string]string) (Camera, error) {",
		"func EmptyFromRecord(_ map[string]string) (Empty, error) {",
		"type PhotoRecordError struct {",
		"func (e *PhotoRecordError) Error() string {",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("missing %q in:\n%s", want, src)
		}
	}
	records := recordSamples()
	data, err := json.Marshal(records)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":          "module example.com/catalog\n\ngo 1.22\n",
		"catalog.go":      src,
		"catalog_test.go": recordRun,
		"records.json":    string(data),
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("go", "test", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go test failed: %v\n%s\n%s", err, out, src)
	}
	out, err := os.ReadFile(filepath.Join(dir, "messages.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	if err := json.Unmarshal(out, &got); err != nil || len(got) != len(records) {
		t.Fatalf("unexpected messages %v: %s", err, out)
	}
	for i, record := range records {
		want := ""
		if err := validator.CheckRecord(photo, "pk", record); err != nil {
			want = err.Error()
		}
		if got[i] != want {
			t.Errorf("record %v: PhotoFromRecord = %q, CheckRecord = %q", record, got[i], want)
		}
	}
}
