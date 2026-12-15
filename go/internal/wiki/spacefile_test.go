package wiki

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasks"
)

// spacesWiki: membersWiki (alice in dev and ops, so in product; bob in
// design, so in product; carol in dev, disabled; dana an admin in no
// group; vera a viewer in ops), with erin, who waits for approval and is in
// dev, and frank, an editor in no group; each group's space as the
// fixtures write it (@<group>:writes).
func spacesWiki(t *testing.T) *Wiki {
	t.Helper()
	wk := membersWiki(t)
	s := wk.Settings()
	s.Users["erin"] = &User{Name: "erin", Groups: []string{"dev"}, Disabled: true, Pending: true}
	s.Users["frank"] = &User{Name: "frank"}
	s.JoinGroups()
	return wk
}

// writeSpace: the space name's file is text, written past Zonewiki and
// taken up as a running Zonewiki takes it up between requests.
func writeSpace(t *testing.T, wk *Wiki, name, text string) {
	t.Helper()
	p := wk.StatePath(people.SpaceFilesDir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.Access.TakeSpacesNow()
}

// stderrOf: what f writes on standard error, Zonewiki's log among it.
// It swaps os.Stderr, the process's: never from a test that runs in parallel,
// or the log of another test races with the swap.
func stderrOf(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stderr
	os.Stderr = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	f()
	os.Stderr = was
	w.Close()
	return <-done
}

// spaceAskers: who asks, by a name for the tables.
func spaceAskers() map[string]access.Asker {
	return map[string]access.Asker{
		"alice": access.AsUser("alice"), "bob": access.AsUser("bob"), "carol": access.AsUser("carol"), "dana": access.AsUser("dana"),
		"vera": access.AsUser("vera"), "erin": access.AsUser("erin"), "frank": access.AsUser("frank"), "visitor": access.AsUser(store.Visitor),
		"zonewiki": {}, "stranger": access.AsUser("stranger"),
	}
}

// inSpace: who of spaceAskers is in the space name, A–Z, each with "!" when
// as its owner.
func inSpace(t *testing.T, wk *Wiki, name string) string {
	t.Helper()
	var out []string
	for who, user := range spaceAskers() {
		switch m := wk.Access.Member(access.SpacePlace(name), user); {
		case m.Owns():
			out = append(out, who+"!")
		case m.In():
			out = append(out, who)
		}
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// A task of a space is given to who writes there: one who reads it alone
// is refused, and a task given to them counts as no one's; a list's view
// says who writes in its space (WritersSaid), as its readers still see it.
func TestATaskIsGivenToWhoWritesInItsSpace(t *testing.T) {
	wk := spacesWiki(t)
	writeSpace(t, wk, "x", "members = frank:owns, alice:reads, bob:writes\n")
	writeSpace(t, wk, place.MainSpaceFile, "members = everyone:reads, alice:writes, frank:writes\n")
	owner, label := taskmodel.SpaceOwner("x"), wk.Access.SpaceLabel(access.SpacePlace("x"))
	for who, gone := range map[string]bool{"alice": true, "bob": false, "frank": false, "dana": true} {
		if got := wk.Tasks.AssigneeGone(&access.Task{Owner: owner, List: "todo", Assignee: who}); got != gone {
			t.Errorf("a task of x given to %s counts as no one's: %v, want %v", who, got, gone)
		}
	}
	for who, want := range map[string]string{
		"alice": tasks.MsgTaskAssigneeReads.With("alice", label, "todo").String(),
		"dana":  tasks.MsgTaskAssigneeNotInGroup.With("dana", label, "todo").String(),
		"bob":   "",
	} {
		task := &access.Task{Owner: owner, List: "todo"}
		err := wk.Tasks.ApplyAssignee(access.AsUser("frank"), task, JSONObj{"assignee": json.RawMessage(`"` + who + `"`)})
		if got := fmt.Sprint(err); want == "" && err != nil || want != "" && got != want {
			t.Errorf("giving a task of x to %s: %v, want %q", who, err, want)
		}
	}
	l := ListInfo{Name: "todo", Owner: owner}
	if got := wk.Access.ListMembers(l); !slices.Equal(got, []string{"alice", "bob", "frank"}) {
		t.Errorf("x's list is seen by %v", got)
	}
	// The main space alike; who writes in each, as the browser is told:
	// by the smaller set, readers in x, writers in the main space.
	main := ListInfo{Name: "todo", Owner: access.Owner("")}
	if got := fmt.Sprint(wk.Access.WritersSaid(access.AsUser("frank"))); got != "map[main:{[alice frank] false} x:{[alice] true}]" {
		t.Errorf("who writes, by space: %s", got)
	}
	if !wk.Tasks.AssigneeGone(&access.Task{Owner: main.Owner, List: "todo", Assignee: "bob"}) || wk.Tasks.AssigneeGone(&access.Task{Owner: main.Owner, List: "todo", Assignee: "alice"}) {
		t.Error("a task of the main space given to bob, who reads it alone, is his")
	}
}

// A changed space's file is taken up at the next look of a request,
// between requests, without the settings file read again: a settings file
// with an error meanwhile keeps the settings from before and holds no
// space's change back.
func TestASpacesFileIsTakenUpBetweenRequests(t *testing.T) {
	t.Parallel()
	wk, path := configWiki(t, "[user frank]\npassword = "+people.HashPassword("pw")+"\n")
	p := wk.StatePath(people.SpaceFilesDir, "recipes")
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	if err := os.WriteFile(p, []byte("members = frank\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if wk.Access.Sees(access.SpacePlace("recipes"), access.AsUser("frank")) {
		t.Fatal("taken up before a look")
	}
	if err := os.WriteFile(path, []byte("not a setting\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := wk.Settings()
	wk.BeginRequest()
	wk.Spaces.ReloadSettings()
	if wk.Settings() != before || wk.Access.Sees(access.SpacePlace("recipes"), access.AsUser("frank")) {
		t.Error("a change in effect while a request runs")
	}
	wk.EndRequest()
	if !wk.Access.Sees(access.SpacePlace("recipes"), access.AsUser("frank")) || wk.SettingsError() == "" || wk.Settings().Users["frank"] == nil {
		t.Errorf("after the request: frank in it %v, the settings' error %q", wk.Access.Sees(access.SpacePlace("recipes"), access.AsUser("frank")), wk.SettingsError())
	}
	if !wk.Settings().SameFile(before) {
		t.Error("the settings file was read again")
	}
}

// writePages: pages "# P" at these slugs.
func writePages(t *testing.T, wk *Wiki, slugs ...string) {
	t.Helper()
	for _, s := range slugs {
		writeTestPage(t, wk, s+".md")
	}
}
