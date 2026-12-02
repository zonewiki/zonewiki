package wiki_test

import (
	"net/url"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// The patterns that spell a kept folder's path, as their source reads.
func TestTheKeptFoldersPatterns(t *testing.T) {
	for _, c := range []struct {
		name string
		re   *regexp.Regexp
		want string
	}{
		{"PrivateUploadRE", wiki.PrivateUploadRE, `^/(private|groups)/([^/\\]+)/_assets/([^/\\]+)$`},
		{"OwnUploadRE", wiki.OwnUploadRE, `/(private|groups)/([a-z0-9-]+)/_assets/([^\s)"'<>/]+)`},
		{"SpacedUploadRE", wiki.SpacedUploadRE, `(\]\()(/(?:(?:private|groups)/[a-z0-9-]+/)?_assets/[^\n<>"]*?\.[A-Za-z0-9]{1,8})(\))`},
		{"QuicknoteRE", wiki.QuicknoteRE, `^(?:private/[a-z0-9-]+/)?(\d{4}-\d{2}-\d{2}_\d{2}-\d{2}-\d{2})_(.+)$`},
	} {
		if got := c.re.String(); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	if got := wiki.UploadFolderGlobs(); !slices.Equal(got, []string{"_assets", "private/*/_assets", "groups/*/_assets", "_tasks/files/*/_assets"}) {
		t.Errorf("the uploads' folders: %q", got)
	}
}

// A note is one at the wiki's top or at the top of a user's own folder,
// spelled as Zonewiki writes it (IsQuicknote).
func TestANoteIsInTheUsersFolderAsSpelled(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	for slug, want := range map[string]bool{
		"2026-03-01_10-00-00_idea":                 true,
		"2026-03-01_10-00-00_idea/x":               true,
		"private/alice/2026-03-01_10-00-00_idea":   true,
		"private/carol/2026-03-01_10-00-00_idea":   false, // no user's folder
		"Private/alice/2026-03-01_10-00-00_idea":   false, // the pattern is in lower case
		"private/alice/x/2026-03-01_10-00-00_idea": false,
		"notes/2026-03-01_10-00-00_idea":           false,
	} {
		if got := wk.IsQuicknote(slug); got != want {
			t.Errorf("%s: %v", slug, got)
		}
	}
}

// The task store keeps each owner's files where it always did, and reads
// an owner back from a path as it did: Zonewiki tells it where
// (OwnerFolder, FolderOwner), with or without users, whatever the name.
func TestTheTaskStoreKeepsEachOwnerWhereItDid(t *testing.T) {
	wk := wikitest.New(t, nil)
	// What the store built itself when it was told the folders' names.
	wasDir := func(owner string) string {
		base := wk.Cfg.Data
		if g, ok := strings.CutPrefix(owner, "@"); ok && g != "" {
			base = filepath.Join(base, "groups", g)
		} else if owner != "" {
			base = filepath.Join(base, "private", owner)
		}
		return filepath.Join(base, "_tasks")
	}
	wasOwner := func(rel string) (string, bool) {
		parts := strings.Split(rel, "/")
		dir := parts[:len(parts)-1]
		if n := len(dir); n >= 3 && dir[n-2] == "lists" && dir[n-3] == "_tasks" {
			dir = dir[:n-2]
		}
		switch {
		case len(dir) == 1 && dir[0] == "_tasks":
			return "", true
		case len(dir) == 3 && dir[2] == "_tasks" && dir[0] == "private" && dir[1] != "" && !strings.HasPrefix(dir[1], "@"):
			return dir[1], true
		case len(dir) == 3 && dir[2] == "_tasks" && dir[0] == "groups" && dir[1] != "":
			return "@" + dir[1], true
		}
		return "", false
	}
	owners := []string{"", "alice", "carol", "Alice", "@dev", "@ops", "@", "@@dev", "@Not_A_Group", "@dev/../alice",
		"a/../../x", "../x", "x y", "@ſ", "private", "groups", "alice/", "@dev/"}
	var rels []string
	for _, folder := range []string{"", "private/alice", "private/carol", "private/@dev", "private/", "private", "groups/dev",
		"groups/Not_A_Group", "groups/", "groups", "Private/alice", "GROUPS/dev", "groupſ/dev", "notes/x", "private/alice/sub",
		"groups/dev/sub", "x/private/alice", "notes"} {
		for _, file := range []string{"_tasks/tasks.json", "_tasks/closed.json", "_tasks/lists/l/tasks.json",
			"_tasks/lists/diary/closed-2025-01.json"} {
			rels = append(rels, strings.TrimPrefix(folder+"/"+file, "/"))
		}
	}
	for _, users := range []bool{false, true} {
		if users {
			wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
		} else {
			wk.Settings().Users = nil
		}
		for _, owner := range owners {
			if got, want := wk.TaskFiles.Dir(taskmodel.ParseOwner(owner)), wasDir(owner); got != want {
				t.Errorf("users %v, %q: %s, was %s", users, owner, got, want)
			}
		}
		for _, rel := range rels {
			got, ok := wk.TaskFiles.FileOwner(rel)
			if want, wok := wasOwner(rel); got.String() != want || ok != wok {
				t.Errorf("users %v, %s: %q %v, was %q %v", users, rel, got, ok, want, wok)
			}
		}
	}
}

// What lies uncommitted in a group's folder that the writer isn't in, or
// in another user's, is committed first, under the folder's name: as
// Zonewiki's for a group, as the user's for theirs.
func TestOthersFilesInAGroupsFolderAreSavedUnderItsName(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for _, c := range []struct{ files, want string }{
		{"groups/dev/a.md groups/dev/b.md", "Save 2 files in groups/dev"},
		{"private/alice/a.md private/alice/notes/b.md", "Save 2 files in private/alice"},
	} {
		wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+wiki.HashPassword("alice-pw")+"\ngroups = dev\n[user bob]\npassword = "+wiki.HashPassword("bob-pw")+"\n")
		wk.Cfg.GitEnabled = true
		wk.GitSetup()
		for _, rel := range strings.Fields(c.files) {
			wikitest.WritePage(t, wk, rel)
		}
		if err := wk.CommitOthersDrafts(wiki.AsUser("bob")); err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(wk.RunGit("log", "-1", "--format=%s").Stdout); got != c.want {
			t.Errorf("the commit of %s: %q, want %q", c.files, got, c.want)
		}
	}
}

// Whether a path is in the users' or the groups' folder: its first name, as
// spelled (who folds case or cleans the path does so first). Each caller
// answers as it did when it spelled the folder itself: IsQuicknote and
// noteTaskCommit asked for "private/" first, NotYours and NotYoursFolder
// for the first name of the path in lower case.
func TestAPathIsInTheUsersOrTheGroupsFolder(t *testing.T) {
	for _, c := range []struct {
		p             string
		users, groups bool
	}{
		{"private", true, false},
		{"private/", true, false},
		{"private/alice/x", true, false},
		{"privatex/alice", false, false},
		{"Private/alice", false, false},
		{"PRIVATE", false, false},
		{"", false, false},
		{"/private/alice", false, false},
		{"x/private/alice", false, false},
		{"groups", false, true},
		{"groups/", false, true},
		{"groups/dev/x", false, true},
		{"GROUPS/x", false, false},
		{"groupſ/x", false, false},
		{"groupsx/dev", false, false},
		{"_tasks/tasks.json", false, false},
	} {
		if got := wiki.InUsersFolder(c.p); got != c.users {
			t.Errorf("InUsersFolder(%q): %v", c.p, got)
		}
		if got := wiki.InGroupsFolder(c.p); got != c.groups {
			t.Errorf("InGroupsFolder(%q): %v", c.p, got)
		}
		// noteTaskCommit's test of a user's task file, as it was spelled.
		if got, was := wiki.InUsersFolder(c.p) && strings.Contains(c.p, "/_tasks/"), strings.HasPrefix(c.p, "private/") && strings.Contains(c.p, "/_tasks/"); got != was {
			t.Errorf("a user's task file %q: %v, was %v", c.p, got, was)
		}
		for _, f := range []string{c.p, c.p + "/_tasks/tasks.json"} {
			if got, was := wiki.InUsersFolder(f) && strings.Contains(f, "/_tasks/"), strings.HasPrefix(f, "private/") && strings.Contains(f, "/_tasks/"); got != was {
				t.Errorf("a user's task file %q: %v, was %v", f, got, was)
			}
		}
	}
}

// A group's home is linked by its route, which for every name a group can
// have is what the links spelled from the folder's name were.
func TestAGroupsHomeIsLinkedByItsRoute(t *testing.T) {
	for _, g := range []string{"dev", "a", "0", "a-b", "ops-2", strings.Repeat("z", 40), "abcdefghijklmnopqrstuvwxyz0123456789-"} {
		if !wiki.GroupNameRE.MatchString(g) {
			t.Fatalf("%s is no group's name", g)
		}
		if got, was := wiki.GroupHomeURL(g), "/"+wiki.GroupFolder(g); got != was {
			t.Errorf("%s: %s, was %s", g, got, was)
		}
	}
	for _, r := range "abcdefghijklmnopqrstuvwxyz0123456789-" {
		if url.PathEscape(string(r)) != string(r) {
			t.Errorf("%c is escaped in a path", r)
		}
	}
}

// The task store's folders, as Zonewiki tells it (OwnerFolder, FolderOwner),
// for each folder the store's own TestFileOwner asks about.
func TestTheTaskStoresFolders(t *testing.T) {
	for owner, want := range map[wiki.Owner]string{"": "", "alice": "private/alice", "@dev": "groups/dev", "@": "private/@", "@@dev": "groups/@dev"} {
		if got := wiki.OwnerFolder(owner); got != want {
			t.Errorf("OwnerFolder(%q): %q, want %q", owner, got, want)
		}
	}
	for _, c := range []struct {
		folder string
		owner  wiki.Owner
		ok     bool
	}{
		{"private/alice", "alice", true},
		{"groups/dev", "@dev", true},
		{"private/@dev", "", false},
		{"notes/x", "", false},
		{"private/", "", false},
		{"groups/", "", false},
		{"Private/alice", "", false},
		{"private/alice/sub", "", false},
	} {
		if owner, ok := wiki.FolderOwner(c.folder); owner != c.owner || ok != c.ok {
			t.Errorf("FolderOwner(%q): %q %v, want %q %v", c.folder, owner, ok, c.owner, c.ok)
		}
	}
}
