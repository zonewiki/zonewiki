package wiki

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/taskfiles"
)

// taskFilesOf: TaskFiles.Files of owners, every folder listed.
func taskFilesOf(t *testing.T, wk *Wiki, owners []access.Owner) []taskfiles.File {
	t.Helper()
	files, err := wk.Access.TaskFiles.Files(owners)
	if err != nil {
		t.Fatal(err)
	}
	return files
}
