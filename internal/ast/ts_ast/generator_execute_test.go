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

// getPhotoUseCase builds a use case exercising every kind of step: a fail step, a call with
// if_missing on an optional entity, a call with an optional scalar result used in CEL, a call
// with a required result, a call whose result is not used and a call without a result.
func getPhotoUseCase(t *testing.T, methods []ir.Method) *ir.UseCase {
	t.Helper()
	get, bonus, count, touch := methods[0], methods[1], methods[2], methods[3]
	inputs := map[string]string{"photo_id": "string", "viewer": "string"}
	invEnv, err := validator.NewInvariantEnv(inputs)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := invEnv.Compile("size(photo_id) > 0")
	if err != nil {
		t.Fatal(err)
	}
	vars := map[string]ir.ValueType{}
	compile := func(expr string) ir.Expr {
		t.Helper()
		env, err := validator.NewStepEnv(inputs, vars)
		if err != nil {
			t.Fatal(err)
		}
		out, err := env.Compile(expr)
		if err != nil {
			t.Fatalf("%s: %v", expr, err)
		}
		return out
	}
	when := compile(`viewer == "banned"`)
	steps := []ir.Step{{Name: "blocked", When: &when, Fail: &ir.Failure{Kind: ir.FailForbidden, Message: "viewer is banned"}}}
	steps = append(steps, ir.Step{Name: "photo", Call: "store", Method: get, Args: []ir.Expr{compile("photo_id")},
		IfMissing: &ir.Failure{Kind: ir.FailNotFound, Message: "no such photo"}})
	vars["photo"] = ir.TypeOf(*get.Returns)
	steps = append(steps, ir.Step{Name: "bonus", Call: "store", Method: bonus, Args: []ir.Expr{compile("viewer")},
		IfMissing: &ir.Failure{Kind: ir.FailConflict, Message: "no bonus"}})
	vars["bonus"] = ir.TypeInt
	steps = append(steps, ir.Step{Name: "views", Call: "store", Method: count})
	vars["views"] = ir.TypeInt
	steps = append(steps, ir.Step{Name: "total", Call: "store", Method: count})
	vars["total"] = ir.TypeInt
	steps = append(steps, ir.Step{Name: "touched", Call: "store", Method: touch, Args: []ir.Expr{compile("photo")}})

	return &ir.UseCase{
		Name:         "GetPhoto",
		Domain:       "catalog",
		Dependencies: map[string]ir.Dependency{"store": {Port: "PhotoStore", Method: "Get"}},
		Inputs:       []ir.Input{{Name: "photo_id", Type: ir.TypeString}, {Name: "viewer", Type: ir.TypeString}},
		Invariants:   []ir.Invariant{{Name: "photo_id_present", CEL: "size(photo_id) > 0", Expr: inv}},
		Execute:      true,
		Outputs: []ir.Output{
			{Name: "photo", Type: *get.Returns},
			{Name: "title", Type: entityField(t, "title", "string", false).Type},
			{Name: "views", Type: *count.Returns},
		},
		Steps:   steps,
		Results: []ir.Expr{compile("photo"), compile(`viewer + "'s photo"`), compile("views + bonus * 2")},
	}
}

const executeSpec = `import { GetPhoto, GetPhotoInput, GetPhotoError } from "./application/GetPhoto.ts";
import { FakePhotoStore } from "./domain/catalog/catalogtest/FakePhotoStore.ts";
import { Photo } from "./domain/catalog/Photo.ts";
import { test } from "node:test";
import assert from "node:assert/strict";

const kind = async (p: Promise<unknown>) => {
    try {
        await p;
    } catch (err) {
        return err instanceof GetPhotoError ? err.kind : String(err);
    }
    return "";
};

test("execute", async () => {
    const store = new FakePhotoStore();
    store.getFunc = async (id) => (id === "p1" ? new Photo("p1", "heron") : undefined);
    let bonus: number | undefined = 3;
    store.bonusFunc = async () => bonus;
    store.countFunc = async () => 10;
    const uc = new GetPhoto(store);

    const out = await uc.execute(new GetPhotoInput({ photoId: "p1", viewer: "ann" }));
    assert.equal(out.photo.species, "heron");
    assert.equal(out.title, "ann's photo");
    assert.equal(out.views, 16);
    assert.equal(store.calls.touch.length, 1);
    assert.equal(store.calls.touch[0][0].id, "p1");
    assert.equal(store.calls.count.length, 2);

    assert.equal(await kind(uc.execute(new GetPhotoInput({ photoId: "", viewer: "ann" }))), "invalid_input");
    assert.equal(await kind(uc.execute(new GetPhotoInput({ photoId: "p1", viewer: "banned" }))), "forbidden");
    assert.equal(await kind(uc.execute(new GetPhotoInput({ photoId: "p2", viewer: "ann" }))), "not_found");
    bonus = undefined;
    assert.equal(await kind(uc.execute(new GetPhotoInput({ photoId: "p1", viewer: "ann" }))), "conflict");
    store.getFunc = async () => {
        throw new Error("boom");
    };
    assert.equal(await kind(uc.execute(new GetPhotoInput({ photoId: "p1", viewer: "ann" }))), "Error: boom");
});
`

func TestGenerateExecute(t *testing.T) {
	port := ir.Port{Name: "PhotoStore", Domain: "catalog", Methods: []ir.Method{
		method(t, "Get", "Photo", true, [2]string{"photo_id", "string"}),
		method(t, "Bonus", "int", true, [2]string{"viewer", "string"}),
		method(t, "Count", "int", false),
		method(t, "Touch", "", false, [2]string{"photo", "Photo"}),
	}}
	uc := getPhotoUseCase(t, port.Methods)

	root := t.TempDir()
	writeTarget(t, root, map[string]string{
		"package.json":                     `{"type": "module"}`,
		"tsconfig.json":                    executeTSConfig,
		"domain/catalog/catalogtest/.keep": "",
		"application/.keep":                "",
	})
	domain := filepath.Join(root, "domain", "catalog")
	ucPath := filepath.Join(root, "application", "GetPhoto.ts")
	photo := ir.Entity{Name: "Photo", Domain: "catalog", Fields: []ir.Field{entityField(t, "species", "string", false)}}
	for name, generate := range map[string]func() error{
		"entity": func() error { return ts_ast.GenerateEntity(filepath.Join(domain, "Photo.ts"), photo) },
		"port":   func() error { return ts_ast.GeneratePort(filepath.Join(domain, "PhotoStore.ts"), port) },
		"fake": func() error {
			return ts_ast.GeneratePortFake(filepath.Join(domain, "catalogtest", "FakePhotoStore.ts"), port)
		},
		"use case": func() error {
			if err := ts_ast.GenerateUseCase(ucPath, uc); err != nil {
				return err
			}
			if err := ts_ast.GenerateUseCaseInput(ucPath, uc); err != nil {
				return err
			}
			return ts_ast.GenerateUseCaseResults(ucPath, uc)
		},
	} {
		if err := generate(); err != nil {
			t.Fatalf("generate %s: %v", name, err)
		}
	}

	src := readFile(t, ucPath)
	t.Run("execute runs the steps in order", func(t *testing.T) {
		for _, want := range []string{
			`import type { Photo } from "../domain/catalog/Photo";`,
			"    async execute(input: GetPhotoInput): Promise<GetPhotoOutput> {\n" +
				"        try {\n" +
				"            input.validate();\n" +
				"        } catch (err) {\n" +
				"            throw new GetPhotoError(\"invalid_input\", (err as Error).message);\n" +
				"        }\n" +
				"        if (input.viewer === \"banned\") {\n" +
				"            throw new GetPhotoError(\"forbidden\", \"viewer is banned\");\n" +
				"        }\n" +
				"        const photo = await this.store.get(input.photoId);\n" +
				"        if (photo === undefined) {\n" +
				"            throw new GetPhotoError(\"not_found\", \"no such photo\");\n" +
				"        }\n",
			"        const views = await this.store.count();\n" +
				"        await this.store.count();\n" +
				"        await this.store.touch(photo);\n" +
				"        return {\n" +
				"            photo: photo,\n" +
				"            title: input.viewer + \"'s photo\",\n" +
				"            views: views + bonus * 2,\n" +
				"        };\n" +
				"    }\n",
			"export interface GetPhotoOutput {\n    readonly photo: Photo;\n    readonly title: string;\n    readonly views: number;\n}\n",
			"export class GetPhotoError extends Error {\n    readonly kind: string;\n",
		} {
			if !strings.Contains(src, want) {
				t.Errorf("missing %q in:\n%s", want, src)
			}
		}
	})

	t.Run("The generated code type checks and behaves", func(t *testing.T) {
		assertTypeChecks(t, root)
		writeTarget(t, root, map[string]string{"execute.spec.ts": executeSpec})
		cmd := exec.Command("node", "--experimental-transform-types", "--no-warnings", "--test-reporter=tap", "--test", "execute.spec.ts")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "# pass 1") {
			t.Errorf("expected the spec to pass, got err=%v:\n%s\n%s", err, out, src)
		}
	})

	t.Run("Removing each symbol empties the file", func(t *testing.T) {
		for _, symbol := range []string{uc.Name, uc.Name + "Input", ir.OutputName(uc.Name), ir.ErrorName(uc.Name)} {
			if _, _, err := ts_ast.RemoveSymbol(ucPath, symbol); err != nil {
				t.Errorf("remove %s: %v", symbol, err)
			}
		}
		if src := readFile(t, ucPath); strings.TrimSpace(src) != "" {
			t.Errorf("expected the file to be empty, got:\n%s", src)
		}
	})
}

func TestGenerateExecuteWithoutOutputs(t *testing.T) {
	root := t.TempDir()
	writeTarget(t, root, map[string]string{"package.json": `{"type": "module"}`, "tsconfig.json": executeTSConfig, "application/.keep": ""})
	path := filepath.Join(root, "application", "Ping.ts")
	uc := &ir.UseCase{Name: "Ping", Domain: "catalog", Execute: true, Inputs: []ir.Input{{Name: "who", Type: ir.TypeString}}}
	if err := ts_ast.GenerateUseCase(path, uc); err != nil {
		t.Fatal(err)
	}
	if err := ts_ast.GenerateUseCaseInput(path, uc); err != nil {
		t.Fatal(err)
	}
	if err := ts_ast.GenerateUseCaseResults(path, uc); err != nil {
		t.Fatal(err)
	}
	src := readFile(t, path)
	if want := "    async execute(_input: PingInput): Promise<void> {\n    }\n"; !strings.Contains(src, want) {
		t.Errorf("missing %q in:\n%s", want, src)
	}
	if strings.Contains(src, "PingOutput") {
		t.Errorf("expected no output type, got:\n%s", src)
	}
	assertTypeChecks(t, root)
}

// executeTSConfig is strictTSConfig checking application/ too, and rejecting unused names.
var executeTSConfig = strings.NewReplacer(
	`"include": ["domain/**/*.ts"]`, `"include": ["domain/**/*.ts", "application/**/*.ts"]`,
	`"strict": true,`, `"strict": true, "noUnusedLocals": true, "noUnusedParameters": true,`,
).Replace(strictTSConfig)

func TestGenerateExecuteWithMapLiteral(t *testing.T) {
	port := ir.Port{Name: "Table", Domain: "catalog", Methods: []ir.Method{
		method(t, "Put", "", false, [2]string{"item", "map(string)"}),
	}}
	env, err := validator.NewStepEnv(map[string]string{"key": "string"}, map[string]ir.ValueType{})
	if err != nil {
		t.Fatal(err)
	}
	item, err := env.Compile(`{'photo_id': key, 'source': 'upload'}`)
	if err != nil {
		t.Fatal(err)
	}
	uc := &ir.UseCase{
		Name: "Save", Domain: "catalog", Execute: true,
		Dependencies: map[string]ir.Dependency{"table": {Port: "Table", Method: "Put"}},
		Inputs:       []ir.Input{{Name: "key", Type: ir.TypeString}},
		Steps:        []ir.Step{{Name: "put", Call: "table", Method: port.Methods[0], Args: []ir.Expr{item}}},
	}
	root := t.TempDir()
	writeTarget(t, root, map[string]string{"package.json": `{"type": "module"}`, "tsconfig.json": executeTSConfig, "application/.keep": "", "domain/catalog/.keep": ""})
	if err := ts_ast.GeneratePort(filepath.Join(root, "domain", "catalog", "Table.ts"), port); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "application", "Save.ts")
	if err := ts_ast.GenerateUseCase(path, uc); err != nil {
		t.Fatal(err)
	}
	if err := ts_ast.GenerateUseCaseInput(path, uc); err != nil {
		t.Fatal(err)
	}
	if err := ts_ast.GenerateUseCaseResults(path, uc); err != nil {
		t.Fatal(err)
	}
	src := readFile(t, path)
	if want := `await this.table.put({ "photo_id": input.key, "source": "upload" });`; !strings.Contains(src, want) {
		t.Errorf("missing %q in:\n%s", want, src)
	}
	assertTypeChecks(t, root)
}

// checksRun runs Check with each record of records.json and prints the kind and message of
// each failure, "" for a record that passes, as JSON.
const checksRun = `import { readFileSync } from "node:fs";
import { Check, CheckInput, CheckError } from "./application/Check.ts";
import { FakeRecords } from "./domain/catalog/catalogtest/FakeRecords.ts";

const records = JSON.parse(readFileSync("records.json", "utf8")) as Record<string, string>[];
const out: string[] = [];
for (const record of records) {
    const store = new FakeRecords();
    store.describeFunc = async () => record;
    try {
        const result = await new Check(store).execute(new CheckInput({ key: record["key"] ?? "uploads/a" }));
        out.push(result.record === record ? "" : "wrong record");
    } catch (err) {
        out.push(err instanceof CheckError ? err.kind + ": " + err.message : "unexpected: " + String(err));
    }
}
console.log(JSON.stringify(out));
`

// checksUseCase reads a record, checks it decodes into Photo, then checks a record literal built
// from the input decodes into the value object Upload.
func checksUseCase(t *testing.T) (*ir.UseCase, ir.Port, ir.Entity, ir.Entity) {
	t.Helper()
	port := ir.Port{Name: "Records", Domain: "catalog", Methods: []ir.Method{
		method(t, "Describe", "map(string)", false, [2]string{"key", "string"}),
	}}
	photo := constrained(t, ir.Entity{Name: "Photo", Domain: "catalog", Fields: []ir.Field{
		entityField(t, "title", "string", false),
		entityField(t, "width", "int", false),
	}}, [3]string{"width_positive", "width > 0", "the width must be positive"})
	upload := constrained(t, ir.Entity{Name: "Upload", Domain: "catalog", ValueObject: true, Fields: []ir.Field{
		entityField(t, "source", "string", false),
	}}, [3]string{"uploaded", `source.startsWith("uploads/")`, ""})
	inputs := map[string]string{"key": "string"}
	vars := map[string]ir.ValueType{"metadata": ir.TypeStringMap}
	env, err := validator.NewStepEnv(inputs, vars)
	if err != nil {
		t.Fatal(err)
	}
	compile := func(expr string) ir.Expr {
		t.Helper()
		out, err := env.Compile(expr)
		if err != nil {
			t.Fatalf("%s: %v", expr, err)
		}
		return out
	}
	uc := &ir.UseCase{
		Name: "Check", Domain: "catalog", Execute: true,
		Dependencies: map[string]ir.Dependency{"records": {Port: "Records", Method: "Describe"}},
		Inputs:       []ir.Input{{Name: "key", Type: ir.TypeString}},
		Steps: []ir.Step{
			{Name: "metadata", Call: "records", Method: port.Methods[0], Args: []ir.Expr{compile("key")}},
			{Name: "valid_metadata", Check: &ir.Check{Value: compile("metadata"), Entity: photo, IDKey: "photo_id", Label: "metadata"}},
			{Name: "valid_upload", Check: &ir.Check{Value: compile(`{'source': key}`), Entity: upload, Label: "valid_upload"}},
		},
		Outputs: []ir.Output{{Name: "record", Type: entityField(t, "record", "map(string)", false).Type}},
		Results: []ir.Expr{compile("metadata")},
	}
	return uc, port, photo, upload
}

func TestGenerateExecuteWithChecks(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	uc, port, photo, upload := checksUseCase(t)
	root := t.TempDir()
	writeTarget(t, root, map[string]string{
		"package.json":                     `{"type": "module"}`,
		"tsconfig.json":                    executeTSConfig,
		"domain/catalog/catalogtest/.keep": "",
		"application/.keep":                "",
	})
	domain := filepath.Join(root, "domain", "catalog")
	ucPath := filepath.Join(root, "application", "Check.ts")
	for name, generate := range map[string]func() error{
		"photo":  func() error { return ts_ast.GenerateEntity(filepath.Join(domain, "Photo.ts"), photo) },
		"upload": func() error { return ts_ast.GenerateEntity(filepath.Join(domain, "Upload.ts"), upload) },
		"port":   func() error { return ts_ast.GeneratePort(filepath.Join(domain, "Records.ts"), port) },
		"fake": func() error {
			return ts_ast.GeneratePortFake(filepath.Join(domain, "catalogtest", "FakeRecords.ts"), port)
		},
		"use case": func() error {
			if err := ts_ast.GenerateUseCase(ucPath, uc); err != nil {
				return err
			}
			if err := ts_ast.GenerateUseCaseInput(ucPath, uc); err != nil {
				return err
			}
			return ts_ast.GenerateUseCaseResults(ucPath, uc)
		},
	} {
		if err := generate(); err != nil {
			t.Fatalf("generate %s: %v", name, err)
		}
	}

	src := readFile(t, ucPath)
	for _, want := range []string{
		`import { Photo } from "../domain/catalog/Photo.ts";`,
		`import { Upload } from "../domain/catalog/Upload.ts";`,
		"        try {\n" +
			"            Photo.fromRecord(metadata, \"photo_id\");\n" +
			"        } catch (err) {\n" +
			"            throw new CheckError(\"invalid_input\", \"metadata is not a valid Photo: \" + (err as Error).message);\n" +
			"        }\n" +
			"        try {\n" +
			"            Upload.fromRecord({ \"source\": input.key });\n" +
			"        } catch (err) {\n" +
			"            throw new CheckError(\"invalid_input\", \"valid_upload is not a valid Upload: \" + (err as Error).message);\n" +
			"        }\n",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("missing %q in:\n%s", want, src)
		}
	}
	if strings.Contains(src, "import type { Photo }") || strings.Count(src, "import { Photo }") != 1 {
		t.Errorf("expected a single value import of Photo, got:\n%s", src)
	}
	assertTypeChecks(t, root)

	records := []map[string]string{
		{"photo_id": "p1", "title": "Robin", "width": "10"},
		{"photo_id": "p1", "width": "ten"},
		{"photo_id": "p1", "title": "Robin", "width": "0"},
		{"photo_id": "p1", "title": "Robin", "width": "10", "key": "elsewhere/a"},
	}
	data, err := json.Marshal(records)
	if err != nil {
		t.Fatal(err)
	}
	writeTarget(t, root, map[string]string{"records.json": string(data), "run.ts": checksRun})
	cmd := exec.Command("node", "--experimental-transform-types", "--no-warnings", "run.ts")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run: %v\n%s\n%s", err, out, src)
	}
	var got []string
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("unexpected output %v:\n%s", err, out)
	}
	uploadErr := validator.CheckRecord(upload, "", map[string]string{"source": "elsewhere/a"})
	photoErr := validator.CheckRecord(photo, "photo_id", records[2])
	if uploadErr == nil || photoErr == nil {
		t.Fatal("expected the records to fail CheckRecord")
	}
	want := []string{
		"",
		"invalid_input: " + ir.CheckMessage("metadata", "Photo", "missing title; invalid width"),
		"invalid_input: " + ir.CheckMessage("metadata", "Photo", photoErr.Error()),
		"invalid_input: " + ir.CheckMessage("valid_upload", "Upload", uploadErr.Error()),
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
