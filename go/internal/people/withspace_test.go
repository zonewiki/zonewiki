package people

import "testing"

// WithSpace: a copy with the made space's file in as though written, its
// list answering for its place (team, bob alone, inside @dev, is within
// dev there), with a stamp of its own and its own memo, the other spaces
// kept; s itself is left without it, asked after the copy too. Settings
// without a book get one holding the space alone.
func TestWithSpaceAddsTheSpaceToACopyAlone(t *testing.T) {
	t.Parallel()
	s, _ := peopleRolesSettings(t)
	team := Space{Name: "team", Title: "Team", Entries: []SpaceEntry{{Who: "bob", Role: SpaceOwns}}}
	c := s.WithSpace(team)
	if !c.WithinIn(spaceOf("team"), spaceOf("dev")) {
		t.Error("the copy's team isn't within dev")
	}
	if s.WithinIn(spaceOf("team"), spaceOf("dev")) || s.Spaces().Space("team") != nil {
		t.Error("s has team")
	}
	if c.Spaces().Space("team") == nil || c.Spaces().Space("dev") == nil || c.Spaces().MainKept() != s.Spaces().MainKept() {
		t.Error("the copy's book lacks team or what s keeps")
	}
	if c.Spaces().Key() == s.Spaces().Key() || c.memo == s.memo {
		t.Errorf("the copy shares s's stamp %q or memo", c.Spaces().Key())
	}
	n := s.WithSpaceBook(nil).WithSpace(team)
	if n.Spaces().Space("team") == nil || !n.WithinIn(spaceOf("team"), spaceOf("team")) || n.Spaces().Key() == "" {
		t.Errorf("no book: %+v", n.Spaces())
	}
}
