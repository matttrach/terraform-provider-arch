// Copyright matttrach 2026

package coordinator

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// entryFor returns the directory entry for name as a directory walk would see it,
// read before anything is removed.
func entryFor(t *testing.T, dir, name string) fs.DirEntry {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	for _, e := range entries {
		if e.Name() == name {
			return e
		}
	}
	t.Fatalf("no entry %s in %s", name, dir)
	return nil
}

// Another tool (a Terraform provisioner, a file provider) may delete part of the
// target while it is being copied into staging. An entry that vanishes between
// being listed and being copied is skipped rather than failing the copy.
func TestTreeCopier_SkipsEntriesRemovedDuringTheWalk(t *testing.T) {
	// walk visits the entry the way filepath.WalkDir would, calling remove at the
	// moment the entry disappears.
	removeFirst := func(c *treeCopier, path string, d fs.DirEntry, remove func()) error {
		remove()
		return c.visit(path, d, nil)
	}
	cases := map[string]struct {
		file string // created under src; its parent is "dist"
		name string // the entry under dist that disappears
		want error  // what the walk callback returns: SkipDir only for a directory
		walk func(c *treeCopier, path string, d fs.DirEntry, remove func()) error
	}{
		"A file removed before it is read": {
			file: "dist/index.mjs", name: "index.mjs", want: nil, walk: removeFirst,
		},
		"A directory removed before it is read": {
			file: "dist/Uploads/index.mjs", name: "Uploads", want: filepath.SkipDir, walk: removeFirst,
		},
		"A directory removed before its entries are listed": {
			file: "dist/Uploads/index.mjs", name: "Uploads", want: filepath.SkipDir,
			walk: func(c *treeCopier, path string, d fs.DirEntry, remove func()) error {
				if err := c.visit(path, d, nil); err != nil {
					return err
				}
				remove()
				// The walk reports the failed listing with a second call.
				_, err := os.ReadDir(path)
				return c.visit(path, d, err)
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			src, dst := t.TempDir(), filepath.Join(t.TempDir(), "staging")
			mustWrite(t, filepath.Join(src, filepath.FromSlash(tc.file)), "x")
			parent := "dist"
			c := &treeCopier{src: src, dst: dst, m: manifest{}}
			for _, dir := range []string{".", parent} {
				info, err := os.Lstat(filepath.Join(src, dir))
				if err != nil {
					t.Fatal(err)
				}
				if err := c.visit(filepath.Join(src, dir), fs.FileInfoToDirEntry(info), nil); err != nil {
					t.Fatalf("visit %s: %v", dir, err)
				}
			}
			path := filepath.Join(src, parent, tc.name)
			d := entryFor(t, filepath.Join(src, parent), tc.name)
			remove := func() {
				if err := os.RemoveAll(path); err != nil {
					t.Fatal(err)
				}
			}

			err := tc.walk(c, path, d, remove)
			if !errors.Is(err, tc.want) {
				t.Fatalf("expected the removed entry to be skipped with %v, got %v", tc.want, err)
			}
			rel := filepath.Join(parent, tc.name)
			if _, ok := c.m[rel]; ok {
				t.Errorf("expected %s to be left out of the manifest", rel)
			}
			if _, err := os.Lstat(filepath.Join(dst, rel)); !os.IsNotExist(err) {
				t.Errorf("expected %s to be left out of staging, got %v", rel, err)
			}
			if _, ok := c.m[parent]; !ok {
				t.Errorf("expected %s to stay in the manifest", parent)
			}
		})
	}
}

// The staged root itself must exist: a missing build root is still an error.
func TestCopyTree_MissingRootFails(t *testing.T) {
	if _, _, err := copyTree(filepath.Join(t.TempDir(), "gone"), filepath.Join(t.TempDir(), "staging"), nil); err == nil {
		t.Fatal("expected an error for a missing root")
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
