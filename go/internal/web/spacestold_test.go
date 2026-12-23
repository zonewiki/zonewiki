package web

import (
	"net/http/httptest"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// The spaces a view shows are listed under one set of settings and named
// after: one its reader was taken off in between is named nowhere, neither
// by its title nor by its people. The names are handed on here as they were
// listed before.
func TestAViewNamesNoSpaceItsReaderWasTakenOff(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:zeta", "bob:dev,zeta", "carol:dev")
	sv, alice := web(wk), access.AsUser("alice")
	rq := sv.newReq(withUser(httptest.NewRequest("GET", "/tasks", nil), "alice"))
	if labels := sv.spaceLabels(alice, []string{"dev", "zeta"}); len(labels) != 1 || labels["zeta"] != "zeta" {
		t.Errorf("the labels: %v", labels)
	}
	for _, c := range []struct {
		listed []string
		want   moduleLink
	}{
		{[]string{"dev"}, moduleLink{Label: "Spaces", Href: "/spaces", Tip: "Your spaces"}},
		{[]string{"zeta"}, moduleLink{Label: "Spaces", Href: "/groups/zeta", Name: "zeta", Tip: "zeta: alice and bob see its pages"}},
		{[]string{"dev", "zeta"}, moduleLink{Label: "Spaces", Href: "/groups/zeta", Name: "zeta", Tip: "zeta: alice and bob see its pages"}},
	} {
		link := moduleLink{Label: "Spaces", Href: "/spaces"}
		sv.spacesLink(rq, &link, c.listed, wiki.Place{})
		if link.Href != c.want.Href || link.Name != c.want.Name || link.Tip != c.want.Tip || len(link.Items)+len(link.Lines) != 0 {
			t.Errorf("listed %v: %+v", c.listed, link)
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

// Who can't sign in any more gets no names a task can be given to.
func TestAGoneUserIsGivenNoNamesToAssign(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice", "bob")
	sv := web(wk)
	for who, want := range map[string][]string{"alice": {"alice", "bob"}, "gone": {}} {
		if got := sv.peopleToAssign(false, access.AsUser(who))["users"]; !slices.Equal(got.([]string), want) {
			t.Errorf("%s is given %q, want %q", who, got, want)
		}
	}
}
