//go:build !sqlitestore

package taskfiles_test

import (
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
