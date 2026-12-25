package access

import (
	"os"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
)

// Where the last line of .zone/spaces.log was cut off (a full disk, a
// kill), wherever in it, the next change starts a line of its own: the
// lines before and after are whole, and of the cut one nothing is lost
// that was there. A whole last line gets no blank line after it.
func TestASpacesLogLineStartsAfterACutOne(t *testing.T) {
	t.Parallel()
	const before = `{"at":"2026-12-01T10:00:00Z","by":"alice","space":"garden","added":["bob:writes"]}` + "\n"
	const cut = `{"at":"2026-12-02T10:00:00Z","by":"alice","space":"garden","title":"Gemüse"}`
	inChar := strings.Index(cut, "ü") + 1
	for name, c := range map[string]struct{ last, glue string }{
		"no log yet":            {"", ""},
		"whole":                 {cut + "\n", ""},
		"but its newline":       {cut, "\n"},
		"after its first byte":  {cut[:1], "\n"},
		"in a key":              {cut[:4], "\n"},
		"in the time":           {cut[:15], "\n"},
		"in the title":          {cut[:inChar-2], "\n"},
		"within a character":    {cut[:inChar], "\n"},
		"before the last brace": {cut[:len(cut)-1], "\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ac := spacesWiki(t)
			writeSpace(t, ac, "garden", "members = alice:owns\n")
			clock(t, ac, mustTime(t, "2026-12-03T10:00:00Z"))
			old := before + c.last
			if name == "no log yet" {
				old = ""
			}
			if err := os.WriteFile(ac.StatePath(people.SpacesLogName), []byte(old), 0o600); err != nil {
				t.Fatal(err)
			}
			for _, title := range []string{"First", "Second"} {
				if err := ac.SetSpaceTitle("alice", "garden", title, nil); err != nil {
					t.Fatal(err)
				}
			}
			line := `{"at":"2026-12-03T10:00:00Z","by":"alice","space":"garden","title":`
			want := old + c.glue + line + `"First"}` + "\n" + line + `"Second"}` + "\n"
			if got := plaintest.FileText(t, ac.StatePath(people.SpacesLogName)); got != want {
				t.Errorf("the log:\n%q\nwant\n%q", got, want)
			}
		})
	}
}
