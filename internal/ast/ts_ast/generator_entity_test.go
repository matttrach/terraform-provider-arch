// Copyright matttrach 2026

package ts_ast_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ast/ts_ast"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

func entityField(t *testing.T, name, typ string, optional bool) ir.Field {
	t.Helper()
	ft, err := ir.ParseFieldType(typ)
	if err != nil {
		t.Fatal(err)
	}
	return ir.Field{Name: name, Type: ft, Optional: optional}
}

// strictTSConfig turns on the strictest options a target might use, so generated entities compile everywhere.
const strictTSConfig = `{
  "compilerOptions": {
    "strict": true,
    "noEmit": true,
    "skipLibCheck": true,
    "target": "ES2022",
    "module": "ESNext",
    "moduleResolution": "Bundler",
    "allowImportingTsExtensions": true,
    "exactOptionalPropertyTypes": true,
    "noPropertyAccessFromIndexSignature": true,
    "noUncheckedIndexedAccess": true,
    "noImplicitOverride": true,
    "types": []
  },
  "include": ["domain/**/*.ts"]
}
`

// roundTripSpec builds a Photo with every kind of field, sends it through JSON and back, and
// expects the same entity; it also checks the snake_case keys and that unset optional fields are
// left out of the JSON.
const roundTripSpec = `import { test } from "node:test";
import assert from "node:assert/strict";
import { Album } from "./Album.ts";
import { Photo } from "./Photo.ts";

test("round trip", () => {
  const album = new Album("a1", "Herons");
  const p = new Photo(
    "p1",
    "Great blue heron",
    new Date("2026-05-01T06:30:00.000Z"),
    3,
    album,
    [new Photo("p2", "Egret", new Date("2026-05-02T00:00:00.000Z"), 1, album, [], {}, {})],
    { morning: [new Date("2026-05-03T00:00:00.000Z")] },
    { cover: album },
    4.5,
    undefined,
    ["wading"],
  );
  const json = JSON.parse(JSON.stringify(p));
  assert.equal(json.taken_at, "2026-05-01T06:30:00.000Z");
  assert.equal(json.album.title, "Herons");
  assert.equal("caption" in json, false);
  assert.deepEqual(Photo.fromJSON(json), p);
  assert.ok(Photo.fromJSON(json).related[0] instanceof Photo);
  assert.ok(Photo.fromJSON(json).sightings["morning"]?.[0] instanceof Date);
});
`

func TestGenerateEntity(t *testing.T) {
	root := t.TempDir()
	writeTarget(t, root, map[string]string{
		"package.json":         `{"type": "module"}`,
		"tsconfig.json":        strictTSConfig,
		"domain/catalog/.keep": "",
	})
	domain := filepath.Join(root, "domain", "catalog")
	album := ir.Entity{Name: "Album", Domain: "catalog", Fields: []ir.Field{entityField(t, "title", "string", false)}}
	photo := ir.Entity{Name: "Photo", Domain: "catalog", Fields: []ir.Field{
		entityField(t, "title", "string", false),
		entityField(t, "rating", "double", true),
		entityField(t, "taken_at", "time", false),
		entityField(t, "caption", "string", true),
		entityField(t, "views", "int", false),
		entityField(t, "album", "Album", false),
		entityField(t, "tags", "list(string)", true),
		entityField(t, "related", "list(Photo)", false),
		entityField(t, "sightings", "map(list(time))", false),
		entityField(t, "covers", "map(Album)", false),
	}}
	if err := ts_ast.GenerateEntity(filepath.Join(domain, "Album.ts"), album); err != nil {
		t.Fatal(err)
	}
	if err := ts_ast.GenerateEntity(filepath.Join(domain, "Photo.ts"), photo); err != nil {
		t.Fatal(err)
	}
	src := readFile(t, filepath.Join(domain, "Photo.ts"))
	for _, want := range []string{
		`import { Album } from "./Album.ts";`,
		"    takenAt: Date;",
		"    caption?: string | undefined;",
		"    sightings: Record<string, Date[]>;",
		"constructor(id: string, title: string, takenAt: Date, views: number, album: Album, related: Photo[], sightings: Record<string, Date[]>, covers: Record<string, Album>, rating?: number, caption?: string, tags?: string[])",
		"            taken_at: this.takenAt,",
		`            json["caption"] == null ? undefined : (json["caption"] as string),`,
		`(json["related"] as unknown[]).map((v0) => Photo.fromJSON(v0 as Record<string, unknown>))`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("missing %q in:\n%s", want, src)
		}
	}
	if strings.Contains(src, `from "./Photo.ts"`) {
		t.Errorf("an entity should not import itself:\n%s", src)
	}
	assertTypeChecks(t, root)

	writeTarget(t, root, map[string]string{"domain/catalog/Photo.spec.ts": roundTripSpec})
	cmd := exec.Command("node", "--experimental-strip-types", "--no-warnings", "--test-reporter=tap", "--test", "domain/catalog/Photo.spec.ts")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "# pass 1") {
		t.Errorf("expected the round trip to pass, got err=%v:\n%s\n%s", err, out, src)
	}
}

func TestGenerateEntityRegenerates(t *testing.T) {
	root := t.TempDir()
	writeTarget(t, root, map[string]string{"package.json": `{"type": "module"}`, "domain/catalog/.keep": ""})
	path := filepath.Join(root, "domain", "catalog", "Photo.ts")
	with := ir.Entity{Name: "Photo", Domain: "catalog", Fields: []ir.Field{entityField(t, "album", "Album", true)}}
	if err := ts_ast.GenerateEntity(path, with); err != nil {
		t.Fatal(err)
	}
	for _, symbol := range []string{"Photo", "PhotoRecordError"} {
		if _, _, err := ts_ast.RemoveSymbol(path, symbol); err != nil {
			t.Fatal(err)
		}
	}
	if err := ts_ast.GenerateEntity(path, ir.Entity{Name: "Photo", Domain: "catalog"}); err != nil {
		t.Fatal(err)
	}
	src := readFile(t, path)
	if strings.Contains(src, "Album") {
		t.Errorf("the unused Album import should be pruned:\n%s", src)
	}
	if strings.Count(src, "export class Photo {") != 1 || strings.Count(src, "export class PhotoRecordError ") != 1 {
		t.Errorf("expected one class:\n%s", src)
	}
}
