// Copyright matttrach 2026

package code_client_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
	c "github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
)

func TestOsCodeClient_WriteEntityUpserts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "domain", "billing", "User.go")
	client := &c.OsCodeClient{}
	entity := ir.Entity{Name: "User", Domain: "billing"}

	for i := 0; i < 2; i++ {
		if err := client.WriteEntity(path, "go", entity); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}

	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(src), "type User struct"); n != 1 {
		t.Errorf("expected exactly one User declaration after two writes, got %d:\n%s", n, src)
	}

	start, end, err := client.Locate(path, "User")
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	if start < 1 || end < start {
		t.Errorf("expected a valid line range, got %d-%d", start, end)
	}
}

func TestOsCodeClient_WritePortUpserts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "domain", "refunds", "PaymentReader.go")
	client := &c.OsCodeClient{}
	port := ir.Port{Name: "PaymentReader", Domain: "refunds"}

	for i := 0; i < 2; i++ {
		if err := client.WritePort(path, "go", port); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}

	src := readFile(t, path)
	if !strings.HasPrefix(src, "package refunds\n") {
		t.Errorf("expected the domain package clause:\n%s", src)
	}
	if n := strings.Count(src, "type PaymentReader interface"); n != 1 {
		t.Errorf("expected exactly one PaymentReader declaration after two writes, got %d:\n%s", n, src)
	}
	start, end, err := client.Locate(path, "PaymentReader")
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	if start < 1 || end < start {
		t.Errorf("expected a valid line range, got %d-%d", start, end)
	}
	for _, symbol := range []string{"PaymentReader", "UnimplementedPaymentReader"} {
		if err := client.Remove(path, symbol); err != nil {
			t.Fatalf("remove %s: %v", symbol, err)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expected %s to be deleted, got err=%v", path, err)
	}
}

func TestOsCodeClient_WriteUseCaseImportsTargetModule(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module github.com/acme/shop\n\ngo 1.26.0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "application", "IssueRefund.go")
	client := &c.OsCodeClient{}
	uc := &ir.UseCase{
		Name:         "IssueRefund",
		Domain:       "refunds",
		Dependencies: map[string]ir.Dependency{"Payments": {Port: "PaymentReader"}},
	}

	if err := client.WriteUseCase(path, "go", uc); err != nil {
		t.Fatalf("write: %v", err)
	}
	src := readFile(t, path)
	if !strings.Contains(src, `"github.com/acme/shop/domain/refunds"`) {
		t.Errorf("expected the target module's domain import:\n%s", src)
	}

	t.Run("changing the domain replaces the import", func(t *testing.T) {
		uc.Domain = "billing"
		if err := client.WriteUseCase(path, "go", uc); err != nil {
			t.Fatalf("write: %v", err)
		}
		src := readFile(t, path)
		if strings.Contains(src, "domain/refunds") {
			t.Errorf("expected the stale refunds import to be pruned:\n%s", src)
		}
		if !strings.Contains(src, `"github.com/acme/shop/domain/billing"`) {
			t.Errorf("expected the billing import:\n%s", src)
		}
	})

	t.Run("removing every dependency drops the import", func(t *testing.T) {
		uc.Dependencies = nil
		if err := client.WriteUseCase(path, "go", uc); err != nil {
			t.Fatalf("write: %v", err)
		}
		if src := readFile(t, path); strings.Contains(src, "import") {
			t.Errorf("expected no imports without dependencies:\n%s", src)
		}
	})
}

func TestOsCodeClient_WriteUseCaseUpsertsTheConstructor(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module github.com/acme/shop\n\ngo 1.26.0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "application", "IssueRefund.go")
	client := &c.OsCodeClient{}
	uc := &ir.UseCase{
		Name:         "IssueRefund",
		Domain:       "refunds",
		Dependencies: map[string]ir.Dependency{"payments": {Port: "PaymentReader"}},
	}

	for i := 0; i < 2; i++ {
		if err := client.WriteUseCase(path, "go", uc); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	src := readFile(t, path)
	if n := strings.Count(src, "func NewIssueRefund("); n != 1 {
		t.Errorf("expected exactly one constructor after two writes, got %d:\n%s", n, src)
	}
	if _, _, err := client.Locate(path, "NewIssueRefund"); err != nil {
		t.Errorf("locate constructor: %v", err)
	}

	if err := client.Remove(path, "IssueRefund"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if err := client.Remove(path, "NewIssueRefund"); err != nil {
		t.Fatalf("remove constructor: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expected %s to be deleted once both symbols are removed, got err=%v", path, err)
	}
}

func TestOsCodeClient_WriteAdapterUpserts(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module github.com/acme/shop\n\ngo 1.26.0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "adapters", "PaymentReaderSQL.go")
	client := &c.OsCodeClient{}
	adapter := ir.Adapter{Name: "PaymentReaderSQL", Port: "PaymentReader", Domain: "refunds", Type: "sql"}

	for i := 0; i < 2; i++ {
		if err := client.WriteAdapter(path, "go", adapter); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}

	src := readFile(t, path)
	if !strings.HasPrefix(src, "package adapters\n") {
		t.Errorf("expected the adapters package clause:\n%s", src)
	}
	for _, want := range []string{
		`"github.com/acme/shop/domain/refunds"`,
		"type PaymentReaderSQL struct {\n\trefunds.UnimplementedPaymentReader\n}",
		"var _ refunds.PaymentReader = (*PaymentReaderSQL)(nil)",
	} {
		if n := strings.Count(src, want); n != 1 {
			t.Errorf("expected %q exactly once after two writes, got %d:\n%s", want, n, src)
		}
	}
	if _, _, err := client.Locate(path, "PaymentReaderSQL"); err != nil {
		t.Fatalf("locate: %v", err)
	}
	if err := client.Remove(path, "PaymentReaderSQL"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expected %s to be deleted, got err=%v", path, err)
	}
}

func TestOsCodeClient_WriteAdapterWithoutGoMod(t *testing.T) {
	path := filepath.Join(t.TempDir(), "adapters", "PaymentReaderSQL.go")
	client := &c.OsCodeClient{}
	adapter := ir.Adapter{Name: "PaymentReaderSQL", Port: "PaymentReader", Domain: "refunds", Type: "sql"}

	if err := client.WriteAdapter(path, "go", adapter); err == nil {
		t.Fatal("expected an error when the target has no go.mod")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expected no file to be written, got err=%v", err)
	}
}

func TestOsCodeClient_WriteUseCaseWithoutGoMod(t *testing.T) {
	path := filepath.Join(t.TempDir(), "application", "IssueRefund.go")
	client := &c.OsCodeClient{}
	uc := &ir.UseCase{Name: "IssueRefund", Domain: "refunds"}

	if err := client.WriteUseCase(path, "go", uc); err == nil {
		t.Fatal("expected an error when the target has no go.mod")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expected no file to be written, got err=%v", err)
	}
}

// Ports owned by another module (Module set) are imported from that module, not the target's;
// the target's go.mod is not consulted for them.
func TestOsCodeClient_PortsFromAnotherModule(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module github.com/acme/payments\n\ngo 1.26.0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	client := &c.OsCodeClient{}

	adapterPath := filepath.Join(root, "adapters", "LedgerSQL.go")
	adapter := ir.Adapter{Name: "LedgerSQL", Port: "Ledger", Domain: "billing", Module: "github.com/acme/billing", Type: "sql"}
	if err := client.WriteAdapter(adapterPath, "go", adapter); err != nil {
		t.Fatalf("write adapter: %v", err)
	}
	ucPath := filepath.Join(root, "application", "ChargeCustomer.go")
	uc := &ir.UseCase{
		Name:         "ChargeCustomer",
		Domain:       "billing",
		Module:       "github.com/acme/billing",
		Dependencies: map[string]ir.Dependency{"ledger": {Port: "Ledger"}},
	}
	if err := client.WriteUseCase(ucPath, "go", uc); err != nil {
		t.Fatalf("write use case: %v", err)
	}

	for _, path := range []string{adapterPath, ucPath} {
		src := readFile(t, path)
		if !strings.Contains(src, `"github.com/acme/billing/domain/billing"`) {
			t.Errorf("expected the port imported from the owning module:\n%s", src)
		}
		if strings.Contains(src, "github.com/acme/payments") {
			t.Errorf("expected no import from the target's own module:\n%s", src)
		}
	}
}

// With Module set the target's go.mod is not needed to resolve the port's import path.
func TestOsCodeClient_WriteAdapterFromAnotherModuleWithoutGoMod(t *testing.T) {
	path := filepath.Join(t.TempDir(), "adapters", "LedgerSQL.go")
	client := &c.OsCodeClient{}
	adapter := ir.Adapter{Name: "LedgerSQL", Port: "Ledger", Domain: "billing", Module: "github.com/acme/billing", Type: "sql"}

	if err := client.WriteAdapter(path, "go", adapter); err != nil {
		t.Fatalf("write adapter: %v", err)
	}
	if src := readFile(t, path); !strings.Contains(src, "var _ billing.Ledger = (*LedgerSQL)(nil)") {
		t.Errorf("expected the interface assertion:\n%s", src)
	}
}

func TestOsCodeClient_WriteCompositionRootUpserts(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module github.com/acme/shop\n\ngo 1.26.0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "cmd", "refundsapi", "main.go")
	client := &c.OsCodeClient{}
	cr := ir.CompositionRoot{
		Name:     "RefundsAPI",
		UseCases: []ir.UseCaseWiring{{Name: "IssueRefund", Bindings: map[string]string{"payments": "PaymentReaderSQL"}}},
	}

	for i := 0; i < 2; i++ {
		if err := client.WriteCompositionRoot(path, "go", cr); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	src := readFile(t, path)
	if !strings.HasPrefix(src, "package main\n") {
		t.Errorf("expected the main package clause:\n%s", src)
	}
	for _, want := range []string{
		`"github.com/acme/shop/adapters"`,
		`"github.com/acme/shop/application"`,
		"type RefundsAPI struct",
		"func NewRefundsAPI() *RefundsAPI",
		"application.NewIssueRefund(&adapters.PaymentReaderSQL{})",
		"func main()",
	} {
		if n := strings.Count(src, want); n != 1 {
			t.Errorf("expected %q exactly once after two writes, got %d:\n%s", want, n, src)
		}
	}

	t.Run("dropping every binding drops the adapters import", func(t *testing.T) {
		cr.UseCases[0].Bindings = nil
		if err := client.WriteCompositionRoot(path, "go", cr); err != nil {
			t.Fatalf("write: %v", err)
		}
		src := readFile(t, path)
		if strings.Contains(src, "/adapters") {
			t.Errorf("expected the adapters import to be pruned:\n%s", src)
		}
		if !strings.Contains(src, "application.NewIssueRefund()") {
			t.Errorf("expected the unbound constructor call:\n%s", src)
		}
	})

	t.Run("removing every symbol deletes the file", func(t *testing.T) {
		for _, symbol := range c.CompositionRootSymbols("go", cr.Name, "") {
			if _, _, err := client.Locate(path, symbol); err != nil {
				t.Errorf("locate %s: %v", symbol, err)
			}
			if err := client.Remove(path, symbol); err != nil {
				t.Fatalf("remove %s: %v", symbol, err)
			}
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("expected %s to be deleted, got err=%v", path, err)
		}
	})
}

func TestOsCodeClient_WriteCompositionRootWithoutGoMod(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cmd", "refundsapi", "main.go")
	client := &c.OsCodeClient{}

	if err := client.WriteCompositionRoot(path, "go", ir.CompositionRoot{Name: "RefundsAPI"}); err == nil {
		t.Fatal("expected an error when the target has no go.mod")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expected no file to be written, got err=%v", err)
	}
}

// A target in a subdirectory of its module imports its own layers through the target's path
// inside the module, not the module root.
func TestOsCodeClient_SubdirectoryTargetImports(t *testing.T) {
	module := t.TempDir()
	if err := os.WriteFile(filepath.Join(module, "go.mod"), []byte("module github.com/acme/mono\n\ngo 1.26.0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(module, "services", "refunds")
	client := &c.OsCodeClient{}

	ucPath := filepath.Join(target, "application", "IssueRefund.go")
	uc := &ir.UseCase{
		Name:         "IssueRefund",
		Domain:       "refunds",
		Dependencies: map[string]ir.Dependency{"payments": {Port: "PaymentReader"}},
	}
	if err := client.WriteUseCase(ucPath, "go", uc); err != nil {
		t.Fatalf("write use case: %v", err)
	}
	adapterPath := filepath.Join(target, "adapters", "PaymentReaderSQL.go")
	if err := client.WriteAdapter(adapterPath, "go", ir.Adapter{Name: "PaymentReaderSQL", Port: "PaymentReader", Domain: "refunds", Type: "sql"}); err != nil {
		t.Fatalf("write adapter: %v", err)
	}
	rootPath := filepath.Join(target, "cmd", "refundsapi", "main.go")
	cr := ir.CompositionRoot{
		Name:     "RefundsAPI",
		UseCases: []ir.UseCaseWiring{{Name: "IssueRefund", Bindings: map[string]string{"payments": "PaymentReaderSQL"}}},
	}
	if err := client.WriteCompositionRoot(rootPath, "go", cr); err != nil {
		t.Fatalf("write composition root: %v", err)
	}

	for path, wants := range map[string][]string{
		ucPath:      {`"github.com/acme/mono/services/refunds/domain/refunds"`},
		adapterPath: {`"github.com/acme/mono/services/refunds/domain/refunds"`},
		rootPath:    {`"github.com/acme/mono/services/refunds/adapters"`, `"github.com/acme/mono/services/refunds/application"`},
	} {
		src := readFile(t, path)
		for _, want := range wants {
			if !strings.Contains(src, want) {
				t.Errorf("expected %s to import %s:\n%s", filepath.Base(path), want, src)
			}
		}
	}
}

func TestOsCodeClient_TypeScriptWriteCompositionRootUpserts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app", "RefundsAPI.ts")
	client := &c.OsCodeClient{}
	cr := ir.CompositionRoot{
		Name:     "RefundsAPI",
		UseCases: []ir.UseCaseWiring{{Name: "IssueRefund", Bindings: map[string]string{"payments": "PaymentReaderSQL"}}},
	}

	for i := 0; i < 2; i++ {
		if err := client.WriteCompositionRoot(path, "typescript", cr); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	for _, want := range []string{
		`import { PaymentReaderSQL } from "../adapters/PaymentReaderSQL.ts";`,
		"export interface RefundsAPI {",
		"issueRefund: new IssueRefund(new PaymentReaderSQL()),",
	} {
		if n := strings.Count(readFile(t, path), want); n != 1 {
			t.Errorf("expected %q exactly once after two writes, got %d:\n%s", want, n, readFile(t, path))
		}
	}

	cr.UseCases[0].Bindings = nil
	if err := client.WriteCompositionRoot(path, "typescript", cr); err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	if src := readFile(t, path); strings.Contains(src, "PaymentReaderSQL") || !strings.Contains(src, "new IssueRefund()") {
		t.Errorf("expected the dropped binding and its import to be gone:\n%s", src)
	}

	for _, symbol := range c.CompositionRootSymbols("typescript", cr.Name, ir.EntryCLI) {
		if err := client.Remove(path, symbol); err != nil {
			t.Fatalf("remove %s: %v", symbol, err)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expected %s to be deleted, got err=%v", path, err)
	}
}

func TestOsCodeClient_TypeScriptWriteCompositionRootEntry(t *testing.T) {
	root := t.TempDir()
	ucPath := filepath.Join(root, "application", "Ping.ts")
	if err := os.MkdirAll(filepath.Dir(ucPath), 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "app", "Pinger.ts")
	client := &c.OsCodeClient{}
	cr := ir.CompositionRoot{
		Name:     "Pinger",
		UseCases: []ir.UseCaseWiring{{Name: "Ping"}},
		Entry:    &ir.Entry{Kind: ir.EntryCLI, UseCase: "Ping"},
	}

	t.Run("Fails without an execute method", func(t *testing.T) {
		if err := os.WriteFile(ucPath, []byte("export class Ping {}\n"), 0644); err != nil {
			t.Fatal(err)
		}
		err := client.WriteCompositionRoot(path, "typescript", cr)
		if err == nil || !strings.Contains(err.Error(), "runs use case Ping, which has no execute method in application/Ping.ts") {
			t.Errorf("expected a missing execute error, got %v", err)
		}
	})

	t.Run("Reads the execute method's shape", func(t *testing.T) {
		src := "export class PingError extends Error {\n    readonly kind = \"x\";\n}\n\n" +
			"export class PingInput {}\n\nexport class Ping {\n    async execute(_input: PingInput): Promise<string> {\n        return \"pong\";\n    }\n}\n"
		if err := os.WriteFile(ucPath, []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 2; i++ {
			if err := client.WriteCompositionRoot(path, "typescript", cr); err != nil {
				t.Fatalf("write %d: %v", i, err)
			}
		}
		got := readFile(t, path)
		for _, want := range []string{"export async function main(args: string[])", "new PingInput(init as", "if (import.meta.main) {"} {
			if n := strings.Count(got, want); n != 1 {
				t.Errorf("expected %q exactly once after two writes, got %d:\n%s", want, n, got)
			}
		}
		if cr.Entry.HasInput || cr.Entry.HasOutput {
			t.Errorf("expected the caller's entry to be left alone, got %+v", *cr.Entry)
		}
	})

	t.Run("Changing the kind replaces main with handler", func(t *testing.T) {
		lambda := cr
		lambda.Entry = &ir.Entry{Kind: ir.EntryLambdaHTTP, UseCase: "Ping"}
		if err := client.WriteCompositionRoot(path, "typescript", lambda); err != nil {
			t.Fatal(err)
		}
		got := readFile(t, path)
		if strings.Contains(got, "main") || strings.Count(got, "export async function handler(event: {") != 1 {
			t.Errorf("expected handler instead of main:\n%s", got)
		}
		if err := client.WriteCompositionRoot(path, "typescript", cr); err != nil {
			t.Fatal(err)
		}
		if got := readFile(t, path); strings.Contains(got, "handler") || !strings.Contains(got, "if (import.meta.main) {") {
			t.Errorf("expected main instead of handler:\n%s", got)
		}
	})

	t.Run("Dropping the entry removes main", func(t *testing.T) {
		withoutEntry := cr
		withoutEntry.Entry = nil
		if err := client.WriteCompositionRoot(path, "typescript", withoutEntry); err != nil {
			t.Fatal(err)
		}
		if got := readFile(t, path); strings.Contains(got, "main") || strings.Contains(got, "PingInput") {
			t.Errorf("expected main, its guard and its imports to be gone:\n%s", got)
		}
	})
}

// browserUseCaseTS is shaped like a generated use case whose input has the given properties.
func browserUseCaseTS(properties ...string) string {
	var fields, params, assigns []string
	for _, p := range properties {
		typ := "string"
		if p == "size" {
			typ = "number"
		}
		fields = append(fields, "    readonly "+p+": "+typ+";\n")
		params = append(params, p+": "+typ)
		assigns = append(assigns, "        this."+p+" = init."+p+";\n")
	}
	return "export class UploadPhotoInput {\n" + strings.Join(fields, "") +
		"\n    constructor(init: { " + strings.Join(params, "; ") + " }) {\n" + strings.Join(assigns, "") + "    }\n}\n\n" +
		"export class UploadPhotoError extends Error {\n    readonly kind: string;\n\n    constructor(kind: string, message: string) {\n        super(message);\n        this.kind = kind;\n    }\n}\n\n" +
		"export class UploadPhoto {\n    async execute(_input: UploadPhotoInput): Promise<{ key: string }> {\n        return { key: \"k\" };\n    }\n}\n"
}

func TestOsCodeClient_TypeScriptWriteCompositionRootBrowserEntry(t *testing.T) {
	root := t.TempDir()
	write := func(rel, src string) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("adapters/OriginalsSender.ts", "export class OriginalsSender {\n    static readonly environment: readonly string[] = [\"SIGNER_URL\"];\n}\n")
	write("adapters/UploaderSrp.ts", "import type { Buffer } from \"node:buffer\";\n\nexport class UploaderSrp {\n    b?: Buffer;\n}\n")
	write("adapters/NodeSender.ts", "import { readFile } from \"node:fs/promises\";\n\nexport class NodeSender {\n    read = readFile;\n}\n")
	path := filepath.Join(root, "app", "UploadPage.ts")
	specPath := c.CompositionRootTestPath(path)
	client := &c.OsCodeClient{}
	page := func(send, signIn string) ir.CompositionRoot {
		return ir.CompositionRoot{
			Name:     "UploadPage",
			UseCases: []ir.UseCaseWiring{{Name: "UploadPhoto", Bindings: map[string]string{"send": send}}},
			Entry:    &ir.Entry{Kind: ir.EntryBrowser, UseCase: "UploadPhoto", SignIn: signIn},
		}
	}

	t.Run("Rejects what a browser entry can't run", func(t *testing.T) {
		testCases := []struct {
			name, uc, send, signIn, want string
		}{
			{"unknown input", browserUseCaseTS("token", "photoId"), "OriginalsSender", "UploaderSrp",
				"composition root UploadPage has a browser entry, but use case UploadPhoto takes input photo_id, which a browser entry can't give: its input must be among content_type, file_name, file_url, size, token"},
			{"token without sign_in", browserUseCaseTS("token"), "OriginalsSender", "",
				"composition root UploadPage has a browser entry without sign_in, but use case UploadPhoto takes a token"},
			{"sign_in without token", browserUseCaseTS("fileName"), "OriginalsSender", "UploaderSrp",
				"composition root UploadPage has a browser entry with sign_in, but use case UploadPhoto takes no token"},
			{"node import", browserUseCaseTS("fileName"), "NodeSender", "",
				"composition root UploadPage has a browser entry, but adapter NodeSender imports node:fs/promises, which browsers lack: use an adapter of a kind that runs in browsers (aws_cognito_srp, aws_s3_presigned_upload, http_json), or a hand-written one that imports no node: module"},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				write("application/UploadPhoto.ts", tc.uc)
				err := client.WriteCompositionRoot(path, "typescript", page(tc.send, tc.signIn))
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Errorf("expected an error containing %q, got %v", tc.want, err)
				}
			})
		}
	})

	t.Run("Writes the page and its spec", func(t *testing.T) {
		write("application/UploadPhoto.ts", browserUseCaseTS("token", "fileName", "size"))
		for i := 0; i < 2; i++ {
			if err := client.WriteCompositionRoot(path, "typescript", page("OriginalsSender", "UploaderSrp")); err != nil {
				t.Fatalf("write %d: %v", i, err)
			}
		}
		got := readFile(t, path)
		for _, want := range []string{
			"export function mount(", "const signIn = new UploaderSrp();", "const useCase = new UploadPhoto(new OriginalsSender(env));",
			"fileName: next.file.name,", "export function attributes(",
		} {
			if n := strings.Count(got, want); n != 1 {
				t.Errorf("expected %q exactly once after two writes, got %d:\n%s", want, n, got)
			}
		}
		// attributes and mount both list the environment variables.
		if n := strings.Count(got, "const names: readonly string[] = [...OriginalsSender.environment];"); n != 2 {
			t.Errorf("expected the environment variables listed twice, got %d", n)
		}
		if spec := readFile(t, specPath); strings.Count(spec, "describe(\"UploadPage\"") != 1 {
			t.Errorf("expected the spec once:\n%s", spec)
		}
	})

	t.Run("Another kind removes the page and its spec", func(t *testing.T) {
		cli := page("OriginalsSender", "")
		cli.Entry.Kind = ir.EntryCLI
		if err := client.WriteCompositionRoot(path, "typescript", cli); err != nil {
			t.Fatal(err)
		}
		if got := readFile(t, path); strings.Contains(got, "mount") || strings.Contains(got, "reference lib") || !strings.Contains(got, "if (import.meta.main) {") {
			t.Errorf("expected main instead of the page:\n%s", got)
		}
		if _, err := os.Stat(specPath); !os.IsNotExist(err) {
			t.Errorf("expected %s to be deleted, got err=%v", specPath, err)
		}
	})
}

func TestOsCodeClient_WriteUseCaseTestUpserts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "application", "RefundPayment_test.go")
	client := &c.OsCodeClient{}
	uc := &ir.UseCase{Name: "RefundPayment"}
	scenarios := []ir.Scenario{{ID: "happy"}}

	for i := 0; i < 2; i++ {
		if err := client.WriteUseCaseTest(path, "go", uc, scenarios); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}

	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(src), "func TestRefundPayment("); n != 1 {
		t.Errorf("expected exactly one TestRefundPayment after two writes, got %d:\n%s", n, src)
	}
}

func TestOsCodeClient_Locate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "User.go")
	src := "package billing\n\n// User is a user.\ntype User struct {\n\tID string\n}\n"
	if err := os.WriteFile(path, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	client := &c.OsCodeClient{}

	start, end, err := client.Locate(path, "User")
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	if start != 3 || end != 6 {
		t.Errorf("expected lines 3-6, got %d-%d", start, end)
	}

	if _, _, err := client.Locate(path, "Account"); !errors.Is(err, c.ErrSymbolNotFound) {
		t.Errorf("expected ErrSymbolNotFound for a missing symbol, got %v", err)
	}
	if _, _, err := client.Locate(filepath.Join(dir, "missing.go"), "User"); !errors.Is(err, c.ErrSymbolNotFound) {
		t.Errorf("expected ErrSymbolNotFound for a missing file, got %v", err)
	}
}

func TestOsCodeClient_Remove(t *testing.T) {
	dir := t.TempDir()
	client := &c.OsCodeClient{}

	t.Run("deletes the file when it becomes empty", func(t *testing.T) {
		path := filepath.Join(dir, "domain", "billing", "User.go")
		if err := client.WriteEntity(path, "go", ir.Entity{Name: "User", Domain: "billing"}); err != nil {
			t.Fatal(err)
		}
		for _, symbol := range c.EntitySymbols("go", "User", false) {
			if err := client.Remove(path, symbol); err != nil {
				t.Fatalf("remove %s: %v", symbol, err)
			}
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("expected %s to be deleted, got err=%v", path, err)
		}
	})

	t.Run("keeps other symbols", func(t *testing.T) {
		path := filepath.Join(dir, "shared.go")
		src := "package billing\n\ntype User struct{}\n\ntype Account struct{}\n"
		if err := os.WriteFile(path, []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
		if err := client.Remove(path, "User"); err != nil {
			t.Fatalf("remove: %v", err)
		}
		if _, _, err := client.Locate(path, "User"); !errors.Is(err, c.ErrSymbolNotFound) {
			t.Errorf("expected User to be gone, got %v", err)
		}
		if _, _, err := client.Locate(path, "Account"); err != nil {
			t.Errorf("expected Account to remain, got %v", err)
		}
	})

	t.Run("missing file or symbol is a no-op", func(t *testing.T) {
		if err := client.Remove(filepath.Join(dir, "missing.go"), "User"); err != nil {
			t.Errorf("expected no error for a missing file, got %v", err)
		}
		if err := client.Remove(filepath.Join(dir, "shared.go"), "Nope"); err != nil {
			t.Errorf("expected no error for a missing symbol, got %v", err)
		}
	})
}

func TestOsCodeClient_TypeScriptWriteEntityUpserts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "domain", "billing", "User.ts")
	client := &c.OsCodeClient{}
	entity := ir.Entity{Name: "User", Domain: "billing"}

	for i := 0; i < 2; i++ {
		if err := client.WriteEntity(path, "typescript", entity); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}

	src := readFile(t, path)
	if n := strings.Count(src, "export class User {"); n != 1 {
		t.Errorf("expected exactly one User class after two writes, got %d:\n%s", n, src)
	}
	start, end, err := client.Locate(path, "User")
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	if start < 1 || end < start {
		t.Errorf("expected a valid line range, got %d-%d", start, end)
	}
}

func TestOsCodeClient_TypeScriptWritePortUpserts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "domain", "refunds", "PaymentReader.ts")
	client := &c.OsCodeClient{}
	port := ir.Port{Name: "PaymentReader", Domain: "refunds"}

	for i := 0; i < 2; i++ {
		if err := client.WritePort(path, "typescript", port); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}

	src := readFile(t, path)
	if n := strings.Count(src, "export interface PaymentReader"); n != 1 {
		t.Errorf("expected exactly one PaymentReader interface after two writes, got %d:\n%s", n, src)
	}
	start, end, err := client.Locate(path, "PaymentReader")
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	if start < 1 || end < start {
		t.Errorf("expected a valid line range, got %d-%d", start, end)
	}
	for _, symbol := range []string{"PaymentReader", "UnimplementedPaymentReader"} {
		if err := client.Remove(path, symbol); err != nil {
			t.Fatalf("remove %s: %v", symbol, err)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expected %s to be deleted, got err=%v", path, err)
	}
}

func TestOsCodeClient_TypeScriptWriteAdapterUpserts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "adapters", "PaymentReaderSQL.ts")
	client := &c.OsCodeClient{}
	adapter := ir.Adapter{Name: "PaymentReaderSQL", Port: "PaymentReader", Domain: "refunds", Type: "sql"}

	if err := client.WriteAdapter(path, "typescript", adapter); err != nil {
		t.Fatalf("first write: %v", err)
	}
	adapter.Port = "PaymentLookup"
	if err := client.WriteAdapter(path, "typescript", adapter); err != nil {
		t.Fatalf("second write: %v", err)
	}

	src := readFile(t, path)
	if n := strings.Count(src, "export class PaymentReaderSQL extends UnimplementedPaymentLookup {}"); n != 1 {
		t.Errorf("expected exactly one PaymentReaderSQL class implementing the new port, got %d:\n%s", n, src)
	}
	if strings.Contains(src, "PaymentReader\"") {
		t.Errorf("expected the stale PaymentReader import to be gone:\n%s", src)
	}
	if !strings.Contains(src, `import { UnimplementedPaymentLookup } from "../domain/refunds/PaymentLookup.ts";`) {
		t.Errorf("expected the PaymentLookup import:\n%s", src)
	}
	if err := client.Remove(path, "PaymentReaderSQL"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expected %s to be deleted once its imports were pruned, got err=%v", path, err)
	}
}

func TestOsCodeClient_TypeScriptWriteUseCaseImportsPorts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "application", "IssueRefund.ts")
	client := &c.OsCodeClient{}
	uc := &ir.UseCase{Name: "IssueRefund", Domain: "refunds", Dependencies: map[string]ir.Dependency{"payments": {Port: "PaymentReader"}}}

	if err := client.WriteUseCase(path, "typescript", uc); err != nil {
		t.Fatalf("first write: %v", err)
	}
	uc.Dependencies = map[string]ir.Dependency{"ledger": {Port: "LedgerWriter"}}
	if err := client.WriteUseCase(path, "typescript", uc); err != nil {
		t.Fatalf("second write: %v", err)
	}

	src := readFile(t, path)
	if n := strings.Count(src, "export class IssueRefund"); n != 1 {
		t.Errorf("expected exactly one IssueRefund class after two writes, got %d:\n%s", n, src)
	}
	if strings.Contains(src, "PaymentReader") {
		t.Errorf("expected the stale PaymentReader import and parameter to be gone:\n%s", src)
	}
	if !strings.Contains(src, `import type { LedgerWriter } from "../domain/refunds/LedgerWriter";`) {
		t.Errorf("expected the LedgerWriter import:\n%s", src)
	}
	if err := client.Remove(path, "IssueRefund"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expected %s to be deleted once its imports were pruned, got err=%v", path, err)
	}
}

func TestOsCodeClient_TypeScriptWriteUseCaseTestRewrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "application", "RefundPayment.spec.ts")
	client := &c.OsCodeClient{}
	uc := &ir.UseCase{Name: "RefundPayment"}

	if err := client.WriteUseCaseTest(path, "typescript", uc, []ir.Scenario{{ID: "happy"}}); err != nil {
		t.Fatalf("first write: %v", err)
	}
	if err := client.WriteUseCaseTest(path, "typescript", uc, []ir.Scenario{{ID: "sad"}}); err != nil {
		t.Fatalf("second write: %v", err)
	}

	src := readFile(t, path)
	if n := strings.Count(src, `describe("RefundPayment"`); n != 1 {
		t.Errorf("expected exactly one RefundPayment describe block, got %d:\n%s", n, src)
	}
	if strings.Contains(src, `it("happy"`) || !strings.Contains(src, `it("sad"`) {
		t.Errorf("expected the scenarios to be rewritten to only sad:\n%s", src)
	}
}

func TestOsCodeClient_TypeScriptLocate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "User.ts")
	src := "import { Money } from \"./Money\";\n\n/** User is a user. */\nexport class User {\n  id: string;\n}\n"
	if err := os.WriteFile(path, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	client := &c.OsCodeClient{}

	start, end, err := client.Locate(path, "User")
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	if start != 3 || end != 6 {
		t.Errorf("expected lines 3-6, got %d-%d", start, end)
	}
	if _, _, err := client.Locate(path, "Account"); !errors.Is(err, c.ErrSymbolNotFound) {
		t.Errorf("expected ErrSymbolNotFound for a missing symbol, got %v", err)
	}
	if _, _, err := client.Locate(filepath.Join(dir, "missing.ts"), "User"); !errors.Is(err, c.ErrSymbolNotFound) {
		t.Errorf("expected ErrSymbolNotFound for a missing file, got %v", err)
	}
}

func TestOsCodeClient_TypeScriptRemove(t *testing.T) {
	dir := t.TempDir()
	client := &c.OsCodeClient{}

	t.Run("deletes the file when it becomes empty", func(t *testing.T) {
		path := filepath.Join(dir, "domain", "billing", "User.ts")
		if err := client.WriteEntity(path, "typescript", ir.Entity{Name: "User", Domain: "billing"}); err != nil {
			t.Fatal(err)
		}
		for _, symbol := range c.EntitySymbols("typescript", "User", false) {
			if err := client.Remove(path, symbol); err != nil {
				t.Fatalf("remove %s: %v", symbol, err)
			}
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("expected %s to be deleted, got err=%v", path, err)
		}
	})

	t.Run("keeps other symbols", func(t *testing.T) {
		path := filepath.Join(dir, "shared.ts")
		src := "export class User {}\n\nexport class Account {}\n"
		if err := os.WriteFile(path, []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
		if err := client.Remove(path, "User"); err != nil {
			t.Fatalf("remove: %v", err)
		}
		if _, _, err := client.Locate(path, "User"); !errors.Is(err, c.ErrSymbolNotFound) {
			t.Errorf("expected User to be gone, got %v", err)
		}
		if _, _, err := client.Locate(path, "Account"); err != nil {
			t.Errorf("expected Account to remain, got %v", err)
		}
	})

	t.Run("missing file or symbol is a no-op", func(t *testing.T) {
		if err := client.Remove(filepath.Join(dir, "missing.ts"), "User"); err != nil {
			t.Errorf("expected no error for a missing file, got %v", err)
		}
		if err := client.Remove(filepath.Join(dir, "shared.ts"), "Nope"); err != nil {
			t.Errorf("expected no error for a missing symbol, got %v", err)
		}
	})
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestOsCodeClient_TypeScriptWriteAdapterTestUpserts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "adapters", "WeatherAPI.spec.ts")
	client := &c.OsCodeClient{}
	adapter := ir.Adapter{Name: "WeatherAPI", Port: "WeatherClient", Domain: "weather", Type: "http", Kind: "http_json"}

	for i := 0; i < 2; i++ {
		if err := client.WriteAdapterTest(path, "typescript", adapter); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	src := readFile(t, path)
	if n := strings.Count(src, `describe("WeatherAPI", () => {`); n != 1 {
		t.Errorf("expected exactly one WeatherAPI block, got %d:\n%s", n, src)
	}
	if !strings.Contains(src, `import { WeatherAPI } from "./WeatherAPI.ts";`) {
		t.Errorf("expected the adapter import:\n%s", src)
	}
	if err := client.Remove(path, "WeatherAPI"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expected %s to be deleted, got err=%v", path, err)
	}
}

func TestOsCodeClient_WriteAdapterTestRejectsGo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "adapters", "weather_api_test.go")
	adapter := ir.Adapter{Name: "WeatherAPI", Port: "WeatherClient", Domain: "weather", Type: "http", Kind: "http_json"}
	if err := (&c.OsCodeClient{}).WriteAdapterTest(path, "go", adapter); err == nil || !strings.Contains(err.Error(), "TypeScript") {
		t.Errorf("expected a TypeScript only error, got %v", err)
	}
}
