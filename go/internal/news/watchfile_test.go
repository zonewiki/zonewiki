package news

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/content"
	"zonewiki/internal/people"
)

// brokenWatchFile writes user's watch file with text that doesn't read.
func brokenWatchFile(t *testing.T, cn *content.Content, user string) string {
	t.Helper()
	path := filepath.Join(cn.StatePath("watch"), user+".json")
	if err := os.MkdirAll(cn.StatePath("watch"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A key this version doesn't know (written by a newer one) neither refuses
// the file nor is dropped by the next write.
func TestAWatchFilesUnknownKeyIsKept(t *testing.T) {
	t.Parallel()
	wk, _ := newsConfig(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nemail = alice@example.org\n")
	path := brokenWatchFile(t, wk.Content, "alice")
	if err := os.WriteFile(path, []byte(`{"watch": {"notes": 1}, "later": {"a": [1, 2]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.SetMails(wk.Settings(), "alice", []string{"mentioned"})
	b, _ := os.ReadFile(path)
	if w := wk.WatchesOf("alice"); w.Watch["notes"] != 1 || len(w.Mail) != 1 || !strings.Contains(string(b), `"later": {`) {
		t.Errorf("after a write: %+v\n%s", w, b)
	}
}

// Tell names who it couldn't tell, a user whose watch file can't be read,
// and doesn't count them told.
func TestTellNamesWhoItCouldntTell(t *testing.T) {
	t.Parallel()
	wk, _, _ := digestWiki(t)
	if err := wk.GitCommit("bob", "Save roadmap", newsWritePageSaying(t, wk, "roadmap.md", "Q1 and Q2.")); err != nil {
		t.Fatal(err)
	}
	path := brokenWatchFile(t, wk.Content, "alice")
	wk.WatchStore.Lock()
	wk.WatchStore.By = nil // read again, as at a start
	wk.WatchStore.Unlock()
	told, untold, err := wk.TellPage(access.AsUser("bob"), "roadmap", []string{"alice"}, nil, "")
	if err != nil || len(told) != 0 || !slices.Equal(untold, []string{"alice"}) {
		t.Errorf("told %v, not %v: %v", told, untold, err)
	}
	if b, _ := os.ReadFile(path); string(b) != "{not json" {
		t.Errorf("written over: %q", b)
	}
}

// SetMails says when it turned nothing on: the user's watch file can't be
// read, and isn't written over.
func TestSetMailsSaysAWatchFileIsUnread(t *testing.T) {
	t.Parallel()
	wk, _ := newsConfig(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nemail = alice@example.org\n")
	path := brokenWatchFile(t, wk.Content, "alice")
	if wk.SetMails(wk.Settings(), "alice", []string{"mentioned"}) {
		t.Error("saved, with the file unread")
	}
	if b, _ := os.ReadFile(path); string(b) != "{not json" {
		t.Errorf("written over: %q", b)
	}
	if err := os.WriteFile(path, []byte(`{"watch": {"notes": 1}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !wk.SetMails(wk.Settings(), "alice", []string{"mentioned"}) || !wk.SetMails(wk.Settings(), "alice", []string{"mentioned"}) {
		t.Error("refused, with the file mended")
	}
	if w := wk.WatchesOf("alice"); w.Watch["notes"] != 1 || !slices.Equal(w.Mail, []string{"mentioned"}) {
		t.Errorf("after the write: %+v", w)
	}
}

// newsAskWiki: alice in dev and ops, bob in design, carol in dev and
// disabled, dana an admin in no group, vera a viewer in ops (the groups
// product of dev and design, and old of none), frank an editor in no
// group; the space garden, listed, that alice owns and bob writes in, with
// a page; and a clock of the test's own (the wiki's askWiki on opsWiki on
// membersWiki).
func newsAskWiki(t *testing.T) (*newsWiki, *time.Time) {
	t.Helper()
	wk := testNews(t, nil)
	newsWithGroups(t, wk, map[string][]string{"product": {"dev", "design"}, "old": {}}, "alice:dev,ops", "bob:design", "carol:dev", "dana", "vera:ops")
	wk.Settings().Users["dana"].Role = people.RoleAdmin
	wk.Settings().Users["vera"].Role = people.RoleViewer
	wk.Settings().Users["carol"].Disabled = true
	wk.Settings().Users["frank"] = &people.User{Name: "frank"}
	newsWriteSpace(t, wk, "garden", "title = The garden\nmembers = alice:owns, bob:writes\n")
	newsWriteTestPage(t, wk, "spaces/garden/beds.md")
	newsWriteSpace(t, wk, "garden", "title = The garden\nmembers = alice:owns, bob:writes\nlisted = yes\n")
	wk.Settings().ListedSpaces = true
	clock := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	newsSet(t, &wk.Clock, func() time.Time { return clock })
	return wk, &clock
}

// No write of any kind (here the mail a user turns on) writes over a watch
// file that can't be read, losing what it holds: it is refused and logged.
func TestNoWriteGoesOverAWatchFileThatCantBeRead(t *testing.T) {
	t.Parallel()
	wk, _ := newsAskWiki(t)
	broken := filepath.Join(wk.StatePath("watch"), "alice.json")
	if err := os.MkdirAll(wk.StatePath("watch"), 0o700); err != nil {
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
	wk, _ := newsAskWiki(t)
	path := filepath.Join(wk.StatePath("watch"), "alice.json")
	if err := os.MkdirAll(wk.StatePath("watch"), 0o700); err != nil {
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
	wk, _ := newsAskWiki(t)
	wk.WatchesOf("alice") // the files are loaded, alice's isn't there yet
	path := filepath.Join(wk.StatePath("watch"), "alice.json")
	if err := os.MkdirAll(wk.StatePath("watch"), 0o700); err != nil {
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

// A watch file of 0 bytes (a write a crash of the host cut off) is none,
// and the next change writes it; one with anything in it that doesn't
// read stays as it is.
func TestAnEmptyWatchFileIsWrittenOver(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"", " ", "{"} {
		wk := testNews(t, map[string]string{"roadmap": "# Roadmap\n"})
		newsWithUsers(t, wk, "alice")
		path := wk.StatePath("watch", "alice.json")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil || os.WriteFile(path, []byte(text), 0o600) != nil {
			t.Fatal(err)
		}
		wk.SetWatch(access.AsUser("alice"), "roadmap", true)
		_, watched := wk.WatchesOf("alice").Watch["roadmap"]
		b, _ := os.ReadFile(path)
		if written := strings.Contains(string(b), "roadmap"); watched != (text == "") || written != (text == "") {
			t.Errorf("%q: watched %v, the file %q", text, watched, b)
		}
	}
}
