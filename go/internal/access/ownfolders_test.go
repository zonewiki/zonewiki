package access

import (
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// A folder whose name holds a space is read whole where the commit holds a
// file of it that its reader sees, and only then: with no such file its
// name ends at the space, and a folder of a place they don't see stays
// hidden beside it.
func TestAFolderOfASeenFileIsReadWhole(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, map[string]string{"main/index": "# M\n", "dev/index": "# D\n", "~/alice/home/index": "# A\n", "~/bob/home/index": "# B\n"})
	withGroups(t, ac, nil, "alice:dev", "bob:dev")
	for _, c := range []struct {
		who, msg string
		seen     []string
		want     string
	}{
		{"alice", "Move ~/alice/home/how to quit/ to main/on time/", []string{"~/alice/home/how to quit/a.md", "main/on time/a.md"},
			"Move ~/alice/home/how to quit/ to main/on time/"},
		{"bob", "Move dev/how to quit/ to dev/on time, now/", []string{"dev/how to quit/a.md", "dev/on time, now/a.md"},
			"Move dev/how to quit/ to dev/on time, now/"},
		{"bob", "Move dev/how to quit/ to ~/alice/home/secret/", []string{"dev/how to quit/a.md"}, "Move dev/how to quit/ to a private page"},
		{"alice", "Move ~/alice/home/how to quit/ to main/x/", []string{"~/alice/home/index.md"}, "Move ~/alice/home/how to a group's page to main/x/"},
	} {
		if got := ac.HideCommitNames(AsUser(c.who), storage.VersionAt{}, c.msg, nil, c.seen...); got != c.want {
			t.Errorf("%s, %q: %q, want %q", c.who, c.msg, got, c.want)
		}
	}
}

// ownFolderWords asks for itself who sees the place of a file it is given,
// takes no folder of a task's files, and finds a folder's name only where
// it stands whole; one named by many files is one word.
func TestOwnFolderWordsAreSeenAndWhole(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, map[string]string{"main/index": "# M\n", "~/alice/home/index": "# A\n"})
	withUsers(t, ac, "alice", "bob")
	ac.Cfg.Public = store.PublicView
	const mine, task = "~/alice/home/a b/", "main/_tasks/files/0a1b2c3d-0000-4000-8000-00000000abcd/"
	for _, c := range []struct {
		who, msg, file string
		want           int
	}{
		{"alice", "Move “" + mine + "” to main/x", mine + "x.md", 1},
		{"alice", mine + " is " + mine, mine + "x.md", 2},
		{"bob", "Move " + mine + " to main/x", mine + "x.md", 0},
		{"alice", "Move x" + mine + " to main/x", mine + "x.md", 0},
		{"alice", "Move " + mine + "c to main/x", mine + "x.md", 0},
		{"alice", "Upload to " + task, task + "_assets/a.png", 0},
		{store.Visitor, "Upload to " + task, task + "_assets/a.png", 0},
	} {
		words := ac.ownFolderWords(AsUser(c.who), place.SpaceStores, c.msg, []string{c.file, c.file})
		if len(words) != c.want {
			t.Errorf("%s, %q: %+v, want %d words", c.who, c.msg, words, c.want)
		}
	}
}
