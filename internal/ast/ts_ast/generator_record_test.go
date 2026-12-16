// Copyright matttrach 2026

package ts_ast_test

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ast/ts_ast"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

// recordEntity has a field of every kind, refers to a value object and has constraints, so its
// fromRecord uses every parser.
func recordEntity(t *testing.T) (ir.Entity, ir.Entity) {
	camera := constrained(t, ir.Entity{Name: "Camera", Domain: "catalog", ValueObject: true, Fields: []ir.Field{
		entityField(t, "make", "string", false),
		entityField(t, "lens", "string", true),
	}}, [3]string{"make_set", `make != ""`, ""})
	photo := constrained(t, ir.Entity{Name: "Photo", Domain: "catalog", Fields: []ir.Field{
		entityField(t, "title", "string", false),
		entityField(t, "width", "int", false),
		entityField(t, "ratio", "double", true),
		entityField(t, "public", "bool", true),
		entityField(t, "taken_at", "time", true),
		entityField(t, "keywords", "list(string)", true),
		entityField(t, "sizes", "map(int)", true),
		entityField(t, "seen", "list(time)", true),
		entityField(t, "scores", "map(list(double))", true),
		entityField(t, "camera", "Camera", true),
		entityField(t, "flags", "list(bool)", true),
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

// recordRun decodes each record of records.json with fromRecord and prints the error messages,
// "" for a record that decodes, as JSON; a decoded Photo must round-trip through toJSON.
const recordRun = `import { readFileSync } from "node:fs";
import { Photo, PhotoRecordError } from "./Photo.ts";

const records = JSON.parse(readFileSync("records.json", "utf8")) as Record<string, string>[];
const messages = records.map((record) => {
  try {
    const photo = Photo.fromRecord(record, "pk");
    if (!(photo instanceof Photo) || photo.id !== record["pk"]) {
      return "not a Photo";
    }
    return "";
  } catch (err) {
    if (err instanceof PhotoRecordError && err.message !== [
      ...(err.missing.length > 0 ? ["missing " + err.missing.join(", ")] : []),
      ...(err.invalid.length > 0 ? ["invalid " + err.invalid.join(", ")] : []),
    ].join("; ")) {
      return "bad lists";
    }
    return (err as Error).message;
  }
});
console.log(JSON.stringify(messages));
`

func TestGenerateEntityFromRecord(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	root := t.TempDir()
	tsconfig := strings.Replace(strictTSConfig, `"strict": true,`, `"strict": true, "noUnusedLocals": true, "noUnusedParameters": true,`, 1)
	writeTarget(t, root, map[string]string{
		"package.json":         `{"type": "module"}`,
		"tsconfig.json":        tsconfig,
		"domain/catalog/.keep": "",
	})
	domain := filepath.Join(root, "domain", "catalog")
	photo, camera := recordEntity(t)
	if err := ts_ast.GenerateEntity(filepath.Join(domain, "Camera.ts"), camera); err != nil {
		t.Fatal(err)
	}
	if err := ts_ast.GenerateEntity(filepath.Join(domain, "Photo.ts"), photo); err != nil {
		t.Fatal(err)
	}
	// An entity without fields or constraints only reads its id.
	if err := ts_ast.GenerateEntity(filepath.Join(domain, "Tag.ts"), ir.Entity{Name: "Tag", Domain: "catalog"}); err != nil {
		t.Fatal(err)
	}
	// A value object without fields reads nothing.
	if err := ts_ast.GenerateEntity(filepath.Join(domain, "Empty.ts"), ir.Entity{Name: "Empty", Domain: "catalog", ValueObject: true}); err != nil {
		t.Fatal(err)
	}
	src := readFile(t, filepath.Join(domain, "Photo.ts"))
	for _, want := range []string{
		"export class PhotoRecordError extends Error {",
		`static fromRecord(record: Readonly<Record<string, string | undefined>>, idKey = "id"): Photo {`,
		`            taken_at: read("taken_at", false, asTime),`,
		"        entity.validate();",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("missing %q in:\n%s", want, src)
		}
	}
	if vo := readFile(t, filepath.Join(domain, "Camera.ts")); !strings.Contains(vo, "static fromRecord(record: Readonly<Record<string, string | undefined>>): Camera {") ||
		strings.Contains(vo, "asInt") || strings.Contains(vo, "validate();\n        return") {
		t.Errorf("unexpected value object fromRecord:\n%s", vo)
	}
	if tag := readFile(t, filepath.Join(domain, "Tag.ts")); strings.Contains(tag, "asJSON") || strings.Contains(tag, "isTime") {
		t.Errorf("Tag should only declare the parsers it uses:\n%s", tag)
	}
	assertTypeChecks(t, root)

	records := recordSamples()
	data, err := json.Marshal(records)
	if err != nil {
		t.Fatal(err)
	}
	writeTarget(t, root, map[string]string{"records.json": string(data), "domain/catalog/run.ts": recordRun})
	cmd := exec.Command("node", "--experimental-strip-types", "--no-warnings", filepath.Join("domain", "catalog", "run.ts"))
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
	var got []string
	if err := json.Unmarshal(out, &got); err != nil || len(got) != len(records) {
		t.Fatalf("unexpected output %v:\n%s", err, out)
	}
	for i, record := range records {
		want := ""
		if err := validator.CheckRecord(photo, "pk", record); err != nil {
			want = err.Error()
		}
		if got[i] != want {
			t.Errorf("record %v: fromRecord = %q, CheckRecord = %q", record, got[i], want)
		}
	}
}
