package taskfiles_test

import (
	"zonewiki/internal/gitstore"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
)

// The tests' store on a git store keeping no history (tasksFilesStore),
// opened here: this package may import the git store.
func init() {
	taskfiles.OpenTasksFilesStore = func(root string, rules storage.NameRules) (storage.Store, error) {
		return gitstore.Open(root, rules, gitstore.Options{NoHistory: true})
	}
}
