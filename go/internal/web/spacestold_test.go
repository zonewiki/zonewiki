package web

import (
	"net/http/httptest"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// The spaces a view shows are listed under one set of settings and named
// after: one its reader was taken off in between is named nowhere, neither
// by its title nor by its people. The names are handed on here as they were
// listed before.
func TestAViewNamesNoSpaceItsReaderWasTakenOff(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:zeta", "bob:dev,zeta", "carol:dev")
	sv, alice := web(wk), access.AsUser("alice")
	rq := sv.newReq(withUser(httptest.NewRequest("GET", "/tasks", nil), "alice"))
	if labels := sv.spaceLabels(alice, []string{"dev", "zeta"}); len(labels) != 1 || labels["zeta"] != "zeta" {
		t.Errorf("the labels: %v", labels)
	}
	for _, c := range []struct {
		listed []string
		want   spacesLine
	}{
		{[]string{"dev"}, spacesLine{Href: "/spaces", Tip: "Your spaces"}},
		{[]string{"zeta"}, spacesLine{Href: "/groups/zeta", Name: "zeta", Tip: "zeta: alice and bob see its pages"}},
		{[]string{"dev", "zeta"}, spacesLine{Href: "/groups/zeta", Name: "zeta", Tip: "zeta: alice and bob see its pages"}},
	} {
		line := spacesLine{Href: "/spaces", Tip: "Your spaces"}
		sv.nameSpaces(rq, &line, c.listed, wiki.Place{})
		if line.Href != c.want.Href || line.Name != c.want.Name || line.Tip != c.want.Tip || len(line.Menu.Items)+len(line.Lines) != 0 {
			t.Errorf("listed %v: %+v", c.listed, line)
		}
	}
	sh := &pageShell{}
	sv.shellSpaces(rq, sh, []string{"dev", "zeta"})
	if !slices.Equal(sh.Groups, []string{"zeta"}) || len(sh.SpaceLabels) != 1 {
		t.Errorf("the shell names %v, %v", sh.Groups, sh.SpaceLabels)
	}
	dev := wiki.ListInfo{Name: "todo", Ref: "dev/todo", Owner: taskmodel.SpaceOwner("dev")}
	for who, want := range map[string][2]string{"alice": {"todo", ""}, "bob": {"dev / todo", "dev"}} {
		user := access.AsUser(who)
		if got := [2]string{sv.listLabel(user, dev), sv.groupSpaceTitle(user, dev)}; got != want {
			t.Errorf("%s reads dev's list as %q, want %q", who, got, want)
		}
	}
	if c := sv.listChoiceOf(&shared.Req{User: alice}, dev, ""); c.SpaceTitle != "" || len(c.Members) != 0 {
		t.Errorf("alice is told of dev's list: %q, %q", c.SpaceTitle, c.Members)
	}
	if c := sv.listChoiceOf(&shared.Req{User: access.AsUser("bob")}, dev, ""); c.SpaceTitle != "dev" || !slices.Equal(c.Members, []string{"bob", "carol"}) {
		t.Errorf("bob is told of dev's list: %q, %q", c.SpaceTitle, c.Members)
	}
}

// Who can't sign in (any more) gets no names a task can be given to, nor
// who writes in a main space that everyone reads.
func TestAGoneUserIsGivenNoNamesToAssign(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	gitDoorSpaceFile(t, wk, place.MainSpaceFile, "members = everyone:reads, alice:owns\n")
	wikitest.WithGroups(t, wk, nil, "alice", "bob") // the file taken up
	sv := web(wk)
	for who, want := range map[string][]string{"alice": {"alice", "bob"}, "gone": {}, store.Visitor: {}} {
		told := sv.peopleToAssign(false, access.AsUser(who))
		if got := told["users"]; !slices.Equal(got.([]string), want) {
			t.Errorf("%s is given %q, want %q", who, got, want)
		}
		if writers := told["writers"]; (writers != nil) != (who == "alice") {
			t.Errorf("%s is told who writes: %v", who, writers)
		}
	}
}
