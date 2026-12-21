package wiki_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// importPrivateNoHistoryFiles: every file under root and its text, so a
// test can tell that nothing was written.
func importPrivateNoHistoryFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		files[p] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// An import holding private tasks reaches two stores kept apart, main's
// and the importer's own, which only a change with history may do: a
// wiki without history refuses it as a conflict, by design, and writes
// nothing, neither the general tasks nor the private ones. (An import
// into one of them alone goes through: here the two stores' first.)
func TestAnImportOfPrivateTasksWithoutHistoryIsRefused(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	wk.Store.Cfg.Caps.History = false
	alice := access.AsUser("alice")
	importOne := func(file string) (err error) {
		wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
			_, err = wk.Tasks.ImportTasksOp(ph, alice, json.RawMessage(file), "", "", "", "")
		})
		return err
	}
	for _, file := range []string{`[{"title": "Bread"}]`, `[{"title": "Letter", "private": true}]`} {
		if err := importOne(file); err != nil {
			t.Fatalf("the import of %s alone: %v", file, err)
		}
	}
	before := importPrivateNoHistoryFiles(t, wk.Store.Cfg.Data)
	err := importOne(`[{"title": "Milk"}, {"title": "Diary", "private": true}]`)
	if rf, ok := refusal.RefusalOf(err); !ok || rf.Kind != refusal.RefusedConflict || !strings.Contains(err.Error(), "one of them keeps no history") {
		t.Fatalf("the import: %v, want the refusal of a change across two spaces without history", err)
	}
	after := importPrivateNoHistoryFiles(t, wk.Store.Cfg.Data)
	for p, text := range after {
		if was, ok := before[p]; !ok || was != text {
			t.Errorf("a refused import wrote %s: %q (was %q)", p, text, before[p])
		}
	}
}
