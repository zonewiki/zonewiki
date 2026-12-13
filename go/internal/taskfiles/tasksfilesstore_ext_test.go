package taskfiles_test

import (
	"zonewiki/internal/gitstore"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
)

// The tests' store on a git store (tasksFilesStore), opened here: this
// package may import the git store.
func init() {
	taskfiles.OpenTasksFilesStore = func(root string, rules storage.NameRules) (storage.Files, error) {
		st, err := gitstore.Open(root, rules, gitstore.Options{})
		if err != nil {
			return nil, err
		}
		return st.Files(), nil
	}
}
