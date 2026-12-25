package pages

import (
	"errors"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
)

// draftWrittenText: the text of rel in cn's wiki ("" where it can't be read).
func draftWrittenText(cn *Pages, rel string) string {
	return accesstest.Text(cn.Access, rel)
}

// An auto-save, a ticked checkbox or Keep mine whose folder sync fails
// after the text is placed is written all the same, the writer's draft:
// it answers as written (before, a 500 made the page put a tick back that
// the page holds, and the next tick took it away).
func TestADraftWhoseSyncFailsIsWrittenAsTheWritersDraft(t *testing.T) {
	t.Parallel()
	for name, save := range map[string]func(ph shared.PagesHeld, cn *Pages, s *EditorSave, text string) error{
		"auto-save": func(ph shared.PagesHeld, cn *Pages, s *EditorSave, text string) error {
			return cn.WriteDraft(ph, access.AsUser("alice"), s, text, false)
		},
		"Keep mine": func(ph shared.PagesHeld, cn *Pages, s *EditorSave, text string) error {
			return cn.KeepMineOp(ph, access.AsUser("alice"), s, text)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cn := importOpContent(t)
			ph := sharedtest.HoldPages(t, cn)
			cn.Steps = func(step store.Step, l store.Landing) error {
				if step == store.StepSync && l.Draft {
					return errors.New("the folder's sync failed")
				}
				return nil
			}
			text := "# Home\n\nalice's line\n"
			if err := save(ph, cn, draftSaveRead(cn, "main/index"), text); err != nil {
				t.Errorf("%v: want the save answered as written", err)
			}
			if got := draftWrittenText(cn, "main/index.md"); got != text {
				t.Errorf("the page holds %q, want %q", got, text)
			}
			if got := draftWriterOf(cn, filepath.Join(cn.Cfg.Data, "main/index.md")); got != "alice" {
				t.Errorf("the draft is %q's, want alice's", got)
			}
		})
	}
}

// Where another's draft can't be committed first, nothing of the
// writer's is placed: the save fails, though that commit's error says
// its text is in place (never answered as written).
func TestADraftNotPlacedBehindAnothersFailedCommitFails(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	bobs := "# Home\n\nbob's line\n"
	if err := cn.WriteDraft(ph, access.AsUser("bob"), draftSaveRead(cn, "main/index"), bobs, false); err != nil {
		t.Fatal(err)
	}
	cn.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepCommit {
			return errors.New("the commit failed")
		}
		return nil
	}
	if err := cn.WriteDraft(ph, access.AsUser("alice"), draftSaveRead(cn, "main/index"), bobs+"\nalice's line\n", false); err == nil {
		t.Error("alice's save answered as written, though nothing of hers was placed")
	}
	if got := draftWrittenText(cn, "main/index.md"); got != bobs {
		t.Errorf("the page holds %q, want bob's text %q", got, bobs)
	}
}

// After a crash (the drafts forgotten), an auto-save of the text the page
// holds notes its writer again, without writing: the next writer's save
// commits it as theirs first, not in the next writer's commit.
func TestAnUnchangedAutoSaveNotesItsWriterAgain(t *testing.T) {
	storeOnDiskOnly(t, "the drafts' writers, kept in memory, forgotten at a crash; SQLite keeps them in its rows, which no crash forgets")
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	alice, path := access.AsUser("alice"), filepath.Join(cn.Cfg.Data, "main/index.md")
	text := "# Home\n\nalice's line\n"
	if err := cn.WriteDraft(ph, alice, draftSaveRead(cn, "main/index"), text, false); err != nil {
		t.Fatal(err)
	}
	drafts, _ := cn.Writers()
	for rel := range drafts {
		cn.ForgetDrafts(rel)
	}
	if err := cn.WriteDraft(ph, alice, draftSaveRead(cn, "main/index"), text, false); err != nil {
		t.Fatal(err)
	}
	if got := draftWriterOf(cn, path); got != "alice" {
		t.Errorf("the unchanged save's draft is %q's, want alice's", got)
	}
}
