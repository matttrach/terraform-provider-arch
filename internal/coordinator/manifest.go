// Copyright matttrach 2026

package coordinator

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

// entryKind is the type of a file system entry tracked in a manifest.
type entryKind int

const (
	kindDir entryKind = iota
	kindFile
	kindSymlink
)

// manifestEntry records the state of one target entry at the moment it was copied
// into staging, so Commit can tell what staging changed and whether the target
// changed underneath it.
type manifestEntry struct {
	kind entryKind
	mode fs.FileMode // permission bits
	size int64
	sum  [sha256.Size]byte // content hash of a file
	link string            // target of a symlink

	origMod   time.Time // mtime of the target entry when it was copied
	stagedMod time.Time // mtime of the staging copy right after it was written
}

// manifest maps paths relative to the staged root to their recorded state.
type manifest map[string]manifestEntry

// ConflictError reports target paths that changed after they were copied into
// staging. Commit returns it before writing anything.
type ConflictError struct {
	Paths []string
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("the target changed since it was staged, so nothing was committed; conflicting paths: %s",
		strings.Join(e.Paths, ", "))
}

// skipped reports whether an entry is never staged or committed. Version control
// metadata belongs to the user: copying it is slow, and mirroring it back would
// revert any commit made while the transaction was open.
func skipped(name string) bool {
	return name == ".git"
}

// linkedDirs are dependency and tool directories that can be large and that generated code
// never writes to. NewStagingWorkspace links them into staging instead of copying them.
var linkedDirs = map[string]bool{
	"node_modules": true, // npm, Yarn and pnpm dependencies
	"vendor":       true, // vendored Go modules
	".terraform":   true, // Terraform providers and modules, when the configuration lives in the repository
}

// copyTree copies src into dst (which must not exist), skipping .git entries, and
// returns a manifest of everything it copied. A directory for which link returns true
// (given its path relative to src) is not copied or recorded: dst gets a symlink to it
// instead, or a plain copy where symlinks can't be created (Windows without Developer
// Mode), and its relative path is returned in linked. link may be nil.
//
// Other tools may remove parts of src while it is copied (Terraform applies resources
// concurrently, so a provisioner can delete a build directory mid-walk). An entry that
// disappears before it is copied is left out, as if it had been removed just before
// the copy started; src itself must exist.
func copyTree(src, dst string, link func(rel string) bool) (m manifest, linked []string, err error) {
	c := &treeCopier{src: src, dst: dst, link: link, m: manifest{}}
	if err := filepath.WalkDir(src, c.visit); err != nil {
		return nil, nil, err
	}
	return c.m, c.linked, nil
}

// treeCopier holds the state of one copyTree walk.
type treeCopier struct {
	src, dst string
	link     func(rel string) bool
	m        manifest
	linked   []string
}

// visit is the filepath.WalkDir callback for copyTree.
func (c *treeCopier) visit(path string, d fs.DirEntry, err error) error {
	rel, relErr := filepath.Rel(c.src, path)
	if relErr != nil {
		return relErr
	}
	target := filepath.Join(c.dst, rel)
	if err != nil {
		if rel != "." && missing(err) {
			// A directory that was copied but removed before its entries could be
			// listed: drop the copy too.
			return c.vanished(rel, target, d)
		}
		return err
	}
	if rel != "." && skipped(d.Name()) {
		if d.IsDir() {
			return filepath.SkipDir
		}
		return nil
	}
	if rel != "." && d.IsDir() && c.link != nil && c.link(rel) {
		if err := os.Symlink(path, target); err != nil {
			if _, _, err := copyTree(path, target, nil); err != nil {
				if missing(err) {
					return c.vanished(rel, target, d)
				}
				return err
			}
		}
		c.linked = append(c.linked, rel)
		return filepath.SkipDir
	}
	// Lstat the path rather than d.Info(): on Windows the entry's info comes from
	// the directory listing, so it would miss an entry removed since.
	info, err := os.Lstat(path)
	if rel != "." && missing(err) {
		return c.vanished(rel, target, d)
	}
	if err != nil {
		return err
	}
	entry := manifestEntry{mode: info.Mode().Perm(), size: info.Size(), origMod: info.ModTime()}

	switch {
	case info.IsDir():
		// Staging must stay writable, whatever the target's permissions are.
		if err := os.Mkdir(target, info.Mode().Perm()|0o700); err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		entry.kind = kindDir
	case info.Mode()&fs.ModeSymlink != 0:
		link, err := os.Readlink(path)
		if missing(err) {
			return c.vanished(rel, target, d)
		}
		if err != nil {
			return err
		}
		if err := os.Symlink(link, target); err != nil {
			return err
		}
		entry.kind = kindSymlink
		entry.link = link
	case info.Mode().IsRegular():
		sum, err := copyFile(path, target, info.Mode().Perm())
		if missing(err) {
			return c.vanished(rel, target, d)
		}
		if err != nil {
			return err
		}
		// Keep the original mtime (like cp -p), so any later write in staging moves
		// it to "now" and is noticed even on file systems with coarse timestamps.
		if err := os.Chtimes(target, info.ModTime(), info.ModTime()); err != nil {
			return err
		}
		staged, err := os.Lstat(target)
		if err != nil {
			return err
		}
		entry.kind = kindFile
		entry.sum = sum
		entry.stagedMod = staged.ModTime()
	default:
		// Sockets, devices and pipes have no place in a source tree.
		return nil
	}
	c.m[rel] = entry
	return nil
}

// vanished forgets an entry that was removed from the source during the walk,
// along with anything already staged for it. For a directory it stops the walk
// descending into it; for anything else it returns nil, because SkipDir from a
// file would skip the rest of its parent directory.
func (c *treeCopier) vanished(rel, target string, d fs.DirEntry) error {
	for k := range c.m {
		if k == rel || strings.HasPrefix(k, rel+string(filepath.Separator)) {
			delete(c.m, k)
		}
	}
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	if d != nil && d.IsDir() {
		return filepath.SkipDir
	}
	return nil
}

// copyFile copies src to a new file dst with the given permissions and returns the
// content hash.
func copyFile(src, dst string, perm fs.FileMode) (sum [sha256.Size]byte, err error) {
	in, err := os.Open(src)
	if err != nil {
		return sum, err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return sum, err
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, h), in); err != nil {
		_ = out.Close()
		return sum, err
	}
	if err := out.Close(); err != nil {
		return sum, err
	}
	if err := os.Chmod(dst, perm); err != nil {
		return sum, err
	}
	copy(sum[:], h.Sum(nil))
	return sum, nil
}

// hashFile returns the content hash of a file.
func hashFile(path string) (sum [sha256.Size]byte, err error) {
	f, err := os.Open(path)
	if err != nil {
		return sum, err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return sum, err
	}
	copy(sum[:], h.Sum(nil))
	return sum, nil
}

// missing reports whether err means a path doesn't exist, including when one of its
// parents is now a file rather than a directory.
func missing(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// describe returns the current state of path, or ok=false when it doesn't exist.
// A file is only hashed when its size and mtime don't match known, the recorded
// entry for the same path (if any), which keeps unchanged trees cheap to scan.
func describe(path string, known *manifestEntry, knownMod func(manifestEntry) time.Time) (entry manifestEntry, ok bool, err error) {
	info, err := os.Lstat(path)
	if missing(err) {
		return entry, false, nil
	}
	if err != nil {
		return entry, false, err
	}
	entry.mode = info.Mode().Perm()
	entry.size = info.Size()
	switch {
	case info.IsDir():
		entry.kind = kindDir
	case info.Mode()&fs.ModeSymlink != 0:
		entry.kind = kindSymlink
		if entry.link, err = os.Readlink(path); err != nil {
			return entry, false, err
		}
	case info.Mode().IsRegular():
		entry.kind = kindFile
		if known != nil && known.kind == kindFile && known.size == info.Size() && knownMod(*known).Equal(info.ModTime()) {
			entry.sum = known.sum
		} else if entry.sum, err = hashFile(path); err != nil {
			return entry, false, err
		}
	default:
		return entry, false, nil
	}
	return entry, true, nil
}

// same reports whether two entries have the same kind and content. Directory
// permissions are not compared; only their existence matters.
func same(a, b manifestEntry) bool {
	if a.kind != b.kind {
		return false
	}
	switch a.kind {
	case kindFile:
		return a.sum == b.sum && a.mode == b.mode
	case kindSymlink:
		return a.link == b.link
	default:
		return true
	}
}

// change is one entry staging added, modified or deleted relative to the manifest.
type change struct {
	rel     string
	entry   manifestEntry // the staging state; unused when deleted
	deleted bool
}

// changes lists what staging changed relative to the manifest. Linked directories are
// not compared: they are never committed.
func (s *StagingWorkspace) changes() ([]change, error) {
	var out []change
	seen := map[string]bool{}
	err := filepath.WalkDir(s.StagingRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(s.StagingRoot, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if skipped(d.Name()) || s.linked[rel] {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		old, inManifest := s.manifest[rel]
		var known *manifestEntry
		if inManifest {
			known = &old
		}
		cur, ok, err := describe(path, known, func(e manifestEntry) time.Time { return e.stagedMod })
		if err != nil || !ok {
			return err
		}
		seen[rel] = true
		if !inManifest || !same(old, cur) {
			out = append(out, change{rel: rel, entry: cur})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for rel := range s.manifest {
		if !seen[rel] {
			out = append(out, change{rel: rel, deleted: true})
		}
	}
	return out, nil
}

// conflicts returns the changes whose target entry no longer matches what was
// copied into staging. An added entry conflicts when something now exists at its
// path that differs from what staging wants to write.
func (s *StagingWorkspace) conflicts(changes []change) ([]string, error) {
	var out []string
	for _, c := range changes {
		old, inManifest := s.manifest[c.rel]
		var known *manifestEntry
		if inManifest {
			known = &old
		}
		cur, exists, err := describe(filepath.Join(s.Root, c.rel), known, func(e manifestEntry) time.Time { return e.origMod })
		if err != nil {
			return nil, err
		}
		switch {
		case inManifest && !exists:
			// Already gone from the target: harmless for a deletion, lost work otherwise.
			if !c.deleted {
				out = append(out, c.rel)
			}
		case inManifest && !same(old, cur):
			out = append(out, c.rel)
		case !inManifest && exists && !same(c.entry, cur):
			out = append(out, c.rel)
		}
	}
	sort.Strings(out)
	return out, nil
}

// apply writes the changes onto the target. Deletions run first, deepest path first,
// so a path that changed between file and directory is cleared before it is rewritten.
// A directory that still holds entries staging didn't know about is left in place.
func (s *StagingWorkspace) apply(changes []change) error {
	var deletes, writes []change
	for _, c := range changes {
		if c.deleted {
			deletes = append(deletes, c)
		} else {
			writes = append(writes, c)
		}
	}
	sort.Slice(deletes, func(i, j int) bool { return deletes[i].rel > deletes[j].rel })
	sort.Slice(writes, func(i, j int) bool { return writes[i].rel < writes[j].rel })

	for _, c := range deletes {
		if err := removeEntry(filepath.Join(s.Root, c.rel)); err != nil {
			return err
		}
	}
	for _, c := range writes {
		if err := writeEntry(filepath.Join(s.StagingRoot, c.rel), filepath.Join(s.Root, c.rel), c.entry); err != nil {
			return err
		}
	}
	return nil
}

// removeEntry deletes a file, symlink or empty directory. A missing entry or a
// directory that still has contents is not an error.
func removeEntry(path string) error {
	err := os.Remove(path)
	if err == nil || os.IsNotExist(err) {
		return nil
	}
	if entries, readErr := os.ReadDir(path); readErr == nil && len(entries) > 0 {
		return nil
	}
	return err
}

// writeEntry makes dst match the staging entry src. Files are written to a
// temporary sibling and renamed into place, so a reader never sees half a file.
func writeEntry(src, dst string, entry manifestEntry) error {
	existing, statErr := os.Lstat(dst)
	if statErr != nil && !os.IsNotExist(statErr) {
		return statErr
	}
	exists := statErr == nil

	switch entry.kind {
	case kindDir:
		if exists && !existing.IsDir() {
			if err := os.Remove(dst); err != nil {
				return err
			}
		}
		if err := os.MkdirAll(dst, entry.mode); err != nil {
			return err
		}
		return os.Chmod(dst, entry.mode)

	case kindSymlink:
		if exists {
			if err := os.Remove(dst); err != nil {
				return err
			}
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.Symlink(entry.link, dst)

	default:
		if exists && existing.IsDir() {
			// Only empty: anything staging knew about was deleted first.
			if err := os.Remove(dst); err != nil {
				return err
			}
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		content, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		if exists && existing.Mode().IsRegular() {
			// Leave a file that already matches alone so its mtime is kept.
			if cur, err := os.ReadFile(dst); err == nil && bytes.Equal(cur, content) && existing.Mode().Perm() == entry.mode {
				return nil
			}
		}
		tmp, err := os.CreateTemp(filepath.Dir(dst), ".arch-tmp-*")
		if err != nil {
			return err
		}
		_, writeErr := tmp.Write(content)
		closeErr := tmp.Close()
		if err := errors.Join(writeErr, closeErr, os.Chmod(tmp.Name(), entry.mode)); err != nil {
			_ = os.Remove(tmp.Name())
			return err
		}
		if err := os.Rename(tmp.Name(), dst); err != nil {
			_ = os.Remove(tmp.Name())
			return err
		}
		return nil
	}
}
