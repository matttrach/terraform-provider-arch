// Copyright matttrach 2026

package coordinator_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/coordinator"
)

// The build root is the nearest workspace, else the nearest module or package, never above the
// git root, and the target itself outside a git repository.
func TestBuildRoot(t *testing.T) {
	cases := []struct {
		name   string
		files  []string // relative paths created under a temp dir; directories end in "/"
		target string
		want   string
	}{
		{
			name:   "target is the module",
			files:  []string{".git/", "go.mod", "svc/go.mod"},
			target: "svc",
			want:   "svc",
		},
		{
			name:   "target is a subdirectory of the module",
			files:  []string{".git/", "go.mod", "services/billing/"},
			target: "services/billing",
			want:   ".",
		},
		{
			name:   "Go workspace beats the nearer module",
			files:  []string{".git/", "go.work", "billing/go.mod", "billing/core/"},
			target: "billing/core",
			want:   ".",
		},
		{
			name:   "npm workspace beats the nearer package",
			files:  []string{".git/", "package.json={\"workspaces\":[\"packages/*\"]}", "packages/orders/package.json"},
			target: "packages/orders",
			want:   ".",
		},
		{
			name:   "pnpm workspace beats the nearer package",
			files:  []string{".git/", "pnpm-workspace.yaml", "package.json", "packages/orders/package.json"},
			target: "packages/orders",
			want:   ".",
		},
		{
			name:   "package.json without workspaces is not a workspace",
			files:  []string{".git/", "package.json={\"name\":\"tools\"}", "packages/orders/package.json"},
			target: "packages/orders",
			want:   "packages/orders",
		},
		{
			name:   "no marker stages the target",
			files:  []string{".git/", "docs/"},
			target: "docs",
			want:   "docs",
		},
		{
			name:   "markers above the git root are ignored",
			files:  []string{"go.work", "go.mod", "repo/.git/", "repo/svc/"},
			target: "repo/svc",
			want:   "repo/svc",
		},
		{
			name:   "outside a git repository the target is staged",
			files:  []string{"go.mod", "services/billing/"},
			target: "services/billing",
			want:   "services/billing",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := canonical(t, t.TempDir())
			for _, f := range tc.files {
				rel, content, _ := strings.Cut(f, "=")
				if strings.HasSuffix(rel, "/") {
					if err := os.MkdirAll(filepath.Join(dir, rel), 0o755); err != nil {
						t.Fatal(err)
					}
					continue
				}
				if content == "" {
					content = "{}\n"
				}
				writeFile(t, dir, rel, content)
			}
			got, err := coordinator.BuildRoot(filepath.Join(dir, tc.target))
			if err != nil {
				t.Fatalf("BuildRoot: %v", err)
			}
			if want := filepath.Join(dir, tc.want); got != want {
				t.Errorf("BuildRoot(%s) = %s, want %s", tc.target, got, want)
			}
		})
	}
}

// monorepo writes a git repository holding one Go module, example.com/mono, with a shared
// package and a target in services/billing that has no go.mod of its own.
func monorepo(t *testing.T) (repo, target string) {
	t.Helper()
	repo = canonical(t, t.TempDir())
	writeFile(t, repo, ".git/HEAD", "ref: refs/heads/main\n")
	writeFile(t, repo, "go.mod", "module example.com/mono\n\ngo 1.21\n")
	writeFile(t, repo, "shared/money.go", "package shared\n\ntype Money int\n")
	writeFile(t, repo, "services/billing/domain/billing/invoice.go",
		"package billing\n\nimport \"example.com/mono/shared\"\n\ntype Invoice struct{ Total shared.Money }\n")
	return repo, filepath.Join(repo, "services", "billing")
}

// A target in a subdirectory of a module is staged with its module, verified from the target,
// and committed back into the target only.
func TestStagingWorkspace_SubdirectoryOfModule(t *testing.T) {
	repo, target := monorepo(t)

	sw, err := coordinator.NewStagingWorkspace(target)
	if err != nil {
		t.Fatalf("failed to create staging workspace: %v", err)
	}
	defer func() { _ = sw.Cleanup() }()

	if sw.Root != repo {
		t.Errorf("expected the module root %s to be staged, got %s", repo, sw.Root)
	}
	if want := filepath.Join(sw.StagingRoot, "services", "billing"); sw.StagingPath != want {
		t.Errorf("expected the staged target at %s, got %s", want, sw.StagingPath)
	}
	if got := readFile(t, sw.StagingRoot, "go.mod"); !strings.HasPrefix(got, "module example.com/mono") {
		t.Errorf("expected go.mod to be staged, got %q", got)
	}
	if _, err := os.Lstat(filepath.Join(sw.StagingRoot, ".git")); !os.IsNotExist(err) {
		t.Errorf("expected .git not to be staged, got err=%v", err)
	}

	// Code in the target imports its own packages through the target's import path.
	writeFile(t, sw.StagingPath, "application/bill.go",
		"package application\n\nimport \"example.com/mono/services/billing/domain/billing\"\n\nfunc Bill() billing.Invoice { return billing.Invoice{} }\n")
	writeFile(t, sw.StagingPath, "application/bill_test.go",
		"package application\n\nimport \"testing\"\n\nfunc TestBill(t *testing.T) { _ = Bill() }\n")
	if err := sw.Verify("go"); err != nil {
		t.Fatalf("verify failed: %v", err)
	}

	// The dependency rule is checked against the target's import path.
	writeFile(t, sw.StagingPath, "domain/billing/leak.go",
		"package billing\n\nimport _ \"example.com/mono/services/billing/application\"\n")
	if err := sw.Verify("go"); err == nil || !strings.Contains(err.Error(), "dependency rule") {
		t.Fatalf("expected a dependency rule failure, got %v", err)
	}
	if err := os.Remove(filepath.Join(sw.StagingPath, "domain", "billing", "leak.go")); err != nil {
		t.Fatal(err)
	}

	if err := sw.Commit(); err != nil {
		t.Fatalf("commit failed: %v", err)
	}
	if got := readFile(t, target, "application/bill.go"); !strings.Contains(got, "func Bill()") {
		t.Errorf("expected application/bill.go to be committed into the target, got %q", got)
	}
	if got := readFile(t, target, "domain/billing/leak.go"); got != "<missing>" {
		t.Errorf("expected leak.go not to be committed, got %q", got)
	}
	if got := readFile(t, repo, ".git/HEAD"); got != "ref: refs/heads/main\n" {
		t.Errorf("expected .git to be untouched, got %q", got)
	}
}

// A target inside a module with no Go packages, such as one whose last file was destroyed,
// has nothing to test and passes verification.
func TestStagingWorkspace_VerifyTargetWithoutPackages(t *testing.T) {
	_, target := monorepo(t)
	writeFile(t, target, "README.md", "billing\n")
	if err := os.RemoveAll(filepath.Join(target, "domain")); err != nil {
		t.Fatal(err)
	}

	sw, err := coordinator.NewStagingWorkspace(target)
	if err != nil {
		t.Fatalf("failed to create staging workspace: %v", err)
	}
	defer func() { _ = sw.Cleanup() }()
	if err := sw.Verify("go"); err != nil {
		t.Fatalf("expected a target without packages to verify, got %v", err)
	}
}

// Dependency directories are linked rather than copied, and Commit and Cleanup never touch them.
func TestStagingWorkspace_LinksDependencyDirectories(t *testing.T) {
	repo := canonical(t, t.TempDir())
	writeFile(t, repo, ".git/HEAD", "ref: refs/heads/main\n")
	writeFile(t, repo, "package.json", "{\"workspaces\":[\"packages/*\"]}\n")
	writeFile(t, repo, "node_modules/left-pad/index.js", "module.exports = 1\n")
	writeFile(t, repo, "packages/orders/package.json", "{}\n")
	writeFile(t, repo, "packages/orders/node_modules/local/index.js", "module.exports = 2\n")
	target := filepath.Join(repo, "packages", "orders")

	sw, err := coordinator.NewStagingWorkspace(target)
	if err != nil {
		t.Fatalf("failed to create staging workspace: %v", err)
	}
	defer func() { _ = sw.Cleanup() }()

	for rel, file := range map[string]string{
		"node_modules":                 "left-pad/index.js",
		"packages/orders/node_modules": "local/index.js",
	} {
		if got := readFile(t, sw.StagingRoot, rel+"/"+file); got == "<missing>" {
			t.Errorf("expected %s to be visible in staging", rel)
		}
		info, err := os.Lstat(filepath.Join(sw.StagingRoot, rel))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode()&os.ModeSymlink == 0 {
			t.Logf("%s was copied, not linked (symlinks unavailable)", rel)
		}
	}

	// Removing a linked directory from staging must not delete the original.
	if err := os.Remove(filepath.Join(sw.StagingRoot, "node_modules")); err != nil {
		if err := os.RemoveAll(filepath.Join(sw.StagingRoot, "node_modules")); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, sw.StagingPath, "application/Orders.ts", "export class Orders {}\n")
	if err := sw.Commit(); err != nil {
		t.Fatalf("commit failed: %v", err)
	}
	if err := sw.Cleanup(); err != nil {
		t.Fatalf("cleanup failed: %v", err)
	}

	if got := readFile(t, target, "application/Orders.ts"); got != "export class Orders {}\n" {
		t.Errorf("expected the change to be committed, got %q", got)
	}
	for rel, want := range map[string]string{
		"node_modules/left-pad/index.js":              "module.exports = 1\n",
		"packages/orders/node_modules/local/index.js": "module.exports = 2\n",
	} {
		if got := readFile(t, repo, rel); got != want {
			t.Errorf("expected %s to be untouched, got %q", rel, got)
		}
	}
}

// A dependency directory that holds the target is copied, so staging writes stay in staging.
func TestStagingWorkspace_NeverLinksTheTarget(t *testing.T) {
	repo := canonical(t, t.TempDir())
	writeFile(t, repo, ".git/HEAD", "ref: refs/heads/main\n")
	writeFile(t, repo, "go.mod", "module example.com/mono\n")
	writeFile(t, repo, "vendor/tool/main.go", "package main\n")
	target := filepath.Join(repo, "vendor", "tool")

	sw, err := coordinator.NewStagingWorkspace(target)
	if err != nil {
		t.Fatalf("failed to create staging workspace: %v", err)
	}
	defer func() { _ = sw.Cleanup() }()

	info, err := os.Lstat(filepath.Join(sw.StagingRoot, "vendor"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		t.Fatal("expected vendor, which holds the target, to be copied rather than linked")
	}
	writeFile(t, sw.StagingPath, "main.go", "package main\n\nfunc main() {}\n")
	if got := readFile(t, target, "main.go"); got != "package main\n" {
		t.Errorf("expected the original to be unchanged before commit, got %q", got)
	}
}
