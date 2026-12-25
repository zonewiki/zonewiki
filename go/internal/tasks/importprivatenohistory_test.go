package tasks

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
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
// nothing, neither the listed tasks nor the private ones, nor those that
// would go to the Inbox for want of their list, nor the folder of a store
// that has none yet; an import into one of
// them alone goes through.
func TestAnImportOfPrivateTasksWithoutHistoryIsRefused(t *testing.T) {
	t.Parallel()
	tk := testTasks(t, nil)
	accesstest.Users(t, tk.Access, "alice")
	tk.WithPagesLocked(func(ph shared.PagesHeld) { mustList(t, ph, tk, "alice", "shop", false) })
	tk.Store.Cfg.Caps.History = false
	alice := access.AsUser("alice")
	importOne := func(file string) (err error) {
		tk.WithPagesLocked(func(ph shared.PagesHeld) {
			_, err = tk.ImportTasksOp(ph, alice, json.RawMessage(file), "", "", "", "")
		})
		return err
	}
	before := importPrivateNoHistoryFiles(t, tk.Store.Cfg.Data)
	for _, second := range []string{`{"title": "Diary", "private": true}`, `{"title": "Stray"}`} {
		err := importOne(`[{"title": "Milk", "list": "shop"}, ` + second + `]`)
		if rf, ok := refusal.RefusalOf(err); !ok || rf.Kind != refusal.RefusedConflict || !strings.Contains(err.Error(), "one of them keeps no history") {
			t.Fatalf("the import: %v, want the refusal of a change across two spaces without history", err)
		}
	}
	after := importPrivateNoHistoryFiles(t, tk.Store.Cfg.Data)
	for p, text := range after {
		if was, ok := before[p]; !ok || was != text {
			t.Errorf("a refused import wrote %s: %q (was %q)", p, text, before[p])
		}
	}
	for _, file := range []string{`[{"title": "Bread", "list": "shop"}]`, `[{"title": "Letter", "private": true}]`} {
		if err := importOne(file); err != nil {
			t.Errorf("the import of %s alone: %v", file, err)
		}
	}
}
