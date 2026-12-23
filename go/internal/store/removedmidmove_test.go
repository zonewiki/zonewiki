package store

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// A user removed between the two parts of a move out of their space (by a
// command or by hand, or under a task's move: the admin's route waits for
// the page lock): the file is in its new place, and the old copy stays
// where it was, in no space of the wiki. The next start leaves it so, kept
// for an admin, who is told of both; one after the user is added again
// takes nothing away either. No text is lost.
func TestAUserRemovedInTheMiddleOfAMoveLeavesTheOldCopy(t *testing.T) {
	st := firstWriteStore(t, true)
	const from, to, text = "~/alice/home/p.md", "dev/p.md", "# p\n"
	for _, rel := range []string{from, "dev/first.md"} { // both stores made
		if _, err := firstWriteLand(t, st, rel, text); err != nil {
			t.Fatal(err)
		}
	}
	with := st.Settings()
	users := map[string]*User{"carol": with.Users["carol"]}
	st.Steps = func(step Step, _ Landing) error {
		if step == StepPart {
			st.Steps = nil
			st.PutInEffect(with.WithUsers(users))()
		}
		return nil
	}
	s, err := st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{{Rel: from}, routedText(to, text)}}, sequenceSays(SequenceMove))
	if !pagefiles.WrittenAnyway(err) || !slices.Equal(s.Pending, []storage.StoreKey{"~/alice/home"}) {
		t.Fatalf("%+v, %v: want the old copy's part pending", s, err)
	}
	holds := func(rel string) bool {
		got, err := os.ReadFile(filepath.Join(st.Cfg.Data, filepath.FromSlash(rel)))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Error(err)
		}
		return string(got) == text
	}
	if !holds(to) {
		t.Error("the page isn't in its new place")
	}
	for _, start := range []string{"without alice", "with alice again"} {
		log := finishStderr(t, func() { finishStart(t, st) })
		if open, err := st.OpenSequences(); err != nil || len(open) != 1 || !strings.Contains(log, "kept for an admin") {
			t.Errorf("a start %s: %d open, %v, says %q; want the move's, kept for an admin", start, len(open), err, log)
		}
		if !holds(from) || !holds(to) {
			t.Errorf("a start %s: old copy %v, new %v; want both", start, holds(from), holds(to))
		}
		st.PutInEffect(with)()
	}
}
