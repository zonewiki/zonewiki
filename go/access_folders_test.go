package main

import (
	"bytes"
	"net/url"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/taskmodel"
)

// Where the users' and the groups' folders are is asked of place.go
// (userFolder, groupFolder, usersFolder, groupsFolder, inUsersFolder,
// inGroupsFolder, ownerFolder, folderOwner, its patterns): the paths,
// patterns and words built from its answers are pinned here as they are
// spelled, each with every case that could tell two ways of building them
// apart.

// The patterns that spell a kept folder's path, as their source reads.
func TestTheKeptFoldersPatterns(t *testing.T) {
	for _, c := range []struct {
		name string
		re   *regexp.Regexp
		want string
	}{
		{"privateUploadRE", privateUploadRE, `^/(private|groups)/([^/\\]+)/_assets/([^/\\]+)$`},
		{"ownUploadRE", ownUploadRE, `/(private|groups)/([a-z0-9-]+)/_assets/([^\s)"'<>/]+)`},
		{"spacedUploadRE", spacedUploadRE, `(\]\()(/(?:(?:private|groups)/[a-z0-9-]+/)?_assets/[^\n<>"]*?\.[A-Za-z0-9]{1,8})(\))`},
		{"quicknoteRE", quicknoteRE, `^(?:private/[a-z0-9-]+/)?(\d{4}-\d{2}-\d{2}_\d{2}-\d{2}-\d{2})_(.+)$`},
	} {
		if got := c.re.String(); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	if got := uploadFolderGlobs(); !slices.Equal(got, []string{"_assets", "private/*/_assets", "groups/*/_assets", "_tasks/files/*/_assets"}) {
		t.Errorf("the uploads' folders: %q", got)
	}
}

// A note is one at the wiki's top or at the top of a user's own folder,
// spelled as Zonewiki writes it (isQuicknote).
func TestANoteIsInTheUsersFolderAsSpelled(t *testing.T) {
	wk := testWiki(t, nil)
	withUsers(t, wk, "alice")
	for slug, want := range map[string]bool{
		"2026-03-01_10-00-00_idea":                 true,
		"2026-03-01_10-00-00_idea/x":               true,
		"private/alice/2026-03-01_10-00-00_idea":   true,
		"private/carol/2026-03-01_10-00-00_idea":   false, // no user's folder
		"Private/alice/2026-03-01_10-00-00_idea":   false, // the pattern is in lower case
		"private/alice/x/2026-03-01_10-00-00_idea": false,
		"notes/2026-03-01_10-00-00_idea":           false,
	} {
		if got := wk.isQuicknote(slug); got != want {
			t.Errorf("%s: %v", slug, got)
		}
	}
}

// The task store keeps each owner's files where it always did, and reads
// an owner back from a path as it did: Zonewiki tells it where
// (ownerFolder, folderOwner), with or without users, whatever the name.
func TestTheTaskStoreKeepsEachOwnerWhereItDid(t *testing.T) {
	wk := testWiki(t, nil)
	// What the store built itself when it was told the folders' names.
	wasDir := func(owner string) string {
		base := wk.cfg.Data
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
			withGroups(t, wk, nil, "alice:dev", "bob")
		} else {
			wk.settings().Users = nil
		}
		for _, owner := range owners {
			if got, want := wk.taskFiles.Dir(taskmodel.ParseOwner(owner)), wasDir(owner); got != want {
				t.Errorf("users %v, %q: %s, was %s", users, owner, got, want)
			}
		}
		for _, rel := range rels {
			got, ok := wk.taskFiles.FileOwner(rel)
			if want, wok := wasOwner(rel); got.String() != want || ok != wok {
				t.Errorf("users %v, %s: %q %v, was %q %v", users, rel, got, ok, want, wok)
			}
		}
	}
}

// What is said of a group's or a user's folder in words, as it was said.
func TestTheKeptFoldersInWords(t *testing.T) {
	wk, _ := configWiki(t, "[user alice]\npassword = "+hashPassword("alice-pw")+"\ngroups = dev, ops\n"+
		"[user bob]\npassword = "+hashPassword("bob-pw")+"\n[user carol]\npassword = "+hashPassword("carol-pw")+"\ngroups = ops\n")
	note, _, _ := strings.Cut(toolsFor(wk).groupsNote(asUser("alice")), " the people")
	for _, c := range []struct{ got, want string }{
		{groupTakenMsg("dev").String(), "The name dev is taken (by a group, a folder in groups/ or a task list that is for it, now or before). Choose another."},
		{web(wk).groupsDone(asUser("alice"), "renamed", "dev", ""), "The group is called dev now. Its people see its pages and its lists as before: " +
			"what was for it is for @dev (its folder is groups/dev/)."},
		{toolsFor(wk).notYours("groups/x/y", asUser("alice")), `"groups/x/y": of groups/, only the folders of the groups you are in are yours to read or write (groups/dev/, groups/ops/)`},
		{toolsFor(wk).notYours("Groups/x", asUser("carol")), `"Groups/x": of groups/, only the folders of the groups you are in are yours to read or write (groups/ops/)`},
		{toolsFor(wk).notYours("groups/x/y", asUser("bob")), `"groups/x/y": groups/ holds the groups' folders, which only a group's members see, and you are in no group`},
		{toolsFor(wk).notYours("groupſ/x/y", asUser("bob")), `"groupſ/x/y": of private/, only your own folder private/bob/ is yours to read or write`}, // ToLower keeps ſ
		{toolsFor(wk).notYours("private/carol/x", asUser("bob")), `"private/carol/x": of private/, only your own folder private/bob/ is yours to read or write`},
		{wk.notYoursFolder("groups/dev/x").String(), "that folder is a group's you aren't in"},
		{wk.notYoursFolder("GROUPS").String(), "that folder is a group's you aren't in"},
		{wk.notYoursFolder("private/carol/x").String(), "that folder is another user's"},
		{groupHomeSlug("dev"), "groups/dev/index"},
		{note, "\n\nWhere a page is kept is who sees it: private/alice/ only this user, groups/dev/, groups/ops/"},
		{toolsFor(wk).groupsNote(asUser("bob")), ""},
		{toolsFor(wk).notYours("private/carol/x", asker{Name: "bob", NoPrivate: true}), `"private/carol/x": private/ holds the users' private folders, and this connection wasn't given yours`},
		{toolsFor(wk).notYours("private/carol/x", asUser("")), `"private/carol/x": private/ holds the users' private folders, which only their users see`},
		{groupHomeURL("dev"), "/groups/dev"},
		{groupFolder("dev"), "groups/dev"},
		{userFolder("carol"), "private/carol"},
		{wk.privateFolder(asUser("carol")), "private/carol"},
	} {
		if c.got != c.want {
			t.Errorf("%q, want %q", c.got, c.want)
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
		wk, _ := configWiki(t, "[user alice]\npassword = "+hashPassword("alice-pw")+"\ngroups = dev\n[user bob]\npassword = "+hashPassword("bob-pw")+"\n")
		wk.cfg.GitEnabled = true
		wk.gitSetup()
		for _, rel := range strings.Fields(c.files) {
			writeTestPage(t, wk, rel)
		}
		if err := wk.commitOthersDrafts(asUser("bob")); err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(wk.runGit("log", "-1", "--format=%s").Stdout); got != c.want {
			t.Errorf("the commit of %s: %q, want %q", c.files, got, c.want)
		}
	}
}

// Whether a path is in the users' or the groups' folder: its first name, as
// spelled (who folds case or cleans the path does so first). Each caller
// answers as it did when it spelled the folder itself: isQuicknote and
// noteTaskCommit asked for "private/" first, notYours and notYoursFolder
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
		if got := inUsersFolder(c.p); got != c.users {
			t.Errorf("inUsersFolder(%q): %v", c.p, got)
		}
		if got := inGroupsFolder(c.p); got != c.groups {
			t.Errorf("inGroupsFolder(%q): %v", c.p, got)
		}
		// noteTaskCommit's test of a user's task file, as it was spelled.
		if got, was := inUsersFolder(c.p) && strings.Contains(c.p, "/_tasks/"), strings.HasPrefix(c.p, "private/") && strings.Contains(c.p, "/_tasks/"); got != was {
			t.Errorf("a user's task file %q: %v, was %v", c.p, got, was)
		}
		for _, f := range []string{c.p, c.p + "/_tasks/tasks.json"} {
			if got, was := inUsersFolder(f) && strings.Contains(f, "/_tasks/"), strings.HasPrefix(f, "private/") && strings.Contains(f, "/_tasks/"); got != was {
				t.Errorf("a user's task file %q: %v, was %v", f, got, was)
			}
		}
	}
}

// A group's home is linked by its route, which for every name a group can
// have is what the links spelled from the folder's name were.
func TestAGroupsHomeIsLinkedByItsRoute(t *testing.T) {
	for _, g := range []string{"dev", "a", "0", "a-b", "ops-2", strings.Repeat("z", 40), "abcdefghijklmnopqrstuvwxyz0123456789-"} {
		if !groupNameRE.MatchString(g) {
			t.Fatalf("%s is no group's name", g)
		}
		if got, was := groupHomeURL(g), "/"+groupFolder(g); got != was {
			t.Errorf("%s: %s, was %s", g, got, was)
		}
	}
	for _, r := range "abcdefghijklmnopqrstuvwxyz0123456789-" {
		if url.PathEscape(string(r)) != string(r) {
			t.Errorf("%c is escaped in a path", r)
		}
	}
}

// The task store's folders, as Zonewiki tells it (ownerFolder, folderOwner),
// for each folder the store's own TestFileOwner asks about.
func TestTheTaskStoresFolders(t *testing.T) {
	for owner, want := range map[Owner]string{"": "", "alice": "private/alice", "@dev": "groups/dev", "@": "private/@", "@@dev": "groups/@dev"} {
		if got := ownerFolder(owner); got != want {
			t.Errorf("ownerFolder(%q): %q, want %q", owner, got, want)
		}
	}
	for _, c := range []struct {
		folder string
		owner  Owner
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
		if owner, ok := folderOwner(c.folder); owner != c.owner || ok != c.ok {
			t.Errorf("folderOwner(%q): %q %v, want %q %v", c.folder, owner, ok, c.owner, c.ok)
		}
	}
}

// What the commands and the settings say of private/ without users, as
// they said it.
func TestTheUsersFolderInTheCommandsWords(t *testing.T) {
	wk, _ := configWiki(t, "[user alice]\npassword = "+hashPassword("alice-pw")+"\n")
	rewrite(t, wk.configPath(), "locale = fr\n")
	wk.reloadSettings()
	if got := wk.settingsError(); got != ".zone/config sets no users and no password now, which leaves the wiki without a login "+
		"(and private/ open to everyone): Zonewiki takes that only at its next start (Zonewiki keeps its settings from before)" {
		t.Errorf("the reload: %q", got)
	}

	wiki := t.TempDir()
	getenv := func(k string) string {
		if k == "ZONE_DATA" {
			return wiki
		}
		return ""
	}
	if err := settingsfile.Write(filepath.Join(wiki, ".zone", "config"), "[user alice]\npassword = "+hashPassword("alice-pw")+"\n"); err != nil {
		t.Fatal(err)
	}
	user := func(input string, args ...string) (string, string) {
		var out, errs bytes.Buffer
		userMain(wk, args, getenv, strings.NewReader(input), &out, &errs)
		return out.String(), errs.String()
	}
	if _, errs := user("", "remove", "alice"); errs != "zonewiki user: alice is the last user. Without users the wiki has no login and private/ is an "+
		"ordinary folder everyone sees. Remove them with --password to set the wiki's password instead, or with --open for no login.\n" {
		t.Errorf("remove the last: %q", errs)
	}
	if out, _ := user("wiki-password\nwiki-password\n", "remove", "alice", "--password"); !strings.Contains(out,
		"\nNo users now: the wiki's password signs in, and private/ is an ordinary folder.\n") {
		t.Errorf("remove the last, with a password: %q", out)
	}
	user("password\npassword\n", "add", "carol")
	if out, _ := user("", "remove", "carol", "--open"); !strings.Contains(out,
		"\nNo users and no password now: the wiki has no login, and private/ is an ordinary folder. "+
			"A running Zonewiki takes this only at its next start (restart it).\n") {
		t.Errorf("remove the last, open: %q", out)
	}
}
