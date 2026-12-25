package spaces

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/plaintest"
)

// A list of a made space that is no group's names carol its owner: a
// stranger doesn't sign up as carol, nor while that file can't be read,
// nor once the space is closed (it may be opened again), by a task of it
// neither.
func TestASignupNameIsTakenByAListOfAMadeSpace(t *testing.T) {
	for _, c := range []struct {
		name, text string
		closed     bool
	}{
		{"names nora", `{"lists":[{"id":"l1","name":"Beds","owners":["nora"]}]}`, false},
		{"can't be read", `{"lists":`, false},
		{"names nora in a closed space", `{"lists":[{"id":"l1","name":"Beds","owners":["nora"]}]}`, true},
		{"names nora in a task of a closed space", "", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			wk := spacesOpsWiki(t)
			if _, err := wk.MakeSpaceOp(access.AsUser("alice"), "shed", "", nil); err != nil {
				t.Fatal(err)
			}
			spacesWriteTestPage(t, wk, layouttest.Space("shed", "tools.md"))
			if wk.userNameHasHistory("nora") {
				t.Fatal("nora is taken before anything names them")
			}
			file, text := "lists.json", c.text
			if text == "" {
				file, text = "tasks.json", `[{"id":"t1","title":"Water","assignee":"nora","created_at":"2026-01-01T00:00:00Z"}]`
			}
			spacesByHand(t, wk, layouttest.Space("shed", "_tasks/"+file), text)
			if c.closed {
				if err := spacesEndIt(t, wk, access.AsUser("alice"), "shed"); err != nil {
					t.Fatal(err)
				}
			}
			taken := false
			logged := plaintest.StderrOf(t, func() { taken = wk.userNameHasHistory("nora") })
			if !taken {
				t.Error("nora is free to a stranger")
			}
			if said := strings.Contains(logged, "sign-up: whether nora is named in a task list can't be told, so the name is taken: "); said != (c.name == "can't be read") {
				t.Errorf("log: %q", logged)
			}
		})
	}
}

// A folder at the wiki's top that is no space (no space's file) holds no
// one's tasks: it takes no name from a sign-up.
func TestASignupNameIsFreeBesideAStrayFolder(t *testing.T) {
	wk := spacesOpsWiki(t)
	page := filepath.Join(wk.Cfg.Data, "leftover", "p.md")
	if err := os.MkdirAll(filepath.Dir(page), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(page, []byte("# P\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if wk.userNameHasHistory("nora") {
		t.Error("a stray folder takes every name")
	}
}
