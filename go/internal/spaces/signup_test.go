package spaces

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/store/storetest"
)

func TestSignupSettings(t *testing.T) {
	t.Parallel()
	hash := people.HashPassword("p")
	s, err := people.LoadSettings(spacesMustParse(t, "signup-domains = Example.org, @b.net\nsignup-role = Editor\n"+
		"signup-approval = yes\n[user a]\npassword = "+hash+"\nemail = A@Example.org\npending = yes\n"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(s.SignupDomains, " ") != "example.org b.net" || s.SignupRole != people.RoleEditor || !s.SignupApproval {
		t.Errorf("%+v", s)
	}
	if u := s.Users["a"]; !u.Pending || !u.Disabled || u.Email != "a@example.org" {
		t.Errorf("%+v", u)
	}
	if s.UserByEmail("a@example.org") == nil || s.UserByEmail("b@example.org") != nil {
		t.Error("UserByEmail")
	}
	if !DomainAllowed(s, "x@b.net") || DomainAllowed(s, "x@c.net") || DomainAllowed(s, "x@sub.example.org") {
		t.Error("DomainAllowed")
	}
	if d, _ := people.LoadSettings(spacesMustParse(t, "")); d.SignupRole != people.RoleViewer || d.SignupApproval || d.SignupDomains != nil {
		t.Errorf("defaults: %+v", d)
	}
	for text, want := range map[string]string{
		"signup-role = admin\n":                               "signup-role = admin isn't a role sign-up gives",
		"signup-approval = maybe\n":                           "signup-approval = maybe isn't yes or no",
		"signup-domains = example\n":                          "example isn't a mail domain",
		"[user a]\npassword = " + hash + "\npending = soon\n": "a's pending = soon isn't yes or no",
		"[user a]\npassword = " + hash + "\nemail = nope\n":   "a's email nope isn't a mail address",
	} {
		if _, err := people.LoadSettings(spacesMustParse(t, text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", text, err)
		}
	}
	// Approving: pending and disabled both go.
	old, _ := people.LoadSettings(spacesMustParse(t, "[user a]\npassword = "+hash+"\npending = yes\n"))
	now, _ := people.LoadSettings(spacesMustParse(t, "[user a]\npassword = "+hash+"\n"))
	if got := people.SettingsChange(old, now); got != "Change settings: approve a" {
		t.Errorf("change: %q", got)
	}
}

// A name whose folder lies under ~/ (a removed user's, whose space no
// store of the settings is of) is no name to sign up under: whoever took
// it would be handed the pages in it.
func TestANameWhoseFolderIsLeftIsNoNewUsers(t *testing.T) {
	t.Parallel()
	spacesOnDiskOnly(t, "a folder no store keeps")
	wk := spacesSpacesWiki(t)
	spacesByHand(t, wk, layouttest.Own("gone", "diary.md"), "# Diary\n")
	if !wk.userNameHasHistory("gone") {
		t.Error("gone, whose personal space lies on disk, is free to sign up under")
	}
	if wk.userNameHasHistory("nobody") {
		t.Error("a name nothing is of is taken: the test asks nothing")
	}
}

// A name whose personal space is gone but under which a private space's
// page lies or lay is no new user's either: whoever took it would be
// handed the private space. On git the folder lies there with no store
// kept in it; on SQLite, which has no folder on disk, the database's pages
// and versions answer.
func TestANameWhosePrivateSpaceIsLeftIsNoNewUsers(t *testing.T) {
	wk := spacesSpacesWiki(t)
	if wk.userNameHasHistory("gone") {
		t.Fatal("taken before anything is of the name")
	}
	if !storetest.KeptWhole() { // there before the page, so no store is made of it (spacesByHandRepo)
		if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, filepath.FromSlash(layouttest.Private("gone", "journal"))), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	spacesByHand(t, wk, layouttest.Private("gone", "journal", "diary.md"), "# Diary\n")
	if !wk.userNameHasHistory("gone") {
		t.Error("gone, whose private space lies there, is free to sign up under")
	}
	if wk.userNameHasHistory("nobody") {
		t.Error("a name nothing is of is taken: the test asks nothing")
	}
}

// A name with a private space's file alone, made and never written to, so
// with no folder, is no new user's: whoever took it would be handed the
// space with its title.
func TestANameWhosePrivateSpacesFileIsLeftIsNoNewUsers(t *testing.T) {
	wk := spacesSpacesWiki(t)
	if wk.userNameHasHistory("fay") {
		t.Fatal("taken before anything is of the name")
	}
	spaceFileAlone(t, wk, "~fay/journal", "title = Secret title\n")
	if !wk.userNameHasHistory("fay") {
		t.Error("fay, whose private space's file is there, is free to sign up under")
	}
	if wk.userNameHasHistory("nobody") {
		t.Error("a name nothing is of is taken: the test asks nothing")
	}
}
