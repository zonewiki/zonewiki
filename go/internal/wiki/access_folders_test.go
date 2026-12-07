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
	t.Parallel()
	for _, c := range []struct {
		name string
		re   *regexp.Regexp
		want string
	}{
		{"PrivateUploadRE", wiki.PrivateUploadRE, `^/(spaces)/(~[^/\\]+/[^/\\]+|[^/\\]+)/_assets/([^/\\]+)$`},
		{"OwnUploadRE", wiki.OwnUploadRE, `(?:https?://[^\s()<>"'/]+)?/(?:(spaces/(?:~[a-z0-9-]+(?:/[a-z0-9-]+)?|[a-z0-9-]+))/)?_assets/([^\s()"'<>/]+)`},
		{"SpacedUploadRE", wiki.SpacedUploadRE, `(\]\()(/(?:spaces/(?:~[a-z0-9-]+(?:/[a-z0-9-]+)?|[a-z0-9-]+)/)?_assets/[^\n<>"]*?\.[A-Za-z0-9]{1,8})(\))`},
		{"QuicknoteRE", wiki.QuicknoteRE, `^(?:spaces/~/[a-z0-9-]+/)?(\d{4}-\d{2}-\d{2}_\d{2}-\d{2}-\d{2})_(.+)$`},
	} {
		if got := c.re.String(); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	if got := wiki.UploadFolderGlobs(); !slices.Equal(got, []string{"_assets", "spaces/*/_assets", "_tasks/files/*/_assets", "spaces/*/_tasks/files/*/_assets",
		"spaces/~/*/_assets", "spaces/~/*/_tasks/files/*/_assets", "spaces/~/*/*/_assets"}) {
		t.Errorf("the uploads' folders: %q", got)
	}
}

// A note is one at the wiki's top or at the top of a user's own folder,
// spelled as Zonewiki writes it (IsQuicknote).
func TestANoteIsInTheUsersFolderAsSpelled(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	for slug, want := range map[string]bool{
		"2026-03-01_10-00-00_idea":                  true,
		"2026-03-01_10-00-00_idea/x":                true,
		"spaces/~/alice/2026-03-01_10-00-00_idea":   true,
		"spaces/~/carol/2026-03-01_10-00-00_idea":   false, // no user's folder
		"Spaces/~/alice/2026-03-01_10-00-00_idea":   false, // the pattern is in lower case
		"spaces/~/alice/x/2026-03-01_10-00-00_idea": false,
		"notes/2026-03-01_10-00-00_idea":            false,
	} {
		if got := wk.IsQuicknote(slug); got != want {
			t.Errorf("%s: %v", slug, got)
		}
	}
}

// The task store keeps each owner's files where it always did, and reads
// an owner back from a path as it did: Zonewiki tells it where
// (OwnerFolder, FolderOwner), with or without users, whatever the name;
// but for a private space's folder, which is now that space's.
func TestTheTaskStoreKeepsEachOwnerWhereItDid(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	// What the store built itself when it was told the folders' names.
	wasDir := func(owner string) string {
		base := wk.Cfg.Data
		if g, ok := strings.CutPrefix(owner, "@"); ok && g != "" {
			base = filepath.Join(base, "spaces", g)
		} else if strings.Contains(owner, "/") {
			base = filepath.Join(base, "spaces", "~") // the other change: a "/" in no private space's spelling is no one's (OwnerFolder)
		} else if owner != "" {
			base = filepath.Join(base, "spaces", "~", owner)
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
		case len(dir) == 4 && dir[3] == "_tasks" && dir[0] == "spaces" && dir[1] == "~" && dir[2] != "" && dir[2][0] != '@':
			return dir[2], true
		case len(dir) == 5 && dir[4] == "_tasks" && strings.Join(dir[:4], "/") == "spaces/~/alice/sub":
			return "alice/sub", true // the one change: a private space's folder is that space's (FolderOwner)
		case len(dir) == 3 && dir[2] == "_tasks" && dir[0] == "spaces" && dir[1] != "" && dir[1][0] != '~':
			return "@" + dir[1], true
		}
		return "", false
	}
	owners := []string{"", "alice", "carol", "Alice", "@dev", "@ops", "@", "@@dev", "@Not_A_Group", "@dev/../alice",
		"a/../../x", "../x", "x y", "@ſ", "private", "groups", "alice/", "@dev/"}
	var rels []string
	for _, folder := range []string{"", "spaces/~/alice", "spaces/~/carol", "spaces/~/@dev", "spaces/~", "spaces/~alice", "spaces/", "spaces", "spaces/dev",
		"spaces/Not_A_Group", "spaces/alice", "Spaces/~/alice", "SPACES/dev", "spaceſ/dev", "notes/x", "spaces/~/alice/sub",
		"spaces/dev/sub", "x/spaces/~/alice", "notes", "private/alice", "groups/dev"} {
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
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for _, c := range []struct{ files, want string }{
		{"spaces/dev/a.md spaces/dev/b.md", "Save 2 files in spaces/dev"},
		{"spaces/~/alice/a.md spaces/~/alice/notes/b.md", "Save 2 files in spaces/~/alice"},
	} {
		wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+wiki.HashPassword("alice-pw")+"\ngroups = dev\n[user bob]\npassword = "+wiki.HashPassword("bob-pw")+"\n")
		wk.Cfg.GitEnabled = true
		wk.GitSetup()
		for _, rel := range strings.Fields(c.files) {
			wikitest.WritePage(t, wk, rel)
		}
		if err := wk.CommitOthersDrafts(wiki.AsUser("bob"), nil); err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(wk.RunGit("log", "-1", "--format=%s").Stdout); got != c.want {
			t.Errorf("the commit of %s: %q, want %q", c.files, got, c.want)
		}
	}
}

// Whether a path is in a user's or a group's folder: its first name spaces
// and its second's first letter, as spelled (who folds case or cleans the
// path does so first). IsQuicknote and noteTaskCommit ask for a user's
// folder, NotYours and NotYoursFolder for a group's, of the path in lower
// case.
func TestAPathIsInTheUsersOrTheGroupsFolder(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		p             string
		users, groups bool
	}{
		{"spaces/~/alice/x", true, false},
		{"spaces/~/alice", true, false},
		{"spaces/~", false, false}, // the users' folder: no user's
		{"spaces/~/", false, false},
		{"spaces/~alice/x", false, false}, // where a user's folder was before it had spaces/~/: nobody's
		{"spaces/~alice", false, false},
		{"spaces", false, false},
		{"spaces/", false, false},
		{"spaces/dev/x", false, true},
		{"spaces/dev", false, true},
		{"spaces/alice/x", false, true}, // a group's name, whatever user has it too
		{"spacesx/~alice", false, false},
		{"Spaces/~/alice", false, false},
		{"SPACES/x", false, false},
		{"spaceſ/x", false, false},
		{"", false, false},
		{"/spaces/~/alice", false, false},
		{"x/spaces/~/alice", false, false},
		{"notes/~alice", false, false},
		{"private/alice/x", false, false},
		{"groups/dev/x", false, false},
		{"_tasks/tasks.json", false, false},
	} {
		if got := wiki.InUserFolder(c.p); got != c.users {
			t.Errorf("InUserFolder(%q): %v", c.p, got)
		}
		if got := wiki.InSpaceFolder(c.p); got != c.groups {
			t.Errorf("InSpaceFolder(%q): %v", c.p, got)
		}
		// noteTaskCommit's test of a user's task file.
		for _, f := range []string{c.p, c.p + "/_tasks/tasks.json"} {
			if got, want := wiki.InUserFolder(f) && strings.Contains(f, "/_tasks/"), strings.HasPrefix(f, "spaces/~/") && !strings.HasPrefix(f, "spaces/~//") && strings.Contains(f, "/_tasks/"); got != want {
				t.Errorf("a user's task file %q: %v, want %v", f, got, want)
			}
		}
	}
}

// A group's home is linked by its route, /groups/<group>, for every name a
// group can have, whatever folder its pages are kept in.
func TestAGroupsHomeIsLinkedByItsRoute(t *testing.T) {
	t.Parallel()
	for _, g := range []string{"dev", "a", "0", "a-b", "ops-2", strings.Repeat("z", 40), "abcdefghijklmnopqrstuvwxyz0123456789-"} {
		if !wiki.GroupNameRE.MatchString(g) {
			t.Fatalf("%s is no group's name", g)
		}
		if got, was := wiki.GroupHomeURL(g), "/groups/"+g; got != was {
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
	t.Parallel()
	for owner, want := range map[wiki.Owner]string{"": "", "alice": "spaces/~/alice", "@dev": "spaces/dev", "@": "spaces/~/@", "@@dev": "spaces/@dev", "alice/journal": "spaces/~/alice/journal"} {
		if got := wiki.OwnerFolder(owner); got != want {
			t.Errorf("OwnerFolder(%q): %q, want %q", owner, got, want)
		}
	}
	for _, c := range []struct {
		folder string
		owner  wiki.Owner
		ok     bool
	}{
		{"spaces/~/alice", "alice", true},
		{"spaces/dev", "@dev", true},
		{"spaces/alice", "@alice", true},
		{"spaces/~/@dev", "", false},
		{"spaces/~", "", false},
		{"notes/x", "", false},
		{"spaces/", "", false},
		{"spaces", "", false},
		{"Spaces/~/alice", "", false},
		{"spaces/~/alice/sub", "alice/sub", true}, // her private space sub's, file or not (OwnerPlace asks)
		{"spaces/~/alice/sub/x", "", false},
		{"private/alice", "", false},
		{"groups/dev", "", false},
	} {
		if owner, ok := wiki.FolderOwner(c.folder); owner != c.owner || ok != c.ok {
			t.Errorf("FolderOwner(%q): %q %v, want %q %v", c.folder, owner, ok, c.owner, c.ok)
		}
	}
}
