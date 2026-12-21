package tasks

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/taskmodel"
)

// A leftover of a carry cut off doesn't replace what the task's space got
// since under the same name (an upload made again there): that stays, and
// so does the leftover, in the store it lies in (no move crosses stores);
// one that holds the same bytes as the file there just goes.
func TestAMendKeepsTheFileInTheTasksSpace(t *testing.T) {
	const from, to = "main/_tasks/files/t1/_assets/", "dev/_tasks/files/t1/_assets/"
	tk := spacedCallersTasks(t, from+"report.txt", from+"spec.txt", to+"report.txt", to+"spec.txt")
	withGroups(t, tk, nil, "alice:dev")
	for rel, text := range map[string]string{"dev/_tasks/tasks.json": `[{"id":"t1","title":"T"}]`, from + "report.txt": "OLD", to + "report.txt": "NEW"} {
		if err := os.WriteFile(filepath.Join(tk.Cfg.Data, filepath.FromSlash(rel)), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tk.MendTaskFiles()
	for rel, want := range map[string]string{to + "report.txt": "NEW", from + "report.txt": "OLD", to + "spec.txt": "bytes"} {
		if got := fileText(t, filepath.Join(tk.Cfg.Data, filepath.FromSlash(rel))); got != want {
			t.Errorf("%s after the mend: %q, want %q", rel, got, want)
		}
	}
	if pagefiles.Exists(filepath.Join(tk.Cfg.Data, filepath.FromSlash(from+"spec.txt"))) {
		t.Error("a leftover that holds the same bytes is still there")
	}
}

// A task restored or imported (Undo of a delete, Import tasks) whose id
// has files in another space's folder than the one it goes to is skipped
// (TaskFolderElsewhere): it would take those files up. The files in its
// own space's folder it takes up, the main space's from when every task's
// files lay there too (t-gone's: the main space's now).
func TestARestoredTaskTakesUpNoFilesOfAnotherSpace(t *testing.T) {
	t.Parallel()
	cn := b3cTaskFilesWiki(t)
	main, dev := taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")
	if !cn.TaskFolderElsewhere("t-dev", main) {
		t.Error("a task restored into the main space under t-dev takes up dev's files")
	}
	if !cn.TaskFolderElsewhere("t-shared", dev) {
		t.Error("a task restored into dev under t-shared takes up the main space's files")
	}
	for _, c := range []struct {
		id    string
		owner access.Owner
	}{{"t-dev", dev}, {"t-shared", main}, {"t-gone", main}, {"t-new", main}} {
		if cn.TaskFolderElsewhere(c.id, c.owner) {
			t.Errorf("a task restored into %s under %s can't take up the files in its own space's folder", c.owner, c.id)
		}
	}
}
