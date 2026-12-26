package store

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// Whatever ZONE_SYNC says, an upload's bytes are on disk before the part
// after them lands (their part's last write a barrier), so a crash of the
// host never leaves the old copy gone and the new one not written; and a
// round that ends at a barrier ends at one in each store it writes, not
// only in the store its last write lies in.
func TestSequencePartsEndAtABarrier(t *testing.T) {
	t.Parallel()
	old := routedText("main/_uploads/old.png", "png")
	for name, c := range map[string]struct {
		writes []storage.Write
		want   []bool // by part: its last write is a barrier
	}{
		"bytes in the first round": {[]storage.Write{sequenceUpload("dev/_uploads/new.png"), {Rel: old.Rel}}, []bool{true, false}},
		"bytes after a text of theirs in another store": {[]storage.Write{
			routedText("main/a.md", "a\n"), routedText("dev/a.md", "a\n"), sequenceUpload("dev/_uploads/new.png")}, []bool{true, false}},
		"bytes of a later round, before its barrier": {[]storage.Write{
			sequenceBarrier(routedText("main/a.md", "a\n")), routedText("dev/a.md", "a\n"), sequenceUpload("dev/_uploads/new.png"),
			sequenceBarrier(routedText("dev/b.md", "b\n")), {Rel: old.Rel}}, []bool{true, true, true, false}},
		"bytes of a later round, at its barrier": {[]storage.Write{
			sequenceBarrier(routedText("main/a.md", "a\n")), routedText("dev/a.md", "a\n"),
			sequenceBarrier(sequenceUpload("dev/_uploads/new.png")), {Rel: old.Rel}}, []bool{true, true, true, false}},
		"a round of two stores": {[]storage.Write{
			routedText("dev/a.md", "a\n"), sequenceBarrier(routedText("main/a.md", "a\n")), {Rel: old.Rel}}, []bool{true, true, false}},
	} {
		t.Run(name, func(t *testing.T) {
			st, _, _, _ := routedStore(t)
			if _, err := st.LandWrites(t.Context(), Landing{Message: "Add old", Writes: []storage.Write{old}}); err != nil {
				t.Fatal(err)
			}
			var got []bool
			st.Steps = func(step Step, l Landing) error {
				if step == StepPart {
					got = append(got, l.Writes[len(l.Writes)-1].Durable)
				}
				return nil
			}
			if _, err := st.LandSequence(t.Context(), Landing{User: "alice", Writes: c.writes}, sequenceSays(SequenceTasks)); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("the parts end at a barrier: %v, want %v", got, c.want)
			}
		})
	}
}

// A sequence has the saved note of each store it writes to on disk, once,
// before it writes anything; where one can't be, it is refused, nothing
// written. A landing in one store syncs its note no more than any save, and
// with ZONE_SYNC off none is.
func TestSequenceSyncsItsStoresNotesFirst(t *testing.T) {
	m := newMendStart(t)
	broken := errors.New("the disk refuses")
	var fails error
	var early, all []string
	syncDurably := func(f *os.File) error {
		key, note := strings.CutSuffix(f.Name(), "/.git/zonewiki-saved")
		if !note {
			return nil
		}
		all = append(all, filepath.Base(key))
		_, err := os.Lstat(m.StatePath(sequencesFolder))
		if errors.Is(err, os.ErrNotExist) {
			early = append(early, filepath.Base(key))
		}
		if fails != nil && strings.HasSuffix(key, "plans") {
			return fails
		}
		return nil
	}
	setAlone(t, &atomicfile.SyncFile, syncDurably)
	move := func(from, to string) error {
		_, err := m.LandSequence(t.Context(), Landing{User: "alice", Message: "Move", Writes: []storage.Write{{Rel: from}, routedText(to, "# 1\n")},
			Expect: []storage.Expect{{Rel: from, At: sequenceIntentStamp(t, m.Store, from)}, {Rel: to}}}, sequenceSays(SequenceMove))
		return err
	}
	at := m.head("dev")
	fails = broken
	if err := move("plans/p.md", "dev/moved.md"); !errors.Is(err, broken) || pagefiles.WrittenAnyway(err) || len(sequenceIntentDirs(t, m.Store)) != 0 {
		t.Errorf("a note not synced: %v, open %q", err, sequenceIntentDirs(t, m.Store))
	}
	if old, moved, _ := m.commitSavedPlaces("dev"); old != "# 1\n" || moved != "" || m.head("dev") != at {
		t.Errorf("a note not synced: the old place has %q, the new one %q, dev at %s", old, moved, m.head("dev"))
	}
	fails, early, all = nil, nil, nil
	if err := move("plans/p.md", "dev/moved.md"); err != nil {
		t.Fatal(err)
	}
	slices.Sort(early)
	if !slices.Equal(early, []string{"dev", "plans"}) || len(all) != 4 { // each store's part syncs its own once more
		t.Errorf("synced %q before the intent, %q in all", early, all)
	}
	all = nil
	if err := move("dev/moved.md", "dev/again.md"); err != nil || !slices.Equal(all, []string{"dev"}) {
		t.Errorf("a move in one store: %v, synced %q", err, all)
	}
	m.Cfg.Sync, all = false, nil
	if err := move("dev/again.md", "plans/p.md"); err != nil || len(all) != 0 {
		t.Errorf("with ZONE_SYNC off: %v, synced %q", err, all)
	}
}

// foundSync: a wiki whose plans/deep/c.md a person replaced as editors do (a
// new file renamed over it), and its move to dev/made, which writes dev/p.md over
// too, to a folder with no such page. At each sync before the record is there, synced is asked with the rel.
func foundSync(t *testing.T, synced func(m *mendStart, rel string) error) (*mendStart, func() (SequenceLanded, error)) {
	t.Helper()
	m := newMendStart(t)
	if _, err := madeLand(t, m.Store, "plans/deep/c.md", "# Old\n"); err != nil {
		t.Fatal(err)
	}
	old, hand := filepath.Join(m.Cfg.Data, "plans/deep/c.md"), filepath.Join(m.Cfg.Data, "plans/deep/.c.md.hand")
	if err := errors.Join(os.Mkdir(filepath.Join(m.Cfg.Data, "dev/made"), 0o700), os.WriteFile(hand, []byte("# By hand\n"), 0o600), os.Rename(hand, old)); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	setAlone(t, &atomicfile.SyncFile, func(f *os.File) error {
		rel, err := filepath.Rel(m.Cfg.Data, f.Name())
		if _, open := os.Lstat(m.StatePath(sequencesFolder)); err != nil || open == nil {
			return err
		}
		mu.Lock()
		defer mu.Unlock()
		return synced(m, filepath.ToSlash(rel))
	})
	return m, func() (SequenceLanded, error) {
		return m.LandSequence(t.Context(), Landing{User: "alice", Message: "Move",
			Writes: []storage.Write{routedText("dev/made/c.md", "# By hand\n"), routedText("dev/p.md", "# Linked\n"), {Rel: "plans/deep/c.md"}},
			Expect: []storage.Expect{{Rel: "dev/made/c.md"}, {Rel: "dev/p.md", At: sequenceIntentStamp(t, m.Store, "dev/p.md")},
				{Rel: "plans/deep/c.md", At: sequenceIntentStamp(t, m.Store, "plans/deep/c.md")}}}, sequenceSays(SequenceMove))
	}
}

// Before a sequence's record is written, the files it says it found are on
// disk as they are then, and the folders that name them, each once: a power
// cut brings back no text older than the record's, and no page deleted by hand. With ZONE_SYNC off none is.
func TestSequenceSyncsTheFilesItFoundFirst(t *testing.T) {
	for _, on := range []bool{true, false} {
		var early []string
		m, move := foundSync(t, func(_ *mendStart, rel string) error {
			if !strings.Contains(rel, ".git") {
				early = append(early, rel)
			}
			return nil
		})
		m.Cfg.Sync = on
		if _, err := move(); err != nil {
			t.Fatal(err)
		}
		want := []string{".", "dev", "dev/made", "dev/p.md", "plans", "plans/deep", "plans/deep/c.md"}
		if !on {
			want = nil
		}
		slices.Sort(early)
		if !slices.Equal(early, want) {
			t.Errorf("ZONE_SYNC %v: synced before the record %q, want %q", on, early, want)
		}
	}
}

// Where a file it found or its folder can't be synced, a sequence is refused,
// nothing written; one gone since it was read refuses nothing: the new page is
// made and the removal left, as for any old copy changed meanwhile.
func TestSequenceWhoseFoundFilesCantBeSynced(t *testing.T) {
	broken := errors.New("the disk refuses")
	for _, bad := range []string{"plans/deep/c.md", "plans/deep"} {
		m, move := foundSync(t, func(_ *mendStart, rel string) error {
			if rel == bad {
				return broken
			}
			return nil
		})
		at := m.head("dev")
		if _, err := move(); !errors.Is(err, broken) || pagefiles.WrittenAnyway(err) || len(sequenceIntentDirs(t, m.Store)) != 0 {
			t.Errorf("%s not synced: %v, open %q", bad, err, sequenceIntentDirs(t, m.Store))
		}
		if _, err := os.Lstat(filepath.Join(m.Cfg.Data, "dev/made/c.md")); !errors.Is(err, os.ErrNotExist) || m.head("dev") != at {
			t.Errorf("%s not synced: the new page is there (%v), dev at %s", bad, err, m.head("dev"))
		}
	}
	m, move := foundSync(t, func(m *mendStart, rel string) error {
		if strings.HasSuffix(rel, "/.git/zonewiki-saved") { // after the reads, before the files' syncs
			_ = os.Remove(filepath.Join(m.Cfg.Data, "plans/deep/c.md"))
		}
		return nil
	})
	s, err := move()
	if !pagefiles.WrittenAnyway(err) || !slices.Equal(s.Left, []storage.StoreKey{"plans"}) {
		t.Errorf("gone since it was read: %v, left %q", err, s.Left)
	}
	if b, err := os.ReadFile(filepath.Join(m.Cfg.Data, "dev/made/c.md")); err != nil || string(b) != "# By hand\n" {
		t.Errorf("gone since it was read: the new page has %q (%v)", b, err)
	}
}
