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

func method(t *testing.T, name, returns string, optional bool, params ...[2]string) ir.Method {
	t.Helper()
	m := ir.Method{Name: name, ReturnsOptional: optional}
	for _, p := range params {
		m.Params = append(m.Params, ir.Param{Name: p[0], Type: entityField(t, p[0], p[1], false).Type})
	}
	if returns != "" {
		ft := entityField(t, "result", returns, false).Type
		m.Returns = &ft
	}
	return m
}

const portMethodsSpec = `import { FakePhotoRepository } from "./domain/catalog/catalogtest/FakePhotoRepository.ts";
import { PhotoRepositoryDynamo } from "./adapters/PhotoRepositoryDynamo.ts";
import { Photo } from "./domain/catalog/Photo.ts";
import { test } from "node:test";
import assert from "node:assert/strict";

test("fake and adapter", async () => {
    const fake = new FakePhotoRepository();
    await fake.save(new Photo("p1", "heron"));
    assert.equal(fake.calls.save.length, 1);
    assert.equal(fake.calls.save[0][0].id, "p1");
    assert.equal(await fake.findByID("p1"), undefined);
    fake.findByIDFunc = async (id) => new Photo(id, "egret");
    assert.equal((await fake.findByID("p2"))?.species, "egret");
    assert.deepEqual(fake.calls.findByID, [["p1"], ["p2"]]);
    await assert.rejects(fake.count(), /FakePhotoRepository.count is not stubbed: set countFunc/);
    await assert.rejects(new PhotoRepositoryDynamo().list(1, new Date()), /PhotoRepository.list is not implemented/);
});
`

func TestGeneratePortMethods(t *testing.T) {
	port := ir.Port{Name: "PhotoRepository", Domain: "catalog", Methods: []ir.Method{
		method(t, "Save", "", false, [2]string{"photo", "Photo"}),
		method(t, "FindByID", "Photo", true, [2]string{"id", "string"}),
		method(t, "List", "list(Photo)", false, [2]string{"limit", "int"}, [2]string{"taken_after", "time"}),
		method(t, "Count", "int", false),
	}}
	adapter := ir.Adapter{Name: "PhotoRepositoryDynamo", Port: port.Name, Domain: "catalog", Type: "dynamodb"}

	root := t.TempDir()
	writeTarget(t, root, map[string]string{
		"package.json":                     `{"type": "module"}`,
		"tsconfig.json":                    strictTSConfig,
		"domain/catalog/catalogtest/.keep": "",
		"adapters/.keep":                   "",
	})
	domain := filepath.Join(root, "domain", "catalog")
	portPath := filepath.Join(domain, "PhotoRepository.ts")
	fakePath := filepath.Join(domain, "catalogtest", "FakePhotoRepository.ts")
	adapterPath := filepath.Join(root, "adapters", "PhotoRepositoryDynamo.ts")
	photo := ir.Entity{Name: "Photo", Domain: "catalog", Fields: []ir.Field{entityField(t, "species", "string", false)}}
	for name, generate := range map[string]func() error{
		"entity": func() error { return ts_ast.GenerateEntity(filepath.Join(domain, "Photo.ts"), photo) },
		"port": func() error {
			if err := ts_ast.GeneratePort(portPath, port); err != nil {
				return err
			}
			return ts_ast.GeneratePortUnimplemented(portPath, port)
		},
		"fake":    func() error { return ts_ast.GeneratePortFake(fakePath, port) },
		"adapter": func() error { return ts_ast.GenerateAdapter(adapterPath, adapter) },
	} {
		if err := generate(); err != nil {
			t.Fatalf("generate %s: %v", name, err)
		}
	}

	t.Run("The port declares each method returning a promise", func(t *testing.T) {
		want := "import type { Photo } from \"./Photo\";\n" +
			"\n" +
			"/** PhotoRepository is a port of the catalog domain. */\n" +
			"export interface PhotoRepository {\n" +
			"    save(photo: Photo): Promise<void>;\n" +
			"    findByID(id: string): Promise<Photo | undefined>;\n" +
			"    list(limit: number, takenAfter: Date): Promise<Photo[]>;\n" +
			"    count(): Promise<number>;\n" +
			"}\n" +
			"\n" +
			"/**\n" +
			" * UnimplementedPhotoRepository implements PhotoRepository with methods that reject as not implemented.\n" +
			" * Adapters extend it, so they only define the methods they implement.\n" +
			" */\n" +
			"export class UnimplementedPhotoRepository implements PhotoRepository {\n" +
			"    async save(_photo: Photo): Promise<void> {\n" +
			"        throw new Error(\"PhotoRepository.save is not implemented\");\n" +
			"    }\n" +
			"\n" +
			"    async findByID(_id: string): Promise<Photo | undefined> {\n" +
			"        throw new Error(\"PhotoRepository.findByID is not implemented\");\n" +
			"    }\n" +
			"\n" +
			"    async list(_limit: number, _takenAfter: Date): Promise<Photo[]> {\n" +
			"        throw new Error(\"PhotoRepository.list is not implemented\");\n" +
			"    }\n" +
			"\n" +
			"    async count(): Promise<number> {\n" +
			"        throw new Error(\"PhotoRepository.count is not implemented\");\n" +
			"    }\n" +
			"}\n"
		if got := readFile(t, portPath); got != want {
			t.Errorf("expected\n%s\ngot\n%s", want, got)
		}
	})

	t.Run("The fake records calls and runs its handlers", func(t *testing.T) {
		src := readFile(t, fakePath)
		for _, want := range []string{
			`import type { PhotoRepository } from "../PhotoRepository";`,
			`import type { Photo } from "../Photo";`,
			"export class FakePhotoRepository implements PhotoRepository {",
			"        list: [limit: number, takenAfter: Date][];\n",
			"    } = { save: [], findByID: [], list: [], count: [] };",
			"    findByIDFunc: ((id: string) => Promise<Photo | undefined>) | undefined = undefined;",
			"    async findByID(id: string): Promise<Photo | undefined> {\n" +
				"        this.calls.findByID.push([id]);\n" +
				"        if (this.findByIDFunc) {\n" +
				"            return this.findByIDFunc(id);\n" +
				"        }\n" +
				"        return undefined;\n" +
				"    }\n",
		} {
			if !strings.Contains(src, want) {
				t.Errorf("missing %q in:\n%s", want, src)
			}
		}
	})

	t.Run("The adapter extends the unimplemented port", func(t *testing.T) {
		want := "import { UnimplementedPhotoRepository } from \"../domain/catalog/PhotoRepository.ts\";\n" +
			"\n" +
			"/** PhotoRepositoryDynamo is the dynamodb adapter for catalog.PhotoRepository. */\n" +
			"export class PhotoRepositoryDynamo extends UnimplementedPhotoRepository {}\n"
		if got := readFile(t, adapterPath); got != want {
			t.Errorf("expected\n%s\ngot\n%s", want, got)
		}
	})

	t.Run("The generated code type checks and behaves", func(t *testing.T) {
		assertTypeChecks(t, root)
		writeTarget(t, root, map[string]string{"port.spec.ts": portMethodsSpec})
		cmd := exec.Command("node", "--experimental-strip-types", "--no-warnings", "--test-reporter=tap", "--test", "port.spec.ts")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "# pass 1") {
			t.Errorf("expected the spec to pass, got err=%v:\n%s\n%s", err, out, readFile(t, fakePath))
		}
	})

	t.Run("Removing each symbol empties its file", func(t *testing.T) {
		for _, ref := range [][2]string{
			{portPath, port.Name}, {portPath, ir.UnimplementedName(port.Name)},
			{fakePath, ir.FakeName(port.Name)}, {adapterPath, adapter.Name},
		} {
			if _, _, err := ts_ast.RemoveSymbol(ref[0], ref[1]); err != nil {
				t.Errorf("remove %s: %v", ref[1], err)
			}
		}
		for _, path := range []string{portPath, fakePath, adapterPath} {
			if src := readFile(t, path); strings.TrimSpace(src) != "" {
				t.Errorf("expected %s to be empty, got:\n%s", path, src)
			}
		}
	})
}
