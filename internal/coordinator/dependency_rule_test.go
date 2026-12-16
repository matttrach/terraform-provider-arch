// Copyright matttrach 2026

package coordinator_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/coordinator"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
}

func newWorkspace(t *testing.T, files map[string]string) *coordinator.StagingWorkspace {
	t.Helper()
	origDir := t.TempDir()
	writeFiles(t, origDir, files)
	sw, err := coordinator.NewStagingWorkspace(origDir)
	if err != nil {
		t.Fatalf("failed to create staging workspace: %v", err)
	}
	t.Cleanup(func() { _ = sw.Cleanup() })
	return sw
}

// Verify fails a Go target whose layers import outward, even when its tests pass.
func TestStagingWorkspace_VerifyChecksGoDependencyRule(t *testing.T) {
	sw := newWorkspace(t, map[string]string{
		"go.mod":                     "module example.com/shop\n\ngo 1.21\n",
		"domain/refunds/refund.go":   "package refunds\n\nimport _ \"fmt\"\n",
		"application/issue.go":       "package application\n\nimport _ \"example.com/shop/domain/refunds\"\n",
		"adapters/sql.go":            "package adapters\n\nimport (\n\t_ \"example.com/shop/application\"\n\t_ \"example.com/shop/domain/refunds\"\n)\n",
		"cmd/api/main.go":            "package main\n\nimport _ \"example.com/shop/adapters\"\n\nfunc main() {}\n",
		"domain/refunds/sql_test.go": "package refunds_test\n\nimport _ \"example.com/shop/adapters\"\n",
		// Go ignores testdata, so the dependency rule does too.
		"domain/testdata/bad.go": "package bad\n\nimport _ \"example.com/shop/adapters\"\n",
	})
	if err := sw.Verify("go"); err != nil {
		t.Fatalf("expected verify to pass when every layer imports inward, got: %v", err)
	}

	writeFiles(t, sw.StagingPath, map[string]string{
		"domain/refunds/leak.go": "package refunds\n\nimport (\n\t_ \"example.com/shop/adapters\"\n\t_ \"example.com/shop/application\"\n)\n",
		"application/wiring.go":  "package application\n\nimport _ \"example.com/shop/cmd/api\"\n",
	})
	err := sw.Verify("go")
	if err == nil {
		t.Fatal("expected verify to fail on imports that break the dependency rule")
	}
	for _, want := range []string{
		"shadow staging dependency rule failed",
		"domain/refunds/leak.go imports adapters: domain must not depend on adapters",
		"domain/refunds/leak.go imports application: domain must not depend on application",
		"application/wiring.go imports cmd/api: application must not depend on cmd",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the error to contain %q, got: %v", want, err)
		}
	}
}

// Verify reports a Go file in the layers that does not parse.
func TestStagingWorkspace_VerifyReportsUnparsableGo(t *testing.T) {
	sw := newWorkspace(t, map[string]string{
		"go.mod":                   "module example.com/shop\n\ngo 1.21\n",
		"domain/refunds/broken.go": "package refunds\nimport (\n",
	})
	err := sw.Verify("go")
	if err == nil || !strings.Contains(err.Error(), "broken.go") {
		t.Fatalf("expected verify to report broken.go, got: %v", err)
	}
}

// Verify fails a TypeScript target whose layers import outward, before its type check and tests.
func TestStagingWorkspace_VerifyChecksTypeScriptDependencyRule(t *testing.T) {
	sw := newWorkspace(t, map[string]string{
		"package.json":                  `{"scripts": {"test": "node -e \"\""}}` + "\n",
		"domain/refunds/Refund.ts":      "export type Refund = { id: string };\n",
		"application/IssueRefund.ts":    "import type { Refund } from \"../domain/refunds/Refund.js\";\nexport type Issued = Refund;\n",
		"adapters/RefundSQL.ts":         "import type { Issued } from \"../application/IssueRefund.js\";\nexport type Row = Issued;\n",
		"app/RefundsAPI.ts":             "import type { Row } from \"../adapters/RefundSQL.js\";\nexport type Api = Row;\n",
		"domain/refunds/Refund.spec.ts": "import type { Row } from \"../../adapters/RefundSQL.js\";\nexport type Fixture = Row;\n",
	})
	if err := sw.Verify("typescript"); err != nil {
		t.Fatalf("expected verify to pass when every layer imports inward, got: %v", err)
	}

	writeFiles(t, sw.StagingPath, map[string]string{
		"domain/refunds/Leak.ts": "import type { Row } from \"../../adapters/RefundSQL.js\";\nexport type Leak = Row;\n",
		"adapters/Bootstrap.ts":  "export async function boot() {\n  return import(\"../app/RefundsAPI.js\");\n}\n",
		"presenters/Site.ts":     "import type { Api } from \"../app/RefundsAPI.js\";\nexport type Site = Api;\n",
	})
	err := sw.Verify("typescript")
	if err == nil {
		t.Fatal("expected verify to fail on imports that break the dependency rule")
	}
	for _, want := range []string{
		"shadow staging dependency rule failed",
		"domain/refunds/Leak.ts imports adapters/RefundSQL.js: domain must not depend on adapters",
		"adapters/Bootstrap.ts imports app/RefundsAPI.js: adapters must not depend on app",
		"presenters/Site.ts imports app/RefundsAPI.js: presenters must not depend on app",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the error to contain %q, got: %v", want, err)
		}
	}
}
