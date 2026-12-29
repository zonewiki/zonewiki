package store

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// openMovesFiles: the names in st's folder of moves' notes; none where it
// isn't there.
func openMovesFiles(t *testing.T, st *Store) (names []string) {
	t.Helper()
	es, err := os.ReadDir(st.StatePath(movesFolder, openMovesFolder))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	for _, e := range es {
		names = append(names, e.Name())
	}
	return names
}

// openMovesTasks: a Sequence's Tasks where each id's files are named.
func openMovesTasks(files map[string][]string) func([]string) []string {
	return func(rels []string) (ids []string) {
		for _, id := range []string{"t1", "t2"} {
			if slices.ContainsFunc(files[id], func(rel string) bool { return slices.Contains(rels, rel) }) {
				ids = append(ids, id)
			}
		}
		return ids
	}
}

// A change across stores has its note on disk from before its first part, for
// its owner alone, naming the pages and tasks that go to another store, and no
// other file; none where nothing does. While it runs it isn't listed as cut
// off, and however it returns the note goes: made, refused as its first part
// lands, or stopped and told; refused by a check before, it has none. Cut off by a
// kill before any part, after the first and after the last, or by a panic, after
// which nobody is told, the note is left and listed.
func TestAMovesNoteIsThereWhileItRuns(t *testing.T) {
	t.Parallel()
	both := []storage.StoreKey{"dev", "main"}
	page := [][2]string{{"main/index.md", "dev/moved.md"}}
	lists := map[string][]string{"t1": {"main/index.md", "dev/moved.md"}, "t2": {"main/index.md"}}
	for name, c := range map[string]struct {
		kind  string
		pairs [][2]string
		tasks map[string][]string
		pages [][2]string // the note's
		moved []MovedTask
	}{
		"a page":                   {SequenceMove, append([][2]string{{"main/a.png", "dev/a.png"}}, page...), nil, page, nil},
		"tasks, one of them moved": {SequenceTasks, nil, lists, nil, []MovedTask{{"t1", both}}},
		"tasks that stay":          {SequenceTasks, nil, map[string][]string{"t1": {"main/index.md"}, "t2": {"dev/moved.md"}}, nil, nil},
		"a page within main":       {SequenceMove, [][2]string{{"main/index.md", "main/moved.md"}}, nil, nil, nil},
		"a list without a task":    {SequenceMove, [][2]string{{"main/_tasks/lists.json", "dev/_tasks/lists.json"}}, nil, nil, nil},
		"a tag":                    {SequenceTag, page, lists, nil, nil},
	} {
		noted := len(c.pages)+len(c.moved) > 0
		for _, end := range []string{"made", "refused", "refused by a check", "stopped", "panicked", "killed at the intent", "killed after part 1", "killed after part 2"} {
			t.Run(name+" "+end, func(t *testing.T) {
				t.Parallel()
				st, _, dev, _ := routedStore(t)
				during, parts, stop := []string(nil), 0, errors.New("stopped here")
				st.Steps = func(step Step, l Landing) error {
					switch step {
					case StepIntent:
						during = openMovesFiles(t, st)
						if open, unread, err := st.OpenMoves(); len(open)+len(unread) > 0 || err != nil {
							t.Errorf("running, it is listed as cut off: %+v, %v, %v", open, unread, err)
						}
						switch end {
						case "killed at the intent":
							return stop
						case "refused":
							finishFirstPut(t, dev, "dev/moved.md", "by hand\n")
						}
					case StepCommit:
						switch end {
						case "stopped":
							return stop // dev's part in place, not committed
						case "panicked":
							panic(stop)
						}
					case StepPart:
						if parts++; end == "killed after part 1" && parts == 1 || end == "killed after part 2" && parts == 2 {
							return stop
						}
					}
					return nil
				}
				l := sequenceIntentMove(t, st)
				seq := sequenceSays(c.kind)
				seq.Pairs = c.pairs
				if c.tasks != nil {
					seq.Tasks = openMovesTasks(c.tasks)
				}
				if end == "refused by a check" {
					l.Writes[1].Text, l.Writes[1].Body = nil, func(io.Writer) error { return stop }
				}
				s, err := openMovesLand(t, st, l, seq)
				if (err != nil) != (end != "made") || s.Stopped != (end == "stopped") {
					t.Fatalf("%+v, %v", s, err)
				}
				want := []string(nil)
				if noted && end != "refused by a check" {
					want = []string{s.ID + ".json"}
				}
				if end == "panicked" && noted { // it answers no id
					want = openMovesFiles(t, st)
					s.ID = strings.TrimSuffix(strings.Join(want, ""), ".json")
				}
				if !slices.Equal(during, want) {
					t.Errorf("before part 1 the notes are %v, want %v", during, want)
				}
				if !slices.Contains([]string{"panicked", "killed at the intent", "killed after part 1", "killed after part 2"}, end) {
					want = nil
				}
				if got := openMovesFiles(t, st); !slices.Equal(got, want) {
					t.Fatalf("it returned, and the notes are %v, want %v", got, want)
				}
				open, unread, err := st.OpenMoves()
				if len(open) != len(want) || len(unread) > 0 || err != nil {
					t.Fatalf("listed: %+v, %v, %v", open, unread, err)
				}
				if len(want) == 0 {
					return
				}
				if o := open[0]; o.At == "" || !reflect.DeepEqual(o, OpenMove{ID: s.ID, At: o.At, User: "alice", Kind: c.kind, Pairs: c.pages, Tasks: c.moved}) {
					t.Errorf("the note: %+v", o)
				}
				for path, mode := range map[string]os.FileMode{st.openMovePath(s.ID): 0o600, filepath.Dir(st.openMovePath(s.ID)): 0o700} {
					if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != mode {
						t.Errorf("%s: %v, %v; want %v", path, fi.Mode(), err, mode)
					}
				}
			})
		}
	}
}

// openMovesLand: LandSequence of l and seq, a panic in it as an error.
func openMovesLand(t *testing.T, st *Store, l Landing, seq Sequence) (s SequenceLanded, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panicked: %v", p)
		}
	}()
	return st.LandSequence(t.Context(), l, seq)
}

// A move whose note can't be written is refused, nothing of it written.
func TestAMoveWithoutItsNoteIsRefused(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	if err := errors.Join(os.MkdirAll(st.StatePath(movesFolder), 0o700), os.WriteFile(st.StatePath(movesFolder, openMovesFolder), nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	befores := []string{routedRepoState(t, main), routedRepoState(t, dev)}
	if s, err := st.LandSequence(t.Context(), sequenceIntentMove(t, st), sequenceIntentMoveSays()); err == nil || len(s.Parts) > 0 {
		t.Errorf("%+v, %v; want it refused", s, err)
	}
	if after := []string{routedRepoState(t, main), routedRepoState(t, dev)}; !slices.Equal(after, befores) {
		t.Errorf("written: %v, was %v", after, befores)
	}
	if open, unread, err := st.OpenMoves(); err == nil {
		t.Errorf("notes that can't be listed read as %v, %v", open, unread)
	}
}

// A start takes away the temp files of moves' files whose write was cut off, in
// both folders, and nothing else there; a folder it can't look at is logged.
func TestDropMoveTempsTakesOnlyTemps(t *testing.T) {
	st := startedStore(t, nil)
	if said := finishStderr(t, st.DropMoveTemps); said != "" {
		t.Errorf("no moves at all: %q", said)
	}
	const id = "00000000000000aa.json"
	gone := []string{placesPut(t, st, "moves/."+id+".tmp-12", "{"), placesPut(t, st, "moves/open/."+id+".tmp-12", "{")}
	stay := []string{placesPut(t, st, "moves/"+id, "{"), placesPut(t, st, "moves/open/"+id, "{"), placesPut(t, st, "moves/open/."+id+".mine", "{")}
	if said := finishStderr(t, st.DropMoveTemps); said != "" {
		t.Errorf("it says %q", said)
	}
	for _, path := range gone {
		if placesThere(path) {
			t.Errorf("%s is still there", path)
		}
	}
	for _, path := range stay {
		if !placesThere(path) {
			t.Errorf("%s is gone", path)
		}
	}
	open := st.StatePath(movesFolder, openMovesFolder)
	if err := errors.Join(os.Rename(open, open+".aside"), os.WriteFile(open, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	if said := finishStderr(t, st.DropMoveTemps); !strings.Contains(said, "whose write a kill cut off may still be in") {
		t.Errorf("not listable: it says %q", said)
	}
}

// A file that isn't the note of a move by its name is told as unread, never
// left out; a temp file of a write cut off is no note.
func TestABrokenMovesNoteIsTold(t *testing.T) {
	t.Parallel()
	st, _, _, _ := routedStore(t)
	const good, pairs = "00000000000000aa", `"pairs": [["main/a.md", "dev/a.md"]]`
	for name, text := range map[string]string{
		good + ".json":              `{"id": "` + good + `", ` + pairs + `}`,
		"00000000000000bb.json":     `{"id": "00000000000000bb", ` + pairs,
		"00000000000000cc.json":     `{"id": "` + good + `", ` + pairs + `}`,
		"00000000000000dd.json":     `{"id": "00000000000000dd"}`,
		"00000000000000ff.json":     `{"id": "00000000000000ff", "pairs": [["main/a.md", "a.md"]]}`,
		"000000000000001a.json":     `{"id": "000000000000001a", "pairs": [["dev/a.md", "dev/a.md"]]}`,
		"000000000000001b.json":     `{"id": "000000000000001b", "tasks": [{"id": "t1", "stores": ["dev", "dev"]}]}`,
		"odd.json":                  `{"id": "odd", ` + pairs + `}`,
		".00000000000000ee.json.t1": `{"id"`,
	} {
		path := st.StatePath(movesFolder, openMovesFolder, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(text), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	open, unread, err := st.OpenMoves()
	if err != nil || len(open) != 1 || open[0].ID != good || !slices.Equal(unread, []string{"000000000000001a", "000000000000001b", "00000000000000bb", "00000000000000cc", "00000000000000dd", "00000000000000ff", "odd"}) {
		t.Errorf("%+v, %q, %v", open, unread, err)
	}
}
