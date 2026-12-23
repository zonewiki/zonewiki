package spaces

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// closeAsk: Close's question of the space name to user, or what refuses it.
func closeAsk(wk *spacesTestWiki, user access.Asker, name string) (text string) {
	wk.WithPagesLocked(func(ph shared.PagesHeld) { text = fmt.Sprint(wk.EndSpaceOp(ph, user, name, "")) })
	return text
}

// Close leaves every file of the space as it was, opens it to nobody, its
// owner and a member neither, and keeps its name taken; Reopen gives back
// what each had. An owner who is no admin has the row to reopen it; to a
// member it isn't there, whatever they ask of it.
func TestCloseKeepsEverythingAndReopenGivesItBack(t *testing.T) {
	t.Parallel()
	wk := spacesOpsWiki(t)
	alice, bob, garden := access.AsUser("alice"), access.AsUser("bob"), access.SpacePlace("garden")
	page := layouttest.Space("garden", "beds.md")
	file := wk.StatePath(people.SpaceFilesDir, "garden")
	before, fileBefore := closeFileText(t, wk, page), closeFileText(t, wk, file)
	if err := spacesEndIt(t, wk, bob, "garden"); !spacesRefusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("a member who writes closed it: %v", err)
	}
	mustDo(t, spacesEndIt(t, wk, alice, "garden"))
	if got := closeFileText(t, wk, page); got != before {
		t.Errorf("its page is now %q", got)
	}
	if sp, ok := wk.Space("garden"); !ok || !sp.Ended || sp.Title != "The garden" || len(sp.Entries) != 2 {
		t.Fatalf("%+v", sp)
	}
	never := restoreLocked(wk, bob, "nothere", "")
	for who, reopens := range map[string]bool{"alice": true, "dana": true, "bob": false, "frank": false} {
		u := access.AsUser(who)
		if wk.Sees(garden, u) || wk.CanSee(u, layouttest.Space("garden", "beds")) || wk.OwnedBy(garden, u) || wk.ManagesSpace(u, "garden") {
			t.Errorf("%s is in the closed space, or manages it", who)
		}
		i := slices.IndexFunc(wk.EndedSpaces(&shared.Req{User: u}), func(s SpaceShown) bool { return s.Name == "garden" && s.Restores })
		if (i >= 0) != reopens || wk.RestoresSpace(u, "garden") != reopens {
			t.Errorf("%s: its row %d, reopens %v", who, i, wk.RestoresSpace(u, "garden"))
		}
		title, reopen, end := wk.SpaceTitleOp(u, "garden", "Mine"), restoreLocked(wk, u, "garden", ""), closeAsk(wk, u, "garden")
		if reopens {
			if want := msgSpaceEndedClosed.With("The garden").String(); title == nil || title.Error() != want || end != want {
				t.Errorf("%s is told %v and %q, want %q", who, title, end, want)
			}
			continue
		}
		if fmt.Sprint(title) != never.Error() || fmt.Sprint(reopen) != never.Error() || end != never.Error() || wk.LeaveSpaceOp(u, "garden") == nil {
			t.Errorf("%s is told %v, %v and %q, not %q", who, title, reopen, end, never)
		}
	}
	if _, err := wk.MakeSpaceOp(access.AsUser("frank"), "garden", "", nil); !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("its name: %v", err)
	}
	if lines := strings.Join(wk.SpacesStartLines(), "\n"); strings.Contains(lines, "garden") {
		t.Errorf("the start warns of it: %s", lines)
	}
	mustDo(t, restoreLocked(wk, alice, "garden", spacesRestoreSpaceYes(wk, alice, "garden")))
	if !wk.Writes(garden, bob) || !wk.CanSee(bob, layouttest.Space("garden", "beds")) || !wk.OwnedBy(garden, alice) || wk.OwnedBy(garden, bob) {
		t.Error("the roles didn't come back as they were")
	}
	if got := closeFileText(t, wk, file); got != fileBefore {
		t.Errorf("its file is now %q, was %q", got, fileBefore)
	}
}

// closeFileText: the text of the file rel (in the wiki, or a whole path).
func closeFileText(t *testing.T, wk *spacesTestWiki, rel string) string {
	t.Helper()
	if !filepath.IsAbs(rel) {
		rel = filepath.Join(wk.Cfg.Data, rel)
	}
	b, err := spacesReadFile(t, wk, rel)
	mustDo(t, err)
	return string(b)
}

// Close's question says who loses sight of the space and to archive it to
// keep it readable, but not of one archived already; its yes holds only for
// the people it named.
func TestClosesQuestion(t *testing.T) {
	t.Parallel()
	wk := spacesOpsWiki(t)
	alice := access.AsUser("alice")
	const said = "Close The garden? Everything in it is kept, but nobody can open it, its members included, until an owner or an admin reopens it. Who loses sight of it: alice, bob."
	if got := closeAsk(wk, alice, "garden"); got != said+" To keep it readable for its members, archive it instead." {
		t.Errorf("asks %q", got)
	}
	yes := spacesEndSpaceYes(wk, alice, "garden")
	spacesWriteSpace(t, wk, "garden", "title = The garden\nmembers = alice:owns, bob:writes, frank\n")
	var ask *shared.AskError
	var err error
	wk.WithPagesLocked(func(ph shared.PagesHeld) { err = wk.EndSpaceOp(ph, alice, "garden", yes) })
	if !errors.As(err, &ask) || !strings.Contains(ask.Text(), "frank") {
		t.Errorf("closed to frank by a yes that named alice and bob: %v", err)
	}
	spacesWriteSpace(t, wk, "garden", "title = The garden\narchived = yes\nmembers = alice:owns, bob:writes\n")
	if got := closeAsk(wk, alice, "garden"); got != said {
		t.Errorf("archived, asks %q", got)
	}
}

// Reopen's question names who sees the space again, whatever kind of entry
// takes them in, and of a space without pages, as an older version left
// one it ended, where its pages are.
func TestReopensQuestion(t *testing.T) {
	t.Parallel()
	for list, who := range map[string]string{"alice:owns, bob": "alice, bob", "alice:owns, admins": "alice, dana", "@design:owns, alice:owns": "alice, bob"} {
		wk := spacesOpsWiki(t)
		spacesWriteSpace(t, wk, "garden", "title = The garden\nended = yes\nmembers = "+list+"\n")
		spacesWriteSpace(t, wk, "yard", "title = Yard\nended = yes\nmembers = "+list+"\n")
		ask := "Reopen %s? " + who + " will see it again, with everything in it. Assistants limited to it before don't get it back: change their connections."
		if got, want := fmt.Sprint(restoreLocked(wk, access.AsUser("alice"), "garden", "")), fmt.Sprintf(ask, "The garden"); got != want {
			t.Errorf("%s: asks %q, want %q", list, got, want)
		}
		if got, want := fmt.Sprint(restoreLocked(wk, access.AsUser("alice"), "yard", "")), msgSpaceRestoreNoPages.With(message(fmt.Sprintf(ask, "Yard")).With()).String(); got != want {
			t.Errorf("%s: without pages asks %q, want %q", list, got, want)
		}
	}
}

// closeOpenWrite: an intent.json of the text in wk's open sequences.
func closeOpenWrite(t *testing.T, wk *spacesTestWiki, text string) {
	t.Helper()
	dir := wk.StatePath("sequences", "0123456789abcdef")
	mustDo(t, os.MkdirAll(dir, 0o700))
	mustDo(t, os.WriteFile(filepath.Join(dir, "intent.json"), []byte(text), 0o600))
}

// A deletion for good of the space left open holds Close and Reopen back,
// the yes said too; so do a sequence that can't be read and one with a part
// in the space's store. A deletion of another space doesn't.
func TestAnUnfinishedSequenceHoldsCloseAndReopenBack(t *testing.T) {
	t.Parallel()
	alice := access.AsUser("alice")
	erase := func(key string) func(t *testing.T, wk *spacesTestWiki) {
		return func(t *testing.T, wk *spacesTestWiki) {
			_, err := wk.WriteSpaceIntent(store.SpaceIntent{User: "alice", Key: storage.StoreKey(key), Direction: store.SpaceErase, Erase: &store.SpaceErased{}})
			mustDo(t, err)
		}
	}
	for _, c := range []struct {
		name string
		left func(t *testing.T, wk *spacesTestWiki)
		held bool
	}{
		{"its deletion", erase("garden"), true},
		{"another's", erase("shed"), false},
		{"unreadable", func(t *testing.T, wk *spacesTestWiki) { closeOpenWrite(t, wk, "{") }, true},
		{"unlistable", func(t *testing.T, wk *spacesTestWiki) {
			mustDo(t, os.WriteFile(wk.StatePath("sequences"), nil, 0o600))
		}, true},
	} {
		for _, step := range []string{"close", "reopen"} {
			t.Run(c.name+", "+step, func(t *testing.T) {
				wk := spacesOpsWiki(t)
				ended := step == "reopen"
				if ended {
					spacesWriteSpace(t, wk, "garden", "title = The garden\nmembers = alice:owns, bob:writes\nended = yes\n")
				}
				do := func(yes string) (err error) {
					if ended {
						return restoreLocked(wk, alice, "garden", yes)
					}
					wk.WithPagesLocked(func(ph shared.PagesHeld) { err = wk.EndSpaceOp(ph, alice, "garden", yes) })
					return err
				}
				var ask *shared.AskError
				if err := do(""); !errors.As(err, &ask) {
					t.Fatalf("no question: %v", err)
				}
				c.left(t, wk)
				err := do(ask.Digest())
				want := msgSpaceDeleteWaits.With("The garden").String()
				if c.name == "unreadable" || c.name == "unlistable" {
					want = pagefiles.SequenceUnread(storage.ErrSequenceUnread).Error()
				}
				if c.held && (err == nil || err.Error() != want) || !c.held && err != nil {
					t.Errorf("held %v: %v", c.held, err)
				}
				if got := mustSpace(t, wk, "garden").Ended; got != (ended == c.held) {
					t.Errorf("closed is now %v", got)
				}
			})
		}
	}
}

// unfinishedRefused by what the open sequences say, the kinds a test can't
// leave through the operations: a deletion for good of the space, and a
// move of pages with a part in its store. Only what the next start goes on
// with is said to go on then: a part left waits for an admin.
func TestWhatIsLeftOfADeletionOrAMoveOfPagesHoldsBack(t *testing.T) {
	t.Parallel()
	const (
		nextStart = "The garden can't be closed, reopened or deleted now: a change across spaces that touches it is left unfinished. Zonewiki goes on with it at its next start; an admin sees it on the Admin page."
		waits     = "The garden is being deleted for good, which can't be undone, but a step failed: the server log says which. Zonewiki goes on with it at its next start."
		forAdmin  = "The garden can't be closed, reopened or deleted now: a change across spaces that touches it is left half done, and Zonewiki doesn't finish it by itself. An admin sees on the Admin page what is left of it and what to do."
	)
	part := func(key, state string) string {
		return `{"format": 1, "id": "0123456789abcdef", "kind": "move", "user": "alice", "at": "2026-12-20T10:00:00Z", "pairs": [["` + key + `/a.md", "main/a.md"]],
			"parts": [{"store": "main", "before": "", "state": "landed", "version": ""}, {"store": "` + key + `", "before": "", "state": "` + state + `", "version": ""}]}`
	}
	for name, c := range map[string]struct {
		text string
		want string // "" not held
	}{
		"its deletion":     {`{"format": 2, "id": "0123456789abcdef", "kind": "space", "user": "alice", "at": "2026-12-20T10:00:00Z", "key": "garden", "direction": "erase", "erase": {}, "stage": "clean"}`, waits},
		"its part":         {part("garden", "left"), forAdmin},
		"its pending part": {part("garden", "pending"), nextStart},
		"another's part":   {part("dev", "left"), ""},
		"a state unknown":  {part("garden", "later"), forAdmin},
	} {
		wk := spacesOpsWiki(t)
		closeOpenWrite(t, wk, c.text)
		for i, key := range []string{"main", "garden"} {
			if strings.Contains(c.text, `"pairs"`) {
				if name == "another's part" && key == "garden" {
					key = "dev"
				}
				mustDo(t, os.WriteFile(wk.StatePath("sequences", "0123456789abcdef", fmt.Sprintf("part-%d.json", i+1)), []byte(`{"store": "`+key+`", "user": "alice", "email": "", "message": "Move", "quiet": false, "writes": [{"rel": "`+key+`/a.md", "text": null, "durable": false, "mayFail": false}], "expect": [], "also": null}`), 0o600))
			}
		}
		if open, err := wk.OpenSequences(); err != nil || len(open) != 1 || open[0].Unreadable {
			t.Fatalf("%s: %+v, %v", name, open, err)
		}
		if err := wk.unfinishedRefused(closing{name: "garden"}, "The garden"); (err != nil) != (c.want != "") || err != nil && err.Error() != c.want {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}
