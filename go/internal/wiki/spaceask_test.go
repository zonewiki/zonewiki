package wiki

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/access"
)

// askWiki: opsWiki with garden listed, frank outside it, and a clock of
// the test's own.
func askWiki(t *testing.T) (*Wiki, *time.Time) {
	t.Helper()
	wk := opsWiki(t)
	writeSpace(t, wk, "garden", "title = The garden\nmembers = alice:owns, bob:writes\nlisted = yes\n")
	wk.Settings().ListedSpaces = true
	clock := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	set(t, &wk.Clock, func() time.Time { return clock })
	return wk, &clock
}

func asksOf(wk *Wiki, user string) int { return len(wk.WatchesOf(user).Asks) }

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
	if !wk.ListedSpaces(&Req{User: frank}, "")[0].Asked {
		t.Error("the row says Asked within the day")
	}
	*clock = clock.Add(2 * time.Hour)
	if wk.ListedSpaces(&Req{User: frank}, "")[0].Asked || len(wk.AsksFor(access.AsUser("alice"))) != 0 {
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
		writeSpace(t, wk, fmt.Sprintf("s%02d", i), "members = alice:owns\nlisted = yes\n")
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
	writeSpace(t, wk, "garden", "members = alice:owns, bob:owns\nlisted = yes\n")
	broken := filepath.Join(wk.WatchDir(), "alice.json")
	if err := os.MkdirAll(wk.WatchDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(broken, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := wk.AskToJoin(access.AsUser("frank"), "garden"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(broken); string(b) != "{not json" {
		t.Errorf("written over: %q", b)
	}
	if asksOf(wk, "bob") != 1 {
		t.Error("bob, whose file reads, not told")
	}
}

// No write of any kind (here the mail a user turns on) writes over a watch
// file that can't be read, losing what it holds: it is refused and logged.
func TestNoWriteGoesOverAWatchFileThatCantBeRead(t *testing.T) {
	t.Parallel()
	wk, _ := askWiki(t)
	broken := filepath.Join(wk.WatchDir(), "alice.json")
	if err := os.MkdirAll(wk.WatchDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(broken, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.SetMails(wk.Settings(), "alice", []string{"mentioned"})
	if b, _ := os.ReadFile(broken); string(b) != "{not json" {
		t.Errorf("written over: %q", b)
	}
}

// A watch file that couldn't be read when the files were loaded, repaired
// on disk since (or one a passing error kept from being read), is read
// again at the next write, without a restart: the write goes through and
// what the file holds is kept.
func TestAWatchFileRepairedIsReadAgain(t *testing.T) {
	t.Parallel()
	wk, _ := askWiki(t)
	path := filepath.Join(wk.WatchDir(), "alice.json")
	if err := os.MkdirAll(wk.WatchDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.SetMails(wk.Settings(), "alice", []string{"mentioned"})
	if err := os.WriteFile(path, []byte(`{"watch": {"notes": 1}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.SetMails(wk.Settings(), "alice", []string{"mentioned"})
	if w := wk.WatchesOf("alice"); w.Watch["notes"] != 1 || len(w.Mail) != 1 {
		t.Errorf("after the repair: %+v", w)
	}
}

// A watch file the load didn't see (the folder couldn't be listed then, or
// it came later) is read before a write, not written over.
func TestAWatchFileNotLoadedIsNotWrittenOver(t *testing.T) {
	t.Parallel()
	wk, _ := askWiki(t)
	wk.WatchesOf("alice") // the files are loaded, alice's isn't there yet
	path := filepath.Join(wk.WatchDir(), "alice.json")
	if err := os.MkdirAll(wk.WatchDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"watch": {"notes": 1}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.SetMails(wk.Settings(), "alice", []string{"mentioned"})
	if w := wk.WatchesOf("alice"); w.Watch["notes"] != 1 || len(w.Mail) != 1 {
		t.Errorf("written over: %+v", w)
	}
}
