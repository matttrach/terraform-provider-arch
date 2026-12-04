// Copyright matttrach 2026

package coordinator_test

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/matttrach/terraform-provider-arch/internal/coordinator"
)

// canonical resolves symlinks in a temp path (macOS puts temp dirs under a /var symlink).
func canonical(t *testing.T, path string) string {
	t.Helper()
	p, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Targets inside one repository share its root; a .git file (worktree or submodule) counts too.
func TestWorkspaceRoot(t *testing.T) {
	repo := canonical(t, t.TempDir())
	writeFile(t, repo, ".git/HEAD", "ref: refs/heads/main\n")
	writeFile(t, repo, "billing/go.mod", "module example.com/billing\n")
	writeFile(t, repo, "orders/package.json", "{}\n")
	worktree := canonical(t, t.TempDir())
	writeFile(t, worktree, ".git", "gitdir: /elsewhere\n")
	writeFile(t, worktree, "svc/main.go", "package main\n")
	plain := canonical(t, t.TempDir())

	cases := map[string]string{
		repo:                              repo,
		filepath.Join(repo, "billing"):    repo,
		filepath.Join(repo, "orders"):     repo,
		filepath.Join(repo, "not", "yet"): repo,
		filepath.Join(worktree, "svc"):    worktree,
		plain:                             plain,
	}
	for path, want := range cases {
		got, err := coordinator.WorkspaceRoot(path)
		if err != nil {
			t.Fatalf("WorkspaceRoot(%s): %v", path, err)
		}
		if got != want {
			t.Errorf("WorkspaceRoot(%s) = %s, want %s", path, got, want)
		}
	}
}

// TestLockHelperProcess is not a real test: TestLock_AcrossProcesses runs it in a child
// process, where it takes the lock, reports "locked" and holds it until stdin closes.
func TestLockHelperProcess(t *testing.T) {
	target := os.Getenv("ARCH_LOCK_HELPER_TARGET")
	if target == "" {
		t.Skip("only runs as a helper process for TestLock_AcrossProcesses")
	}
	release, err := coordinator.New().Lock(target)
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("locked")
	_, _ = io.Copy(io.Discard, os.Stdin)
	release()
	os.Exit(0)
}

// Another provider process (another alias) holding the lock on a repository blocks this
// one, even when the two target different directories in that repository.
func TestLock_AcrossProcesses(t *testing.T) {
	repo := t.TempDir()
	writeFile(t, repo, ".git/HEAD", "ref: refs/heads/main\n")
	writeFile(t, repo, "billing/go.mod", "module example.com/billing\n")
	writeFile(t, repo, "orders/package.json", "{}\n")

	cmd := exec.Command(os.Args[0], "-test.run=^TestLockHelperProcess$")
	cmd.Env = append(os.Environ(), "ARCH_LOCK_HELPER_TARGET="+filepath.Join(repo, "billing"))
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stdin.Close(); _ = cmd.Wait() })

	scanner := bufio.NewScanner(stdout)
	locked := false
	for !locked && scanner.Scan() {
		locked = scanner.Text() == "locked"
	}
	if !locked {
		t.Fatalf("helper process exited before locking (err=%v)", scanner.Err())
	}
	go func() { _, _ = io.Copy(io.Discard, stdout) }()

	acquired := make(chan func(), 1)
	go func() {
		release, err := coordinator.New().Lock(filepath.Join(repo, "orders"))
		if err != nil {
			t.Errorf("lock failed: %v", err)
			close(acquired)
			return
		}
		acquired <- release
	}()

	select {
	case <-acquired:
		t.Fatal("acquired the lock while another process held it")
	case <-time.After(300 * time.Millisecond):
	}

	_ = stdin.Close()
	select {
	case release, ok := <-acquired:
		if ok {
			release()
		}
	case <-time.After(10 * time.Second):
		t.Fatal("lock was not acquired after the other process released it")
	}
}

// Within one process, a lock on one target in a repository blocks another target in it.
func TestLock_SameProcessSharesRepositoryLock(t *testing.T) {
	repo := t.TempDir()
	writeFile(t, repo, ".git/HEAD", "ref: refs/heads/main\n")
	c := coordinator.New()

	release, err := c.Lock(filepath.Join(repo, "billing"))
	if err != nil {
		t.Fatal(err)
	}
	acquired := make(chan func(), 1)
	go func() {
		r, err := c.Lock(filepath.Join(repo, "orders"))
		if err != nil {
			t.Errorf("lock failed: %v", err)
			close(acquired)
			return
		}
		acquired <- r
	}()

	select {
	case <-acquired:
		t.Fatal("acquired the repository lock twice")
	case <-time.After(200 * time.Millisecond):
	}
	release()
	select {
	case r, ok := <-acquired:
		if ok {
			r()
		}
	case <-time.After(5 * time.Second):
		t.Fatal("lock was not acquired after release")
	}
}
