package wiki_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki/wikitest"
)

// A sign-up link sent twice at once (two tabs, two names): the first
// makes its user and spends the link, the second makes none, as it is
// asked again at its write whether the link is still there.
func TestASignupLinkSpentMeanwhileMakesNoSecondUser(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+
		"\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\nrole = admin\n")
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	if err := wk.Spaces.ChangeSettings("bob", func(f *settingsfile.File) error { f.Set("", "base-url", "https://wiki.example.org"); return nil }); err != nil {
		t.Errorf("swap: %v", err)
	}
	wk.Store.Cfg.Signup, wk.Store.Cfg.Mail = true, store.MailConfig{Spool: true}
	if err := wk.Spaces.MailSignup(wk.Store.Settings(), "eve@example.org"); err != nil {
		t.Fatal(err)
	}
	outbox := filepath.Join(wk.Store.Cfg.Data, ".zone", "outbox")
	files, _ := os.ReadDir(outbox)
	if len(files) != 1 {
		t.Fatalf("%d mails", len(files))
	}
	b, _ := os.ReadFile(filepath.Join(outbox, files[0].Name()))
	token := regexp.MustCompile(`/welcome/([0-9a-f]{64})`).FindStringSubmatch(string(b))
	if token == nil {
		t.Fatalf("no link in %s", b)
	}
	link, err := wk.Spaces.FindLink(token[1])
	if link == nil {
		t.Fatalf("no link stored: %v", err)
	}
	if _, _, err := wk.Spaces.UseSignup(link, "eve", "eve-pw-12"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := wk.Spaces.UseSignup(link, "mallory", "mallory-pw-12"); err == nil || wk.Store.Settings().Users["mallory"] != nil {
		t.Errorf("a spent sign-up link made a second user (%v)", err)
	}
}
