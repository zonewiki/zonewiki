package wiki_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki/wikitest"
)

// spaceMoveStartSQLiteOpen: the SQLite store's opener, set in the build with
// the tag sqlitestore alone (spacemovestart_sqlite_test.go); nil: the
// test on it is skipped.
var spaceMoveStartSQLiteOpen func(db string, rules storage.NameRules, sync bool) (storage.Store, error)

// On SQLite, whose store has no upkeep, Make private of dev stopped
// before its entries moved is finished by the next start (MakeReady),
// which finds no pages opened yet: dev's page then in alice's private
// space and the intent gone.
func TestSpaceMoveSQLiteStartFinishesAStoppedMove(t *testing.T) {
	if spaceMoveStartSQLiteOpen == nil {
		t.Skip("the SQLite store is in the build with the tag sqlitestore alone")
	}
	before := store.OpenerInUse()
	t.Cleanup(func() { store.UseStore(before) })
	store.UseStore(&store.Opener{Caps: storage.Caps{History: true}, Open: spaceMoveStartSQLiteOpen})
	pw := people.HashPassword("pw")
	wk, _ := wikitest.ConfigWikiSpaces(t, "[user alice]\npassword = "+pw+"\nrole = editor\n",
		map[string]string{"dev": "title = Dev\nmembers = alice:owns\n"})
	wk.Store.Cfg.Caps = store.OpenerInUse().Caps
	t.Cleanup(wk.Store.ClosePages)
	wk.Access.PageStore()
	text := "# Plan\n"
	if _, err := wk.Store.Land(store.Landing{User: "alice", Message: "Write plan", Writes: []storage.Write{{Rel: "dev/plan.md", Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	stop := errors.New("stopped by the test")
	wk.Store.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepCommit && len(l.Writes) > 0 && l.Writes[0].From != "" {
			return stop
		}
		return nil
	}
	alice := access.AsUser("alice")
	alice.Under = wk.Store.LatestSettings()
	var err error
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		err = wk.Spaces.MakePrivateOp(ph, alice, "dev", wk.Spaces.MakePrivateYes(alice, "dev"))
	})
	if err == nil || !strings.Contains(err.Error(), stop.Error()) {
		t.Fatalf("Make private: %v, want the stop", err)
	}
	wk.Store.Steps = nil
	if open, err := wk.Store.OpenSpaceIntents(); err != nil || len(open) != 1 {
		t.Fatalf("after the stop: %+v, %v", open, err)
	}
	format, err := wk.Store.CheckWikiFormat()
	if err != nil {
		t.Fatal(err)
	}
	wk.Store.ClosePages() // a new process: MakeReady opens them
	wk.MakeReady(format, store.Named)
	if open, err := wk.Store.OpenSpaceIntents(); err != nil || len(open) != 0 {
		t.Errorf("the start left the move open: %+v, %v", open, err)
	}
	if got, _, err := wk.Access.PageStore().Read(context.Background(), "~/alice/dev/plan"); err != nil || got != text {
		t.Errorf("dev's page in alice's private space: %q, %v", got, err)
	}
}
