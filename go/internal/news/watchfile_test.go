package news

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/content"
	"zonewiki/internal/people"
)

// brokenWatchFile writes user's watch file with text that doesn't read.
func brokenWatchFile(t *testing.T, cn *content.Content, user string) string {
	t.Helper()
	path := filepath.Join(cn.WatchDir(), user+".json")
	if err := os.MkdirAll(cn.WatchDir(), 0o700); err != nil {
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
