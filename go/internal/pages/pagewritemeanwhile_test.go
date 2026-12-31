package pages

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// meanwhileContent: a wiki with history whose page notes alice committed
// twice ("# Notes\n\nOne.\n", then Two), then auto-saved (Three, not in
// git): what a write over it commits first (KeepPending). first: the sha
// of the first version.
func meanwhileContent(t *testing.T) (cn *Pages, first string) {
	t.Helper()
	cn = importOpContent(t)
	first = moveCommitText(t, cn, "alice", "main/notes.md", "# Notes\n\nOne.\n", "Create notes")
	moveCommitText(t, cn, "alice", "main/notes.md", "# Notes\n\nTwo.\n", "Update notes")
	accesstest.ByHand(t, cn.Access, "main/notes.md", storeText("# Notes\n\nThree.\n"))
	return cn, first
}

// meanwhileRefused: err is the refusal of a write over notes changed
// meanwhile, in the words of msg, and notes holds the hand edit (want).
func meanwhileRefused(t *testing.T, cn *Pages, err error, want string, msg message) {
	t.Helper()
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedConflict || err.Error() != msg.With("main/notes").String() {
		t.Errorf("%v: want %q", err, msg.With("main/notes"))
	}
	if got, _ := accesstest.DataFile(t, cn.Access, "main/notes.md"); got != want {
		t.Errorf("notes.md holds %q, want the hand edit %q", got, want)
	}
}

const meanwhileHand = "# Notes\n\nTyped by hand meanwhile.\n"

// meanwhileByAssistant: the suffix of an assistant's commit message (mcp's
// msgSuffix): its refusals are worded for it (doorOf).
var meanwhileByAssistant = " " + history.AssistantMark + history.CommitTrailers("", "")

// A deletion and a restore of a version rest on the page as they found
// it: a hand edit made while its auto-saved text is committed first (after
// the look, before the write) is neither taken away nor overwritten. An
// assistant is told to read it again and call again.
func TestADeletionOrRestoreRefusesAPageChangedMeanwhile(t *testing.T) {
	t.Parallel()
	for what, op := range map[string]func(ph shared.PagesHeld, cn *Pages, first, suffix string) error{
		"delete": func(ph shared.PagesHeld, cn *Pages, _, suffix string) error {
			_, err := cn.DeletePageOp(ph, access.AsUser("alice"), "main/notes", commitwords.Subject(suffix))
			return err
		},
		"restore": func(ph shared.PagesHeld, cn *Pages, first, suffix string) error {
			_, _, err := cn.RestorePageOp(ph, access.AsUser("alice"), "main/notes", first, commitwords.Subject(suffix))
			return err
		},
	} {
		for _, by := range []struct {
			who, suffix string
			msg         message
		}{{"a person", "", MsgPageChangedMeanwhile}, {"an assistant", meanwhileByAssistant, msgPageChangedCallAgain}} {
			t.Run(what+" by "+by.who, func(t *testing.T) {
				t.Parallel()
				cn, first := meanwhileContent(t)
				ph := sharedtest.HoldPages(t, cn)
				landFilesStopAtKeep(cn, func() { landFilesWrite(t, cn, "main/notes.md", meanwhileHand) })
				meanwhileRefused(t, cn, op(ph, cn, first, by.suffix), meanwhileHand, by.msg)
			})
		}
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
			ph := sharedtest.HoldPages(t, cn)
			calls := 0
			_, text, _, err := cn.ChangePageOp(ph, access.AsUser("alice"), "main/notes", "Update", commitwords.Subject(meanwhileByAssistant), false, func(old string) (string, error) {
				if calls++; calls <= times {
					landFilesWrite(t, cn, "main/notes.md", meanwhileHand)
				}
				return old + "Added.\n", nil
			})
			if times == 2 {
				meanwhileRefused(t, cn, err, meanwhileHand, msgPageChangedCallAgain)
				return
			}
			if want := meanwhileHand + "Added.\n"; err != nil || text != want || calls != 2 {
				t.Errorf("%v, %d calls: wrote %q, want %q", err, calls, text, want)
			}
			if got, _ := accesstest.DataFile(t, cn.Access, "main/notes.md"); got != meanwhileHand+"Added.\n" {
				t.Errorf("notes.md holds %q", got)
			}
		})
	}
}

// A page changed by hand once a change of it was placed, before its commit:
// put back as it was, the change is made again; edited, the hand's text may
// hold the change, so it isn't made a second time, and the answer says to
// check the page, never that nothing was written; nor where it is gone (an
// editor may be making it anew) or can't be read.
func TestAChangeEditedBeforeItsCommitIsNotMadeTwice(t *testing.T) {
	storeOnDiskOnly(t, "a page's file placed before its commit")
	t.Parallel()
	const three = "# Notes\n\nThree.\n"
	for name, c := range map[string]struct {
		hands []string // what the page is changed to, at each landing of the change
		want  string   // what it holds then
		calls int
		check bool // said to be checked
		first bool // changed at the commit of what the page held uncommitted, the change not placed yet
		shut  bool // can't be read then
	}{
		"edited":                  {[]string{three + "Added.\nBy hand.\n"}, three + "Added.\nBy hand.\n", 1, true, false, false},
		"put back":                {[]string{three}, three + "Added.\n", 2, false, false, false},
		"put back, then edited":   {[]string{three, three + "Added.\nBy hand.\n"}, three + "Added.\nBy hand.\n", 2, true, false, false},
		"put back, and once more": {[]string{three, three}, three, 2, false, false, false},
		"edited before it":        {[]string{meanwhileHand}, meanwhileHand + "Added.\n", 2, false, true, false},
		"deleted":                 {[]string{""}, "", 1, true, false, false},
		"edited, unreadable":      {[]string{three + "Added.\nBy hand.\n"}, three + "Added.\nBy hand.\n", 1, true, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cn, _ := meanwhileContent(t)
			ph := sharedtest.HoldPages(t, cn)
			hands, file := c.hands, filepath.Join(cn.Cfg.Data, "main", "notes.md")
			cn.Steps = func(step store.Step, l store.Landing) error {
				if step == store.StepCommit && (len(l.Writes) == 0) == c.first && len(hands) > 0 {
					if landFilesWrite(t, cn, "main/notes.md", hands[0]); hands[0] == "" {
						if err := os.Remove(file); err != nil {
							t.Error(err)
						}
					}
					if c.shut {
						if err := os.Chmod(file, 0); err != nil {
							t.Error(err)
						}
					}
					hands = hands[1:]
				}
				return nil
			}
			calls := 0
			_, _, _, err := cn.ChangePageOp(ph, access.AsUser("alice"), "main/notes", "Append to", commitwords.Subject(meanwhileByAssistant), false, func(old string) (string, error) {
				calls++
				return old + "Added.\n", nil
			})
			if c.shut {
				if err := os.Chmod(file, 0o644); err != nil {
					t.Error(err)
				}
			}
			if got, _ := accesstest.DataFile(t, cn.Access, "main/notes.md"); got != c.want || calls != c.calls {
				t.Errorf("notes.md holds %q after %d calls, want %q after %d", got, calls, c.want, c.calls)
			}
			if left := pagefiles.LandingLeftBy(err); (left.PutBack && left.InPart) != c.check || pagefiles.WrittenAnyway(err) != c.check {
				t.Errorf("%v: left %+v; said to be checked: want %v", err, left, c.check)
			}
			if name == "put back, and once more" {
				meanwhileRefused(t, cn, err, c.want, msgPageChangedCallAgain)
			} else if (err != nil) != c.check {
				t.Errorf("%v; want an error: %v", err, c.check)
			}
		})
	}
}

// A note edited by hand once it was placed, before its commit, or taken away
// then (an editor may be making it anew), isn't made a second time under
// another name: the answer says to check it.
func TestANoteEditedBeforeItsCommitIsNotMadeTwice(t *testing.T) {
	storeOnDiskOnly(t, "a note's file placed before its commit")
	t.Parallel()
	for name, hand := range map[string]string{"edited": "Buy milk\nBy hand.\n", "gone": ""} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cn, _ := meanwhileContent(t)
			ph, text, made := sharedtest.HoldPages(t, cn), "Buy milk", []string(nil)
			cn.Steps = func(step store.Step, l store.Landing) error {
				if step != store.StepCommit || len(l.Writes) != 1 {
					return nil
				}
				if made = append(made, l.Writes[0].Rel); len(made) == 1 {
					file := filepath.Join(cn.Cfg.Data, filepath.FromSlash(made[0]))
					if landFilesWrite(t, cn, made[0], hand); hand == "" {
						return os.Remove(file)
					}
				}
				return nil
			}
			slug, err := cn.CreateQuicknote(ph, access.AsUser("alice"), "milk", &text, "")
			if left := pagefiles.LandingLeftBy(err); len(made) != 1 || !left.PutBack || !left.InPart {
				t.Errorf("made %q, last %q, %v; want one note, said to be checked", made, slug, err)
			}
		})
	}
}

// Setting an edit aside writes twice: the second (theirs put back) rests
// on the page as the first left it, so a hand edit between the two (made
// once the first is committed) is not overwritten, and the refusal says the
// text is set aside (its commit made), the page not reloaded.
func TestASetAsideRefusesAPageChangedBetweenItsWrites(t *testing.T) {
	t.Parallel()
	aSetAsideRefusesAPageChangedBetweenItsWrites(t)
}

// TestASetAsideRefusesAPageChangedBetweenItsWrites on SQLite.
func TestOnSQLiteASetAsideRefusesAPageChangedBetweenItsWrites(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestASetAsideRefusesAPageChangedBetweenItsWrites")
	aSetAsideRefusesAPageChangedBetweenItsWrites(t)
}

// aSetAsideRefusesAPageChangedBetweenItsWrites: TestASetAsideRefusesAPageChangedBetweenItsWrites, on the store in use.
func aSetAsideRefusesAPageChangedBetweenItsWrites(t *testing.T) {
	cn, _ := meanwhileContent(t)
	ph := sharedtest.HoldPages(t, cn)
	aside := "Set aside an edit of main/notes"
	if storetest.KeptWhole() {
		accesstest.EditOnNextCommit(t, cn.Access, filepath.Join(cn.Cfg.Data, "main/notes.md"), meanwhileHand)
	} else {
		was := cn.Committed
		cn.Committed = func(c store.Commit) {
			was(c)
			if strings.HasPrefix(storetest.GitIn(t, cn.Store, "main", "log", "-1", "--format=%s").Stdout, aside) { // not what is committed before it
				landFilesWrite(t, cn, "main/notes.md", meanwhileHand)
			}
		}
	}
	err := cn.SetAsideOp(ph, access.AsUser("alice"), draftSaveRead(cn, "main/notes"), "# Notes\n\nMine.\n", "# Notes\n\nThree.\n")
	meanwhileRefused(t, cn, err, meanwhileHand, msgPageSetAsideNotReloaded)
	if storetest.KeptWhole() { // the hand edit a version of its own, the last
		ctx := context.Background()
		hand, err := accesstest.MainHistory(t, cn.Access).Change(ctx, storage.Version(accesstest.Head(t, cn.Access)))
		if err != nil || len(hand.Parents) != 1 {
			t.Fatalf("the hand's version: %v", err)
		}
		if c, err := accesstest.MainHistory(t, cn.Access).Change(ctx, hand.Parents[0]); err != nil || !strings.HasPrefix(c.Message, aside) {
			t.Errorf("the version before the hand's is %q (%v), want the text set aside", c.Message, err)
		}
	} else {
		if log := storetest.GitIn(t, cn.Store, "main", "log", "-1", "--format=%s").Stdout; !strings.HasPrefix(log, aside) {
			t.Errorf("the last commit is %q, want the text set aside", log)
		}
	}
}

// Set aside's first write rests on the editor's read of theirs: a hand
// edit after that read (before the operation looks) is not overwritten,
// nothing written.
func TestASetAsideRefusesAPageChangedSinceTheEditorsRead(t *testing.T) {
	t.Parallel()
	cn, _ := meanwhileContent(t)
	ph := sharedtest.HoldPages(t, cn)
	s := draftSaveRead(cn, "main/notes")
	accesstest.ByHand(t, cn.Access, "main/notes.md", storeText(meanwhileHand))
	err := cn.SetAsideOp(ph, access.AsUser("alice"), s, "# Notes\n\nMine.\n", *s.Current)
	meanwhileRefused(t, cn, err, meanwhileHand, MsgPageChangedMeanwhile)
}

// A deleted page brought back rests on its name being free when it was
// looked at: a page made there by hand before the write takes the commit
// lock (its text staged) is not overwritten, the restore refused as the
// page existing.
func TestARestoredDeletedPageLeavesAPageMadeMeanwhile(t *testing.T) {
	storeOnDiskOnly(t, "git's staged temp file and git show, run between the restore's look and its write; SQLite's case: TestOnSQLiteARestoredDeletedPageLeavesAPageMadeMeanwhile")
	t.Parallel()
	cn, _ := meanwhileContent(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	if _, err := cn.DeletePageOp(ph, alice, "main/notes", ""); err != nil {
		t.Fatal(err)
	}
	gone := accesstest.Head(t, cn.Access)
	cn.Store.CommitMu.Lock()
	unlock := sync.OnceFunc(cn.Store.CommitMu.Unlock)
	defer unlock()
	restored := make(chan error, 1)
	go func() { _, err := cn.RestoreDeletedOp(ph, alice, "main/notes", gone, ""); restored <- err }()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		if staged, _ := filepath.Glob(filepath.Join(cn.Cfg.Data, "main", ".notes.md.tmp-*")); len(staged) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the restore's text never staged")
		}
	}
	landFilesWrite(t, cn, "main/notes.md", meanwhileHand)
	unlock()
	if err := <-restored; !meanwhileRefusedAs(err, refusal.RefusedExists) {
		t.Errorf("%v: want refused as existing", err)
	}
	if b, _ := os.ReadFile(filepath.Join(cn.Cfg.Data, "main/notes.md")); string(b) != meanwhileHand {
		t.Errorf("notes.md holds %q", b)
	}
}

// meanwhileRefusedAs: err is a refusal of kind.
func meanwhileRefusedAs(err error, kind refusal.Refusal) bool {
	r, ok := refusal.RefusalOf(err)
	return ok && r.Kind == kind
}

// A deleted page brought back rests on no page being at its name: one
// made there by hand after the restore looked (here while it asks git for
// the deleted text) is not overwritten, the restore refused as the page
// existing (review B6.1b2, its test).
func TestARestoredDeletedPageLeavesAPageMadeAfterItsLook(t *testing.T) {
	storeOnDiskOnly(t, "git's staged temp file and git show, run between the restore's look and its write; SQLite's case: TestOnSQLiteARestoredDeletedPageLeavesAPageMadeAfterItsLook")
	cn, _ := meanwhileContent(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	if _, err := cn.DeletePageOp(ph, alice, "main/notes", ""); err != nil {
		t.Fatal(err)
	}
	gone := accesstest.Head(t, cn.Access)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	page, mark, hand := filepath.Join(cn.Cfg.Data, "main/notes.md"), filepath.Join(dir, "made"), filepath.Join(dir, "hand")
	if err := os.WriteFile(hand, []byte(meanwhileHand), 0o666); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\ncase \" $* \" in *\" cat-file blob \"*) [ -f '" + mark + "' ] || { cp '" + hand + "' '" + page + "'; : > '" + mark + "'; } ;; esac\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	_, err = cn.RestoreDeletedOp(ph, alice, "main/notes", gone, "")
	if _, statErr := os.Stat(mark); statErr != nil {
		t.Fatal("git show never ran")
	}
	if b, _ := os.ReadFile(page); string(b) != meanwhileHand {
		t.Errorf("notes.md holds %q, want the page made by hand", b)
	}
	if !meanwhileRefusedAs(err, refusal.RefusedExists) {
		t.Errorf("%v: want refused as existing", err)
	}
}

// A deleted page brought back asks no room, as no restore does (Storage
// limit: what was there can always be brought back): the page is back in
// a full wiki.
func TestARestoredDeletedPageAsksNoRoom(t *testing.T) {
	t.Parallel()
	cn, _ := meanwhileContent(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	if _, err := cn.DeletePageOp(ph, alice, "main/notes", ""); err != nil {
		t.Fatal(err)
	}
	gone := accesstest.Head(t, cn.Access)
	s := *cn.Settings()
	s.StorageMax = accesstest.UsedBytes(t, cn.Access, true) + 5
	cn.Current.Store(&s)
	if _, err := cn.RestoreDeletedOp(ph, alice, "main/notes", gone, ""); err != nil {
		t.Errorf("the restore in a full wiki: %v", err)
	}
	if _, ok := accesstest.DataFile(t, cn.Access, "main/notes.md"); !ok {
		t.Error("notes.md not back")
	}
}

// A hand edit that comes before Set aside's first write is committed took its
// text away: the refusal never says that the text is set aside.
func TestASetAsideChangedBeforeItsCommitIsntSaidSetAside(t *testing.T) {
	storeOnDiskOnly(t, "a page changed between its write and its commit")
	cn, _ := meanwhileContent(t)
	ph := sharedtest.HoldPages(t, cn)
	cn.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepCommit {
			landFilesWrite(t, cn, "main/notes.md", meanwhileHand)
		}
		return nil
	}
	err := cn.SetAsideOp(ph, access.AsUser("alice"), draftSaveRead(cn, "main/notes"), "# Notes\n\nMine.\n", "# Notes\n\nThree.\n")
	meanwhileRefused(t, cn, err, meanwhileHand, MsgPageChangedMeanwhile)
}
