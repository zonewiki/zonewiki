package access

// Decision tables of who may find, see, make, put, restore and manage
// what: every decision asked of an owner, a member who writes, one who
// reads, a viewer, another user, a disabled one and a visitor, with rows
// it allows and rows it refuses.

import (
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// decisionsAccess: opsAccess with gus, an editor in no group and in no
// space but the main one, and the garden's list widened: alice owns it,
// bob writes in it, frank reads it, vera, a viewer, is named to write,
// and carol, disabled, is named to write too.
func decisionsAccess(t *testing.T) *Access {
	t.Helper()
	ac := opsAccess(t)
	ac.Settings().Users["gus"] = &people.User{Name: "gus"}
	writeSpace(t, ac, "garden", "title = The garden\nmembers = alice:owns, bob:writes, frank:reads, vera:writes, carol:writes\n")
	return ac
}

// decisionsAskers: who asks, by a name for the tables: carol is disabled,
// visitor a public wiki's visitor.
func decisionsAskers() map[string]Asker {
	return map[string]Asker{
		"alice": AsUser("alice"), "bob": AsUser("bob"), "frank": AsUser("frank"), "vera": AsUser("vera"),
		"gus": AsUser("gus"), "carol": AsUser("carol"), "dana": AsUser("dana"), "visitor": AsUser(store.Visitor),
	}
}

// decisionsCheck: ask(who) for each row against want, and that want has
// a row allowed and one refused.
func decisionsCheck(t *testing.T, what string, want map[string]bool, ask func(Asker) bool) {
	t.Helper()
	var yes, no bool
	for who, w := range want {
		yes, no = yes || w, no || !w
		user, ok := decisionsAskers()[who]
		if !ok {
			t.Fatalf("%s: no asker %q", what, who)
		}
		if got := ask(user); got != w {
			t.Errorf("%s, %s: %v, want %v", what, who, got, w)
		}
	}
	if !yes || !no {
		t.Fatalf("%s: the table allows or refuses no one", what)
	}
}

// Who finds a page in a list, a search or the history: who is in its
// space, whatever their role; a page of the main space, whose first list
// takes in everyone, a visitor too (whether a visitor is let in at all is
// the public mode's, asked at the door), never a disabled user.
func TestCanFindGoesByWhoIsInThePlace(t *testing.T) {
	t.Parallel()
	ac := decisionsAccess(t)
	writePages(t, ac, "plans", "spaces/~/bob/mine")
	decisionsCheck(t, "garden's page", map[string]bool{"alice": true, "bob": true, "frank": true, "vera": true,
		"gus": false, "carol": false, "dana": false, "visitor": false}, func(u Asker) bool { return ac.CanFind(u, "spaces/garden/beds") })
	decisionsCheck(t, "the main space's page", map[string]bool{"alice": true, "gus": true, "vera": true, "dana": true,
		"visitor": true, "carol": false}, func(u Asker) bool { return ac.CanFind(u, "plans") })
	decisionsCheck(t, "bob's private page", map[string]bool{"bob": true, "alice": false, "dana": false, "visitor": false},
		func(u Asker) bool { return ac.CanFind(u, "spaces/~/bob/mine") })
}

// Who manages a list of the garden: its space's owners and who the list
// names its owner, if they write there; never who only reads, a viewer
// named its owner, another user or a visitor. A private list is its
// owner's alone.
func TestCanManageListOfASpace(t *testing.T) {
	t.Parallel()
	ac := decisionsAccess(t)
	l := tasksyntax.ListInfo{Ref: "garden/beds", Name: "beds", Owner: taskmodel.SpaceOwner("garden")}
	manages := func(l tasksyntax.ListInfo) func(Asker) bool {
		return func(u Asker) bool { return ac.CanManageList(u, l) }
	}
	decisionsCheck(t, "no owners named", map[string]bool{"alice": true, "bob": false, "frank": false, "vera": false,
		"gus": false, "dana": false, "visitor": false}, manages(l))
	l.Owners = []string{"bob", "frank", "vera", "gus"}
	decisionsCheck(t, "bob, frank, vera and gus named", map[string]bool{"alice": true, "bob": true, "frank": false,
		"vera": false, "gus": false, "visitor": false}, manages(l))
	own := tasksyntax.ListInfo{Ref: "private/todo", Name: "todo", Owner: taskmodel.UserOwner("bob")}
	decisionsCheck(t, "bob's private list", map[string]bool{"bob": true, "alice": false, "dana": false, "visitor": false}, manages(own))
}

// What the history shows of a file at a commit, and a PastSeer asked of
// many files alike: the garden's page to who is in the garden, bob's own
// file to bob; asked twice the same, the second from what it kept.
func TestCanSeeInHistoryAtAndThePastSeerAgree(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	ac := movedGitOpsAccess(t)
	writeSpace(t, ac, "garden", "title = The garden\nmembers = alice:owns, bob:writes, frank:reads, vera:writes, carol:writes\n")
	ac.Settings().Users["gus"] = &people.User{Name: "gus"}
	mine := "# Mine\n"
	accessLandTexts(t, ac, "bob", "Save", map[string]*string{"spaces/~/bob/x.md": &mine})
	sha := movedHeadSHA(t, ac)
	for rel, want := range map[string]map[string]bool{
		"spaces/garden/beds.md": {"alice": true, "bob": true, "frank": true, "vera": true, "gus": false, "carol": false, "visitor": false},
		"spaces/~/bob/x.md":     {"bob": true, "alice": false, "dana": false, "gus": false, "visitor": false},
		".zone/config":          {"alice": false, "dana": false},
	} {
		if rel == ".zone/config" {
			want["bob"] = false // no row allowed: no one reads the settings file in the past
			for who, w := range want {
				if ac.CanSeeInHistoryAt(decisionsAskers()[who], rel, sha) != w || ac.PastSeer(decisionsAskers()[who]).At(rel, sha) != w {
					t.Errorf("%s reads %s in the past", who, rel)
				}
			}
			continue
		}
		decisionsCheck(t, rel+" at HEAD", want, func(u Asker) bool { return ac.CanSeeInHistoryAt(u, rel, sha) })
		decisionsCheck(t, rel+" by a PastSeer", want, func(u Asker) bool {
			ps := ac.PastSeer(u)
			first := ps.At(rel, sha)
			if again := ps.At(rel, sha); again != first {
				t.Errorf("%s: a PastSeer's second answer %v, its first %v", u.Name, again, first)
			}
			return first
		})
	}
}

// Who may make a page straight in a folder: who sees and writes there; not
// who only reads there, a viewer, another user or a visitor.
func TestMayMakePageInAFolder(t *testing.T) {
	t.Parallel()
	ac := decisionsAccess(t)
	decisionsCheck(t, "the garden", map[string]bool{"alice": true, "bob": true, "frank": false, "vera": false,
		"gus": false, "carol": false, "visitor": false}, func(u Asker) bool { return ac.MayMakePageIn(u, "spaces/garden") })
	decisionsCheck(t, "the wiki's top", map[string]bool{"alice": true, "gus": true, "dana": true, "vera": false,
		"carol": false, "visitor": false}, func(u Asker) bool { return ac.MayMakePageIn(u, "") })
	decisionsCheck(t, "bob's own folder", map[string]bool{"bob": true, "alice": false, "dana": false},
		func(u Asker) bool { return ac.MayMakePageIn(u, "spaces/~/bob") })
}

// Who may put a list or a task at a place: who sees its tasks and writes
// there. Who isn't in a space is told so by the space's name alone; who
// names another's private place is told there is none; who reads there
// is refused as one who only reads.
func TestMayPutAtAPlace(t *testing.T) {
	t.Parallel()
	ac := decisionsAccess(t)
	garden := taskmodel.SpaceOwner("garden")
	decisionsCheck(t, "the garden", map[string]bool{"alice": true, "bob": true, "frank": false, "vera": false,
		"gus": false, "visitor": false}, func(u Asker) bool { return ac.MayPutAt(u, garden) == nil })
	if err := ac.MayPutAt(AsUser("gus"), garden); err == nil || !strings.Contains(err.Error(), "garden") {
		t.Errorf("gus, outside the garden: %v", err)
	}
	decisionsCheck(t, "the main space", map[string]bool{"alice": true, "gus": true, "vera": false, "visitor": false},
		func(u Asker) bool { return ac.MayPutAt(u, taskmodel.SharedOwner()) == nil })
	decisionsCheck(t, "bob's private place", map[string]bool{"bob": true, "alice": false, "dana": false, "visitor": false},
		func(u Asker) bool { return ac.MayPutAt(u, taskmodel.UserOwner("bob")) == nil })
	if a, b := ac.MayPutAt(AsUser("alice"), taskmodel.UserOwner("bob")), ac.MayPutAt(AsUser("alice"), taskmodel.UserOwner("nobody")); a == nil || b == nil || a.Error() != b.Error() {
		t.Errorf("alice naming bob's private place is told %v, naming none %v", a, b)
	}
}

// Who may bring back an ended space: its owners and an admin, never who
// writes in it, a viewer, another user or a visitor; and no one a space
// that hasn't ended.
func TestMayRestoreAnEndedSpace(t *testing.T) {
	t.Parallel()
	ac := decisionsAccess(t)
	garden := SpacePlace("garden")
	for _, who := range []string{"alice", "dana", "bob"} {
		if ac.MayRestore(AsUser(who), garden) {
			t.Errorf("%s restores the garden, which hasn't ended", who)
		}
	}
	writeSpace(t, ac, "garden", "title = The garden\nmembers = alice:owns, bob:writes, frank:reads, vera:writes, carol:writes\nended = yes\n")
	decisionsCheck(t, "the garden ended", map[string]bool{"alice": true, "dana": true, "bob": false, "frank": false,
		"vera": false, "gus": false, "carol": false, "visitor": false}, func(u Asker) bool { return ac.MayRestore(u, garden) })
	if ac.MayRestore(Asker{Name: "alice", ReadOnly: true}, garden) {
		t.Error("alice's connection that only reads restores the garden")
	}
}

// Who may write task files at places: all of them or none: who writes at
// each; one place they only read refuses the whole write.
func TestMayWriteTaskFilesAtEveryPlace(t *testing.T) {
	t.Parallel()
	ac := decisionsAccess(t)
	garden, main := taskmodel.SpaceOwner("garden"), taskmodel.SharedOwner()
	decisionsCheck(t, "the garden", map[string]bool{"alice": true, "bob": true, "frank": false, "vera": false,
		"gus": false, "carol": false, "visitor": false}, func(u Asker) bool { return ac.MayWriteTaskFiles(u, garden) == nil })
	decisionsCheck(t, "the main space and the garden", map[string]bool{"bob": true, "frank": false, "gus": false},
		func(u Asker) bool { return ac.MayWriteTaskFiles(u, main, garden) == nil })
	decisionsCheck(t, "no place", map[string]bool{"gus": true, "vera": false, "visitor": false},
		func(u Asker) bool { return ac.MayWriteTaskFiles(u) == nil })
}

// The zero Owner (a field never set) is no one's to the access code: its
// place is no one's (OwnerPlace), nobody sees its tasks, and a write of its
// task files is refused as itself (taskmodel.ErrNoOwner), to alice, who
// writes everywhere, too. Seen failing before MayWriteTaskFiles asked
// Check (another refusal's words).
func TestTheZeroOwnerIsNoOnesToAccess(t *testing.T) {
	t.Parallel()
	ac := decisionsAccess(t)
	var zero Owner
	if p := ac.OwnerPlace(zero); p != (place.Place{}) {
		t.Errorf("the zero owner's place: %+v, want no one's", p)
	}
	for _, u := range []Asker{AsUser("alice"), AsUser("bob")} {
		if ac.SeesTasksAt(u, ac.OwnerPlace(zero)) {
			t.Errorf("%s sees the zero owner's tasks", u.Name)
		}
		if err := ac.MayWriteTaskFiles(u, taskmodel.SharedOwner(), zero); !errors.Is(err, taskmodel.ErrNoOwner) {
			t.Errorf("%s writes the zero owner's task files: %v, want ErrNoOwner", u.Name, err)
		}
	}
}

// Who sees a file by its path in the wiki: CanSeePath of it inside the
// wiki; nothing outside it.
func TestSeesFileByItsPath(t *testing.T) {
	t.Parallel()
	ac := decisionsAccess(t)
	beds := filepath.Join(ac.Cfg.Data, "spaces", "garden", "beds.md")
	decisionsCheck(t, "the garden's page", map[string]bool{"alice": true, "frank": true, "gus": false, "carol": false,
		"visitor": false}, func(u Asker) bool { return ac.SeesFile(u, beds) })
	for _, path := range []string{ac.ConfigPath(), filepath.Dir(ac.Cfg.Data) + "/other.md", "/etc/passwd"} {
		if ac.SeesFile(AsUser("dana"), path) {
			t.Errorf("dana, an admin, sees %s", path)
		}
	}
}

// Who sees into a folder: a space's to who is in it; spaces/ and spaces/~
// to who has a place there, never a visitor.
func TestSeesInAFolder(t *testing.T) {
	t.Parallel()
	ac := decisionsAccess(t)
	decisionsCheck(t, "the garden's folder", map[string]bool{"alice": true, "frank": true, "vera": true, "gus": false,
		"carol": false, "visitor": false}, func(u Asker) bool { return ac.SeesIn(u, "spaces/garden") })
	decisionsCheck(t, "spaces/", map[string]bool{"gus": true, "alice": true, "visitor": false},
		func(u Asker) bool { return ac.SeesIn(u, "spaces") })
	decisionsCheck(t, "bob's folder", map[string]bool{"bob": true, "alice": false, "dana": false, "visitor": false},
		func(u Asker) bool { return ac.SeesIn(u, "spaces/~/bob") })
}

// Who sees a task's files: who sees the task; a disabled user, a visitor
// and an id that is no folder's name never. Before there is a task of an
// id, who put its first file there alone.
func TestSeesTaskFilesOfATask(t *testing.T) {
	t.Parallel()
	ac := decisionsAccess(t)
	writeTasks(t, ac, taskmodel.SpaceOwner("garden"), &Task{ID: "t-water", Title: "Water"})
	decisionsCheck(t, "a task of the garden", map[string]bool{"alice": true, "bob": true, "frank": true, "gus": false,
		"carol": false, "visitor": false}, func(u Asker) bool { return ac.SeesTaskFiles(u, "t-water") })
	for _, id := range []string{"../t-water", "t-water/..", "T-WATER", "t-none"} {
		for _, who := range []string{"alice", "dana", "bob"} {
			if ac.SeesTaskFiles(AsUser(who), id) {
				t.Errorf("%s sees the files of %q", who, id)
			}
		}
	}
}

// Of names, those among a place's people, A–Z, however many of either.
func TestSeersAmongAPlacesPeople(t *testing.T) {
	t.Parallel()
	ac := decisionsAccess(t)
	garden := SpacePlace("garden")
	for _, c := range []struct {
		names []string
		want  []string
	}{
		{[]string{"alice", "gus"}, []string{"alice"}},
		{[]string{"alice", "bob", "carol", "dana", "frank", "gus", "vera", "zed"}, []string{"alice", "bob", "frank", "vera"}},
		{[]string{"gus", "zed"}, nil},
		{nil, nil},
	} {
		if got := ac.SeersAmong(ac.Settings(), garden, c.names); !slices.Equal(got, c.want) {
			t.Errorf("of %v: %v, want %v", c.names, got, c.want)
		}
	}
	if got := ac.SeersAmong(ac.Settings(), place.Place{Kind: place.OfUser, Name: "bob"}, []string{"alice", "bob"}); !slices.Equal(got, []string{"bob"}) {
		t.Errorf("of bob's place: %v", got)
	}
}

// A guide reading reads a start's lines and a file's pulled in before the
// last step; not one at the last step, nor one it never reached.
func TestAGuideReadingReadsUpToTheLastStep(t *testing.T) {
	t.Parallel()
	r := GuideReading{starts: map[string]bool{"/w/wiki-guide.md": true},
		steps: map[string]int{"/w/a.md": 0, "/w/b.md": ImportDepth - 1, "/w/c.md": ImportDepth}}
	for file, want := range map[string]bool{"/w/wiki-guide.md": true, "/w/a.md": true, "/w/b.md": true, "/w/c.md": false, "/w/d.md": false} {
		if got := r.Reads(file); got != want {
			t.Errorf("%s: %v, want %v", file, got, want)
		}
	}
}

// What a list's space is said as: the main space by its title (and, in
// full, who is in it), a space by its label (its title and name) and its
// list, a private list
// as its owner's alone.
func TestAListsSpaceIsSaid(t *testing.T) {
	t.Parallel()
	ac := decisionsAccess(t)
	for _, c := range []struct {
		owner       Owner
		said, short string
	}{
		{taskmodel.SharedOwner(), "the space Wiki, the main space (everyone who uses the wiki)", "the space Wiki, the main space"},
		{taskmodel.SpaceOwner("garden"), "the space The garden (garden) (alice, bob, frank, vera, carol: alice, bob, frank and vera)", "the space The garden (garden)"},
		{taskmodel.UserOwner("bob"), "only bob (a private list, in spaces/~/bob/)", "private: only the user sees it"},
	} {
		if got := ac.ListSeenBy(c.owner); got != c.said {
			t.Errorf("%q: ListSeenBy %q, want %q", c.owner, got, c.said)
		}
		if got := ac.ListSpaceSaid(c.owner); got != c.short {
			t.Errorf("%q: ListSpaceSaid %q, want %q", c.owner, got, c.short)
		}
	}
	writeSpace(t, ac, place.MainSpaceFile, "title = Home\nmembers = alice, admins:owns\n")
	if got := ac.ListSeenBy(taskmodel.SharedOwner()); got != "the space Home, the main space (alice and dana)" {
		t.Errorf("a narrowed main space: %q", got)
	}
}

// Who asks for a group's name that is taken is told the name.
func TestGroupTakenMsgNamesTheGroup(t *testing.T) {
	t.Parallel()
	if got := GroupTakenMsg("dev").String(); !strings.Contains(got, "dev") || got == GroupTakenMsg("ops").String() {
		t.Errorf("%q", got)
	}
}
