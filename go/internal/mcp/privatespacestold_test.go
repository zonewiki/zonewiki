package mcp

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// privateToldMake: a private space of user's of that name, made as the
// Spaces page makes one.
func privateToldMake(t *testing.T, wk *wiki.Wiki, user, name string) {
	t.Helper()
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Spaces.MakePrivateSpaceOp(ph, access.AsUser(user), name, ""); err != nil {
			t.Fatal(err)
		}
	})
}

// privateToldLog: what f writes on stderr, the log.
func privateToldLog(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stderr
	os.Stderr = w
	defer func() { os.Stderr = was }()
	f()
	w.Close()
	b, _ := io.ReadAll(r)
	return string(b)
}

// The instructions name the user's other private spaces beside their own
// folder, seen by them alone, with what the connection may do there; no
// one else (another user, an admin, a visitor, a connection not given
// Private) is told of them: what they read is the same as before the
// spaces were made. One removed is named no more.
func TestTheInstructionsNameTheUsersPrivateSpaces(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob", "root:dev", "carol")
	wk.Store.Settings().Users["root"].Role = people.RoleAdmin
	if !wk.Store.Settings().IsAdmin("root") {
		t.Fatal("root is no admin")
	}
	tl := toolsFor(wk)
	dev, main := []string{"dev"}, []string{"main"}
	others := map[string]asker.Asker{
		"another user": access.AsUser("bob"), "an admin": access.AsUser("root"), "a visitor": access.AsUser(store.Visitor), "no user": {},
		"no Private":                 access.Less{NoPrivate: true}.Asker("alice"),
		"narrowed to dev":            access.Less{NoPrivate: true, Spaces: &dev}.Asker("alice"),
		"narrowed to the main space": access.Less{NoPrivate: true, Spaces: &main}.Asker("alice"),
		"given no space":             access.Less{NoPrivate: true, Spaces: &[]string{}}.Asker("alice"),
	}
	told := func(who asker.Asker) string {
		return tl.instructionsWithGuide(who) + tl.NotYours("main/x", who) + tl.NotYours("~/alice/journal/x", who)
	}
	before := map[string]string{}
	for name, who := range others {
		before[name] = told(who)
	}
	privateToldMake(t, wk, "alice", "papers")
	privateToldMake(t, wk, "alice", "journal")
	privateToldMake(t, wk, "carol", "diary")
	for name, who := range others {
		if got := told(who); got != before[name] || strings.Contains(tl.GroupsNote(who), "journal") {
			t.Errorf("%s is told of alice's private spaces: %q, before them %q", name, got, before[name])
		}
	}
	const hers = "~/alice/home/, ~/alice/journal/, ~/alice/papers/"
	for _, c := range []struct {
		name string
		who  asker.Asker
		want string
	}{
		{"alice", access.AsUser("alice"), "who sees it: " + hers + " only this user, dev/ the people in that space, anywhere else everyone"},
		{"alice, only reading", access.Less{ReadOnly: true}.Asker("alice"), " Here the user only reads " + hers + ", dev/, the main space: nothing can be written"},
		{"alice, given her Private and dev", access.Less{Spaces: &dev}.Asker("alice"), "Only these spaces are reached here: " + hers + ", dev/. The main space"},
		{"carol, in no made space", access.AsUser("carol"), "who sees it: ~/carol/home/, ~/carol/diary/ only this user, anywhere else everyone"},
	} {
		if note := tl.GroupsNote(c.who); !strings.Contains(note, c.want) || !strings.Contains(tl.instructionsWithGuide(c.who), note) {
			t.Errorf("%s: %q, want %q", c.name, note, c.want)
		}
	}
	alice := access.AsUser("alice")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		var ask *shared.AskError
		err := wk.Spaces.RemovePrivateSpaceOp(ph, alice, "papers", "")
		if errors.As(err, &ask) {
			err = wk.Spaces.RemovePrivateSpaceOp(ph, alice, "papers", ask.Digest())
		}
		if err != nil {
			t.Fatal(err)
		}
	})
	if note := tl.GroupsNote(alice); strings.Contains(note, "papers") || !strings.Contains(note, "~/alice/journal/") {
		t.Errorf("papers removed: %q", note)
	}
}

// A private space's file that can't be read, and then the folder of them
// all, is said in the log, and what it would name is left out, never
// guessed: the rest is told as it is.
func TestTheInstructionsLeaveOutAPrivateSpaceThatCantBeRead(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\ngroups = dev\n")
	for _, name := range []string{"journal", "papers"} {
		privateToldMake(t, wk, "alice", name)
	}
	tl, alice := toolsFor(wk), access.AsUser("alice")
	if note := tl.GroupsNote(alice); !strings.Contains(note, "~/alice/papers/") {
		t.Fatalf("papers isn't named while it is read: %q", note)
	}
	dir := filepath.Join(store.StateDirIn(wk.Store.Cfg.Data), people.SpaceFilesDir)
	if err := os.WriteFile(filepath.Join(dir, "~alice", "papers"), []byte("[broken\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	log := privateToldLog(t, wk.Spaces.ReloadSettings)
	if note := tl.GroupsNote(alice); !strings.Contains(log, "papers") || strings.Contains(note, "papers") || !strings.Contains(note, "~/alice/home/, ~/alice/journal/ only this user") {
		t.Errorf("papers' file broken: %q, the log %q", note, log)
	}
	if err := os.Rename(dir, dir+"-aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("x"), 0o600); err != nil { // no folder: it can't be listed
		t.Fatal(err)
	}
	log = privateToldLog(t, wk.Spaces.ReloadSettings)
	if got := tl.yourSpaces(alice, true); !strings.Contains(log, "can't be read") || len(got) != 1 || got[0].name != "~/alice/home/" {
		t.Errorf("the listing failed: %+v, the log %q; want her own folder alone", got, log)
	}
}

// Many private spaces are each named once, by the folder alone.
func TestManyPrivateSpacesAreNamedOnce(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev")
	var folders []string
	for i := range 20 {
		name := fmt.Sprintf("p%02d", i)
		privateToldMake(t, wk, "alice", name)
		folders = append(folders, "~/alice/"+name+"/")
	}
	want := "who sees it: ~/alice/home/, " + strings.Join(folders, ", ") + " only this user, dev/ the people"
	if note := toolsFor(wk).GroupsNote(access.AsUser("alice")); !strings.Contains(note, want) || strings.Count(note, "~/alice/") != 21 {
		t.Errorf("%q, want each folder once: %q", note, want)
	}
}
