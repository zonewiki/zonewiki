//go:build !sqlitestore

package taskfiles_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/modetest"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
)

// The tests' store on a git store keeping no history (tasksFilesStore),
// opened here: this package may import the git store. Its files are on
// the disk under root, and a hand writes them there.
func init() {
	taskfiles.OpenTasksFilesStore = func(_ testing.TB, root string, rules storage.NameRules) (storage.Store, error) {
		return gitstore.Open(root, rules, gitstore.Options{NoHistory: true})
	}
	taskfiles.TasksFilesOnDisk = true
	taskfiles.TasksFilesUnreadable = func(t testing.TB, _ storage.Store, root, rel string) {
		t.Helper()
		modetest.Unreadable(t, filepath.Join(root, filepath.FromSlash(rel)))
	}
	taskfiles.TasksFilesTakenBack = func(t testing.TB) error {
		t.Helper()
		text, rules := "x", storage.NameRules{Page: func(string) bool { return true }}
		st, err := gitstore.Open(t.TempDir(), rules, gitstore.Options{NoHistory: true, Hooks: storage.Hooks{Step: func(step storage.Step, _ storage.Landing) error {
			if step != storage.StepSync {
				return nil
			}
			return fmt.Errorf("%w: denied", storage.ErrTakeBack)
		}}})
		if err != nil {
			t.Fatal(err)
		}
		_, err = st.Land(context.Background(), storage.Landing{User: "alice", Message: "Write", Writes: []storage.Write{{Rel: "main/a.md", Text: &text}}})
		if !errors.Is(err, storage.ErrTakeBack) || !errors.Is(err, storage.ErrNotCommitted) {
			t.Fatalf("%v; want an ErrTakeBack", err)
		}
		return err
	}
	taskfiles.TasksFilesByHand = func(_ storage.Store, root, rel string, text *string) error {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if text == nil {
			return os.Remove(p)
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			return err
		}
		return os.WriteFile(p, []byte(*text), 0o666)
	}
}
