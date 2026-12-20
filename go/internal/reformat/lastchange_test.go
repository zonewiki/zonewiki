package reformat

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// reformatLastChangeLog: a log of the changes cs, newest first, as
// LastChanges asks it: see is called until it says no more; the number
// of versions seen in *n.
func reformatLastChangeLog(cs []storage.Change, n *int) func(func(storage.Change) bool) error {
	return func(see func(storage.Change) bool) error {
		for _, c := range cs {
			*n++
			if !see(c) {
				return nil
			}
		}
		return nil
	}
}

// The table keeps each page's last commit with its author's address and
// its co-writers (which LastCommit never encodes), keyed by the rel inside
// its space's store, a file a space bound to its repository's first
// commit (none for a space without one); a merge is no page's last change, a
// page removed last has none, and the pass ends once every page is seen.
func TestReformatLastChangeKeepsEmailWith(t *testing.T) {
	pl := reformatPlanOf(t, reformatPlanWiki(t), []string{"a.md", "spaces/dev/b.md", "spaces/~/alice/journal/c.md", "spaces/dev/gone.md"}, nil)
	at := time.Unix(1700000000, 0)
	file := func(rel string) storage.FileChange { return storage.FileChange{Rel: rel} }
	cs := []storage.Change{
		{ID: "m1", Parents: []storage.Version{"x", "y"}, Author: "Merger", At: at.Add(5 * time.Second), Files: []storage.FileChange{file("a.md")}},
		{ID: "c4", Author: "Bob", Email: "bob@x", At: at.Add(4 * time.Second), Message: "Edit\n\n" + history.CoWriterTrailerKey + ": carol <" + history.AuthorEmail("carol") + ">\n", Files: []storage.FileChange{file("spaces/dev/b.md"), file("a.md")}},
		{ID: "c3", Author: "Alice", Email: "alice@x", At: at.Add(3 * time.Second), Message: "Edit\n\n" + history.ViaTrailerKey + ": Claude\n", Files: []storage.FileChange{file("spaces/~/alice/journal/c.md")}},
		{ID: "c2", Author: "Bob", At: at.Add(2 * time.Second), Files: []storage.FileChange{{Rel: "spaces/dev/gone.md", How: storage.Removed}}},
		{ID: "c1", Author: "Old", At: at.Add(1 * time.Second), Files: []storage.FileChange{file("a.md"), file("spaces/dev/b.md")}},
	}
	// dev's repository has no first commit: its rows are bound to none,
	// and it writes no table.
	firstShas := map[string]string{"main": "rootmain", "~/alice/journal": "rootjournal"}
	var seen int
	files, err := LastChanges(pl, []string{"a.md", "spaces/dev/b.md", "spaces/~/alice/journal/c.md", "spaces/dev/gone.md"}, firstShas, reformatLastChangeLog(cs, &seen))
	if err != nil {
		t.Fatal(err)
	}
	if seen != 4 {
		t.Errorf("%d versions read, want 4: the pass ends once every page is seen", seen)
	}
	c4 := history.LastChangeOf(history.LastCommitOf(cs[1], map[string]string{}))
	if c4.Email != "bob@x" || len(c4.With) == 0 {
		t.Fatalf("the commit's row %+v has no address or co-writer to keep", c4)
	}
	c3 := history.LastChangeOf(history.LastCommitOf(cs[2], map[string]string{}))
	want := map[string]history.LastChangeTable{
		"last-change/main.json":            {Root: "rootmain", Pages: map[string]history.LastChange{"a.md": c4}},
		"last-change/~/alice/journal.json": {Root: "rootjournal", Pages: map[string]history.LastChange{"c.md": c3}},
	}
	got := map[string]history.LastChangeTable{}
	for name, b := range files {
		var table history.LastChangeTable
		if err := json.Unmarshal(b, &table); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got[name] = table
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tables\n%+v\nwant\n%+v", got, want)
	}
	boom := errors.New("boom")
	if _, err := LastChanges(pl, nil, nil, func(func(storage.Change) bool) error { return boom }); !errors.Is(err, boom) {
		t.Errorf("a failed log: %v", err)
	}
}
