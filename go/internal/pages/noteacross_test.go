package pages

// A note filed from alice's personal space into a space kept in another
// store (MoveQuicknote) lands as a page's move does (store.LandSequence):
// the target's store gains the page, the note's store loses the note,
// each commit in the page-move words naming its own store's name alone
// (docs/spec/spaces.md, Moving a page to another space). Within one store
// it stays one commit, "Promote … to …".

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// noteAcrossNote: alice's note in her personal space's store.
const noteAcrossNote = "~/alice/home/2026-01-02_10-00-00_idea"

// noteAcrossWiki: movedAcrossWiki with alice's note noteAcrossNote.
func noteAcrossWiki(t *testing.T) *Pages {
	t.Helper()
	return movedAcrossWiki(t, map[string]string{noteAcrossNote: "# Idea\n"})
}

// noteAcrossFile: alice's filing of the note into folder as name, asked
// and said yes to as the door does; the new slug.
func noteAcrossFile(pg *Pages, note, folder, name string) (string, error) {
	alice := access.AsUser("alice")
	var moved string
	err := movedAcrossWaitsLocked(pg, func(ph shared.PagesHeld) error {
		yes := digestOf(pg.CheckQuicknoteMove(alice, note, pg.Layout().PromotedSlug(folder, name, ""), ""))
		var err error
		moved, _, err = pg.MoveQuicknote(ph, alice, note, folder, name, false, "", yes)
		return err
	})
	return moved, err
}

// A note filed into dev is in dev and gone from alice's home: dev's
// commit says the page came in, naming dev/idea and not the note, the
// home's that the note left, naming the note and not dev's page, both
// with one Zone-Move trailer, no intent left.
func TestNoteAcrossFiledIntoAnotherStore(t *testing.T) {
	pg := noteAcrossWiki(t)
	moved, err := noteAcrossFile(pg, noteAcrossNote, "dev", "idea")
	if err != nil || moved != "dev/idea" {
		t.Fatalf("filed as %q, %v; want dev/idea", moved, err)
	}
	if storePage(pg, "dev/idea.md") == "" || storePage(pg, noteAcrossNote+".md") != "" {
		t.Errorf("dev/idea %q, the note %q: want the page in dev alone", storePage(pg, "dev/idea.md"), storePage(pg, noteAcrossNote+".md"))
	}
	movedAcrossSaid(t, pg, "~/alice/home", "dev", commitwords.PageMovedAway.Say(noteAcrossNote), commitwords.PageMovedHere.Say("dev/idea"))
	if head := movedAcrossHead(t, pg, "dev"); strings.Contains(head, "idea_") || strings.Contains(head, "2026-01-02") {
		t.Errorf("dev's commit names the note: %q", head)
	}
	if head := movedAcrossHead(t, pg, "~/alice/home"); strings.Contains(head, "dev/") {
		t.Errorf("the home's commit names dev's page: %q", head)
	}
}

// A filing stopped after dev's gain, before the home's loss (a kill),
// has the page in both; the next start takes the note away, and the
// page is in dev once.
func TestNoteAcrossStopBetweenPartsThenStart(t *testing.T) {
	pg := noteAcrossWiki(t)
	movedAcrossWaitsStopped(t, pg, func() error {
		_, err := noteAcrossFile(pg, noteAcrossNote, "dev", "idea")
		return err
	})
	if storePage(pg, "dev/idea.md") == "" || storePage(pg, noteAcrossNote+".md") == "" {
		t.Fatalf("after the gain alone dev/idea %q, the note %q: want both", storePage(pg, "dev/idea.md"), storePage(pg, noteAcrossNote+".md"))
	}
	if err := pg.FinishSequences(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := storePage(pg, noteAcrossNote+".md"); got != "" {
		t.Errorf("the start left the note: %q", got)
	}
	if storePage(pg, "dev/idea.md") == "" || storePage(pg, "dev/idea-2.md") != "" {
		t.Error("the page is not in dev once")
	}
	movedAcrossSaid(t, pg, "~/alice/home", "dev", commitwords.PageMovedAway.Say(noteAcrossNote), commitwords.PageMovedHere.Say("dev/idea"))
}

// A note changed by hand between the gain and the loss is left (the
// loss refused as changed): the filing is made, its answer names the
// old copy; a second filing of that note is refused, nothing written.
func TestNoteAcrossChangedMeanwhileIsLeft(t *testing.T) {
	pg := noteAcrossWiki(t)
	pg.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			pg.Steps = nil
			return os.WriteFile(filepath.Join(pg.Cfg.Data, filepath.FromSlash(noteAcrossNote)+".md"), []byte("# Idea by hand\n"), 0o600)
		}
		return nil
	}
	moved, err := noteAcrossFile(pg, noteAcrossNote, "dev", "idea")
	note, perr := Partly(err)
	if perr != nil || moved != "dev/idea" {
		t.Fatalf("filed as %q, %v", moved, err)
	}
	if !strings.Contains(note, "old copy is still at “"+noteAcrossNote+"”") {
		t.Errorf("the filing's note is %q, want it to name the old copy", note)
	}
	if storePage(pg, "dev/idea.md") == "" || storePage(pg, noteAcrossNote+".md") != "# Idea by hand\n" {
		t.Errorf("dev/idea %q, the note %q: want both, the note the hand's", storePage(pg, "dev/idea.md"), storePage(pg, noteAcrossNote+".md"))
	}
	head := movedAcrossHead(t, pg, "main")
	if _, err := noteAcrossFile(pg, noteAcrossNote, "main", "idea"); !errors.Is(err, ErrMoveCopiesLeft) {
		t.Errorf("a second filing of the left note answers %v, want it refused as a copy left", err)
	}
	if movedAcrossHead(t, pg, "main") != head || storePage(pg, "main/idea.md") != "" {
		t.Error("the refused filing wrote into main")
	}
}

// A note filed into a folder of its own store lands in one commit whose
// message is the promote words, byte for byte as before.
func TestNoteAcrossWithinOneStoreSaysPromote(t *testing.T) {
	pg := noteAcrossWiki(t)
	moved, err := noteAcrossFile(pg, noteAcrossNote, "~/alice/home/notes", "idea")
	if err != nil || moved != "~/alice/home/notes/idea" {
		t.Fatalf("filed as %q, %v", moved, err)
	}
	if got, want := movedAcrossHead(t, pg, "~/alice/home"), commitwords.NotePromoted.Say(noteAcrossNote, moved); got != want {
		t.Errorf("the commit says %q, want %q", got, want)
	}
}

// Appending a note to a page of a space kept in another store stays
// refused (part A2 lands it): nothing written in either store.
func TestNoteAcrossAppendStaysRefused(t *testing.T) {
	pg := noteAcrossWiki(t)
	dev, home := movedAcrossHead(t, pg, "dev"), movedAcrossHead(t, pg, "~/alice/home")
	err := movedAcrossWaitsLocked(pg, func(ph shared.PagesHeld) error {
		_, _, _, err := pg.AppendQuicknote(ph, access.AsUser("alice"), noteAcrossNote, "dev/x", "Idea", "")
		return err
	})
	if !errors.Is(err, storage.ErrAcrossStores) {
		t.Fatalf("an append across stores answers %v, want refused as reaching two stores", err)
	}
	if storePage(pg, "dev/x.md") != "# X\n" || storePage(pg, noteAcrossNote+".md") != "# Idea\n" {
		t.Errorf("dev/x %q, the note %q: want both as they were", storePage(pg, "dev/x.md"), storePage(pg, noteAcrossNote+".md"))
	}
	if movedAcrossHead(t, pg, "dev") != dev || movedAcrossHead(t, pg, "~/alice/home") != home {
		t.Error("the refused append committed")
	}
}
