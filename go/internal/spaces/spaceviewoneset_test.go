package spaces

import (
	"context"
	"errors"
	"os"
	"slices"
	"sync"
	"syscall"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
)

// walkedCtx: a request's context that runs walked once, the first time it
// is asked anything: as the wiki's pages are listed for the request.
type walkedCtx struct {
	context.Context
	once   *sync.Once
	walked func()
}

func (c walkedCtx) Done() <-chan struct{} { c.once.Do(c.walked); return c.Context.Done() }
func (c walkedCtx) Err() error            { c.once.Do(c.walked); return c.Context.Err() }
func (c walkedCtx) Value(key any) any     { c.once.Do(c.walked); return c.Context.Value(key) }

// The Spaces page's rows are of one set of the settings: who a change takes
// off a space, closed or not, or makes no admin any more, reads nothing of
// what it is from that change on, though it comes while the rows are made.
// An admin's row (EverySpace) is held by each row's own question (AdminAt)
// here: between that question and the row nothing runs a test could change
// the settings from.
func TestTheSpacesPagesRowsAreOfOneSet(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		before, after string // the space recipes' file
		demoted       bool   // the change makes bob, an admin until then, none
		rows          func(wk *spacesTestWiki, rq *shared.Req) []SpaceShown
	}{
		"a space of theirs": {"title = Soups\nmembers = alice:owns, bob:writes\n", "title = Secret now\nmembers = alice:owns, dana:writes\n", false,
			func(wk *spacesTestWiki, rq *shared.Req) []SpaceShown { return wk.SpacesOf(rq) }},
		"a closed one they own": {"title = Soups\nmembers = alice:owns, bob:owns\nended = yes\n", "title = Secret now\nmembers = alice:owns, dana:writes\nended = yes\n", false,
			func(wk *spacesTestWiki, rq *shared.Req) []SpaceShown { return wk.EndedSpaces(rq) }},
		"an admin's": {"title = Soups\nmembers = alice:owns\n", "title = Secret now\nmembers = alice:owns, dana:writes\n", true,
			func(wk *spacesTestWiki, rq *shared.Req) []SpaceShown { return wk.EverySpace(rq) }},
	} {
		role := map[bool]string{true: "role = admin\n"}
		users := func(bob string) string {
			return userSection("alice", "") + userSection("bob", bob) + userSection("dana", "role = admin\n")
		}
		wk, path := spacesConfig(t, users(role[c.demoted]))
		spacesWriteSpace(t, wk, "recipes", c.before)
		titles := func(ctx context.Context) (all []string) {
			for _, sp := range c.rows(wk, &shared.Req{User: access.AsUser("bob"), Ctx: ctx}) {
				if sp.Name == "recipes" {
					all = append(all, sp.Title)
				}
			}
			return all
		}
		if got := titles(context.Background()); len(got) != 1 || got[0] != "Soups" {
			t.Fatalf("%s: bob is shown %q before the change", name, got)
		}
		changed := false
		got := titles(walkedCtx{context.Background(), &sync.Once{}, func() {
			if changed = true; c.demoted {
				writeSettings(t, wk, path, users(""))
			}
			spacesWriteSpace(t, wk, "recipes", c.after)
		}})
		if !changed {
			t.Fatalf("%s: nothing changed while the rows were made: the test sees nothing", name)
		}
		if len(got) != 0 {
			t.Errorf("%s: bob is shown %q", name, got)
		}
	}
}

// Who is taken off a space while its changes are read is told none of them.
func TestASpacesChangesAreOfOneSet(t *testing.T) {
	t.Parallel()
	wk, _ := heldWiki(t)
	log := wk.StatePath(people.SpacesLogName)
	if err := os.Remove(log); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(log, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { // the log opened for reading is where the change comes
		f, err := os.OpenFile(log, os.O_WRONLY, 0)
		if err == nil {
			spacesWriteSpace(t, wk, "recipes", "members = alice:owns, dana:writes\n")
			_, err = f.WriteString(`{"at":"2026-12-01T10:00:00Z","by":"alice","space":"recipes","added":["dana:writes"],"removed":["bob:writes"]}` + "\n")
			err = errors.Join(err, f.Close())
		}
		done <- err
	}()
	got, _ := wk.SpacesChanges(access.AsUser("bob"), "recipes")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("bob, taken off, is told %+v", got)
	}
}

// What the Groups page names of a group's spaces is of the set its reader is
// asked under: never the title a space they were in has only since. (For an
// asker under none it is the set it begins with; nothing runs within it a
// test could change the settings from.)
func TestAGroupsSpacesAreNamedUnderOneSet(t *testing.T) {
	t.Parallel()
	wk, _ := spacesConfig(t, userSection("alice", "")+userSection("bob", "groups = cooks\n")+userSection("dana", "role = admin\n"))
	spacesWriteSpace(t, wk, "recipes", "title = Soups\nmembers = alice:owns, bob:reads, @cooks:reads\n")
	bob := access.AsUser("bob")
	bob.Under = wk.Settings()
	spacesWriteSpace(t, wk, "recipes", "title = Secret now\nmembers = alice:owns, @cooks:reads\n")
	if got := wk.GroupSpacesSeen(bob, "cooks"); !slices.Contains(got, "Soups") || slices.Contains(got, "Secret now") {
		t.Errorf("under the settings before: %q", got)
	}
	if got := wk.GroupSpacesSeen(access.AsUser("bob"), "cooks"); !slices.Contains(got, "Secret now") {
		t.Errorf("in effect: %q", got)
	}
}
