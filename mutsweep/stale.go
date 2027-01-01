package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// staleTemps lists the `.<name>.atomicwrite-<digits>` files under each root.
//
// ⛔ internal/atomicwrite creates its temp file beside the target, so a sweep
// that was killed between the temp file and the rename leaves it in the tree it
// mutates, where `git add -A` commits it (go-fde/veracrypt v0.8.0 shipped
// `.kdf.go.atomicwrite-4168939430`). A sweep refuses to start while one exists:
// it cannot tell a leftover from the temp file of a sweep still running in the
// same tree, and either way the person has to look.
func staleTemps(roots ...string) ([]string, error) {
	seen := map[string]bool{}
	var found []string
	for _, root := range roots {
		if root == "" {
			continue
		}
		err := shown(filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == ".git" {
					return filepath.SkipDir
				}
				return nil
			}
			if isAtomicTemp(d.Name()) && !seen[path] {
				seen[path] = true
				found = append(found, path)
			}
			return nil
		}))
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(found)
	return found, nil
}

// isAtomicTemp: a dot, a name, ".atomicwrite-" and a non-empty suffix.
func isAtomicTemp(name string) bool {
	if !strings.HasPrefix(name, ".") {
		return false
	}
	i := strings.LastIndex(name, ".atomicwrite-")
	return i > 0 && i+len(".atomicwrite-") < len(name)
}

// tempsOf lists the atomicwrite temp files of ONE source file, beside it.
func tempsOf(path string) ([]string, error) {
	dir := filepath.Dir(path)
	entries, err := os.ReadDir(dir)
	var found []string
	for _, e := range entries {
		n, ok := strings.CutPrefix(e.Name(), "."+filepath.Base(path)+".atomicwrite-")
		if ok && n != "" && strings.Trim(n, "0123456789") == "" {
			found = append(found, filepath.Join(dir, e.Name()))
		}
	}
	return found, err
}

// dropNewTemps removes the temp files of path that are not in held, which is
// what tempsOf answered before the mutant started.
//
// A mutate killed outright between its temp file and the rename cannot remove
// it, and the next sweep of the tree is then refused. Called only once that
// mutate is dead, so this mutant is no longer about to rename what is removed
// here. A SECOND sweep of the same source at the same time could be: its rename
// then fails and it says so. Two such sweeps already overwrite each other's
// mutants. The temp files of other source files are not this mutant's and stay.
func dropNewTemps(path string, held []string, heldErr error) error {
	if heldErr != nil {
		return fmt.Errorf("the temp files of %s were not listed before the mutant, none removed: %w", path, heldErr)
	}
	now, err := tempsOf(path)
	errs := []error{err}
	for _, p := range now {
		if !slices.Contains(held, p) {
			errs = append(errs, removeTemp(p))
		}
	}
	return errors.Join(errs...)
}

// removeTemp removes one temp file. One that is already gone is not left behind.
func removeTemp(p string) error {
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("temp file left behind: %w", err)
	}
	return nil
}

// leftTemps names, for the note of a restore that failed, the temp files of path
// that are not in held. It removes none: the source may still hold the mutation,
// and one of them may be the only file with the original bytes.
func leftTemps(path string, held []string, heldErr error) string {
	if heldErr != nil {
		return fmt.Sprintf("; the temp files of %s were not listed before the mutant: %v", path, heldErr)
	}
	now, err := tempsOf(path)
	note := ""
	for _, p := range slices.DeleteFunc(now, func(p string) bool { return slices.Contains(held, p) }) {
		note += "; temp file left behind, compare it with the source before deleting it: " + p
	}
	if err != nil {
		note += fmt.Sprintf("; the temp files of %s could not all be listed: %v", path, err)
	}
	return note
}

// refuseStale is the gate: nil when the tree holds no stale temp file.
func refuseStale(cfg config) error {
	found, err := staleTemps(cfg.dir, cfg.runIn)
	if err != nil {
		return fmt.Errorf("looking for stale .atomicwrite- temp files: %w", err)
	}
	if len(found) == 0 {
		return nil
	}
	for i, p := range found {
		found[i] = visible(p)
	}
	return fmt.Errorf("%d stale atomicwrite temp file(s) in the tree, left by a sweep that did not finish "+
		"(or one still running here); inspect and delete them, then run again:\n  %s",
		len(found), strings.Join(found, "\n  "))
}
