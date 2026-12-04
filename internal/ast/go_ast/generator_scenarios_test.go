// Copyright matttrach 2026

package go_ast_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ast/go_ast"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

// viewPhotoUseCase builds a use case with a fail step, a call with if_missing, two calls of the
// same dependency around a call without a result, and a dependency no step calls, with a
// scenario case for each kind of outcome.
func viewPhotoUseCase(t *testing.T) (*ir.UseCase, ir.Port) {
	t.Helper()
	inputs := map[string]string{"photo_id": "string", "viewer": "string"}
	invEnv, err := validator.NewInvariantEnv(inputs)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := invEnv.Compile("size(photo_id) > 0")
	if err != nil {
		t.Fatal(err)
	}
	photo := mustType(t, "Photo")
	integer := mustType(t, "int")
	id := []ir.Param{{Name: "id", Type: mustType(t, "string")}}
	find := ir.Method{Name: "FindByID", Params: id, Returns: &photo, ReturnsOptional: true}
	count := ir.Method{Name: "CountViews", Params: id, Returns: &integer}
	record := ir.Method{Name: "RecordView", Params: id}
	port := ir.Port{Name: "PhotoStore", Domain: "catalog", Methods: []ir.Method{find, count, record}}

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
	vars["found"] = ir.TypeOf(photo)
	steps = append(steps, ir.Step{Name: "before", Call: "views", Method: count, Args: []ir.Expr{compile("photo_id")}})
	vars["before"] = ir.TypeInt
	steps = append(steps, ir.Step{Name: "touch", Call: "touch", Method: record, Args: []ir.Expr{compile("photo_id")}})
	steps = append(steps, ir.Step{Name: "after", Call: "views", Method: count, Args: []ir.Expr{compile("photo_id")}})
	vars["after"] = ir.TypeInt

	values := map[string]any{"photo_id": "p1", "viewer": "ann"}
	uc := &ir.UseCase{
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
		Outputs:    []ir.Output{{Name: "photo", Type: photo}, {Name: "views", Type: integer}, {Name: "added", Type: integer}},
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
	return uc, port
}

func generateScenarios(t *testing.T, uc *ir.UseCase) []byte {
	t.Helper()
	editor, err := go_ast.ParseSource([]byte("package application_test\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := editor.GenerateUseCaseScenarios(uc, "example.com/app", "example.com/app"); err != nil {
		t.Fatal(err)
	}
	out, err := editor.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestEditor_GenerateUseCaseScenarios(t *testing.T) {
	uc, _ := viewPhotoUseCase(t)
	out := generateScenarios(t, uc)
	got := normalize(out)
	for _, want := range []string{
		`"example.com/app/application"`,
		`"example.com/app/domain/catalog"`,
		`"example.com/app/domain/catalog/catalogtest"`,
		"func TestViewPhoto(t *testing.T) {",
		`t.Run("found", func(t *testing.T) {`,
		"fakePhotos := &catalogtest.FakePhotoStore{}",
		"fakePhotos.FindByIDFunc = func(_ context.Context, _ string) (*catalog.Photo, error) { return &catalog.Photo{}, nil }",
		"callsViews := 0 fakeViews.CountViewsFunc = func(_ context.Context, _ string) (int64, error) { callsViews++ switch callsViews { case 1: return 41, nil default: return 42, nil } }",
		"fakeTouch.RecordViewFunc = func(_ context.Context, _ string) error { return nil }",
		"uc := application.NewViewPhoto(nil, fakePhotos, fakeTouch, fakeViews)",
		`out, err := uc.Execute(context.Background(), application.ViewPhotoInput{PhotoID: "p1", Viewer: "ann"})`,
		`if out.Views != 42 { t.Errorf("Views = %v, want 42", out.Views) }`,
		`if out.Added != 1 {`,
		`var ucErr *application.ViewPhotoError if !errors.As(err, &ucErr) || ucErr.Kind != "forbidden" {`,
		`_, err := uc.Execute(context.Background(), application.ViewPhotoInput{PhotoID: "", Viewer: "ann"})`,
		"return nil, nil",
		`errTouch := errors.New("touch failed")`,
		"fakeTouch.RecordViewFunc = func(_ context.Context, _ string) error { return errTouch }",
		`if !errors.Is(err, errTouch) { t.Fatalf("expected the error of step touch, got %v", err) }`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q, got:\n%s", want, out)
		}
	}
	if _, _, found, err := go_ast.LocateSymbol(out, "TestViewPhoto"); err != nil || !found {
		t.Errorf("expected TestViewPhoto to be locatable, got found=%v err=%v", found, err)
	}
}

// TestEditor_GenerateUseCaseScenarios_Runs generates the domain, the fake, the use case and its
// scenario tests into a module and runs them with the go tool.
func TestEditor_GenerateUseCaseScenarios_Runs(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the go tool")
	}
	uc, port := viewPhotoUseCase(t)
	dir := t.TempDir()
	write := func(rel string, content []byte) {
		t.Helper()
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	generate := func(pkg string, gen func(e *go_ast.Editor) error) []byte {
		t.Helper()
		editor, err := go_ast.ParseSource([]byte("package " + pkg + "\n"))
		if err != nil {
			t.Fatal(err)
		}
		if err := gen(editor); err != nil {
			t.Fatal(err)
		}
		out, err := editor.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	entity := ir.Entity{Name: "Photo", Domain: "catalog", Fields: []ir.Field{{Name: "species", Type: mustType(t, "string")}}}
	write("go.mod", []byte("module example.com/app\n\ngo 1.22\n"))
	write("domain/catalog/photo.go", generate("catalog", func(e *go_ast.Editor) error { return e.GenerateEntity(entity) }))
	write("domain/catalog/photo_store.go", generate("catalog", func(e *go_ast.Editor) error { return e.GeneratePort(port) }))
	write("domain/catalog/catalogtest/fake_photo_store.go", generate("catalogtest", func(e *go_ast.Editor) error {
		return e.GeneratePortFake(port, "example.com/app")
	}))
	write("application/view_photo.go", generateApplication(t, uc))
	write("application/view_photo_test.go", generateScenarios(t, uc))

	cmd := exec.Command("go", "test", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOTOOLCHAIN=local")
	if out, err := cmd.CombinedOutput(); err != nil {
		test, _ := os.ReadFile(filepath.Join(dir, "application/view_photo_test.go"))
		t.Fatalf("go test failed: %v\n%s\ntest:\n%s", err, out, test)
	}

	t.Run("a scenario Execute does not meet fails", func(t *testing.T) {
		uc.ScenarioCases[0].Outputs["views"] = int64(43)
		write("application/view_photo_test.go", generateScenarios(t, uc))
		cmd := exec.Command("go", "test", "./...")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOTOOLCHAIN=local")
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "Views = 42, want 43") {
			t.Errorf("expected the found scenario to fail, got %v:\n%s", err, out)
		}
	})
}
