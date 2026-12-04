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

func mustType(t *testing.T, s string) ir.FieldType {
	t.Helper()
	ft, err := ir.ParseFieldType(s)
	if err != nil {
		t.Fatal(err)
	}
	return ft
}

// getPhotoUseCase builds a use case exercising every kind of step: a fail step, a call with
// if_missing on an optional entity, a call with an optional scalar result used in CEL, a call
// with a required result, a call whose result is not used and a call without a result.
func getPhotoUseCase(t *testing.T) *ir.UseCase {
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
	get := ir.Method{Name: "Get", Params: []ir.Param{{Name: "photo_id", Type: mustType(t, "string")}}, Returns: &photo, ReturnsOptional: true}
	bonus := ir.Method{Name: "Bonus", Params: []ir.Param{{Name: "viewer", Type: mustType(t, "string")}}, Returns: &integer, ReturnsOptional: true}
	count := ir.Method{Name: "Count", Returns: &integer}
	touch := ir.Method{Name: "Touch", Params: []ir.Param{{Name: "photo", Type: photo}}}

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
	vars["photo"] = ir.TypeOf(photo)
	steps = append(steps, ir.Step{Name: "bonus", Call: "store", Method: bonus, Args: []ir.Expr{compile("viewer")},
		IfMissing: &ir.Failure{Kind: ir.FailConflict, Message: "no bonus"}})
	vars["bonus"] = ir.TypeOf(integer)
	steps = append(steps, ir.Step{Name: "views", Call: "store", Method: count})
	vars["views"] = ir.TypeOf(integer)
	steps = append(steps, ir.Step{Name: "total", Call: "store", Method: count})
	vars["total"] = ir.TypeOf(integer)
	steps = append(steps, ir.Step{Name: "touched", Call: "store", Method: touch, Args: []ir.Expr{compile("photo")}})

	return &ir.UseCase{
		Name:         "GetPhoto",
		Domain:       "catalog",
		Dependencies: map[string]ir.Dependency{"store": {Port: "PhotoStore", Method: "Get"}},
		Inputs:       []ir.Input{{Name: "photo_id", Type: ir.TypeString}, {Name: "viewer", Type: ir.TypeString}},
		Invariants:   []ir.Invariant{{Name: "photo_id_present", CEL: "size(photo_id) > 0", Expr: inv}},
		Execute:      true,
		Outputs:      []ir.Output{{Name: "photo", Type: photo}, {Name: "title", Type: mustType(t, "string")}, {Name: "views", Type: integer}},
		Steps:        steps,
		Results:      []ir.Expr{compile("photo"), compile(`viewer + "'s photo"`), compile("views + bonus * 2")},
	}
}

// generateApplication generates the use case into package application of module example.com/app.
func generateApplication(t *testing.T, uc *ir.UseCase) []byte {
	t.Helper()
	editor, err := go_ast.ParseSource([]byte("package application\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := editor.GenerateUseCase(uc, "example.com/app"); err != nil {
		t.Fatal(err)
	}
	if err := editor.GenerateUseCaseInput(uc); err != nil {
		t.Fatal(err)
	}
	if err := editor.GenerateUseCaseResults(uc); err != nil {
		t.Fatal(err)
	}
	out, err := editor.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestEditor_GenerateExecute(t *testing.T) {
	out := generateApplication(t, getPhotoUseCase(t))
	got := normalize(out)

	for _, want := range []string{
		"func (uc *GetPhoto) Execute(ctx context.Context, in GetPhotoInput) (GetPhotoOutput, error) {",
		`if err := in.Validate(); err != nil { return GetPhotoOutput{}, &GetPhotoError{Kind: "invalid_input", Message: err.Error()} }`,
		`if in.Viewer == "banned" { return GetPhotoOutput{}, &GetPhotoError{Kind: "forbidden", Message: "viewer is banned"} }`,
		`photo, err := uc.store.Get(ctx, in.PhotoID) if err != nil { return GetPhotoOutput{}, err } if photo == nil { return GetPhotoOutput{}, &GetPhotoError{Kind: "not_found", Message: "no such photo"} }`,
		`views, err := uc.store.Count(ctx) if err != nil { return GetPhotoOutput{}, err }`,
		`if _, err := uc.store.Count(ctx); err != nil { return GetPhotoOutput{}, err }`,
		`if err := uc.store.Touch(ctx, *photo); err != nil { return GetPhotoOutput{}, err }`,
		`return GetPhotoOutput{ Photo: *photo, Title: in.Viewer + "'s photo", Views: views + *bonus*2, }, nil`,
		"type GetPhotoOutput struct { Photo catalog.Photo Title string Views int64 }",
		"type GetPhotoError struct { Kind string Message string }",
		`func (e *GetPhotoError) Error() string { return e.Kind + ": " + e.Message }`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q, got:\n%s", want, out)
		}
	}

	t.Run("each type is a separate symbol and Execute belongs to the use case", func(t *testing.T) {
		lines := strings.Split(string(out), "\n")
		span := func(symbol string) string {
			start, end, found, err := go_ast.LocateSymbol(out, symbol)
			if err != nil || !found {
				t.Fatalf("expected %s to be locatable, got found=%v err=%v", symbol, found, err)
			}
			return strings.Join(lines[start-1:end], "\n")
		}
		if s := span("GetPhoto"); !strings.Contains(s, "Execute(") || strings.Contains(s, "func NewGetPhoto") {
			t.Errorf("expected the GetPhoto span to hold Execute and not the constructor, got:\n%s", s)
		}
		if s := span("GetPhotoError"); !strings.Contains(s, "Error() string") || strings.Contains(s, "GetPhotoOutput") {
			t.Errorf("expected the GetPhotoError span to hold its method only, got:\n%s", s)
		}
		if s := span("GetPhotoOutput"); strings.Contains(s, "GetPhotoError") {
			t.Errorf("expected the GetPhotoOutput span to exclude GetPhotoError, got:\n%s", s)
		}
	})

	t.Run("a map literal argument becomes a map[string]string literal", func(t *testing.T) {
		inputs := map[string]string{"key": "string"}
		env, err := validator.NewStepEnv(inputs, map[string]ir.ValueType{})
		if err != nil {
			t.Fatal(err)
		}
		item, err := env.Compile(`{'photo_id': key, 'source': 'upload'}`)
		if err != nil {
			t.Fatal(err)
		}
		put := ir.Method{Name: "Put", Params: []ir.Param{{Name: "item", Type: mustType(t, "map(string)")}}}
		uc := &ir.UseCase{
			Name: "Save", Domain: "catalog", Execute: true,
			Dependencies: map[string]ir.Dependency{"table": {Port: "Table", Method: "Put"}},
			Inputs:       []ir.Input{{Name: "key", Type: ir.TypeString}},
			Steps:        []ir.Step{{Name: "put", Call: "table", Method: put, Args: []ir.Expr{item}}},
		}
		got := normalize(generateApplication(t, uc))
		if want := `if err := uc.table.Put(ctx, map[string]string{"photo_id": in.Key, "source": "upload"}); err != nil { return err }`; !strings.Contains(got, want) {
			t.Errorf("expected %q, got:\n%s", want, got)
		}
	})

	t.Run("without outputs Execute only returns an error", func(t *testing.T) {
		uc := &ir.UseCase{Name: "Ping", Domain: "catalog", Execute: true}
		got := normalize(generateApplication(t, uc))
		if want := "func (uc *Ping) Execute(ctx context.Context) error { return nil }"; !strings.Contains(got, want) {
			t.Errorf("expected %q, got:\n%s", want, got)
		}
		if strings.Contains(got, "PingOutput") || strings.Contains(got, "catalog") {
			t.Errorf("expected no output type and no domain import, got:\n%s", got)
		}
	})

	t.Run("a step variable does not shadow a package", func(t *testing.T) {
		n := mustType(t, "int")
		uc := &ir.UseCase{
			Name: "Count", Domain: "catalog", Execute: true,
			Dependencies: map[string]ir.Dependency{"store": {Port: "PhotoStore", Method: "Count"}},
			Outputs:      []ir.Output{{Name: "n", Type: n}},
			Steps:        []ir.Step{{Name: "strings", Call: "store", Method: ir.Method{Name: "Count", Returns: &n}}},
			Results:      []ir.Expr{{Op: ir.OpVar, Type: ir.TypeInt, Value: "strings"}},
		}
		got := normalize(generateApplication(t, uc))
		if want := "strings_, err := uc.store.Count(ctx)"; !strings.Contains(got, want) {
			t.Errorf("expected %q, got:\n%s", want, got)
		}
	})
}

const catalogDomain = `package catalog

import "context"

type Photo struct {
	ID string
}

type PhotoStore interface {
	Get(ctx context.Context, photoId string) (*Photo, error)
	Bonus(ctx context.Context, viewer string) (*int64, error)
	Count(ctx context.Context) (int64, error)
	Touch(ctx context.Context, photo Photo) error
}
`

const executeSpec = `package application

import (
	"context"
	"errors"
	"testing"

	"example.com/app/domain/catalog"
)

type store struct {
	photos  map[string]catalog.Photo
	bonus   *int64
	touched []string
	err     error
}

func (s *store) Get(_ context.Context, id string) (*catalog.Photo, error) {
	if s.err != nil {
		return nil, s.err
	}
	if p, ok := s.photos[id]; ok {
		return &p, nil
	}
	return nil, nil
}

func (s *store) Bonus(context.Context, string) (*int64, error) { return s.bonus, nil }
func (s *store) Count(context.Context) (int64, error)          { return 10, nil }
func (s *store) Touch(_ context.Context, p catalog.Photo) error {
	s.touched = append(s.touched, p.ID)
	return nil
}

func kind(err error) string {
	var e *GetPhotoError
	if errors.As(err, &e) {
		return e.Kind
	}
	return ""
}

func TestExecute(t *testing.T) {
	three := int64(3)
	s := &store{photos: map[string]catalog.Photo{"p1": {ID: "p1"}}, bonus: &three}
	uc := NewGetPhoto(s)

	out, err := uc.Execute(context.Background(), GetPhotoInput{PhotoID: "p1", Viewer: "ann"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Photo.ID != "p1" || out.Title != "ann's photo" || out.Views != 16 {
		t.Errorf("unexpected output %+v", out)
	}
	if len(s.touched) != 1 || s.touched[0] != "p1" {
		t.Errorf("expected p1 to be touched, got %v", s.touched)
	}

	for name, tc := range map[string]struct {
		in   GetPhotoInput
		kind string
	}{
		"invalid input": {GetPhotoInput{Viewer: "ann"}, "invalid_input"},
		"fail step":     {GetPhotoInput{PhotoID: "p1", Viewer: "banned"}, "forbidden"},
		"if_missing":    {GetPhotoInput{PhotoID: "p2", Viewer: "ann"}, "not_found"},
	} {
		if _, err := uc.Execute(context.Background(), tc.in); kind(err) != tc.kind {
			t.Errorf("%s: expected kind %q, got %v", name, tc.kind, err)
		}
	}

	s.bonus = nil
	if _, err := uc.Execute(context.Background(), GetPhotoInput{PhotoID: "p1", Viewer: "ann"}); kind(err) != "conflict" {
		t.Errorf("expected kind conflict for a missing optional scalar, got %v", err)
	}

	boom := errors.New("boom")
	s.err = boom
	if _, err := uc.Execute(context.Background(), GetPhotoInput{PhotoID: "p1", Viewer: "ann"}); !errors.Is(err, boom) {
		t.Errorf("expected the dependency error as it is, got %v", err)
	}
}
`

// TestEditor_GenerateExecute_Runs compiles the generated use case against a domain package and
// runs a spec driving Execute through every kind of step.
func TestEditor_GenerateExecute_Runs(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the go tool")
	}
	dir := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/app\n\ngo 1.22\n")
	write("domain/catalog/catalog.go", catalogDomain)
	write("application/get_photo.go", string(generateApplication(t, getPhotoUseCase(t))))
	write("application/get_photo_test.go", executeSpec)

	cmd := exec.Command("go", "test", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOTOOLCHAIN=local")
	if out, err := cmd.CombinedOutput(); err != nil {
		generated, _ := os.ReadFile(filepath.Join(dir, "application/get_photo.go"))
		t.Fatalf("go test failed: %v\n%s\ngenerated:\n%s", err, out, generated)
	}
}
