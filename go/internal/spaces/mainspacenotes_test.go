package spaces

import (
	"os"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// The start says what sign-up and a public wiki come to where nobody is in
// the main space, and only there: a file that is missing or can't be read keeps
// its own warning (of an emptied one the log says so as it is taken up), and a
// list that lets people in needs none.
func TestStartSaysWhatNobodyInMainMeansForNewcomers(t *testing.T) {
	t.Parallel()
	const (
		viewer  = "a new account sees only the spaces that take it in."
		editor  = "a new account sees only its own pages and the spaces that take it in."
		visitor = "ZONE_PUBLIC=view shows visitors nothing but the sign-in page, as nobody is in the main space: only everyone on its member list shows them its pages."
	)
	for _, c := range []struct {
		name, main   string // the main space's file, "none": there is none
		role, public string
		signup       bool
		want         []string
	}{
		{"sign-up", "members =\n", "", "", true, []string{viewer}},
		{"sign-up as editor", "members =\n", "editor", "", true, []string{editor}},
		{"public", "members =\n", "", store.PublicView, false, []string{visitor}},
		{"both", "members =\n", "", store.PublicView, true, []string{viewer, visitor}},
		{"neither", "members =\n", "", "", false, nil},
		{"everyone in it", whoForFirst, "", store.PublicView, true, nil},
		{"its owner alone in it", "members = dana:owns\n", "", store.PublicView, true, nil},
		{"only who is gone in it", "members = gone:owns\n", "", store.PublicView, true, nil},
		{"no file", "none", "", store.PublicView, true, nil},
		{"an emptied file", "", "", store.PublicView, true, nil},
		{"a file that can't be read", "nonsense = 1\n", "", store.PublicView, true, nil},
		{"not named yet", "members =\n", "", store.PublicView, true, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			wk := namingReloadWiki(t)
			if c.name != "not named yet" {
				wk, _ = spacesConfig(t, "base-url = https://wiki.example.org\nsignup-role = "+c.role+"\n"+userSection("dana", "role = admin\n"))
			}
			spacesWriteSpace(t, wk, "main", c.main)
			if c.main == "none" {
				mustDo(t, os.Remove(wk.StatePath(people.SpaceFilesDir, "main")))
				wk.TakeSpacesNow()
			}
			if nobody := wk.Settings().NobodyInMain(); nobody != (c.main == "members =\n") {
				t.Fatalf("nobody is in the main space: %v", nobody)
			}
			wk.Cfg.Signup, wk.Cfg.Mail.Host, wk.Cfg.Public = c.signup, "smtp.example.org", c.public
			lines := strings.Join(wk.SpacesStartLines(), "\n")
			for _, said := range []string{viewer, editor, visitor} {
				if want := strings.Contains(strings.Join(c.want, "\n"), said); strings.Contains(lines, said) != want {
					t.Errorf("says %q: %v, want %v, in\n%s", said, !want, want, lines)
				}
			}
			if fault := c.main == "none" || strings.HasPrefix(c.main, "nonsense"); fault != (strings.Contains(lines, "spaces/main isn't there") || strings.Contains(lines, "spaces/main can't be read")) {
				t.Errorf("warns of the main space's file: %v, want %v, in\n%s", !fault, fault, lines)
			}
		})
	}
}
