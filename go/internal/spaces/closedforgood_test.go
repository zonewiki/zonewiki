package spaces

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
)

// shedWiki: spacesWiki with the space shed, alice its one entry,
// owning, holding the page beds, which plan in it and alice's notes in
// her personal space link to.
func shedWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := spacesSpacesWiki(t)
	spacesWriteSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns\n")
	for rel, text := range map[string]string{layouttest.Space("shed", "beds.md"): "# P\n", layouttest.Space("shed", "plan.md"): "# Plan\n\n[[/shed/beds]]\n",
		layouttest.Own("alice", "notes.md"): "# Notes\n\n[[/shed/beds]]\n"} {
		spacesByHand(t, wk, rel, text)
	}
	return wk
}

// A space whose file's ended is a word Zonewiki doesn't know is no one's:
// its owner is told of no such space, an admin is shown of it what they are
// of any whose file can't be read, and that it can't be; neither reopens or
// changes it, its name stays taken, however a space is made, and its file
// as it was. With a word it knows it is reopened again.
func TestAnEndedZonewikiDoesntKnowShutsTheSpace(t *testing.T) {
	wk := shedWiki(t)
	path := wk.StatePath(people.SpaceFilesDir, "shed")
	alice, dana := access.AsUser("alice"), access.AsUser("dana")
	const members = "title = The shed\nmembers = alice:owns\n"
	shown := func(user access.Asker) (out []SpaceShown) {
		rq := &shared.Req{User: user}
		for _, v := range append(wk.adminsSpaces(rq, false), wk.EndedSpaces(rq)...) {
			if v.Name == "shed" {
				v.MayBeErased = false
				out = append(out, v)
			}
		}
		return out
	}
	why := func(vs []SpaceShown) (broken []string) {
		for i := range vs {
			broken, vs[i].Broken = append(broken, vs[i].Broken), ""
		}
		return broken
	}
	spacesWriteSpace(t, wk, "shed", members+"nokey = 1\n")
	anyBroken := shown(dana)
	if got := why(anyBroken); len(got) != 1 {
		t.Fatalf("a file that can't be read: dana is shown %q", got)
	}
	for _, word := range []string{"privat", "private", "Private"} {
		spacesWriteSpace(t, wk, "shed", members+"ended = "+word+"\n")
		before, _ := spacesReadFile(t, wk, path)
		got := shown(dana)
		if said := why(got); !slices.Equal(said, []string{people.SpaceFileName("shed") + " line 3 can't be read"}) || !reflect.DeepEqual(got, anyBroken) {
			t.Errorf("%s: dana is shown %q, %+v; want %+v", word, said, got, anyBroken)
		}
		if got := wk.EndedSpaces(&shared.Req{User: alice}); len(got) != 0 {
			t.Errorf("%s: alice is shown %+v", word, got)
		}
		if err := wk.SpaceTitleOp(alice, "shed", "Yard"); !errors.Is(err, refusal.ErrNotFound) {
			t.Errorf("%s: alice changes its title: %v", word, err)
		}
		for who, err := range map[string]error{"dana": wk.SpaceTitleOp(dana, "shed", "Yard"), "the host": wk.SpaceTitleOnHost("shed", "Yard")} {
			if err == nil || !strings.Contains(err.Error(), people.SpaceFileName("shed")) {
				t.Errorf("%s: %s changes its title: %v", word, who, err)
			}
		}
		for _, u := range []access.Asker{alice, dana} {
			if err := restoreLocked(wk, u, "shed", ""); wk.RestoresSpace(u, "shed") || !errors.Is(err, refusal.ErrNotFound) {
				t.Errorf("%s: %s reopens it: %v", word, u.Name, err)
			}
			if wk.CanSee(u, layouttest.Space("shed", "beds")) {
				t.Errorf("%s: %s reads its page", word, u.Name)
			}
			if _, err := wk.MakeSpaceOp(u, "shed", "", nil); !spacesRefusedWith(err, refusal.RefusedExists) {
				t.Errorf("%s: %s makes it anew: %v", word, u.Name, err)
			}
		}
		if _, err := wk.MakeSpaceOnHost("shed", entries(t, wk, "alice:owns")); err == nil || !wk.SpaceNameTaken("shed") {
			t.Errorf("%s: its name is free, made anew by the host: %v", word, err)
		}
		if after, _ := spacesReadFile(t, wk, path); string(after) != string(before) {
			t.Errorf("%s: its file changed: %q", word, after)
		}
	}
	spacesWriteSpace(t, wk, "shed", "members = alice:owns\nended = yes\n")
	if err := restoreLocked(wk, access.AsUser("dana"), "shed", spacesRestoreSpaceYes(wk, access.AsUser("dana"), "shed")); err != nil {
		t.Errorf("one that says yes isn't reopened: %v", err)
	}
}
