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
	"zonewiki/internal/content"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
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
	wk.TakeSpacesNow()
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
func spaceAskers() map[string]Asker {
	return map[string]Asker{
		"alice": AsUser("alice"), "bob": AsUser("bob"), "carol": AsUser("carol"), "dana": AsUser("dana"),
		"vera": AsUser("vera"), "erin": AsUser("erin"), "frank": AsUser("frank"), "visitor": AsUser(store.Visitor),
		"zonewiki": {}, "stranger": AsUser("stranger"),
	}
}

// inSpace: who of spaceAskers is in the space name, A–Z, each with "!" when
// as its owner.
func inSpace(t *testing.T, wk *Wiki, name string) string {
	t.Helper()
	var out []string
	for who, user := range spaceAskers() {
		switch m := wk.Member(access.SpacePlace(name), user); {
		case m.Owns():
			out = append(out, who+"!")
		case m.In():
			out = append(out, who)
		}
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// Who writes in a space is asked of its list, as who is in it: one it
// takes in to read alone writes nothing there, one it takes in to write or
// to own writes, and the account's role caps what the list says (a viewer
// who owns writes nothing).
func TestWhoWritesInASpaceIsAskedOfItsList(t *testing.T) {
	wk := spacesWiki(t)
	writeSpace(t, wk, "x", "members = frank:owns, alice:reads, bob:writes, vera:owns\n")
	p := access.SpacePlace("x")
	for who, want := range map[string]bool{"alice": false, "bob": true, "frank": true, "vera": false, "dana": false} {
		if got := wk.Writes(p, AsUser(who)); got != want {
			t.Errorf("%s writes in x: %v, want %v", who, got, want)
		}
	}
	if !wk.Sees(p, AsUser("alice")) {
		t.Error("alice, who reads x, doesn't see it")
	}
	// Why not: the place's for who reads there, the account's for a viewer,
	// the connection's for one that only reads, each as one function says.
	for who, want := range map[string]said{
		"alice": msgSpaceReadsOnly.With("x"), "vera": MsgReadOnly.With(),
	} {
		if got := wk.WriteRefused(AsUser(who), p); got.String() != want.String() {
			t.Errorf("%s is told %q, want %q", who, got, want)
		}
	}
	if got := wk.WriteRefused(Asker{Name: "bob", ReadOnly: true}, p); got.String() != MsgReadOnlyConnection.With().String() {
		t.Errorf("bob's connection that only reads is told %q", got)
	}
}

// A task of a space is given to who writes there: one who reads it alone
// is refused, and a task given to them counts as no one's; a list's view
// says who writes in its space (WritersSaid), as its readers still see it.
func TestATaskIsGivenToWhoWritesInItsSpace(t *testing.T) {
	wk := spacesWiki(t)
	writeSpace(t, wk, "x", "members = frank:owns, alice:reads, bob:writes\n")
	writeSpace(t, wk, place.MainSpaceFile, "members = everyone:reads, alice:writes, frank:writes\n")
	owner, label := taskmodel.SpaceOwner("x"), wk.SpaceLabel(access.SpacePlace("x"))
	for who, gone := range map[string]bool{"alice": true, "bob": false, "frank": false, "dana": true} {
		if got := wk.AssigneeGone(&Task{Owner: owner, List: "todo", Assignee: who}); got != gone {
			t.Errorf("a task of x given to %s counts as no one's: %v, want %v", who, got, gone)
		}
	}
	for who, want := range map[string]string{
		"alice": content.MsgTaskAssigneeReads.With("alice", label, "todo").String(),
		"dana":  content.MsgTaskAssigneeNotInGroup.With("dana", label, "todo").String(),
		"bob":   "",
	} {
		task := &Task{Owner: owner, List: "todo"}
		err := wk.ApplyAssignee(AsUser("frank"), task, JSONObj{"assignee": json.RawMessage(`"` + who + `"`)})
		if got := fmt.Sprint(err); want == "" && err != nil || want != "" && got != want {
			t.Errorf("giving a task of x to %s: %v, want %q", who, err, want)
		}
	}
	l := ListInfo{Name: "todo", Owner: owner}
	if got := wk.ListMembers(l); !slices.Equal(got, []string{"alice", "bob", "frank"}) {
		t.Errorf("x's list is seen by %v", got)
	}
	// The main space alike; who writes in each, as the browser is told:
	// by the smaller set, readers in x, writers in the main space.
	main := ListInfo{Name: "todo", Owner: Owner("")}
	if got := fmt.Sprint(wk.WritersSaid(AsUser("frank"))); got != "map[main:{[alice frank] false} x:{[alice] true}]" {
		t.Errorf("who writes, by space: %s", got)
	}
	if !wk.AssigneeGone(&Task{Owner: main.Owner, List: "todo", Assignee: "bob"}) || wk.AssigneeGone(&Task{Owner: main.Owner, List: "todo", Assignee: "alice"}) {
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
	if wk.Sees(access.SpacePlace("recipes"), AsUser("frank")) {
		t.Fatal("taken up before a look")
	}
	if err := os.WriteFile(path, []byte("not a setting\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := wk.Settings()
	wk.BeginRequest()
	wk.ReloadSettings()
	if wk.Settings() != before || wk.Sees(access.SpacePlace("recipes"), AsUser("frank")) {
		t.Error("a change in effect while a request runs")
	}
	wk.EndRequest()
	if !wk.Sees(access.SpacePlace("recipes"), AsUser("frank")) || wk.SettingsError() == "" || wk.Settings().Users["frank"] == nil {
		t.Errorf("after the request: frank in it %v, the settings' error %q", wk.Sees(access.SpacePlace("recipes"), AsUser("frank")), wk.SettingsError())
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
