package content

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
)

// meanwhileContent: a wiki with history whose page notes alice committed
// twice ("# Notes\n\nOne.\n", then Two), then auto-saved (Three, not in
// git): what a write over it commits first (KeepPending). first: the sha
// of the first version.
func meanwhileContent(t *testing.T) (cn *Content, first string) {
	t.Helper()
	cn = importOpContent(t)
	first = moveCommitText(t, cn, "alice", "notes.md", "# Notes\n\nOne.\n", "Create notes")
	moveCommitText(t, cn, "alice", "notes.md", "# Notes\n\nTwo.\n", "Update notes")
	landFilesWrite(t, cn, "notes.md", "# Notes\n\nThree.\n")
	return cn, first
}

// meanwhileRefused: err is the refusal of a write over notes changed
// meanwhile, and notes holds the hand edit (want).
func meanwhileRefused(t *testing.T, cn *Content, err error, want string) {
	t.Helper()
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedConflict || err.Error() != msgPageChangedMeanwhile.With("notes").String() {
		t.Errorf("%v: want %q", err, msgPageChangedMeanwhile.With("notes"))
	}
	if got, _ := moveDataFile(t, cn, "notes.md"); got != want {
		t.Errorf("notes.md holds %q, want the hand edit %q", got, want)
	}
}

const meanwhileHand = "# Notes\n\nTyped by hand meanwhile.\n"

// A deletion and a restore of a version rest on the page as they found
// it: a hand edit made while its auto-saved text is committed first (after
// the look, before the write) is neither taken away nor overwritten.
func TestADeletionOrRestoreRefusesAPageChangedMeanwhile(t *testing.T) {
	t.Parallel()
	for what, op := range map[string]func(cn *Content, first string) error{
		"delete": func(cn *Content, _ string) error {
			_, err := cn.DeletePageOp(access.AsUser("alice"), "notes", "")
			return err
		},
		"restore": func(cn *Content, first string) error {
			_, _, err := cn.RestorePageOp(access.AsUser("alice"), "notes", first, "")
			return err
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			cn, first := meanwhileContent(t)
			landFilesStopAtKeep(cn, func() { landFilesWrite(t, cn, "notes.md", meanwhileHand) })
			meanwhileRefused(t, cn, op(cn, first), meanwhileHand)
		})
	}
}

// A change (an assistant's edit, a link pointed elsewhere) rests on its
// read: a page changed by hand after it is read again and the change made
// once more of what it holds; changed again, the change is refused,
// nothing of it written.
func TestAChangeIsMadeAgainOfAPageChangedMeanwhile(t *testing.T) {
	t.Parallel()
	for _, times := range []int{1, 2} {
		t.Run(strings.Repeat("again", times), func(t *testing.T) {
			t.Parallel()
			cn, _ := meanwhileContent(t)
			calls := 0
			_, text, _, err := cn.ChangePageOp(access.AsUser("alice"), "notes", "Update", "", func(old string) (string, error) {
				if calls++; calls <= times {
					landFilesWrite(t, cn, "notes.md", meanwhileHand)
				}
				return old + "Added.\n", nil
			})
			if times == 2 {
				meanwhileRefused(t, cn, err, meanwhileHand)
				return
			}
			if want := meanwhileHand + "Added.\n"; err != nil || text != want || calls != 2 {
				t.Errorf("%v, %d calls: wrote %q, want %q", err, calls, text, want)
			}
			if got, _ := moveDataFile(t, cn, "notes.md"); got != meanwhileHand+"Added.\n" {
				t.Errorf("notes.md holds %q", got)
			}
		})
	}
}

// Setting an edit aside writes twice: the second (theirs put back) rests
// on the page as the first left it, so a hand edit between the two (made
// while the first commits) is not overwritten.
func TestASetAsideRefusesAPageChangedBetweenItsWrites(t *testing.T) {
	t.Parallel()
	cn, _ := meanwhileContent(t)
	aside := "Set aside an edit of notes"
	cn.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepCommit && strings.HasPrefix(l.Message, aside) {
			landFilesWrite(t, cn, "notes.md", meanwhileHand)
		}
		return nil
	}
	err := cn.SetAsideOp(access.AsUser("alice"), "notes", "# Notes\n\nMine.\n", "# Notes\n\nThree.\n")
	meanwhileRefused(t, cn, err, meanwhileHand)
}

// A deleted page brought back rests on its name being free when it was
// looked at: a page made there by hand before the write takes the commit
// lock (its text staged) is not overwritten, the restore refused as the
// page existing.
func TestARestoredDeletedPageLeavesAPageMadeMeanwhile(t *testing.T) {
	t.Parallel()
	cn, _ := meanwhileContent(t)
	alice := access.AsUser("alice")
	if _, err := cn.DeletePageOp(alice, "notes", ""); err != nil {
		t.Fatal(err)
	}
	gone := headSHA(t, cn)
	cn.Store.CommitMu.Lock()
	unlock := sync.OnceFunc(cn.Store.CommitMu.Unlock)
	defer unlock()
	restored := make(chan error, 1)
	go func() { _, err := cn.RestoreDeletedOp(alice, "notes", gone, ""); restored <- err }()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		if staged, _ := filepath.Glob(filepath.Join(cn.Cfg.Data, ".notes.md.tmp-*")); len(staged) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the restore's text never staged")
		}
	}
	landFilesWrite(t, cn, "notes.md", meanwhileHand)
	unlock()
	if err := <-restored; !meanwhileRefusedAs(err, refusal.RefusedExists) {
		t.Errorf("%v: want refused as existing", err)
	}
	if b, _ := os.ReadFile(filepath.Join(cn.Cfg.Data, "notes.md")); string(b) != meanwhileHand {
		t.Errorf("notes.md holds %q", b)
	}
}

// meanwhileRefusedAs: err is a refusal of kind.
func meanwhileRefusedAs(err error, kind refusal.Refusal) bool {
	r, ok := refusal.RefusalOf(err)
	return ok && r.Kind == kind
}
