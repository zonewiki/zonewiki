package store

import (
	"os"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// commitSavedBranchOld: the store's branch back at base, its index and all
// objects as they are: the cut took the branch's file alone.
func (m *mendStart) commitSavedBranchOld(key, base string) {
	m.t.Helper()
	firstWriteGit(m.t, m.Store, key, "update-ref", "HEAD", base)
}

// A lost deletion, by itself or of a page or a list moved to another space,
// is committed where the cut left the branch old and the index new.
func TestCommitSavedCommitsALostDeletion(t *testing.T) {
	list := "plans/lists.md" // to the store a list's file is any other
	for name, c := range map[string]struct {
		do    func(m *mendStart)
		entry string
	}{
		"a page deleted": {func(m *mendStart) { m.commitSavedLand(storage.Write{Rel: "plans/p.md"}) }, " D p.md"},
		"a page moved":   {func(m *mendStart) { m.commitSavedMove("dev", nil) }, " D p.md"},
		"a list moved": {func(m *mendStart) {
			l := Landing{User: "alice", Writes: []storage.Write{{Rel: list}, routedText("dev/lists.md", "[]\n")},
				Expect: []storage.Expect{{Rel: list, At: sequenceIntentStamp(m.t, m.Store, list)}, {Rel: "dev/lists.md"}}}
			if _, err := m.LandSequence(m.t.Context(), l, sequenceSays(SequenceTasks)); err != nil {
				m.t.Fatal(err)
			}
		}, " D lists.md"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMendStart(t)
			m.commitSavedLand(routedText(list, "[]\n"))
			_ = m.commitSavedStart()
			base := m.head("plans")
			c.do(m)
			m.commitSavedBranchOld("plans", base)
			_ = os.Remove(m.StatePath(bootedName))
			log := m.commitSavedStart()
			if entry, status := m.commitSavedEntries("plans", base); entry != commitSavedSays+c.entry || status != "" {
				t.Errorf("%q, left %q, log %s", entry, status, log)
			}
			if m.whole() != "[dev plans]" || m.commitSavedNoted("plans") {
				t.Errorf("the mark names %s, the note there %v", m.whole(), m.commitSavedNoted("plans"))
			}
		})
	}
}

// The note stays, and the store is looked at again, while a file it names is
// still not in the newest version after the commit.
func TestCommitSavedKeepsTheNoteOfWhatIsStillNotCommitted(t *testing.T) {
	m := newMendStart(t)
	base := m.head("dev")
	m.commitSavedLand(routedText("dev/p.md", "two\n"))
	m.commitSavedLose("dev", base)
	was := m.Committed
	m.Committed = func(Commit) { m.commitSavedBranchOld("dev", "HEAD~1") }
	log := m.commitSavedStart()
	m.Committed = was
	if strings.Contains(m.whole(), "dev") || !m.commitSavedNoted("dev") || !strings.Contains(log, "aren't committed though") {
		t.Errorf("the mark names %s, the note there %v, log %s", m.whole(), m.commitSavedNoted("dev"), log)
	}
	_ = m.commitSavedStart()
	if entry, status := m.commitSavedEntries("dev", base); entry != commitSavedSays+" M p.md" || status != "" || m.whole() != "[dev plans]" {
		t.Errorf("the next start: %q, left %q, the mark names %s", entry, status, m.whole())
	}
}
