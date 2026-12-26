package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/storage"
)

// The ids of the entries sequenceReadersStore and the cases of
// TestSequenceReaders write: bad is the case's own, met first by each
// reader.
const (
	sequenceReadersBad   = "bbbbbbbbbbbbbbbb"
	sequenceReadersSpace = "cccccccccccccccc"
	sequenceReadersLoss  = "dddddddddddddddd"
)

// sequenceReadersStore: a store with two open records that can be read,
// dev's deletion for good and a sequence whose loss in main is left.
func sequenceReadersStore(t *testing.T) *Store {
	t.Helper()
	st, _, _, _ := routedStore(t)
	made := spaceIntentOfDev(t, st).ID
	text, err := os.ReadFile(st.StatePath(sequencesFolder, made, "intent.json"))
	if err != nil {
		t.Fatal(err)
	}
	spaceIntentFileAt(t, st, sequenceReadersSpace, strings.ReplaceAll(string(text), made, sequenceReadersSpace))
	if err := os.RemoveAll(st.StatePath(sequencesFolder, made)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.LandWrites(t.Context(), Landing{Message: "Add a", AsksNoRoom: true, Writes: []storage.Write{routedText("main/a.md", "a\n")}}); err != nil && !errors.Is(err, storage.ErrSpaceErasing) {
		t.Fatal(err)
	}
	dir := openSequenceWrite(t, st, sequenceReadersLoss, [2]string{partLanded, partLeft})
	loss := `{"store": "main", "user": "bob", "email": "", "message": "Tag", "quiet": false, "writes": [{"rel": "main/a.md", "text": null, "durable": false, "mayFail": false}], "expect": [], "also": null}`
	if err := os.WriteFile(filepath.Join(dir, "part-2.json"), []byte(loss), 0o600); err != nil {
		t.Fatal(err)
	}
	return st
}

// sequenceReadersAnswers: what each of the six readers of .zone/sequences
// answers and logs, a line each, its folder's path written TOP, an error
// that is storage.ErrSequenceUnread marked "unread"; last, as it alone
// writes, the start's, with the entries it leaves.
func sequenceReadersAnswers(t *testing.T, st *Store) string {
	t.Helper()
	top := st.StatePath(sequencesFolder)
	var out strings.Builder
	ask := func(name string, read func() (found []string, err error)) {
		st.straysForgotten()
		var found []string
		var err error
		log := finishStderr(t, func() { found, err = read() })
		fmt.Fprintf(&out, "%s: [%s]", name, strings.Join(found, ", "))
		if errors.Is(err, storage.ErrSequenceUnread) {
			out.WriteString(" unread")
		}
		if err != nil {
			fmt.Fprintf(&out, " error: %v", err)
		}
		out.WriteString("\n")
		for line := range strings.Lines(log) {
			out.WriteString("  log: " + line)
		}
	}
	listed := func(open []OpenSequence, err error) (found []string, _ error) {
		for _, o := range open {
			s := fmt.Sprintf("%.4s", o.ID)
			for _, p := range o.Parts {
				s += " " + p.Store + " " + p.State
			}
			if o.Erase != "" {
				s += " erases " + o.Erase
			}
			if o.Unreadable {
				s += " unreadable"
			}
			if o.Lost {
				s += " lost"
			}
			found = append(found, s)
		}
		return found, err
	}
	ask("OpenSequences", func() ([]string, error) { return listed(st.OpenSequences()) })
	ask("LostErasures", func() ([]string, error) { return listed(st.LostErasures()) })
	ask("openLosses", func() (found []string, _ error) {
		losses, err := st.openLosses()
		for _, o := range losses {
			found = append(found, fmt.Sprintf("%.4s %s left %v %v", o.id, o.key, o.left, o.rels))
		}
		return found, err
	})
	ask("openSpaceIntents", func() (found []string, _ error) {
		open, err := st.openSpaceIntents()
		for _, f := range open {
			found = append(found, fmt.Sprintf("%.4s %s", f.ID, f.Key))
		}
		return found, err
	})
	ask("SequencesNaming main", func() ([]string, error) { return nil, st.SequencesNaming("main") })
	ask("SequencesNaming plans", func() ([]string, error) { return nil, st.SequencesNaming("plans") })
	ask("FinishSequences", func() (left []string, _ error) {
		err := st.FinishSequences(t.Context())
		es, _ := os.ReadDir(top)
		for _, e := range es {
			left = append(left, fmt.Sprintf("%.4s", e.Name()))
		}
		return left, err
	})
	return strings.ReplaceAll(out.String(), top, "TOP")
}

// Each of the six readers of .zone/sequences beside an entry, or with a
// folder, that can't be read: what it answers and logs, word for word.
// An error is never read as "nothing open": a page would land twice, or
// a moved task be shown to who shouldn't see it. The entries beside it
// are two that can be read (sequenceReadersStore).
func TestSequenceReaders(t *testing.T) {
	write := func(t *testing.T, path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	record := func(t *testing.T, st *Store) string {
		t.Helper()
		return openSequenceWrite(t, st, sequenceReadersBad, [2]string{partLanded, partPending})
	}
	aside := func(t *testing.T, path string) string {
		t.Helper()
		to := filepath.Join(t.TempDir(), "aside")
		if err := os.Rename(path, to); err != nil {
			t.Fatal(err)
		}
		return to
	}
	for _, c := range []struct {
		name string
		make func(t *testing.T, st *Store, top string)
		want string
	}{
		{"none unread", func(*testing.T, *Store, string) {}, `
OpenSequences: [cccc erases dev, dddd dev landed main left]
LostErasures: []
openLosses: [dddd main left true [main/a.md]]
openSpaceIntents: [cccc dev]
SequencesNaming main: [] error: the store "main", in the open sequence dddddddddddddddd: a store it takes files from has a part of an earlier change to land at the next start: refused
SequencesNaming plans: []
FinishSequences: [cccc, dddd]
  log: Zonewiki: A sequence dddddddddddddddd has its part in the store "main" left (no reason noted: a file not as recorded or a write that failed, never tried again), kept for an admin (check both stores before taking anything away): main/a.md
`},
		{"no folder", func(t *testing.T, _ *Store, top string) { aside(t, top) }, `
OpenSequences: []
LostErasures: []
openLosses: []
openSpaceIntents: []
SequencesNaming main: []
SequencesNaming plans: []
FinishSequences: []
`},
		{"broken JSON", func(t *testing.T, st *Store, _ string) {
			spaceIntentFileAt(t, st, sequenceReadersBad, "{")
		}, `
OpenSequences: [bbbb unreadable, cccc erases dev, dddd dev landed main left]
LostErasures: []
openLosses: [] unread error: the open sequence bbbbbbbbbbbbbbbb can't be read: unexpected EOF: the changes still to land at the next start can't be read, refused, nothing written
openSpaceIntents: [cccc dev] unread error: the open sequence bbbbbbbbbbbbbbbb can't be read: unexpected EOF: the changes still to land at the next start can't be read, refused, nothing written
SequencesNaming main: [] unread error: the open sequence bbbbbbbbbbbbbbbb can't be read: unexpected EOF: the changes still to land at the next start can't be read, refused
SequencesNaming plans: [] unread error: the open sequence bbbbbbbbbbbbbbbb can't be read: unexpected EOF: the changes still to land at the next start can't be read, refused
FinishSequences: [bbbb, cccc, dddd]
  log: Zonewiki: A sequence bbbbbbbbbbbbbbbb isn't finished and removed: unexpected EOF
  log: Zonewiki: A sequence dddddddddddddddd has its part in the store "main" left (no reason noted: a file not as recorded or a write that failed, never tried again), kept for an admin (check both stores before taking anything away): main/a.md
`},
		{"a move's record of a later format", func(t *testing.T, st *Store, _ string) {
			spaceIntentFileAt(t, st, sequenceReadersBad, `{"format": 9, "kind": "tag", "at": "2099-01-01T00:00:00Z"}`)
		}, `
OpenSequences: [bbbb unreadable, cccc erases dev, dddd dev landed main left]
LostErasures: []
openLosses: [] unread error: the open sequence bbbbbbbbbbbbbbbb can't be read: an intent of the format 9 with 0 parts, not known: the changes still to land at the next start can't be read, refused, nothing written
openSpaceIntents: [cccc dev]
SequencesNaming main: [] unread error: the open sequence bbbbbbbbbbbbbbbb can't be read: an intent of the format 9 with 0 parts, not known: the changes still to land at the next start can't be read, refused
SequencesNaming plans: [] unread error: the open sequence bbbbbbbbbbbbbbbb can't be read: an intent of the format 9 with 0 parts, not known: the changes still to land at the next start can't be read, refused
FinishSequences: [bbbb, cccc, dddd]
  log: Zonewiki: A sequence bbbbbbbbbbbbbbbb isn't finished and removed: an intent of the format 9 with 0 parts, not known
  log: Zonewiki: A sequence dddddddddddddddd has its part in the store "main" left (no reason noted: a file not as recorded or a write that failed, never tried again), kept for an admin (check both stores before taking anything away): main/a.md
`},
		{"broken JSON, landing now", func(t *testing.T, st *Store, _ string) {
			spaceIntentFileAt(t, st, sequenceReadersBad, "{")
			st.sequenceLanding(sequenceReadersBad, true)
		}, `
OpenSequences: [cccc erases dev, dddd dev landed main left]
LostErasures: []
openLosses: [] unread error: the open sequence bbbbbbbbbbbbbbbb can't be read: unexpected EOF: the changes still to land at the next start can't be read, refused, nothing written
openSpaceIntents: [cccc dev] unread error: the open sequence bbbbbbbbbbbbbbbb can't be read: unexpected EOF: the changes still to land at the next start can't be read, refused, nothing written
SequencesNaming main: [] unread error: the open sequence bbbbbbbbbbbbbbbb can't be read: unexpected EOF: the changes still to land at the next start can't be read, refused
SequencesNaming plans: [] unread error: the open sequence bbbbbbbbbbbbbbbb can't be read: unexpected EOF: the changes still to land at the next start can't be read, refused
FinishSequences: [bbbb, cccc, dddd]
  log: Zonewiki: A sequence bbbbbbbbbbbbbbbb isn't finished and removed: unexpected EOF
  log: Zonewiki: A sequence dddddddddddddddd has its part in the store "main" left (no reason noted: a file not as recorded or a write that failed, never tried again), kept for an admin (check both stores before taking anything away): main/a.md
`},
		{"no part file", func(t *testing.T, st *Store, _ string) {
			aside(t, filepath.Join(record(t, st), "part-2.json"))
		}, `
OpenSequences: [bbbb unreadable, cccc erases dev, dddd dev landed main left]
LostErasures: []
openLosses: [] unread error: the open sequence bbbbbbbbbbbbbbbb can't be read: its part 2: open TOP/bbbbbbbbbbbbbbbb/part-2.json: no such file or directory: the changes still to land at the next start can't be read, refused, nothing written
openSpaceIntents: [cccc dev]
SequencesNaming main: [] unread error: the open sequence bbbbbbbbbbbbbbbb can't be read: its part 2: open TOP/bbbbbbbbbbbbbbbb/part-2.json: no such file or directory: the changes still to land at the next start can't be read, refused
SequencesNaming plans: [] unread error: the open sequence bbbbbbbbbbbbbbbb can't be read: its part 2: open TOP/bbbbbbbbbbbbbbbb/part-2.json: no such file or directory: the changes still to land at the next start can't be read, refused
FinishSequences: [bbbb, cccc, dddd]
  log: Zonewiki: A sequence bbbbbbbbbbbbbbbb isn't finished and removed: its part 2: open TOP/bbbbbbbbbbbbbbbb/part-2.json: no such file or directory
  log: Zonewiki: A sequence dddddddddddddddd has its part in the store "main" left (no reason noted: a file not as recorded or a write that failed, never tried again), kept for an admin (check both stores before taking anything away): main/a.md
`},
		{"no right to read the record", func(t *testing.T, st *Store, _ string) {
			modetest.Unreadable(t, filepath.Join(record(t, st), "intent.json"))
		}, `
OpenSequences: [bbbb unreadable, cccc erases dev, dddd dev landed main left]
LostErasures: []
openLosses: [] unread error: the open sequence bbbbbbbbbbbbbbbb can't be read: open TOP/bbbbbbbbbbbbbbbb/intent.json: permission denied: the changes still to land at the next start can't be read, refused, nothing written
openSpaceIntents: [cccc dev] unread error: the open sequence bbbbbbbbbbbbbbbb can't be read: open TOP/bbbbbbbbbbbbbbbb/intent.json: permission denied: the changes still to land at the next start can't be read, refused, nothing written
SequencesNaming main: [] unread error: the open sequence bbbbbbbbbbbbbbbb can't be read: open TOP/bbbbbbbbbbbbbbbb/intent.json: permission denied: the changes still to land at the next start can't be read, refused
SequencesNaming plans: [] unread error: the open sequence bbbbbbbbbbbbbbbb can't be read: open TOP/bbbbbbbbbbbbbbbb/intent.json: permission denied: the changes still to land at the next start can't be read, refused
FinishSequences: [bbbb, cccc, dddd]
  log: Zonewiki: A sequence bbbbbbbbbbbbbbbb isn't finished and removed: open TOP/bbbbbbbbbbbbbbbb/intent.json: permission denied
  log: Zonewiki: A sequence dddddddddddddddd has its part in the store "main" left (no reason noted: a file not as recorded or a write that failed, never tried again), kept for an admin (check both stores before taking anything away): main/a.md
`},
		{"no right to read its folder", func(t *testing.T, st *Store, _ string) {
			modetest.Unreadable(t, record(t, st))
		}, `
OpenSequences: [bbbb unreadable, cccc erases dev, dddd dev landed main left]
LostErasures: []
openLosses: [] unread error: the open sequence bbbbbbbbbbbbbbbb can't be read: open TOP/bbbbbbbbbbbbbbbb/intent.json: permission denied: the changes still to land at the next start can't be read, refused, nothing written
openSpaceIntents: [cccc dev] unread error: the open sequence bbbbbbbbbbbbbbbb can't be read: open TOP/bbbbbbbbbbbbbbbb/intent.json: permission denied: the changes still to land at the next start can't be read, refused, nothing written
SequencesNaming main: [] unread error: the open sequence bbbbbbbbbbbbbbbb can't be read: open TOP/bbbbbbbbbbbbbbbb/intent.json: permission denied: the changes still to land at the next start can't be read, refused
SequencesNaming plans: [] unread error: the open sequence bbbbbbbbbbbbbbbb can't be read: open TOP/bbbbbbbbbbbbbbbb/intent.json: permission denied: the changes still to land at the next start can't be read, refused
FinishSequences: [bbbb, cccc, dddd]
  log: Zonewiki: A sequence bbbbbbbbbbbbbbbb isn't finished and removed: open TOP/bbbbbbbbbbbbbbbb/intent.json: permission denied
  log: Zonewiki: A sequence dddddddddddddddd has its part in the store "main" left (no reason noted: a file not as recorded or a write that failed, never tried again), kept for an admin (check both stores before taking anything away): main/a.md
`},
		{"no intent.json", func(t *testing.T, st *Store, _ string) {
			aside(t, filepath.Join(record(t, st), "intent.json"))
		}, `
OpenSequences: [cccc erases dev, dddd dev landed main left]
LostErasures: []
openLosses: [dddd main left true [main/a.md]]
openSpaceIntents: [cccc dev]
SequencesNaming main: [] error: the store "main", in the open sequence dddddddddddddddd: a store it takes files from has a part of an earlier change to land at the next start: refused
SequencesNaming plans: []
FinishSequences: [cccc, dddd]
  log: Zonewiki: A sequence dddddddddddddddd has its part in the store "main" left (no reason noted: a file not as recorded or a write that failed, never tried again), kept for an admin (check both stores before taking anything away): main/a.md
`},
		{"no intent.json, a deleted space's folder in it", func(t *testing.T, st *Store, _ string) {
			dir := record(t, st)
			aside(t, filepath.Join(dir, "intent.json"))
			if err := os.Mkdir(filepath.Join(dir, erasedSpaceDir), 0o700); err != nil {
				t.Fatal(err)
			}
		}, `
OpenSequences: [cccc erases dev, dddd dev landed main left]
LostErasures: [bbbb lost]
openLosses: [dddd main left true [main/a.md]]
openSpaceIntents: [cccc dev]
SequencesNaming main: [] error: the store "main", in the open sequence dddddddddddddddd: a store it takes files from has a part of an earlier change to land at the next start: refused
SequencesNaming plans: []
FinishSequences: [bbbb, cccc, dddd]
  log: Zonewiki: A sequence bbbbbbbbbbbbbbbb isn't finished and removed: a space's folder is still in TOP/bbbbbbbbbbbbbbbb: kept
  log: Zonewiki: A sequence dddddddddddddddd has its part in the store "main" left (no reason noted: a file not as recorded or a write that failed, never tried again), kept for an admin (check both stores before taking anything away): main/a.md
`},
		{"a stray file", func(t *testing.T, _ *Store, top string) {
			write(t, filepath.Join(top, "a.txt"), "x")
		}, `
OpenSequences: [cccc erases dev, dddd dev landed main left]
  log: Zonewiki: the sequences' folder TOP: a.txt is no folder, so no sequence: skipped
LostErasures: []
  log: Zonewiki: the sequences' folder TOP: a.txt is no folder, so no sequence: skipped
openLosses: [dddd main left true [main/a.md]]
  log: Zonewiki: the sequences' folder TOP: a.txt is no folder, so no sequence: skipped
openSpaceIntents: [cccc dev]
  log: Zonewiki: the sequences' folder TOP: a.txt is no folder, so no sequence: skipped
SequencesNaming main: [] error: the store "main", in the open sequence dddddddddddddddd: a store it takes files from has a part of an earlier change to land at the next start: refused
  log: Zonewiki: the sequences' folder TOP: a.txt is no folder, so no sequence: skipped
SequencesNaming plans: []
  log: Zonewiki: the sequences' folder TOP: a.txt is no folder, so no sequence: skipped
FinishSequences: [a.tx, cccc, dddd]
  log: Zonewiki: the sequences' folder TOP: a.txt is no folder, so no sequence: skipped
  log: Zonewiki: A sequence dddddddddddddddd has its part in the store "main" left (no reason noted: a file not as recorded or a write that failed, never tried again), kept for an admin (check both stores before taking anything away): main/a.md
`},
		{"a link to a record's folder", func(t *testing.T, st *Store, top string) {
			if err := os.Symlink(aside(t, record(t, st)), filepath.Join(top, sequenceReadersBad)); err != nil {
				t.Fatal(err)
			}
		}, `
OpenSequences: [bbbb dev landed main pending, cccc erases dev, dddd dev landed main left]
LostErasures: []
openLosses: [dddd main left true [main/a.md]]
openSpaceIntents: [cccc dev]
SequencesNaming main: [] error: the store "main", in the open sequence bbbbbbbbbbbbbbbb: a store it takes files from has a part of an earlier change to land at the next start: refused
SequencesNaming plans: []
FinishSequences: [cccc, dddd]
  log: Zonewiki: A sequence dddddddddddddddd has its part in the store "main" left (no reason noted: a file not as recorded or a write that failed, never tried again), kept for an admin (check both stores before taking anything away): main/a.md
`},
		{"a link that leads nowhere", func(t *testing.T, _ *Store, top string) {
			if err := os.Symlink("nowhere", filepath.Join(top, sequenceReadersBad)); err != nil {
				t.Fatal(err)
			}
		}, `
OpenSequences: [cccc erases dev, dddd dev landed main left]
  log: Zonewiki: the sequences' folder TOP: bbbbbbbbbbbbbbbb is no folder, so no sequence: skipped
LostErasures: []
  log: Zonewiki: the sequences' folder TOP: bbbbbbbbbbbbbbbb is no folder, so no sequence: skipped
openLosses: [dddd main left true [main/a.md]]
  log: Zonewiki: the sequences' folder TOP: bbbbbbbbbbbbbbbb is no folder, so no sequence: skipped
openSpaceIntents: [cccc dev]
  log: Zonewiki: the sequences' folder TOP: bbbbbbbbbbbbbbbb is no folder, so no sequence: skipped
SequencesNaming main: [] error: the store "main", in the open sequence dddddddddddddddd: a store it takes files from has a part of an earlier change to land at the next start: refused
  log: Zonewiki: the sequences' folder TOP: bbbbbbbbbbbbbbbb is no folder, so no sequence: skipped
SequencesNaming plans: []
  log: Zonewiki: the sequences' folder TOP: bbbbbbbbbbbbbbbb is no folder, so no sequence: skipped
FinishSequences: [bbbb, cccc, dddd]
  log: Zonewiki: the sequences' folder TOP: bbbbbbbbbbbbbbbb is no folder, so no sequence: skipped
  log: Zonewiki: A sequence dddddddddddddddd has its part in the store "main" left (no reason noted: a file not as recorded or a write that failed, never tried again), kept for an admin (check both stores before taking anything away): main/a.md
`},
		{"no right to list the folder", func(t *testing.T, _ *Store, top string) {
			modetest.Unreadable(t, top)
		}, `
OpenSequences: [] unread error: the open sequences in TOP can't be listed: open TOP: permission denied: the changes still to land at the next start can't be read
LostErasures: [] error: open TOP: permission denied
openLosses: [] unread error: the open sequences in TOP can't be listed: open TOP: permission denied: the changes still to land at the next start can't be read, refused, nothing written
openSpaceIntents: [] unread error: the open sequences in TOP can't be listed: open TOP: permission denied: the changes still to land at the next start can't be read, refused, nothing written
SequencesNaming main: [] unread error: the open sequences in TOP can't be listed: open TOP: permission denied: the changes still to land at the next start can't be read, refused
SequencesNaming plans: [] unread error: the open sequences in TOP can't be listed: open TOP: permission denied: the changes still to land at the next start can't be read, refused
FinishSequences: [] error: the open sequences in TOP can't be listed, so none is finished: open TOP: permission denied
`},
		{"a file in the folder's place", func(t *testing.T, _ *Store, top string) {
			aside(t, top)
			write(t, top, "x")
		}, `
OpenSequences: [] unread error: the open sequences in TOP can't be listed: open TOP: not a directory: the changes still to land at the next start can't be read
LostErasures: [] error: open TOP: not a directory
openLosses: [] unread error: the open sequences in TOP can't be listed: open TOP: not a directory: the changes still to land at the next start can't be read, refused, nothing written
openSpaceIntents: [] unread error: the open sequences in TOP can't be listed: open TOP: not a directory: the changes still to land at the next start can't be read, refused, nothing written
SequencesNaming main: [] unread error: the open sequences in TOP can't be listed: open TOP: not a directory: the changes still to land at the next start can't be read, refused
SequencesNaming plans: [] unread error: the open sequences in TOP can't be listed: open TOP: not a directory: the changes still to land at the next start can't be read, refused
FinishSequences: [] error: the open sequences in TOP can't be listed, so none is finished: open TOP: not a directory
`},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := sequenceReadersStore(t)
			c.make(t, st, st.StatePath(sequencesFolder))
			if got := sequenceReadersAnswers(t, st); got != strings.TrimPrefix(c.want, "\n") {
				t.Errorf("got:\n%s\nwant:%s", got, c.want)
			}
		})
	}
}

// A record behind a link in .zone/sequences is finished as any other, and
// the start takes the link away only where nothing of the record is left
// to land, never the folder it leads to; one with a part left keeps both,
// as it is.
func TestSequenceReadersFinishBehindALink(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		states [2]string
		intent bool // the folder has its intent.json
		kept   bool // the link and the intent are there after the start
	}{
		{"a part to land", [2]string{partLanded, partPending}, true, false},
		{"a part left", [2]string{partLeft, partPending}, true, true},
		{"no intent.json", [2]string{partPending, partPending}, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			st, main, _, _ := routedStore(t)
			link := openSequenceWrite(t, st, sequenceReadersBad, c.states)
			to := filepath.Join(t.TempDir(), "aside")
			if err := errors.Join(os.Rename(link, to), os.Symlink(to, link)); err != nil {
				t.Fatal(err)
			}
			if !c.intent {
				if err := os.Remove(filepath.Join(to, "intent.json")); err != nil {
					t.Fatal(err)
				}
			}
			if err := st.FinishSequences(t.Context()); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(link); (err == nil) != c.kept {
				t.Errorf("the link after the start: %v, want it kept: %v", err, c.kept)
			}
			if _, err := os.Stat(filepath.Join(to, "intent.json")); (err == nil) != c.kept {
				t.Errorf("the intent after the start: %v, want it kept: %v", err, c.kept)
			}
			for name := range openSequencesStuckParts {
				if _, err := os.Stat(filepath.Join(to, name)); err != nil {
					t.Errorf("a part file behind the link: %v", err)
				}
			}
			_, err := os.Stat(filepath.Join(main.dir(), "b.md"))
			if landed := err == nil; landed != (c.states[0] == partLanded) {
				t.Errorf("main/b.md after the start: %v", err)
			}
		})
	}
}
