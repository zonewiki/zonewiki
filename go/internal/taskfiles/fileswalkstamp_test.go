package taskfiles

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/taskmodel"
)

// Files gives each file the stamp its walk found (File.At): a file there
// the stamp the store's Stat gives it (on the git store its
// storage.FileStamp, on SQLite its row's), one the walk didn't meet "", a link in a file's
// place a word that is another one at each call (the store reads through
// none, so its state can't be told).
func TestFilesStampEachFileFromTheWalk(t *testing.T) {
	t.Parallel()
	f := newStore(t)
	f.put(t, "main/_tasks/closed.json", `[]`)
	if TasksFilesOnDisk {
		if err := os.Symlink("closed.json", filepath.Join(f.root, "main/_tasks", "tasks.json")); err != nil {
			t.Fatal(err)
		}
	}
	at := func() map[string]string {
		files, err := f.Files([]Owner{taskmodel.SharedOwner()})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, file := range files {
			out[filepath.Base(file.Path)] = file.At
		}
		return out
	}
	first, second := at(), at()
	st, err := f.lander.Files().Stat(context.Background(), "main/_tasks/closed.json")
	if err != nil {
		t.Fatal(err)
	}
	if want := st.At.String(); want == "" || first["closed.json"] != want || second["closed.json"] != want {
		t.Errorf("closed.json: %q then %q, want the store's %q", first["closed.json"], second["closed.json"], want)
	}
	if !TasksFilesOnDisk {
		return // a link in a file's place: only a disk holds one
	}
	if first["tasks.json"] == "" || first["tasks.json"] == second["tasks.json"] {
		t.Errorf("a link in tasks.json's place: %q then %q", first["tasks.json"], second["tasks.json"])
	}
	if err := os.Remove(f.OpenPath(taskmodel.SharedOwner())); err != nil {
		t.Fatal(err)
	}
	if got := at()["tasks.json"]; got != "" {
		t.Errorf("a tasks.json that isn't there: %q", got)
	}
}

// A link in place of a list's task file: FilesApart gives it as that one
// file and its owner's others as listed; Files, for what goes over every
// file, stops and names it.
func TestFilesStopsAtALinkFilesApartGives(t *testing.T) {
	if !TasksFilesOnDisk {
		t.Skip("only a disk holds a link")
	}
	t.Parallel()
	f := newStore(t)
	f.put(t, "main/_tasks/lists/paint/closed.json", `[]`)
	const rel = "main/_tasks/lists/paint/tasks.json"
	if err := os.Symlink("closed.json", filepath.Join(f.root, rel)); err != nil {
		t.Fatal(err)
	}
	owners := []Owner{taskmodel.SharedOwner()}
	files, unlisted := f.FilesApart(owners)
	var links []string
	for _, file := range files {
		if file.Link {
			links = append(links, file.Path)
		}
	}
	if len(links) != 1 || links[0] != filepath.Join(f.root, rel) || len(unlisted) != 0 {
		t.Errorf("apart: links %q, unlisted %v; want %s alone", links, unlisted, rel)
	}
	if _, err := f.Files(owners); err == nil || !strings.Contains(err.Error(), rel) {
		t.Errorf("Files: %v; want it to name %s", err, rel)
	}
}
