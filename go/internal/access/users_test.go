package access

// The roles a settings file gives, as access reads them (IsViewer) beside
// the people's own answers (test moved from the wiki's configfile_test.go).

import (
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
)

// movedMustParse, a copy of wikitest.MustParse: the settings file text
// parsed, or the test ends.
func movedMustParse(t *testing.T, text string) *settingsfile.File {
	t.Helper()
	f, err := people.ParseConfig(text)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestRolesInTheFile(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	hash := people.HashPassword("p")
	f, err := people.ParseConfig("[user a]\npassword = " + hash + "\nrole = Admin\n\n[user b]\npassword = " + hash +
		"\ndisabled = yes\n\n[user c]\npassword = " + hash + "\nrole = viewer\n")
	if err != nil {
		t.Fatal(err)
	}
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	if !s.IsAdmin("a") || s.IsAdmin("b") || s.Users["b"].Role != people.RoleEditor || !s.Users["b"].Disabled ||
		!ac.IsViewer(s, "c") || ac.IsViewer(s, "a") || !s.HasAdmin() {
		t.Errorf("%+v %+v %+v", s.Users["a"], s.Users["b"], s.Users["c"])
	}
	for text, want := range map[string]string{
		"[user a]\npassword = " + hash + "\nrole = boss\n":                                                                   "line 3: a's role boss isn't one",
		"[user a]\npassword = " + hash + "\ndisabled = maybe\n":                                                              "line 3: a's disabled = maybe isn't yes or no",
		"[user a]\npassword = " + hash + "\nshared = maybe\n":                                                                "line 3: a's shared = maybe isn't yes or no",
		"[user a]\npassword = " + hash + "\nrole = admin\n\n[user d]\npassword = " + hash + "\nrole = admin\nshared = yes\n": "line 8: d is shared and an admin",
		"role = admin\n": `"role" isn't a setting Zonewiki knows`,
	} {
		f, err := people.ParseConfig(text)
		if err == nil {
			_, err = people.LoadSettings(f)
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", text, err)
		}
	}
	// A disabled admin is no admin: KeepsAdmin counts the enabled ones.
	old, _ := people.LoadSettings(movedMustParse(t, "[user a]\npassword = "+hash+"\nrole = admin\n"))
	now, _ := people.LoadSettings(movedMustParse(t, "[user a]\npassword = "+hash+"\nrole = admin\ndisabled = yes\n"))
	if people.KeepsAdmin(old, now) == nil || people.KeepsAdmin(old, &people.Settings{}) != nil {
		t.Error("KeepsAdmin")
	}
	if got := people.SettingsChange(old, now); got != "Change settings: disable a" {
		t.Errorf("change: %q", got)
	}
	// A shared account: said in the file, and in what a change is called.
	one, _ := people.LoadSettings(movedMustParse(t, "[user a]\npassword = "+hash+"\nrole = admin\n\n[user d]\npassword = "+hash+"\n"))
	many, _ := people.LoadSettings(movedMustParse(t, "[user a]\npassword = "+hash+"\nrole = admin\n\n[user d]\npassword = "+hash+"\nshared = Yes\n"))
	if one.SharedAccount("d") || !many.SharedAccount("d") || many.SharedAccount("a") || many.SharedAccount("nobody") {
		t.Error("SharedAccount")
	}
	if got := people.SettingsChange(one, many); got != "Change settings: d is shared" {
		t.Errorf("change to shared: %q", got)
	}
	if got := people.SettingsChange(many, one); got != "Change settings: d is no longer shared" {
		t.Errorf("change from shared: %q", got)
	}
}

// Who has My tasks: an admin and an editor; a viewer, the visitor (of a
// wiki public to edit too), Zonewiki itself, a name the settings don't
// know and a role access doesn't know have none (HasMyTasks fails closed).
func TestHasMyTasksIsAnAdminsOrAnEditors(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	hash := people.HashPassword("p")
	s, err := people.LoadSettings(movedMustParse(t, "[user a]\npassword = "+hash+"\nrole = admin\n\n[user e]\npassword = "+hash+
		"\n\n[user v]\npassword = "+hash+"\nrole = viewer\n"))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"a": true, "e": true, "v": false, store.Visitor: false, "": false, "nobody": false} {
		if got := ac.HasMyTasks(s, name); got != want {
			t.Errorf("%q has My tasks: %v", name, got)
		}
	}
	s.Users["e"].Role = "boss" // a role written past the file's check
	if ac.HasMyTasks(s, "e") {
		t.Error("an unknown role has My tasks")
	}
	ac.Cfg.Public = store.PublicEdit
	if ac.HasMyTasks(s, store.Visitor) {
		t.Error("the visitor of a wiki public to edit has My tasks")
	}
}
