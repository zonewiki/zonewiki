package spaces

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
)

// askWiki: opsWiki with garden listed, frank outside it, and a clock of
// the test's own.
func askWiki(t *testing.T) (*spacesTestWiki, *time.Time) {
	t.Helper()
	wk := spacesOpsWiki(t)
	spacesWriteSpace(t, wk, "garden", "title = The garden\nmembers = alice:owns, bob:writes\nlisted = yes\n")
	wk.Settings().ListedSpaces = true
	clock := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	spacesSet(t, &wk.Clock, func() time.Time { return clock })
	return wk, &clock
}

func asksOf(wk *spacesTestWiki, user string) int { return len(wk.WatchesOf(user).Asks) }

// A space closed for good is listed to no one, its file's listed = yes or
// not, and an ask for it is one for a space that isn't there.
func TestASpaceClosedForGoodIsNotListed(t *testing.T) {
	wk, _ := askWiki(t)
	frank := access.AsUser("frank")
	if got := wk.ListedSpaces(&shared.Req{User: frank}, ""); len(got) != 1 {
		t.Fatalf("open, it isn't listed: %+v", got)
	}
	spacesWriteSpace(t, wk, "garden", "title = The garden\nmembers = alice:owns, bob:writes\nlisted = yes\nended = private\n")
	wk.Settings().ListedSpaces = true
	for _, who := range []string{"frank", "bob", "alice"} {
		if got := wk.ListedSpaces(&shared.Req{User: access.AsUser(who)}, ""); len(got) != 0 {
			t.Errorf("listed to %s: %+v", who, got)
		}
	}
	if err := wk.AskToJoin(frank, "garden"); !errors.Is(err, refusal.ErrNotFound) || asksOf(wk, "alice") != 0 {
		t.Errorf("asked to join: %v, %d asks", err, asksOf(wk, "alice"))
	}
}

// One ask a person and space: a second within a day tells nobody; after a
// day it tells again, and the day-old entry is gone at that write.
func TestAnAskTellsAgainAfterADay(t *testing.T) {
	t.Parallel()
	wk, clock := askWiki(t)
	frank := access.AsUser("frank")
	if err := wk.AskToJoin(frank, "garden"); err != nil || len(wk.AsksFor(access.AsUser("alice"))) != 1 {
		t.Fatalf("asked: %v, %+v", err, wk.AsksFor(access.AsUser("alice")))
	}
	at := wk.WatchesOf("alice").Asks["garden/frank"].At
	*clock = clock.Add(23 * time.Hour)
	if err := wk.AskToJoin(frank, "garden"); err != nil || wk.WatchesOf("alice").Asks["garden/frank"].At != at {
		t.Fatalf("asked again within a day: %v, %+v", err, wk.WatchesOf("alice").Asks)
	}
	if !wk.ListedSpaces(&shared.Req{User: frank}, "")[0].Asked {
		t.Error("the row says Asked within the day")
	}
	*clock = clock.Add(2 * time.Hour)
	if wk.ListedSpaces(&shared.Req{User: frank}, "")[0].Asked || len(wk.AsksFor(access.AsUser("alice"))) != 0 {
		t.Error("a day-old ask is shown")
	}
	if err := wk.AskToJoin(frank, "garden"); err != nil || wk.WatchesOf("alice").Asks["garden/frank"].At == at {
		t.Fatalf("not told again after a day: %v, %+v", err, wk.WatchesOf("alice").Asks)
	}
}

// What is kept at an owner's is bounded: a day-old entry is cleared at the
// next write of their file, and one person asks at most askDayMost spaces
// a day.
func TestAPersonAsksAtMostSoManySpacesADay(t *testing.T) {
	t.Parallel()
	wk, clock := askWiki(t)
	for i := range askDayMost + 2 {
		spacesWriteSpace(t, wk, fmt.Sprintf("s%02d", i), "members = alice:owns\nlisted = yes\n")
	}
	for i := range askDayMost + 2 {
		if err := wk.AskToJoin(access.AsUser("frank"), fmt.Sprintf("s%02d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if n := asksOf(wk, "alice"); n != askDayMost {
		t.Fatalf("%d asks kept, want %d", n, askDayMost)
	}
	*clock = clock.Add(25 * time.Hour)
	if err := wk.AskToJoin(access.AsUser("frank"), "garden"); err != nil || asksOf(wk, "alice") != 1 {
		t.Fatalf("after a day: %v, %d kept", err, asksOf(wk, "alice"))
	}
}

// A watch file that can't be read is not written over: its owner isn't
// told, the others are.
func TestAnAskWritesNoWatchFileThatCantBeRead(t *testing.T) {
	t.Parallel()
	wk, _ := askWiki(t)
	spacesWriteSpace(t, wk, "garden", "members = alice:owns, bob:owns\nlisted = yes\n")
	broken := wk.WatchPath("alice")
	if err := os.MkdirAll(filepath.Dir(broken), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(broken, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := wk.AskToJoin(access.AsUser("frank"), "garden"); err != nil {
		t.Fatal(err)
	}
	if b, _ := spacesReadFile(t, wk, broken); string(b) != "{not json" {
		t.Errorf("written over: %q", b)
	}
	if asksOf(wk, "bob") != 1 {
		t.Error("bob, whose file reads, not told")
	}
	if !wk.ListedSpaces(&shared.Req{User: access.AsUser("frank")}, "")[0].Asked {
		t.Error("the row doesn't say Asked, which bob's file has")
	}
}
