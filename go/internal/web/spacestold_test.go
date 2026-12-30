package web

import (
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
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
		want   *spacesLine
	}{
		{[]string{"dev"}, nil},
		{[]string{"zeta"}, &spacesLine{Href: "/groups/zeta", Name: "zeta", Tip: "zeta: alice and bob see its pages"}},
		{[]string{"dev", "zeta"}, &spacesLine{Href: "/groups/zeta", Name: "zeta", Tip: "zeta: alice and bob see its pages"}},
	} {
		sb := &sidebar{}
		sv.addSpaceLines(rq, sb, nil, c.listed, "", wiki.Place{})
		if sb.More.Count() != btoi(c.want != nil) {
			t.Errorf("listed %v: the rows %+v", c.listed, sb.More)
		}
		if sb.More = nil; !reflect.DeepEqual(sb, &sidebar{Spaces: c.want}) {
			t.Errorf("listed %v: %+v, %+v", c.listed, sb, sb.Spaces)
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
	// Private spaces of one title are told apart, as in their labels.
	gitDoorSpaceFile(t, wk, "~alice/work", "title = Private\n")
	wikitest.WithGroups(t, wk, nil, "alice:zeta", "bob:dev,zeta", "carol:dev") // the file taken up
	for owner, want := range map[taskmodel.Owner]string{taskmodel.UserOwner("alice"): "Private (home)", taskmodel.PrivateSpaceOwner("alice", "work"): "Private (work)", taskmodel.UserOwner("bob"): ""} {
		todo := wiki.ListInfo{Name: "todo", Owner: owner}
		read := strings.TrimPrefix(want+" / todo", " / ")
		if got := [2]string{sv.listLabel(alice, todo), sv.listChoiceOf(&shared.Req{User: alice}, todo, "").SpaceTitle}; got != [2]string{read, want} {
			t.Errorf("alice reads the list of %s as %q, want %q", owner, got, read)
		}
	}
	if c := sv.listChoiceOf(&shared.Req{User: alice}, dev, ""); c.SpaceTitle != "" || len(c.Members) != 0 {
		t.Errorf("alice is told of dev's list: %q, %q", c.SpaceTitle, c.Members)
	}
	if c := sv.listChoiceOf(&shared.Req{User: access.AsUser("bob")}, dev, ""); c.SpaceTitle != "dev" || !slices.Equal(c.Members, []string{"bob", "carol"}) {
		t.Errorf("bob is told of dev's list: %q, %q", c.SpaceTitle, c.Members)
	}
	// Made ones of one title too.
	gitDoorSpaceFile(t, wk, "dev", "title = Garden\nmembers = bob:writes, carol:writes\n")
	gitDoorSpaceFile(t, wk, "zeta", "title = Garden\nmembers = alice:writes, bob:writes\n")
	wikitest.WithGroups(t, wk, nil, "alice:zeta", "bob:dev,zeta", "carol:dev")
	if got := [2]string{sv.listLabel(access.AsUser("bob"), dev), sv.groupSpaceTitle(access.AsUser("bob"), dev)}; got != [2]string{"Garden (dev) / todo", "Garden (dev)"} {
		t.Errorf("bob reads the list of one of two Gardens as %q", got)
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
		told := sv.peopleToAssign(access.AsUser(who))
		if got := told["users"]; !slices.Equal(got.([]string), want) {
			t.Errorf("%s is given %q, want %q", who, got, want)
		}
		if writers := told["writers"]; (writers != nil) != (who == "alice") {
			t.Errorf("%s is told who writes: %v", who, writers)
		}
	}
}
