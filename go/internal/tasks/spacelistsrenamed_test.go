package tasks

import (
	"testing"
	"zonewiki/internal/embeds"
	"zonewiki/internal/taskmodel"
)

// spaceListsRenamed re-points the list addresses of the space moved
// (Make private: dev → alice's private dev; Share…: alice's private
// garden → the made garden), each as the text's own space writes it, and
// leaves every other: a reader-relative private/ address in another
// user's private space or in a made space (it names the reader's own),
// another space's lists, code; a second run changes nothing.
func TestSpaceListsRenamedPointsOnlyTheMovedSpaces(t *testing.T) {
	dev, devPrivate := taskmodel.SpaceOwner("dev").String(), taskmodel.PrivateSpaceOwner("alice", "dev").String()
	garden, gardenMade := taskmodel.PrivateSpaceOwner("alice", "garden").String(), taskmodel.SpaceOwner("garden").String()
	notes, bobs, other := taskmodel.PrivateSpaceOwner("alice", "notes").String(), taskmodel.PrivateSpaceOwner("bob", "x").String(), taskmodel.SpaceOwner("ops").String()
	makePrivate := func(home string) embeds.SpaceRename { return embeds.SpaceRename{From: dev, To: devPrivate, Home: home} }
	share := func(home string) embeds.SpaceRename {
		return embeds.SpaceRename{From: garden, To: gardenMade, Home: home}
	}
	for _, tc := range []struct {
		name       string
		r          embeds.SpaceRename
		text, want string
	}{
		{"made private, alice's other space", makePrivate(notes),
			"[[tasks: list=dev/board]] [t](/tasks?list=dev/board) [[tasks: list=dev2/board]]\n",
			"[[tasks: list=private/dev/board]] [t](/tasks?list=private/dev/board) [[tasks: list=dev2/board]]\n"},
		{"made private, its own text", makePrivate(dev),
			"[[tasks: list=board]] [[tasks: list=dev/board]]\n", "[[tasks: list=board]] [[tasks: list=board]]\n"},
		{"made private, code", makePrivate(notes), "`[[tasks: list=dev/board]]`\n", "`[[tasks: list=dev/board]]`\n"},
		{"made private, another made space", makePrivate(other),
			"[[tasks: list=dev/board]]\n", "[[tasks: list=private/dev/board]]\n"},
		{"shared, alice's other space", share(notes),
			"[[tasks: list=private/garden/todo]] [t](/tasks?list=private/garden/todo)\n",
			"[[tasks: list=garden/todo]] [t](/tasks?list=garden/todo)\n"},
		{"shared, its own text", share(garden), "[[tasks: list=todo]]\n", "[[tasks: list=todo]]\n"},
		{"shared, bob's private space", share(bobs), "[[tasks: list=private/garden/todo]]\n", "[[tasks: list=private/garden/todo]]\n"},
		{"shared, a made space", share(other), "[[tasks: list=private/garden/todo]]\n", "[[tasks: list=private/garden/todo]]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := spaceListsRenamed(tc.text, tc.r)
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
			if again := spaceListsRenamed(got, tc.r); again != got {
				t.Errorf("a second run: %q, want %q", again, got)
			}
		})
	}
}
