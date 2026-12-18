package main

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// ⛔ Fixture repositories are built ONCE per key and copied for every test that
// asks (the pattern of removalRepo, #93/#101): building one is ten git processes,
// and on Windows under -race a process costs more than the whole copy of such a
// small repository (mutate#104's Windows lane ran past 30 min on those builds).
// The copy is file for file what the build produced, so a test sees the repository
// it always saw; only the origin's URL, which names the template, is re-pointed.
// Tests of this package run one at a time.
var (
	repoTemplatesMu   sync.Mutex
	repoTemplatesRoot string
	repoTemplates     = map[string]string{}
)

// copiedRepo returns a fresh directory holding origin.git and work, copied from
// the template of key, which build makes (in the directory it is given) on the
// first ask.
func copiedRepo(t *testing.T, key string, build func(t *testing.T, root string)) (root string) {
	t.Helper()
	tmpl := repoTemplate(t, key, build)
	root = t.TempDir()
	if err := os.CopyFS(root, os.DirFS(tmpl)); err != nil {
		t.Fatal(err)
	}
	gitIn(t, filepath.Join(root, "work"), "remote", "set-url", "origin", filepath.Join(root, "origin.git"))
	return root
}

func repoTemplate(t *testing.T, key string, build func(t *testing.T, root string)) string {
	t.Helper()
	repoTemplatesMu.Lock()
	defer repoTemplatesMu.Unlock()
	if dir, ok := repoTemplates[key]; ok {
		return dir
	}
	if repoTemplatesRoot == "" {
		dir, err := os.MkdirTemp("", "mutsweep-repo-templates-")
		if err != nil {
			t.Fatal(err)
		}
		repoTemplatesRoot = dir
	}
	dir, err := os.MkdirTemp(repoTemplatesRoot, "t")
	if err != nil {
		t.Fatal(err)
	}
	build(t, dir)
	repoTemplates[key] = dir
	return dir
}
