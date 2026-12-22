package web

import (
	"bytes"
	"strings"
	"testing"

	"zonewiki/internal/people"
)

// The folder hints of import.html and new.html, which the funcs
// spaceFolder, userFolder and privateSpaceFolder hand in from place, and
// of users.html, which its view hands in, read as the folders they name: each argument in its place (a private
// space's user before its name), the user mark escaped like the rest.
func TestTemplateFolderHintsNameTheFolders(t *testing.T) {
	sh := &pageShell{User: "alice", SpaceLabels: map[string]string{"dev": "Dev"}, MainLabel: "Everyone"}
	for _, c := range []struct {
		name string
		data viewData
		want []string
	}{
		{"import.html", &importView{Main: true, Groups: []string{"dev"}, PrivateSpaces: []people.Space{{Name: "journal", Title: "Journal"}}},
			[]string{"its members see the pages (spaces/dev/)", "your private pages (spaces/~/alice/)", "only you (spaces/~/alice/journal/)"}},
		{"import.html", &importView{Main: true},
			[]string{"only you see them (in spaces/~/alice/)"}},
		{"new.html", &newPageView{Main: true, Groups: []string{"dev"}},
			[]string{"its members see it (in spaces/dev/)", "Only you (in spaces/~/alice/)"}},
		{"new.html", &newPageView{Main: true},
			[]string{"only you see it (in spaces/~/alice/)"}},
		{"users.html", &usersView{Users: []userRow{{Name: "bob", Private: true, PrivateFolder: "spaces/~/bob"}}, UsersFolder: "spaces/~", Stray: []string{"spaces/~/gone"}},
			[]string{"in <code>spaces/~/bob/</code>, seen by no one", "A folder <code>spaces/~/&lt;name&gt;/</code> is for"}},
	} {
		c.data.setShell(sh)
		var b bytes.Buffer
		if err := views[c.name].ExecuteTemplate(&b, "body", c.data); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		for _, want := range c.want {
			if !strings.Contains(b.String(), want) {
				t.Errorf("%s: no %q in\n%s", c.name, want, b.String())
			}
		}
	}
}
