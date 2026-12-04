// Copyright matttrach 2026

package coordinator_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/matttrach/terraform-provider-arch/internal/coordinator"
)

// writeFile writes content to root/rel, creating parent directories.
func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

// readFile returns the content of root/rel, or "<missing>" if it doesn't exist.
func readFile(t *testing.T, root, rel string) string {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(root, rel))
	if os.IsNotExist(err) {
		return "<missing>"
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(got)
}

// stage creates an origin with files, stages it and registers cleanup.
func stage(t *testing.T, files map[string]string) (string, *coordinator.StagingWorkspace) {
	t.Helper()
	origDir := t.TempDir()
	for rel, content := range files {
		writeFile(t, origDir, rel, content)
	}
	sw, err := coordinator.NewStagingWorkspace(origDir)
	if err != nil {
		t.Fatalf("failed to create staging workspace: %v", err)
	}
	t.Cleanup(func() { _ = sw.Cleanup() })
	return origDir, sw
}

// conflictPaths returns the paths of a *ConflictError, failing the test for any other error.
func conflictPaths(t *testing.T, err error) []string {
	t.Helper()
	var conflict *coordinator.ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("expected a *ConflictError, got %v", err)
	}
	return conflict.Paths
}

// Files staging didn't change keep their mtime, even when they were rewritten with the same content.
func TestCommit_LeavesUnchangedFilesAlone(t *testing.T) {
	origDir, sw := stage(t, map[string]string{"a.txt": "old", "b.txt": "same"})
	past := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(origDir, "b.txt"), past, past); err != nil {
		t.Fatal(err)
	}

	writeFile(t, sw.StagingPath, "a.txt", "new")
	writeFile(t, sw.StagingPath, "b.txt", "same")
	if err := sw.Commit(); err != nil {
		t.Fatalf("commit failed: %v", err)
	}

	if got := readFile(t, origDir, "a.txt"); got != "new" {
		t.Errorf("expected a.txt to be %q, got %q", "new", got)
	}
	info, err := os.Stat(filepath.Join(origDir, "b.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(past) {
		t.Errorf("expected b.txt mtime to stay %v, got %v", past, info.ModTime())
	}
}

// An edit made to the origin after staging aborts the whole commit before anything is written.
func TestCommit_ConflictWritesNothing(t *testing.T) {
	origDir, sw := stage(t, map[string]string{"a.txt": "old", "b.txt": "old", "gone.txt": "old"})

	writeFile(t, sw.StagingPath, "a.txt", "ours")
	writeFile(t, sw.StagingPath, "b.txt", "ours")
	writeFile(t, sw.StagingPath, "c.txt", "ours")
	if err := os.Remove(filepath.Join(sw.StagingPath, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, origDir, "b.txt", "theirs")

	paths := conflictPaths(t, sw.Commit())
	if !reflect.DeepEqual(paths, []string{"b.txt"}) {
		t.Errorf("expected conflict on [b.txt], got %v", paths)
	}
	for rel, want := range map[string]string{"a.txt": "old", "b.txt": "theirs", "c.txt": "<missing>", "gone.txt": "old"} {
		if got := readFile(t, origDir, rel); got != want {
			t.Errorf("expected %s to be %q, got %q", rel, want, got)
		}
	}
}

// Each way the origin can diverge from the snapshot under a path staging changed.
func TestCommit_Conflicts(t *testing.T) {
	cases := []struct {
		name    string
		staging func(t *testing.T, staging string)
		origin  func(t *testing.T, orig string)
		want    []string
	}{
		{
			name:    "modified in staging, deleted in origin",
			staging: func(t *testing.T, s string) { writeFile(t, s, "a.txt", "ours") },
			origin: func(t *testing.T, o string) {
				if err := os.Remove(filepath.Join(o, "a.txt")); err != nil {
					t.Fatal(err)
				}
			},
			want: []string{"a.txt"},
		},
		{
			name: "deleted in staging, modified in origin",
			staging: func(t *testing.T, s string) {
				if err := os.Remove(filepath.Join(s, "a.txt")); err != nil {
					t.Fatal(err)
				}
			},
			origin: func(t *testing.T, o string) { writeFile(t, o, "a.txt", "theirs") },
			want:   []string{"a.txt"},
		},
		{
			name:    "added in both with different content",
			staging: func(t *testing.T, s string) { writeFile(t, s, "new.txt", "ours") },
			origin:  func(t *testing.T, o string) { writeFile(t, o, "new.txt", "theirs") },
			want:    []string{"new.txt"},
		},
		{
			name:    "added in both with the same content",
			staging: func(t *testing.T, s string) { writeFile(t, s, "new.txt", "same") },
			origin:  func(t *testing.T, o string) { writeFile(t, o, "new.txt", "same") },
		},
		{
			name: "deleted in both",
			staging: func(t *testing.T, s string) {
				if err := os.Remove(filepath.Join(s, "a.txt")); err != nil {
					t.Fatal(err)
				}
			},
			origin: func(t *testing.T, o string) {
				if err := os.Remove(filepath.Join(o, "a.txt")); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name:    "origin changed a path staging didn't touch",
			staging: func(t *testing.T, s string) { writeFile(t, s, "b.txt", "ours") },
			origin:  func(t *testing.T, o string) { writeFile(t, o, "a.txt", "theirs") },
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			origDir, sw := stage(t, map[string]string{"a.txt": "old", "b.txt": "old"})
			tc.staging(t, sw.StagingPath)
			tc.origin(t, origDir)

			err := sw.Commit()
			if tc.want == nil {
				if err != nil {
					t.Fatalf("expected commit to succeed, got %v", err)
				}
				return
			}
			if paths := conflictPaths(t, err); !reflect.DeepEqual(paths, tc.want) {
				t.Errorf("expected conflicts %v, got %v", tc.want, paths)
			}
		})
	}
}

// Entries created in the origin after staging survive, even inside a directory staging removed.
func TestCommit_KeepsEntriesAddedToOrigin(t *testing.T) {
	origDir, sw := stage(t, map[string]string{"dir/x.txt": "x", "a.txt": "old"})

	if err := os.RemoveAll(filepath.Join(sw.StagingPath, "dir")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, sw.StagingPath, "a.txt", "new")
	writeFile(t, origDir, "extra.txt", "theirs")
	writeFile(t, origDir, "dir/extra.txt", "theirs")

	if err := sw.Commit(); err != nil {
		t.Fatalf("commit failed: %v", err)
	}
	for rel, want := range map[string]string{"a.txt": "new", "dir/x.txt": "<missing>", "extra.txt": "theirs", "dir/extra.txt": "theirs"} {
		if got := readFile(t, origDir, rel); got != want {
			t.Errorf("expected %s to be %q, got %q", rel, want, got)
		}
	}
}

// A path can change between file and directory in staging.
func TestCommit_ReplacesFileWithDirectoryAndBack(t *testing.T) {
	origDir, sw := stage(t, map[string]string{"was_file": "f", "was_dir/inner.txt": "i"})

	if err := os.Remove(filepath.Join(sw.StagingPath, "was_file")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, sw.StagingPath, "was_file/inner.txt", "now a dir")
	if err := os.RemoveAll(filepath.Join(sw.StagingPath, "was_dir")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, sw.StagingPath, "was_dir", "now a file")

	if err := sw.Commit(); err != nil {
		t.Fatalf("commit failed: %v", err)
	}
	for rel, want := range map[string]string{"was_file/inner.txt": "now a dir", "was_dir": "now a file"} {
		if got := readFile(t, origDir, rel); got != want {
			t.Errorf("expected %s to be %q, got %q", rel, want, got)
		}
	}
}

// A permission change alone is committed.
func TestCommit_AppliesModeChange(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no executable bit; chmod only toggles read-only")
	}
	origDir, sw := stage(t, map[string]string{"run.sh": "#!/bin/sh\n"})
	if err := os.Chmod(filepath.Join(sw.StagingPath, "run.sh"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := sw.Commit(); err != nil {
		t.Fatalf("commit failed: %v", err)
	}
	info, err := os.Stat(filepath.Join(origDir, "run.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0755 {
		t.Errorf("expected run.sh mode 0755, got %v", info.Mode().Perm())
	}
}

// .git is never copied into staging, and the origin's .git is never touched by a commit,
// even when it changes while the workspace is open (for example, a git commit).
func TestStagingWorkspace_SkipsGit(t *testing.T) {
	origDir, sw := stage(t, map[string]string{
		".git/HEAD":     "ref: refs/heads/main\n",
		"sub/.git":      "gitdir: ../.git/modules/sub\n",
		"sub/module.go": "package sub\n",
	})

	for _, rel := range []string{".git", "sub/.git"} {
		if _, err := os.Lstat(filepath.Join(sw.StagingPath, rel)); !os.IsNotExist(err) {
			t.Errorf("expected %s not to be staged, got err=%v", rel, err)
		}
	}

	writeFile(t, origDir, ".git/HEAD", "ref: refs/heads/feature\n")
	writeFile(t, origDir, ".git/objects/ab/cdef", "blob")
	writeFile(t, sw.StagingPath, "sub/module.go", "package sub\n\nconst X = 1\n")
	if err := sw.Commit(); err != nil {
		t.Fatalf("commit failed: %v", err)
	}

	for rel, want := range map[string]string{
		".git/HEAD":            "ref: refs/heads/feature\n",
		".git/objects/ab/cdef": "blob",
		"sub/.git":             "gitdir: ../.git/modules/sub\n",
		"sub/module.go":        "package sub\n\nconst X = 1\n",
	} {
		if got := readFile(t, origDir, rel); got != want {
			t.Errorf("expected %s to be %q, got %q", rel, want, got)
		}
	}
}

// A workspace that wasn't opened by NewStagingWorkspace has no snapshot to compare against.
func TestCommit_RequiresManifest(t *testing.T) {
	sw := &coordinator.StagingWorkspace{OriginalPath: t.TempDir(), StagingPath: t.TempDir()}
	if err := sw.Commit(); err == nil {
		t.Fatal("expected commit without a manifest to fail")
	}
}
