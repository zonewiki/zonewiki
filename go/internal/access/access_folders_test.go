package access

import (
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
)

// A note is one at the top of a user's own folder,
// spelled as Zonewiki writes it (IsQuicknote).
func TestANoteIsInTheUsersFolderAsSpelled(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	withUsers(t, ac, "alice")
	for slug, want := range map[string]bool{
		"2026-03-01_10-00-00_idea":                false, // a main-space page
		"2026-03-01_10-00-00_idea/x":              false,
		"~/alice/home/2026-03-01_10-00-00_idea":   true,
		"~/carol/home/2026-03-01_10-00-00_idea":   false, // no user's folder
		"Spaces/~/alice/2026-03-01_10-00-00_idea": false, // the pattern is in lower case
		"~/alice/home/x/2026-03-01_10-00-00_idea": false,
		"notes/2026-03-01_10-00-00_idea":          false,
	} {
		if got := ac.IsQuicknote(slug); got != want {
			t.Errorf("%s: %v", slug, got)
		}
	}
}

// The task store keeps each owner's files in the folder of their space's
// store, and reads an owner back from such a path alone: Zonewiki tells it
// where (OwnerFolder, FolderOwner), with or without users, whatever the
// name. An owner no store keeps is filed in the folder no one's files are
// in, and a file of no owner's is the zero Owner's, never the shared one's.
func TestTheTaskStoreKeepsEachOwnerWhereItDid(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	folders := map[string]string{"": "main", "alice": "~/alice/home", "carol": "~/carol/home", "alice/journal": "~/alice/journal",
		"@dev": "dev", "@ops": "ops", "private": "~/private/home", "groups": "~/groups/home"}
	for _, owner := range []string{"Alice", "@", "@@dev", "@Not_A_Group", "@dev/../alice", "a/../../x", "../x", "x y", "@ſ", "alice/",
		"@dev/", "alice/home", "@main"} {
		folders[owner] = place.NoOwnersFolder
	}
	files := []string{"_tasks/tasks.json", "_tasks/closed.json", "_tasks/lists/l/tasks.json", "_tasks/lists/diary/closed-2025-01.json"}
	for _, users := range []bool{false, true} {
		if users {
			withGroups(t, ac, nil, "alice:dev", "bob")
		} else {
			ac.Settings().Users = nil
		}
		for spelled, folder := range folders {
			owner := taskmodel.ParseOwner(spelled)
			if got, want := ac.TaskFiles.Dir(owner), filepath.Join(ac.Cfg.Data, filepath.FromSlash(folder), "_tasks"); got != want {
				t.Errorf("users %v, %q: %s, want %s", users, spelled, got, want)
			}
			if folder == place.NoOwnersFolder {
				continue
			}
			for _, file := range files {
				if got, ok := ac.TaskFiles.FileOwner(folder + "/" + file); !ok || got != owner {
					t.Errorf("users %v, %s/%s: %q %v, want %q", users, folder, file, got, ok, spelled)
				}
			}
		}
		for _, folder := range []string{"", place.NoOwnersFolder, "spaces", "spaces/dev", "spaces/~/alice", "~", "~/alice", "~alice", "Dev", "~/Alice/home",
			"~/alice/Home", "~/@dev/home", "Not_A_Group", "ſhed", "main/x", "dev/sub", "~/alice/home/sub", "x/~/alice/home", "main/private/alice", "main/groups/dev"} {
			for _, file := range files {
				rel := strings.TrimPrefix(folder+"/"+file, "/")
				if got, ok := ac.TaskFiles.FileOwner(rel); ok || got != (Owner{}) {
					t.Errorf("users %v, %s: %q's, want no one's", users, rel, got)
				}
			}
		}
	}
}

// A group's home is linked by its route, /groups/<group>, for every name a
// group can have, whatever folder its pages are kept in.
func TestAGroupsHomeIsLinkedByItsRoute(t *testing.T) {
	t.Parallel()
	for _, g := range []string{"dev", "a", "0", "a-b", "ops-2", strings.Repeat("z", 40), "abcdefghijklmnopqrstuvwxyz0123456789-"} {
		if !place.GroupNameRE.MatchString(g) {
			t.Fatalf("%s is no group's name", g)
		}
		if got, was := GroupHomeURL(g), "/groups/"+g; got != was {
			t.Errorf("%s: %s, was %s", g, got, was)
		}
	}
	for _, r := range "abcdefghijklmnopqrstuvwxyz0123456789-" {
		if url.PathEscape(string(r)) != string(r) {
			t.Errorf("%c is escaped in a path", r)
		}
	}
}
