package spaces

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/store"
)

// An owner whose watch file can't be written isn't told of an ask, by mail
// neither: it isn't kept, so each further ask would mail them again. Once
// it can be written they are told, once.
func TestAnAskThatCantBeKeptMailsNoOne(t *testing.T) {
	wk, _ := askWiki(t)
	spacesSet(t, &wk.Cfg.Mail, store.MailConfig{Spool: true})
	wk.Settings().Users["alice"].Email = "alice@example.com"
	if !wk.SetMails(wk.Settings(), "alice", []string{"mentioned"}) || !wk.news.Mails(wk.Settings(), "alice", "mentioned") {
		t.Fatal("alice has no mail of mentions")
	}
	path, frank := wk.WatchPath("alice"), access.AsUser("frank")
	blocks := filepath.Join(path, "x") // a folder in the file's place
	if err := errors.Join(os.Remove(path), os.MkdirAll(blocks, 0o755)); err != nil {
		t.Fatal(err)
	}
	ask := func() {
		if err := wk.AskToJoin(frank, "garden"); err != nil {
			t.Fatal(err)
		}
	}
	mails := func() int {
		files, _ := filepath.Glob(filepath.Join(wk.StatePath("outbox"), "*"))
		return len(files)
	}
	ask()
	ask()
	if asksOf(wk, "alice") != 0 {
		t.Error("an ask that isn't in the file is shown")
	}
	if err := errors.Join(os.Remove(blocks), os.Remove(path)); err != nil {
		t.Fatal(err)
	}
	ask()
	ask()
	for end := time.Now().Add(10 * time.Second); mails() == 0 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
	}
	time.Sleep(50 * time.Millisecond) // one sent wrongly goes out beside it
	if n := mails(); n != 1 || asksOf(wk, "alice") != 1 {
		t.Errorf("%d mails, %d asks, want one each", n, asksOf(wk, "alice"))
	}
}
