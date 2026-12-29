package store

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/storage"
)

// droppedID: the record the tests write.
const droppedID = "00000000000000dd"

// droppedRecord: the files of a record as 0.10 wrote one of kind: dev gains
// two.md and three.md, main loses index.md, the parts in states.
func droppedRecord(kind string, states ...string) map[string]string {
	return map[string]string{
		"intent.json": fmt.Sprintf(`{"format": 1, "id": %q, "kind": %q, "user": "alice", "at": "2026-12-20T10:00:00.000Z", "pairs": [["main/index.md", "dev/two.md"]],
			"parts": [{"store": "dev", "before": "", "state": %q, "version": ""}, {"store": "main", "before": "", "state": %q, "version": ""}]}`, droppedID, kind, states[0], states[1]),
		"part-1.json": `{"store": "dev", "user": "alice", "email": "", "message": "m", "quiet": false, "writes": [{"rel": "dev/two.md", "text": "# main\n", "durable": false, "mayFail": false}, {"rel": "dev/three.md", "text": "3\n", "durable": true, "mayFail": false}], "expect": [{"rel": "dev/two.md", "sha256": ""}], "also": null}`,
		"part-2.json": `{"store": "main", "user": "alice", "email": "", "message": "m", "quiet": false, "writes": [{"rel": "main/index.md", "text": null, "durable": false, "mayFail": false}], "expect": [], "also": null}`,
	}
}

// droppedWrite: files as the record droppedID of st.
func droppedWrite(t *testing.T, st *Store, files map[string]string) {
	t.Helper()
	dir := st.StatePath(sequencesFolder, droppedID)
	must(0, os.MkdirAll(dir, 0o700))
	for name, text := range files {
		must(0, os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600))
	}
}

// droppedFilesOf: the files of the folder dir by name, a folder in it as
// "a folder"; none where it isn't there.
func droppedFilesOf(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	es, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	for _, e := range es {
		if e.IsDir() {
			files[e.Name()] = "a folder"
			continue
		}
		files[e.Name()] = string(must(os.ReadFile(filepath.Join(dir, e.Name()))))
	}
	return files
}

// A change across spaces 0.10 left open, of each kind and however far it
// came, is set aside at the first start: every file and commit of both spaces
// as they were, its record whole in .zone/sequences-dropped, one line logged,
// and nothing held back; the next start says nothing more.
func TestDropSequencesSetsAside(t *testing.T) {
	first := []string{"dev/two.md", "dev/three.md"}
	for name, c := range map[string]struct {
		states [2]string
		placed []string // of dev's two files
		commit bool
		spoil  func(files map[string]string)
		linked bool // .zone/sequences has a link to its folder
		says   string
	}{
		"nothing in place":          {states: [2]string{"pending", "pending"}, says: `in "dev" dev/two.md, dev/three.md; in "main" main/index.md`},
		"half of the first part":    {states: [2]string{"pending", "pending"}, placed: first[:1], says: `in "dev" dev/two.md`},
		"the first part, not noted": {states: [2]string{"pending", "pending"}, placed: first, says: `in "main" main/index.md`},
		"the first part, no commit": {states: [2]string{"written", "pending"}, placed: first, says: `made: in "main" main/index.md`},
		"the first part committed":  {states: [2]string{"landed", "pending"}, placed: first, commit: true, says: `made: in "main" main/index.md`},
		"the last part left":        {states: [2]string{"landed", "left"}, placed: first, commit: true, says: `made: in "main" main/index.md`},
		"every part noted as made":  {states: [2]string{"landed", "written"}, placed: first, commit: true, says: "by alice, every file noted as made."},
		"behind a link":             {states: [2]string{"landed", "pending"}, placed: first, commit: true, linked: true, says: `made: in "main" main/index.md`},
		"a part file gone":          {states: [2]string{"landed", "pending"}, placed: first, commit: true, spoil: func(f map[string]string) { delete(f, "part-2.json") }, says: `in "main" files that can't be told`},
		"a part file cut":           {states: [2]string{"pending", "pending"}, spoil: func(f map[string]string) { f["part-1.json"] = f["part-1.json"][:40] }, says: `in "dev" files that can't be told`},
		"a field not known": {states: [2]string{"landed", "pending"}, placed: first, commit: true,
			spoil: func(f map[string]string) {
				f["intent.json"] = strings.Replace(f["intent.json"], `"format"`, `"more": 1, "format"`, 1)
			}, says: `in "main" main/index.md`},
	} {
		for _, kind := range []string{SequenceMove, SequenceTasks, SequenceTag, SequenceUndo} {
			t.Run(name+", "+kind, func(t *testing.T) {
				st, main, dev, _ := routedStore(t)
				texts := map[string]string{"dev/two.md": "# main\n", "dev/three.md": "3\n"}
				for _, rel := range c.placed {
					finishFirstPut(t, dev, rel, texts[rel])
				}
				if c.commit {
					dev.RunGit("add", "-A")
					dev.RunGit("-c", "user.name=a", "-c", "user.email=a@b", "commit", "-qm", "gain")
				}
				record := droppedRecord(kind, c.states[:]...)
				if c.spoil != nil {
					c.spoil(record)
				}
				droppedWrite(t, st, record)
				if c.linked {
					at, to := st.StatePath(sequencesFolder, droppedID), filepath.Join(t.TempDir(), "record")
					must(0, errors.Join(os.Rename(at, to), os.Symlink(to, at)))
				}
				if err := spaceIntentLand(t, st, "main/held.md"); !errors.Is(err, storage.ErrSequenceUnread) {
					t.Errorf("before it is set aside a write answers %v, want refused", err)
				}
				state := func() string {
					return sequenceStopFiles(t, main, dev) + routedRepoState(t, main) + routedRepoState(t, dev)
				}
				before := state()
				for start := 1; start <= 2; start++ {
					said := finishStderr(t, func() { must(0, st.DropSequences()) })
					if start == 2 {
						if said != "" {
							t.Errorf("the second start says %q", said)
						}
						break
					}
					if strings.Count(said, "\n") != 1 {
						t.Errorf("logged %q, want one line", said)
					}
					for _, want := range []string{"a " + kind + " of 2026-12-20T10:00:00.000Z by alice", c.says, "may be in both places", "a text in neither place is in its record", ".zone/sequences-dropped/" + droppedID} {
						if !strings.Contains(said, want) {
							t.Errorf("logged %q, want %q in it", said, want)
						}
					}
				}
				if got := state(); got != before {
					t.Errorf("the start changed\n%s\nto\n%s", before, got)
				}
				if got := droppedFilesOf(t, st.StatePath(droppedFolder, droppedID)); !maps.Equal(got, record) {
					t.Errorf("set aside as %v, want %v", got, record)
				}
				if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
					t.Errorf("left in .zone/sequences: %v", dirs)
				}
				if open, err := st.OpenSequences(); err != nil || len(open) != 0 {
					t.Errorf("listed %+v, %v", open, err)
				}
				if err := spaceIntentLand(t, st, "main/free.md"); err != nil {
					t.Errorf("a write after it: %v", err)
				}
			})
		}
	}
}

// What the start can't tell is no change across spaces, a space's deletion and
// a record it can't set aside stay where they are, as they were; a folder
// without a record, which holds nothing back, goes.
func TestDropSequencesKeeps(t *testing.T) {
	move := droppedRecord(SequenceMove, "landed", "pending")
	for name, c := range map[string]struct {
		intent string // "": intent.json is a folder, which root can't read either
		taken  bool   // something is at its name in .zone/sequences-dropped
		says   string
	}{
		"not json":         {intent: move["intent.json"][:60], says: "is kept"},
		"no kind":          {intent: `{}`, says: "is kept"},
		"a kind not known": {intent: `{"kind": "share"}`, says: "is kept"},
		"can't be read":    {says: "is kept"},
		"a deletion":       {intent: `{"format": 2, "id": "` + droppedID + `", "kind": "space", "user": "alice", "at": "", "key": "dev", "direction": "erase", "erase": {"owner": ""}, "stage": ""}`},
		"its name taken":   {intent: move["intent.json"], taken: true, says: "is there already"},
	} {
		t.Run(name, func(t *testing.T) {
			st, _, _, _ := routedStore(t)
			files := map[string]string{"intent.json": c.intent, "part-1.json": move["part-1.json"], "part-2.json": move["part-2.json"]}
			if c.intent == "" {
				delete(files, "intent.json")
			}
			droppedWrite(t, st, files)
			dir := st.StatePath(sequencesFolder, droppedID)
			if c.intent == "" {
				must(0, os.MkdirAll(filepath.Join(dir, "intent.json", "x"), 0o700))
				files["intent.json"] = "a folder"
			}
			if c.taken {
				must(0, os.MkdirAll(st.StatePath(droppedFolder, droppedID), 0o700))
			}
			for range 2 {
				said := finishStderr(t, func() { must(0, st.DropSequences()) })
				if c.says == "" && said != "" || strings.Count(said, "\n") > 1 || !strings.Contains(said, strings.Replace(c.says, "is there already", "already", 1)) {
					t.Errorf("logged %q, want one line with %q", said, c.says)
				}
			}
			if c.intent == "" { // remove takes intent.json first, and nothing where that can't go
				if err := (&sequenceIntent{dir: dir}).remove(); err == nil {
					t.Error("removed, though its intent.json can't be")
				}
			}
			if got := droppedFilesOf(t, dir); !maps.Equal(got, files) {
				t.Errorf("it is %v, want %v", slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(files)))
			}
			if err := spaceIntentLand(t, st, "dev/p.md"); err == nil {
				t.Error("a write in dev isn't held back")
			}
		})
	}
	st, _, _, _ := routedStore(t)
	droppedWrite(t, st, map[string]string{"part-1.json": move["part-1.json"]})
	if open, err := st.OpenSequences(); err != nil || len(open) != 0 {
		t.Errorf("a folder without a record is listed: %+v, %v", open, err)
	}
	if err := spaceIntentLand(t, st, "main/beside.md"); err != nil {
		t.Errorf("a write beside a folder without a record: %v", err)
	}
	if err := st.DropSequences(); err != nil || len(sequenceIntentDirs(t, st)) != 0 {
		t.Errorf("a folder without a record: %v, %v", err, sequenceIntentDirs(t, st))
	}
	if modetest.FolderModeHolds(t) { // the line is logged before the record goes: a kill between them leaves a word of it
		droppedWrite(t, st, move)
		must(0, os.Chmod(st.StatePath(sequencesFolder), 0o500))
		said := finishStderr(t, func() { must(0, st.DropSequences()) })
		must(0, os.Chmod(st.StatePath(sequencesFolder), 0o700))
		if strings.Count(said, "\n") != 2 || !strings.Contains(said, "isn't finished") || !strings.Contains(said, "is kept") {
			t.Errorf("a record that can't be moved: logged %q, want what it is, then that it is kept", said)
		}
	}
	must(0, os.RemoveAll(st.StatePath(sequencesFolder)))
	must(0, os.WriteFile(st.StatePath(sequencesFolder), nil, 0o600))
	if err := st.DropSequences(); err == nil {
		t.Error("a folder that can't be listed is read as empty")
	}
	if open, err := st.OpenSequences(); !errors.Is(err, storage.ErrSequenceUnread) {
		t.Errorf("a folder that can't be listed: %+v, %v, want unread", open, err)
	}
}
