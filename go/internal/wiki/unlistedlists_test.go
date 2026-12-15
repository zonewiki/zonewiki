package wiki

import (
	"os"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/taskfiles"
)

// unlistedListsModes: a lists folder that can't be listed, whether it can
// be entered or not (as TestAWriteStopsWhereAListsFolderCantBeListed).
var unlistedListsModes = []os.FileMode{0o000, 0o111, 0o311}

// taskFilesOf: TaskFiles.Files of owners, every folder listed.
func taskFilesOf(t *testing.T, wk *Wiki, owners []access.Owner) []taskfiles.File {
	t.Helper()
	files, err := wk.Access.TaskFiles.Files(owners)
	if err != nil {
		t.Fatal(err)
	}
	return files
}
