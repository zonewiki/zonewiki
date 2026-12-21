package access

// Who reads the past: a PastSeer asked anew once the settings change, and
// a list's name in a commit's message hidden by the registries the commit
// had (tests moved from the wiki's changes_test.go).

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// movedGitAccess, a copy of the wiki tests' importOpWiki: users alice (in
// dev), bob and vera (a viewer), a home page, and git.
func movedGitAccess(t *testing.T) *Access {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	ac, _ := configAccess(t, entriesUser("alice", "groups = dev\n")+entriesUser("bob", "")+entriesUser("vera", "role = viewer\n"))
	putTestFile(t, ac, "main/index.md", "# Home\n\nWelcome.\n")
	storetest.GitOn(t, ac.Store)
	return ac
}

// movedHeadSHA, a copy of the wiki tests' headSHA: the commit HEAD names.
func movedHeadSHA(t *testing.T, ac *Access) string {
	t.Helper()
	if store.OpenerInUse() != nil {
		h, err := ac.HistoryIn("")
		if err != nil {
			t.Fatal("no history of the wiki's store:", err)
		}
		v, err := h.Head(context.Background())
		if err != nil || v == "" {
			t.Fatal("no head in the wiki's store:", err)
		}
		return string(v)
	}
	return strings.TrimSpace(ac.RunGit("rev-parse", "HEAD").Stdout)
}

// What a PastSeer asked once is asked anew once other settings are in
// effect: a request held up past DrainWait sees a change come in, and
// a reader taken out of a space mustn't go on being told its files from
// what was asked of the settings before, any more than when each file is
// asked alone.
func TestAPastSeerAsksAnewOnceTheSettingsChange(t *testing.T) {
	t.Parallel()
	ac, _ := configAccess(t, "[user alice]\npassword = "+people.HashPassword("a")+"\ngroups = dev\n[user bob]\npassword = "+people.HashPassword("b")+"\n")
	past := ac.PastSeer(AsUser("alice"))
	if !past.At("dev/plan.md", "") {
		t.Fatal("alice, in dev, doesn't see dev/plan.md")
	}
	if err := ac.SetSpaceMembers("", "dev", []people.SpaceEntry{{Who: "bob", Role: people.SpaceOwns}}); err != nil {
		t.Fatal(err)
	}
	if ac.CanSeeInHistoryAt(AsUser("alice"), "dev/plan.md", "") {
		t.Fatal("alice still in dev once its list names bob alone")
	}
	if past.At("dev/plan.md", "") {
		t.Error("the PastSeer still tells alice dev/plan.md, from the settings before")
	}
}

// A registry committed that doesn't parse hides a list's name from who
// doesn't see its space.
func TestAListNameStaysHiddenWhenItsRegistryDoesntParse(t *testing.T) {
	ac := movedGitAccess(t)
	rel, _ := ac.WikiRel(ac.TaskFiles.ListsPath(taskmodel.SpaceOwner("dev")))
	msg := "Change list #secretboard"
	accessLandTexts(t, ac, "alice", msg, map[string]*string{rel: ptr("not json")})
	sha := storetest.HeadSHA(t, ac.Store, "dev")
	if got, hidden := ac.HideCommitNames(AsUser("bob"), storage.VersionAt{Store: "dev", ID: storage.Version(sha)}, msg, []string{rel}), MsgListChangedHidden.With().String(); got != hidden {
		t.Errorf("bob, registry not JSON: %q, want %q", got, hidden)
	}
	// In a wiki of its own (a registry before that didn't parse hides too),
	// a registry that parses and doesn't name the list: the name is shown,
	// so the one above was hidden for the registry, not for the version.
	ac = movedGitAccess(t)
	accessLandTexts(t, ac, "alice", msg, map[string]*string{rel: ptr(`{"lists":[{"name":"board"}]}`)})
	if got := ac.HideCommitNames(AsUser("bob"), storage.VersionAt{Store: "dev", ID: storage.Version(storetest.HeadSHA(t, ac.Store, "dev"))}, msg, []string{rel}); got != msg {
		t.Errorf("bob, a registry without the name: %q, want %q", got, msg)
	}
}

// A first commit has no before to read: a registry it holds still tells
// which lists it names, and a list not in it isn't hidden.
func TestAFirstCommitsRegistryIsReadWithoutABefore(t *testing.T) {
	accessOnDiskOnly(t, "a registry on disk taken into git's first commit by GitSetup only git has")
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	ac, _ := configAccess(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\ngroups = dev\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	path := ac.TaskFiles.ListsPath(taskmodel.SpaceOwner("dev"))
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"lists":[{"name":"secretboard"}]}`), 0o666); err != nil {
		t.Fatal(err)
	}
	storetest.GitOn(t, ac.Store, "dev") // dev's folder, made by hand after the stores were read
	sha := storetest.HeadSHA(t, ac.Store, "dev")
	if p := strings.TrimSpace(storetest.GitIn(t, ac.Store, "dev", "log", "-1", "--format=%P", sha).Stdout); p != "" {
		t.Fatalf("HEAD has parents %q, want a first commit", p)
	}
	rel, _ := ac.WikiRel(path)
	for _, c := range []struct{ msg, want string }{
		{"Add list #board", "Add list #board"},
		{"Add list #secretboard", MsgListChangedHidden.With().String()},
	} {
		for _, user := range []string{"alice", "bob"} {
			want := c.want
			if user == "alice" {
				want = c.msg
			}
			if got := ac.HideCommitNames(AsUser(user), storage.VersionAt{Store: "dev", ID: storage.Version(sha)}, c.msg, []string{rel}); got != want {
				t.Errorf("%s, %q: %q, want %q", user, c.msg, got, want)
			}
		}
	}
}

// A registry landed in a version is read for that version's names, in
// whichever store keeps the wiki (TestAFirstCommitsRegistryIsReadWithoutABefore
// on git's first commit): a list it names is hidden from who isn't in the
// space, one it doesn't name is shown.
func TestAListRegistrysVersionIsReadForItsNames(t *testing.T) {
	t.Parallel()
	ac := movedGitAccess(t)
	rel, _ := ac.WikiRel(ac.TaskFiles.ListsPath(taskmodel.SpaceOwner("dev")))
	accessLandTexts(t, ac, "alice", "Add list #secretboard", map[string]*string{rel: ptr(`{"lists":[{"name":"secretboard"}]}`)})
	sha := storetest.HeadSHA(t, ac.Store, "dev")
	for _, c := range []struct{ msg, want string }{
		{"Add list #board", "Add list #board"},
		{"Add list #secretboard", MsgListChangedHidden.With().String()},
	} {
		for _, user := range []string{"alice", "bob"} {
			want := c.want
			if user == "alice" {
				want = c.msg
			}
			if got := ac.HideCommitNames(AsUser(user), storage.VersionAt{Store: "dev", ID: storage.Version(sha)}, c.msg, []string{rel}); got != want {
				t.Errorf("%s, %q: %q, want %q", user, c.msg, got, want)
			}
		}
	}
}

// movedWritePage, a copy of the wiki tests' write: the file rel holds
// text; its path.
func movedWritePage(t *testing.T, ac *Access, rel, text string) string {
	t.Helper()
	p := filepath.Join(ac.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	return p
}

// HistoryPlaceOf differs from PlaceOf only in how it reads spaces/, so the
// doors that read the past ask the rule of the doors to what is on disk
// everywhere else; without users it is everyone's, as PlaceOf. A task's
// file in the main space's folder is the exception: every version there is
// the main space's past (seesTaskFilesPast; taskfilesmend_test.go).
func TestTheHistorysPlaceIsTheLiveOne(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	withGroups(t, ac, nil, "alice:dev", "bob")
	for _, rel := range []string{"main/index", "main/notes/x.md", "~/alice/home/x", "~/bob/home/x", "dev/x", "x_y/z", "~/ghost/home/x",
		"main/spaces", "~/Alice/Home/x", "main/_tasks/tasks.json", ".zone/config", "main/privately/alice/x", "main/groupsx/dev/x"} {
		if ac.HistoryPlaceOf(rel) != ac.PlaceOf(rel) {
			t.Errorf("%s: the history's place isn't PlaceOf's", rel)
		}
		for _, name := range []string{"alice", "bob", store.Visitor} {
			if ac.CanSeeInHistory(AsUser(name), rel) != ac.CanSeePath(AsUser(name), rel) {
				t.Errorf("%s, %s: the history's rule isn't CanSeePath's", name, rel)
			}
		}
	}
	plain := testAccess(t, nil)
	for _, rel := range []string{"main/private/alice/x", "main/groups/dev/x", "main/private"} {
		if !plain.HistoryPlaceOf(rel).Shared() || !plain.CanSeeInHistory(Asker{}, rel+".md") {
			t.Errorf("without users %s isn't everyone's", rel)
		}
	}
}

// A version under private/<user>/ or groups/<group>/, where a user's and a
// space's pages were kept before spaces/, is no longer that user's or that
// space's past: it is read as the same path is on disk (PlaceOf), in any
// case, so alice reads her old private pages' past and dev's only as a
// member of the main space does.
func TestThePastInTheOldFoldersIsNoUsersNorSpaces(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	withGroups(t, ac, nil, "alice:dev", "bob")
	for rel, was := range map[string]place.Place{
		"main/private/alice/x.md": {Kind: place.OfUser, Name: "alice"}, "main/Private/Alice/x.md": {Kind: place.OfUser, Name: "alice"},
		"main/private/bob/../alice/x.md": {Kind: place.OfUser, Name: "alice"},
		"main/groups/dev/x.md":           {Kind: place.OfSpace, Name: "dev"}, "main/Groups/DEV/x.md": {Kind: place.OfSpace, Name: "dev"},
		"main/groups/dev/_tasks/files/abc/a.png": {Kind: place.OfSpace, Name: "dev"},
	} {
		if got := ac.HistoryPlaceOf(rel); got == was || got != ac.PlaceOf(rel) {
			t.Errorf("HistoryPlaceOf(%q) = %+v, want PlaceOf's %+v, not the old place's", rel, got, ac.PlaceOf(rel))
		}
		for _, name := range []string{"alice", "bob", store.Visitor} {
			if ac.CanSeeInHistory(AsUser(name), rel) != ac.CanSeePath(AsUser(name), rel) {
				t.Errorf("%s, %s: the history's rule isn't CanSeePath's", name, rel)
			}
		}
	}
}

// What the history holds in spaces/ is read with A–Z folded alone, as the
// name check (GroupNameTaken, :(icase) in git) finds it: a spelling it
// can't find (ſpaces/kit/, spaces/Kit/ with a Kelvin sign) is no one's in
// the history, so a new group of the name reads none of an old one's
// past; likewise a user's folder.
func TestTheHistoryInSpacesFoldsAsTheNameCheck(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	ac.Cfg.Caps.History = true
	ac.GitSetup()
	withGroups(t, ac, nil, "alice:kit", "bob")
	rels := []string{"ſpaces/kit/x.md", "spaces/Kit/y.md", "ſpaces/~bob/z.md"}
	for _, rel := range rels {
		if store.OpenerInUse() != nil { // the store's own versions; a "~" out of place its rules refuse
			if !strings.Contains(rel, "~") {
				text := "# Old secret\n"
				accessLandTexts(t, ac, "alice", "Create", map[string]*string{rel: &text})
				accessLandTexts(t, ac, "alice", "Delete", map[string]*string{rel: nil})
			}
			continue
		}
		p := movedWritePage(t, ac, rel, "# Old secret\n")
		if err := ac.GitCommit("alice", "Create", p); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Join(ac.Cfg.Data, strings.SplitN(rel, "/", 2)[0])); err != nil {
			t.Fatal(err)
		}
		_ = ac.GitCommit("alice", "Delete", p)
	}
	withGroups(t, ac, nil, "alice", "bob:kit")
	for _, rel := range rels {
		for _, who := range []string{"alice", "bob"} {
			if ac.CanSeeInHistory(AsUser(who), rel) {
				t.Errorf("%s reads the history at %s", who, rel)
			}
		}
	}
	if !ac.CanSeeInHistory(AsUser("bob"), "spaces/kit/w.md") || !ac.CanSeeInHistory(AsUser("bob"), "Spaces/Kit/w.md") {
		t.Error("an ASCII spelling of the group's folder isn't the group's")
	}
}

// The made spaces' list names, kept as read, take in a space that comes
// after they were read (here by hand) whatever spaces/ itself looks like
// then: a folder made within one tick of the file system's clock, or
// while the names were read, leaves spaces/ with the time it had, and here
// with its size too (one folder gone, one of a name as long come), and
// its lists' names would be shown to everyone for good.
func TestAMadeSpacesListNamesTakeInANewSpace(t *testing.T) {
	accessOnDiskOnly(t, "spaces/ kept at its time and size by hand (os.Chtimes) only a disk has; the store's made spaces: TestAMadeSpacesListNameIsHiddenFromAnOutsider")
	t.Parallel()
	ac, _ := configAccess(t, entriesUser("owner", "")+entriesUser("outsider", ""))
	folder := filepath.Join(ac.Cfg.Data, place.SpacesDir)
	for _, dir := range []string{"lone", "temp"} {
		if err := os.MkdirAll(filepath.Join(folder, dir), 0o777); err != nil {
			t.Fatal(err)
		}
	}
	writeSpace(t, ac, "frsh", "members = owner:owns\n")
	msg := "Rename #newplan to x"
	if got := ac.HideNames(AsUser("outsider"), msg, nil); got != msg { // the names read now
		t.Fatalf("a list no space has is hidden: %q", got)
	}
	st, err := os.Stat(folder)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(folder, "temp")); err != nil {
		t.Fatal(err)
	}
	reg := ac.TaskFiles.ListsPath(taskmodel.SpaceOwner("frsh"))
	if err := os.MkdirAll(filepath.Dir(reg), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(reg, []byte(`{"lists": [{"name": "newplan"}]}`+"\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(folder, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	if now, err := os.Stat(folder); err != nil || now.Size() != st.Size() || !now.ModTime().Equal(st.ModTime()) {
		t.Skipf("spaces/ doesn't look as it did here: %v", err)
	}
	if got := ac.HideNames(AsUser("outsider"), msg, nil); got == msg {
		t.Errorf("the new space's list is named to an outsider: %q", got)
	}
	if got := ac.HideNames(AsUser("owner"), msg, nil); got != msg {
		t.Errorf("hidden from frsh's owner: %q", got)
	}
}
