// Copyright matttrach 2026

package ts_ast_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ast/ts_ast"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

// viewPhotoUseCase builds a use case with a fail step, a call with if_missing, two calls of the
// same dependency around a call without a result, and a dependency no step calls, with a
// scenario case for each kind of outcome.
func viewPhotoUseCase(t *testing.T, port ir.Port) *ir.UseCase {
	t.Helper()
	find, count, record := port.Methods[0], port.Methods[1], port.Methods[2]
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
	banned := compile(`viewer == "banned"`)
	steps := []ir.Step{{Name: "banned", When: &banned, Fail: &ir.Failure{Kind: ir.FailForbidden, Message: "viewer is banned"}}}
	steps = append(steps, ir.Step{Name: "found", Call: "photos", Method: find, Args: []ir.Expr{compile("photo_id")},
		IfMissing: &ir.Failure{Kind: ir.FailNotFound, Message: "no such photo"}})
	vars["found"] = ir.TypeOf(*find.Returns)
	steps = append(steps, ir.Step{Name: "before", Call: "views", Method: count, Args: []ir.Expr{compile("photo_id")}})
	vars["before"] = ir.TypeInt
	steps = append(steps, ir.Step{Name: "touch", Call: "touch", Method: record, Args: []ir.Expr{compile("photo_id")}})
	steps = append(steps, ir.Step{Name: "after", Call: "views", Method: count, Args: []ir.Expr{compile("photo_id")}})
	vars["after"] = ir.TypeInt

	values := map[string]any{"photo_id": "p1", "viewer": "ann"}
	return &ir.UseCase{
		Name:   "ViewPhoto",
		Domain: "catalog",
		Dependencies: map[string]ir.Dependency{
			"audit":  {Port: "PhotoStore", Method: "RecordView"},
			"photos": {Port: "PhotoStore", Method: "FindByID"},
			"touch":  {Port: "PhotoStore", Method: "RecordView"},
			"views":  {Port: "PhotoStore", Method: "CountViews"},
		},
		Inputs:     []ir.Input{{Name: "photo_id", Type: ir.TypeString}, {Name: "viewer", Type: ir.TypeString}},
		Invariants: []ir.Invariant{{Name: "photo_id_given", CEL: "size(photo_id) > 0", Expr: inv}},
		Execute:    true,
		Outputs:    []ir.Output{{Name: "photo", Type: *find.Returns}, {Name: "views", Type: *count.Returns}, {Name: "added", Type: *count.Returns}},
		Steps:      steps,
		Results:    []ir.Expr{compile("found"), compile("after"), compile("after - before")},
		ScenarioCases: []ir.ScenarioCase{
			{Scenario: "found", Values: values,
				Stubs:   map[string]ir.Stub{"before": {Value: int64(41)}, "after": {Value: int64(42)}},
				Outputs: map[string]any{"views": int64(42), "added": int64(1)}},
			{Scenario: "banned", Values: map[string]any{"photo_id": "p1", "viewer": "banned"}, ExpectKind: ir.FailForbidden},
			{Scenario: "invalid", Values: map[string]any{"photo_id": "", "viewer": "ann"}, ExpectKind: ir.FailInvalidInput},
			{Scenario: "missing", Values: values, Stubs: map[string]ir.Stub{"found": {Absent: true}}, ExpectKind: ir.FailNotFound},
			{Scenario: "store down", Values: values, Stubs: map[string]ir.Stub{"touch": {Error: true}}, ExpectStep: "touch"},
		},
	}
}

// scenariosTSConfig is strictTSConfig checking application/ too, with the describe/it globals
// declared. Like the scaffold's, it allows unused names, as a dependency no step calls is a field
// that is never read.
var scenariosTSConfig = strings.Replace(strictTSConfig, `"include": ["domain/**/*.ts"]`,
	`"include": ["domain/**/*.ts", "application/**/*.ts", "test/describe.d.ts"]`, 1)

const scenariosGlobals = `import { describe, it } from "node:test";
Object.assign(globalThis, { describe, it });
`

const scenariosDescribeDTS = `declare function describe(name: string, fn: () => void | Promise<void>): void;
declare function it(name: string, fn: () => void | Promise<void>): void;
`

func TestGenerateUseCaseScenarios(t *testing.T) {
	port := ir.Port{Name: "PhotoStore", Domain: "catalog", Methods: []ir.Method{
		method(t, "FindByID", "Photo", true, [2]string{"id", "string"}),
		method(t, "CountViews", "int", false, [2]string{"id", "string"}),
		method(t, "RecordView", "", false, [2]string{"id", "string"}),
	}}
	uc := viewPhotoUseCase(t, port)

	root := t.TempDir()
	writeTarget(t, root, map[string]string{
		"package.json":                     `{"type": "module"}`,
		"tsconfig.json":                    scenariosTSConfig,
		"test/globals.mjs":                 scenariosGlobals,
		"test/describe.d.ts":               scenariosDescribeDTS,
		"domain/catalog/catalogtest/.keep": "",
		"application/.keep":                "",
	})
	domain := filepath.Join(root, "domain", "catalog")
	ucPath := filepath.Join(root, "application", "ViewPhoto.ts")
	specPath := filepath.Join(root, "application", "ViewPhoto.spec.ts")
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
		"scenarios": func() error { return ts_ast.GenerateUseCaseScenarios(specPath, uc) },
	} {
		if err := generate(); err != nil {
			t.Fatalf("generate %s: %v", name, err)
		}
	}

	src := readFile(t, specPath)
	t.Run("each scenario runs execute against the fakes", func(t *testing.T) {
		for _, want := range []string{
			`import { ViewPhoto, ViewPhotoInput, ViewPhotoError } from "./ViewPhoto.ts";`,
			`import { FakePhotoStore } from "../domain/catalog/catalogtest/FakePhotoStore.ts";`,
			"describe(\"ViewPhoto\", () => {\n    it(\"found\", async () => {\n",
			"        const fakePhotos = new FakePhotoStore();\n        fakePhotos.findByIDFunc = async () => ({}) as never;\n",
			"        let callsViews = 0;\n" +
				"        fakeViews.countViewsFunc = async () => {\n" +
				"            callsViews++;\n" +
				"            switch (callsViews) {\n" +
				"                case 1:\n" +
				"                    return 41;\n" +
				"                default:\n" +
				"                    return 42;\n" +
				"            }\n" +
				"        };\n",
			"        const uc = new ViewPhoto(undefined as never, fakePhotos, fakeTouch, fakeViews);\n",
			"        const out = await uc.execute(new ViewPhotoInput({ photoId: \"p1\", viewer: \"ann\" }));\n" +
				"        if (out.views !== 42) {\n" +
				"            throw new Error(\"views should be 42, got \" + String(out.views));\n" +
				"        }\n",
			"        if (!(caught instanceof ViewPhotoError) || caught.kind !== \"forbidden\") {\n",
			"        const errTouch = new Error(\"touch failed\");\n",
			"        if (caught !== errTouch) {\n",
		} {
			if !strings.Contains(src, want) {
				t.Errorf("missing %q in:\n%s", want, src)
			}
		}
	})

	run := func() (string, error) {
		cmd := exec.Command("node", "--experimental-transform-types", "--no-warnings", "--import", "./test/globals.mjs",
			"--test-reporter=tap", "--test", "application/ViewPhoto.spec.ts")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	t.Run("the generated tests type check and pass", func(t *testing.T) {
		assertTypeChecks(t, root)
		if out, err := run(); err != nil || !strings.Contains(out, "# pass 5") {
			t.Errorf("expected the scenarios to pass, got err=%v:\n%s\n%s", err, out, src)
		}
	})

	t.Run("a scenario execute does not meet fails", func(t *testing.T) {
		if _, _, err := ts_ast.RemoveSymbol(specPath, uc.Name); err != nil {
			t.Fatal(err)
		}
		uc.ScenarioCases[0].Outputs["views"] = int64(43)
		if err := ts_ast.GenerateUseCaseScenarios(specPath, uc); err != nil {
			t.Fatal(err)
		}
		if out, err := run(); err == nil || !strings.Contains(out, "views should be 43, got 42") {
			t.Errorf("expected the found scenario to fail, got err=%v:\n%s", err, out)
		}
	})
}

// TestGenerateUseCaseScenariosWithChecks gives a check step's records as maps, and expects the
// message of the failures.
func TestGenerateUseCaseScenariosWithChecks(t *testing.T) {
	uc, port, photo, upload := checksUseCase(t)
	good := map[string]string{"photo_id": "p1", "title": "Robin", "width": "10"}
	values := map[string]any{"key": "uploads/a"}
	uc.ScenarioCases = []ir.ScenarioCase{
		{Scenario: "valid", Values: values, Stubs: map[string]ir.Stub{"metadata": {Value: good}}},
		{Scenario: "untitled", Values: values, Stubs: map[string]ir.Stub{"metadata": {Value: map[string]string{"photo_id": "p1", "width": "10"}}},
			ExpectKind: ir.FailInvalidInput, ExpectMessage: ir.CheckMessage("metadata", "Photo", "missing title")},
		{Scenario: "present", Values: values,
			ExpectKind: ir.FailInvalidInput, ExpectMessage: ir.CheckMessage("metadata", "Photo", "missing photo_id, title, width")},
		{Scenario: "elsewhere", Values: map[string]any{"key": "elsewhere/a"}, Stubs: map[string]ir.Stub{"metadata": {Value: good}},
			ExpectKind: ir.FailInvalidInput},
	}
	root := t.TempDir()
	writeTarget(t, root, map[string]string{
		"package.json":                     `{"type": "module"}`,
		"tsconfig.json":                    scenariosTSConfig,
		"test/globals.mjs":                 scenariosGlobals,
		"test/describe.d.ts":               scenariosDescribeDTS,
		"domain/catalog/catalogtest/.keep": "",
		"application/.keep":                "",
	})
	domain := filepath.Join(root, "domain", "catalog")
	ucPath := filepath.Join(root, "application", "Check.ts")
	specPath := filepath.Join(root, "application", "Check.spec.ts")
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
		"scenarios": func() error { return ts_ast.GenerateUseCaseScenarios(specPath, uc) },
	} {
		if err := generate(); err != nil {
			t.Fatalf("generate %s: %v", name, err)
		}
	}
	src := readFile(t, specPath)
	for _, want := range []string{
		`fakeRecords.describeFunc = async () => ({ "photo_id": "p1", "title": "Robin", "width": "10" });`,
		`if (!(caught instanceof CheckError) || caught.kind !== "invalid_input" || caught.message !== "metadata is not a valid Photo: missing title") {`,
		`if (!(caught instanceof CheckError) || caught.kind !== "invalid_input") {`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("missing %q in:\n%s", want, src)
		}
	}
	run := func() (string, error) {
		cmd := exec.Command("node", "--experimental-transform-types", "--no-warnings", "--import", "./test/globals.mjs",
			"--test-reporter=tap", "--test", "application/Check.spec.ts")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	assertTypeChecks(t, root)
	if out, err := run(); err != nil || !strings.Contains(out, "# pass 4") {
		t.Fatalf("expected the scenarios to pass, got err=%v:\n%s\n%s", err, out, src)
	}

	if _, _, err := ts_ast.RemoveSymbol(specPath, uc.Name); err != nil {
		t.Fatal(err)
	}
	uc.ScenarioCases[1].ExpectMessage = ir.CheckMessage("metadata", "Photo", "missing width")
	if err := ts_ast.GenerateUseCaseScenarios(specPath, uc); err != nil {
		t.Fatal(err)
	}
	if out, err := run(); err == nil || !strings.Contains(out, "# fail 1") {
		t.Errorf("expected the untitled scenario to fail on its message, got err=%v:\n%s", err, out)
	}
}
