package store

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	set(t, &atomicfile.SyncFile, syncDurably)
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
