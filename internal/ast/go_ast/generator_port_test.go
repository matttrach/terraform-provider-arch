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
)

func method(t *testing.T, name, returns string, optional bool, params ...[2]string) ir.Method {
	t.Helper()
	m := ir.Method{Name: name, ReturnsOptional: optional}
	for _, p := range params {
		ft, err := ir.ParseFieldType(p[1])
		if err != nil {
			t.Fatal(err)
		}
		m.Params = append(m.Params, ir.Param{Name: p[0], Type: ft})
	}
	if returns != "" {
		ft, err := ir.ParseFieldType(returns)
		if err != nil {
			t.Fatal(err)
		}
		m.Returns = &ft
	}
	return m
}

func photoRepository(t *testing.T) ir.Port {
	return ir.Port{Name: "PhotoRepository", Domain: "catalog", Methods: []ir.Method{
		method(t, "Save", "", false, [2]string{"photo", "Photo"}),
		method(t, "FindByID", "Photo", true, [2]string{"id", "string"}),
		method(t, "List", "list(Photo)", false, [2]string{"limit", "int"}, [2]string{"taken_after", "time"}),
		method(t, "Count", "int", false),
	}}
}

func generateWith(t *testing.T, pkg string, generate func(*go_ast.Editor) error) string {
	t.Helper()
	editor, err := go_ast.ParseSource([]byte("package " + pkg + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := generate(editor); err != nil {
		t.Fatalf("generate: %v", err)
	}
	out, err := editor.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func photoEntity(t *testing.T) string {
	return generateWith(t, "catalog", func(e *go_ast.Editor) error {
		return e.GenerateEntity(ir.Entity{Name: "Photo", Domain: "catalog", Fields: []ir.Field{
			constraintField(t, "species", "string", false),
		}})
	})
}

func TestEditor_GeneratePortMethods(t *testing.T) {
	const module = "example.com/birds"
	port := photoRepository(t)
	portSrc := generateWith(t, "catalog", func(e *go_ast.Editor) error { return e.GeneratePort(port) })
	unimplementedSrc := generateWith(t, "catalog", func(e *go_ast.Editor) error { return e.GeneratePortUnimplemented(port) })
	fakeSrc := generateWith(t, "catalogtest", func(e *go_ast.Editor) error { return e.GeneratePortFake(port, module) })
	adapterSrc := generateWith(t, "adapters", func(e *go_ast.Editor) error {
		return e.GenerateAdapter(ir.Adapter{Name: "PhotoRepositoryDynamo", Port: port.Name, Domain: "catalog", Type: "dynamodb"}, module)
	})

	t.Run("the port declares each method with a context and an error", func(t *testing.T) {
		got := normalize([]byte(portSrc))
		want := `package catalog import ( "context" "time" ) ` +
			"// PhotoRepository is a port of the catalog domain. type PhotoRepository interface { " +
			"Save(ctx context.Context, photo Photo) error " +
			"FindByID(ctx context.Context, id string) (*Photo, error) " +
			"List(ctx context.Context, limit int64, takenAfter time.Time) ([]Photo, error) " +
			"Count(ctx context.Context) (int64, error) }"
		if got != want {
			t.Errorf("expected\n%s\ngot\n%s", want, got)
		}
	})

	t.Run("the unimplemented port fails each method", func(t *testing.T) {
		got := normalize([]byte(unimplementedSrc))
		for _, want := range []string{
			`import ( "context" "errors" "time" )`,
			"type UnimplementedPhotoRepository struct{} var _ PhotoRepository = UnimplementedPhotoRepository{}",
			"// Save is not implemented. func (UnimplementedPhotoRepository) Save(ctx context.Context, photo Photo) error { " +
				`return errors.New("PhotoRepository.Save is not implemented") }`,
			`return nil, errors.New("PhotoRepository.FindByID is not implemented")`,
			`return 0, errors.New("PhotoRepository.Count is not implemented")`,
		} {
			if !strings.Contains(got, want) {
				t.Errorf("expected output to contain\n%s\ngot\n%s", want, got)
			}
		}
	})

	t.Run("an empty port has an empty unimplemented port", func(t *testing.T) {
		got := normalize([]byte(generateWith(t, "catalog", func(e *go_ast.Editor) error {
			return e.GeneratePortUnimplemented(ir.Port{Name: "Clock", Domain: "catalog"})
		})))
		if strings.Contains(got, "import") || !strings.HasSuffix(got, "type UnimplementedClock struct{} var _ Clock = UnimplementedClock{}") {
			t.Errorf("expected an empty struct and no imports, got\n%s", got)
		}
	})

	t.Run("the fake records calls and runs its handlers", func(t *testing.T) {
		got := normalize([]byte(fakeSrc))
		for _, want := range []string{
			`"example.com/birds/domain/catalog"`,
			"type FakePhotoRepository struct { mu sync.Mutex",
			"SaveFunc func(ctx context.Context, photo catalog.Photo) error",
			"SaveCalls []struct{ Photo catalog.Photo }",
			"CountCalls []struct{}",
			"var _ catalog.PhotoRepository = (*FakePhotoRepository)(nil)",
			"func (fake *FakePhotoRepository) FindByID(ctx context.Context, id string) (*catalog.Photo, error) { " +
				"fake.mu.Lock() fake.FindByIDCalls = append(fake.FindByIDCalls, struct{ ID string }{id}) " +
				"fn := fake.FindByIDFunc fake.mu.Unlock() if fn != nil { return fn(ctx, id) } return nil, nil }",
			`return 0, errors.New("FakePhotoRepository.Count is not stubbed: set CountFunc")`,
			`return nil, errors.New("FakePhotoRepository.List is not stubbed: set ListFunc")`,
		} {
			if !strings.Contains(got, want) {
				t.Errorf("expected output to contain\n%s\ngot\n%s", want, got)
			}
		}
	})

	t.Run("the adapter embeds the unimplemented port", func(t *testing.T) {
		got := normalize([]byte(adapterSrc))
		want := "// PhotoRepositoryDynamo is the dynamodb adapter for catalog.PhotoRepository. " +
			"type PhotoRepositoryDynamo struct { catalog.UnimplementedPhotoRepository } " +
			"var _ catalog.PhotoRepository = (*PhotoRepositoryDynamo)(nil)"
		if !strings.Contains(got, want) {
			t.Errorf("expected output to contain\n%s\ngot\n%s", want, got)
		}
	})

	t.Run("each type owns its methods", func(t *testing.T) {
		for name, src := range map[string]string{
			"PhotoRepository":              portSrc,
			"UnimplementedPhotoRepository": unimplementedSrc,
			"FakePhotoRepository":          fakeSrc,
			"PhotoRepositoryDynamo":        adapterSrc,
		} {
			editor, err := go_ast.ParseSource([]byte(src))
			if err != nil {
				t.Fatal(err)
			}
			if !editor.RemoveSymbol(name) {
				t.Errorf("expected %s to be removed", name)
			}
			if !editor.IsEmpty() {
				out, _ := editor.Bytes()
				t.Errorf("expected an empty file after removing %s, got\n%s", name, out)
			}
		}
	})

	t.Run("a parameter named after the domain does not shadow it", func(t *testing.T) {
		port := ir.Port{Name: "Ledger", Domain: "photo", Methods: []ir.Method{
			method(t, "Get", "Photo", false, [2]string{"photo", "Photo"}),
		}}
		got := normalize([]byte(generateWith(t, "phototest", func(e *go_ast.Editor) error { return e.GeneratePortFake(port, module) })))
		want := "func (fake *FakeLedger) Get(ctx context.Context, photo_ photo.Photo) (photo.Photo, error)"
		if !strings.Contains(got, want) {
			t.Errorf("expected output to contain\n%s\ngot\n%s", want, got)
		}
	})

	t.Run("the generated code behaves", func(t *testing.T) {
		if _, err := exec.LookPath("go"); err != nil {
			t.Skip("go is not on the PATH")
		}
		dir := t.TempDir()
		files := map[string]string{
			"go.mod":                            "module " + module + "\n\ngo 1.22\n",
			"domain/catalog/Photo.go":           photoEntity(t),
			"domain/catalog/PhotoRepository.go": portSrc,

			"domain/catalog/UnimplementedPhotoRepository.go":    unimplementedSrc,
			"domain/catalog/catalogtest/FakePhotoRepository.go": fakeSrc,
			"adapters/PhotoRepositoryDynamo.go":                 adapterSrc,
			"adapters/adapters_test.go":                         adaptersTestSrc,
		}
		for name, src := range files {
			path := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command("go", "test", "./...")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go test failed: %v\n%s\n%s\n%s", err, out, fakeSrc, adapterSrc)
		}
	})
}

// adaptersTestSrc drives the generated fake and adapter in a temporary module.
const adaptersTestSrc = `package adapters

import (
	"context"
	"testing"
	"time"

	"example.com/birds/domain/catalog"
	"example.com/birds/domain/catalog/catalogtest"
)

func TestBehavior(t *testing.T) {
	ctx := context.Background()
	fake := &catalogtest.FakePhotoRepository{}
	var repo catalog.PhotoRepository = fake
	if err := repo.Save(ctx, catalog.Photo{ID: "p1"}); err != nil {
		t.Errorf("save: %v", err)
	}
	if len(fake.SaveCalls) != 1 || fake.SaveCalls[0].Photo.ID != "p1" {
		t.Errorf("save calls: %+v", fake.SaveCalls)
	}
	if photo, err := repo.FindByID(ctx, "p1"); photo != nil || err != nil {
		t.Errorf("unstubbed find: %v %v", photo, err)
	}
	fake.FindByIDFunc = func(_ context.Context, id string) (*catalog.Photo, error) {
		return &catalog.Photo{ID: id}, nil
	}
	if photo, err := repo.FindByID(ctx, "p2"); err != nil || photo.ID != "p2" {
		t.Errorf("stubbed find: %v %v", photo, err)
	}
	if _, err := repo.Count(ctx); err == nil || err.Error() != "FakePhotoRepository.Count is not stubbed: set CountFunc" {
		t.Errorf("unstubbed count: %v", err)
	}
	var adapter catalog.PhotoRepository = &PhotoRepositoryDynamo{}
	if _, err := adapter.List(ctx, 1, time.Time{}); err == nil || err.Error() != "PhotoRepository.List is not implemented" {
		t.Errorf("adapter list: %v", err)
	}
}
`
