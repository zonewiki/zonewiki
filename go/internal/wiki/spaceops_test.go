package wiki

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// opsWiki: membersWiki (alice in dev and ops, bob in design, carol in dev
// and disabled, dana an admin in no group, vera a viewer in ops) with
// frank, an editor in no group, and the space garden that alice owns and
// bob writes in, with a page.
func opsWiki(t *testing.T) *Wiki {
	t.Helper()
	wk := membersWiki(t)
	wk.Settings().Users["frank"] = &User{Name: "frank"}
	writeSpace(t, wk, "garden", "title = The garden\nmembers = alice:owns, bob:writes\n")
	writeTestPage(t, wk, "spaces/garden/beds.md")
	return wk
}

// entries: the entries text writes, for a test.
func entries(t *testing.T, wk *Wiki, text string) []SpaceEntry {
	t.Helper()
	e, err := ParseSpaceEntries(wk.Settings(), text)
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return e
}

// readOnly: the user name through a connection that only reads.
func readOnly(name string) access.Asker {
	a := access.AsUser(name)
	a.ReadOnly = true
	return a
}

func TestWhoeverMayWriteMakesASpaceAndOwnsIt(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	name, err := wk.MakeSpaceOp(access.AsUser("bob"), " Kitchen ", "Our kitchen", entries(t, wk, "frank, @dev:owns"))
	if err != nil || name != "kitchen" {
		t.Fatalf("made %q: %v", name, err)
	}
	sp, ok := wk.Space("kitchen")
	if !ok || sp.Title != "Our kitchen" || SpaceEntriesText(sp.Entries) != "frank:writes, @dev:owns, bob:owns" {
		t.Fatalf("its file: %+v", sp)
	}
	if !wk.OwnedBy(access.SpacePlace("kitchen"), access.AsUser("bob")) || !wk.Sees(access.SpacePlace("kitchen"), access.AsUser("frank")) {
		t.Error("its maker owns it, and who it names is in it")
	}
	if _, err := os.Stat(filepath.Join(wk.Cfg.Data, "spaces/kitchen")); err == nil {
		t.Error("the file is all: the folder comes with the home, at a later visit")
	}
	for who, user := range map[string]access.Asker{"viewer": access.AsUser("vera"), "visitor": access.AsUser(store.Visitor), "read-only connection": readOnly("bob"),
		"disabled": access.AsUser("carol"), "no user": access.AsUser("stranger")} {
		if _, err := wk.MakeSpaceOp(user, "porch", "", nil); !refusedWith(err, refusal.RefusedReadOnly) {
			t.Errorf("%s made a space: %v", who, err)
		}
	}
	if _, ok := wk.Space("porch"); ok {
		t.Error("a refused space has a file")
	}
}

func TestASpaceNameIsOneASpaceCanHave(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	for _, bad := range []string{"private", "main", "everyone", "admins", "Main", "a_b", "-x", strings.Repeat("a", 41), "~alice", "a/b", ""} {
		if _, err := wk.MakeSpaceOp(access.AsUser("alice"), bad, "", nil); err == nil || refusedWith(err, refusal.RefusedExists) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	// A user's name and a group's are free: spaces/<name>/ is neither's.
	wk.Settings().Users["frank"].Groups = []string{"crew"}
	wk.Settings().JoinGroups()
	for _, free := range []string{"alice", "crew"} {
		if _, err := wk.MakeSpaceOp(access.AsUser("frank"), free, "", nil); err != nil {
			t.Errorf("%s: %v", free, err)
		}
	}
}

// What makes a name taken for good, each alone, and what is said: "taken",
// the same for each.
func TestASpacesNameIsTakenForGood(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cases := map[string]func(t *testing.T, wk *Wiki){
		"a space has it": func(t *testing.T, wk *Wiki) {},
		"a file that can't be read": func(t *testing.T, wk *Wiki) {
			writeSpace(t, wk, "garden2", "members = alice:owns\nnonsense = 1\n")
		},
		"an ended space": func(t *testing.T, wk *Wiki) {
			writeSpace(t, wk, "garden2", "members = alice:owns\nended = yes\n")
		},
		"a folder in spaces/, in another case": func(t *testing.T, wk *Wiki) {
			_ = os.MkdirAll(filepath.Join(wk.Cfg.Data, "Spaces", "Garden2", "_assets"), 0o777)
		},
		"the history under spaces/, in another case": func(t *testing.T, wk *Wiki) { committedAndGone(t, wk, "SPACES/Garden2/old.md") },
		"the history under spaces/, where git can't read it": func(t *testing.T, wk *Wiki) {
			committedAndGone(t, wk, "spaces/garden2/old.md")
			corruptHead(t, wk)
		},
		"a connection's limit": func(t *testing.T, wk *Wiki) {
			if err := wk.ChangeGrants(func(g []access.Grant) ([]access.Grant, error) {
				return append(g, access.Grant{ID: "x", User: "alice", Less: access.Less{Spaces: &[]string{"garden2"}}, RefreshExpires: wk.Now().Add(time.Hour)}), nil
			}); err != nil {
				t.Fatal(err)
			}
		},
		"an open authorization code": func(t *testing.T, wk *Wiki) {
			wk.AuthCodes.Lock()
			if wk.AuthCodes.ByHash == nil {
				wk.AuthCodes.ByHash = map[string]access.AuthCode{}
			}
			wk.AuthCodes.ByHash["h"] = access.AuthCode{Less: access.Less{Spaces: &[]string{"garden2"}}}
			wk.AuthCodes.Unlock()
		},
		"a watch of a page in it": func(t *testing.T, wk *Wiki) {
			wk.ChangeWatches("frank", func(w *Watched) bool { w.Watch = map[string]int64{"Spaces/garden2/old": 1}; return true })
		},
		"a list of it followed": func(t *testing.T, wk *Wiki) {
			wk.ChangeWatches("frank", func(w *Watched) bool {
				w.Lists = map[string]string{ListFollowKey(taskmodel.SpaceOwner("garden2"), "todo"): "2026-01-01T00:00"}
				return true
			})
		},
	}
	for what, setUp := range cases {
		t.Run(what, func(t *testing.T) {
			wk := opsWiki(t)
			wk.Cfg.GitEnabled = true
			if err := wk.GitSetup(); err != nil {
				t.Fatal(err)
			}
			name := "garden2"
			if what == "a space has it" {
				name = "garden"
			}
			setUp(t, wk)
			_, err := wk.MakeSpaceOp(access.AsUser("frank"), name, "", nil)
			if !refusedWith(err, refusal.RefusedExists) || !strings.Contains(err.Error(), "is taken") {
				t.Fatalf("made %s: %v", name, err)
			}
			if sp, ok := wk.Space(name); ok && strings.Contains(SpaceEntriesText(sp.Entries), "frank") {
				t.Error("the file was written")
			}
		})
	}
	// What lies in groups/ or its history is read as any main-space path:
	// it takes no space's name.
	free := map[string]func(t *testing.T, wk *Wiki){
		"a folder in groups/": func(t *testing.T, wk *Wiki) {
			_ = os.MkdirAll(filepath.Join(wk.Cfg.Data, "groups", "garden2", "_tasks"), 0o777)
		},
		"the history under groups/": func(t *testing.T, wk *Wiki) { committedAndGone(t, wk, "groups/garden2/old.md") },
	}
	for what, setUp := range free {
		t.Run(what, func(t *testing.T) {
			wk := opsWiki(t)
			wk.Cfg.GitEnabled = true
			if err := wk.GitSetup(); err != nil {
				t.Fatal(err)
			}
			setUp(t, wk)
			if _, err := wk.MakeSpaceOp(access.AsUser("frank"), "garden2", "", nil); err != nil {
				t.Errorf("taken: %v", err)
			}
		})
	}
}

// corruptHead: the wiki's latest commit made unreadable (its object's
// bytes replaced), so that a git log fails while HEAD still names it.
func corruptHead(t *testing.T, wk *Wiki) {
	t.Helper()
	corruptObject(t, wk, "HEAD")
	if r := wk.RunGit("log", "-1"); r.Code == 0 {
		t.Fatal("git still reads the log")
	}
}

// corruptObject: the object rev names (a commit, a tree: "HEAD^{tree}",
// "HEAD:private/alice") made unreadable, its bytes replaced.
func corruptObject(t *testing.T, wk *Wiki, rev string) {
	t.Helper()
	sha := strings.TrimSpace(wk.RunGit("rev-parse", rev).Stdout)
	if len(sha) < 3 {
		t.Fatalf("no object %s", rev)
	}
	obj := filepath.Join(wk.Cfg.Data, ".git", "objects", sha[:2], sha[2:])
	_ = os.Chmod(obj, 0o644)
	if err := os.WriteFile(obj, []byte("junk"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A repository with no commit yet has no past under any name: a space
// may have one, whatever git answers of a log there.
func TestASpacesNameIsFreeInAHistoryWithNoCommitYet(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := opsWiki(t)
	wk.Cfg.GitEnabled = true
	if r := wk.RunGit("init", "-q"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if _, err := wk.MakeSpaceOp(access.AsUser("frank"), "garden2", "", nil); err != nil {
		t.Fatal(err)
	}
}

// committedAndGone: a page at rel committed, then its folder removed from
// disk (and that committed): only the history holds it.
func committedAndGone(t *testing.T, wk *Wiki, rel string) {
	t.Helper()
	p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
	_ = os.MkdirAll(filepath.Dir(p), 0o777)
	if err := os.WriteFile(p, []byte("# Old\n\nonlythem\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := wk.GitCommit("", "Save", p); err != nil {
		t.Fatal(err)
	}
	top := filepath.Join(wk.Cfg.Data, strings.SplitN(rel, "/", 2)[0])
	if err := os.RemoveAll(top); err != nil {
		t.Fatal(err)
	}
	if err := wk.GitCommit("", "Gone", top); err != nil {
		t.Fatal(err)
	}
}

// A space's name is no longer taken by what the history holds under
// groups/, so nothing but the history's rule keeps a new space from reading
// a stranger's past there: what git holds in groups/attic/ is not the new
// space attic's, nor is private/frank/ frank's; each is read as the same
// path on disk (PlaceOf), so frank reads them only as anyone would.
func TestANewSpaceOnAnOldNameReadsNoStrangersPast(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := opsWiki(t)
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	committedAndGone(t, wk, "groups/attic/diary.md")
	committedAndGone(t, wk, "private/frank/diary.md")
	if _, err := wk.MakeSpaceOp(access.AsUser("frank"), "attic", "", nil); err != nil {
		t.Fatalf("frank can't make attic: %v", err)
	}
	frank := access.AsUser("frank")
	for rel, stranger := range map[string]Place{
		"groups/attic/diary.md": access.SpacePlace("attic"), "private/frank/diary.md": {Kind: place.OfUser, Name: "frank"},
	} {
		if got := wk.HistoryPlaceOf(rel); got == stranger || got != wk.PlaceOf(rel) {
			t.Errorf("%s: the history's place is %+v, want PlaceOf's %+v", rel, got, wk.PlaceOf(rel))
		}
		if wk.CanSeeInHistory(frank, rel) != wk.CanSeePath(frank, rel) {
			t.Errorf("%s: frank reads its past otherwise than its path", rel)
		}
	}
}

func TestOwnersAndAdminsChangeASpacesListAndTitle(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	writeSpace(t, wk, "shed", "members = alice:owns, vera:owns, @design:writes\n")
	for who, c := range map[string]struct {
		user access.Asker
		want Refusal
	}{
		"member who writes":    {access.AsUser("bob"), refusal.RefusedReadOnly},
		"outsider":             {access.AsUser("frank"), refusal.RefusedNotFound},
		"visitor":              {access.AsUser(store.Visitor), refusal.RefusedNotFound},
		"read-only connection": {readOnly("alice"), refusal.RefusedReadOnly},
	} {
		err := wk.SpaceTitleOp(c.user, "garden", "Mine")
		if !refusedWith(err, c.want) {
			t.Errorf("%s: %v", who, err)
		}
	}
	if err := wk.SpaceTitleOp(access.AsUser("vera"), "shed", "Mine"); !refusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("a viewer who owns changed the title: %v", err)
	}
	if err := wk.SpaceMembersOp(access.AsUser("vera"), "shed", entries(t, wk, "vera:owns"), "vera:owns"); !refusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("a viewer who owns changed the list: %v", err)
	}
	if err := wk.SpaceTitleOp(access.AsUser("alice"), "garden", "Beds"); err != nil {
		t.Fatal(err)
	}
	// An admin who isn't in it manages it, and isn't let in by that.
	if err := wk.SpaceTitleOp(access.AsUser("dana"), "garden", "Beds and paths"); err != nil {
		t.Fatal(err)
	}
	if sp, _ := wk.Space("garden"); sp.Title != "Beds and paths" || wk.Sees(access.SpacePlace("garden"), access.AsUser("dana")) {
		t.Errorf("%+v", sp)
	}
	if err := wk.SpaceMembersOp(access.AsUser("dana"), "garden", entries(t, wk, "alice:owns, bob, frank"), spaceMembersYes(wk, "garden", entries(t, wk, "alice:owns, bob, frank"))); err != nil {
		t.Fatal(err)
	}
	if !wk.Sees(access.SpacePlace("garden"), access.AsUser("frank")) {
		t.Error("frank is not in it")
	}
}

func TestAChangeToWhoSeesASpaceIsAskedFirst(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	alice := access.AsUser("alice")
	var ask *AskError
	err := wk.SpaceMembersOp(alice, "garden", entries(t, wk, "alice:owns"), "")
	if !errors.As(err, &ask) || !strings.Contains(ask.Text(), "bob will no longer see The garden") {
		t.Fatalf("taking bob out: %v", err)
	}
	// A yes to another list is none to this one.
	if err := wk.SpaceMembersOp(alice, "garden", entries(t, wk, "alice:owns"), "alice:owns, frank:writes"); !errors.As(err, &ask) {
		t.Fatalf("%v", err)
	}
	if sp, _ := wk.Space("garden"); SpaceEntriesText(sp.Entries) != "alice:owns, bob:writes" {
		t.Fatal("changed before the yes")
	}
	err = wk.SpaceMembersOp(alice, "garden", entries(t, wk, "alice:owns, bob, everyone"), "")
	if !errors.As(err, &ask) || !strings.Contains(ask.Text(), "dana, frank, vera will see The garden") {
		t.Fatalf("adding everyone: %v", err)
	}
	// A role changed between writes and owns shows it to no one new: not asked.
	if err := wk.SpaceMembersOp(alice, "garden", entries(t, wk, "alice:owns, bob:owns"), ""); err != nil {
		t.Fatal(err)
	}
	if err := wk.SpaceMembersOp(alice, "garden", entries(t, wk, "alice:owns"), spaceMembersYes(wk, "garden", entries(t, wk, "alice:owns"))); err != nil {
		t.Fatal(err)
	}
	if wk.Sees(access.SpacePlace("garden"), access.AsUser("bob")) {
		t.Error("bob is in it still")
	}
}

// A yes to a member change is a yes to it from the list it was asked on:
// a change by another owner in between asks again, and the yes the new
// question gives holds.
func TestAYesToAMemberChangeHoldsOnlyOnTheListItWasAskedOn(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	writeSpace(t, wk, "garden", "members = alice:owns, bob:owns\n")
	alice, want := access.AsUser("alice"), entries(t, wk, "alice:owns")
	yes := spaceMembersYes(wk, "garden", want)
	more := entries(t, wk, "alice:owns, bob:owns, frank")
	if err := wk.SpaceMembersOp(access.AsUser("bob"), "garden", more, spaceMembersYes(wk, "garden", more)); err != nil {
		t.Fatal(err)
	}
	var ask *AskError
	if err := wk.SpaceMembersOp(alice, "garden", want, yes); !errors.As(err, &ask) || !strings.Contains(ask.Text(), "bob, frank will no longer see") {
		t.Fatalf("frank taken out by a yes to taking bob out: %v (%s)", err, membersOf(t, wk, "garden"))
	}
	if err := wk.SpaceMembersOp(alice, "garden", want, spaceMembersYes(wk, "garden", want)); err != nil {
		t.Fatal(err)
	}
	if got := membersOf(t, wk, "garden"); got != "alice:owns" {
		t.Errorf("after the yes: %q", got)
	}
}

// Another owner's change that is in the space's file and not yet taken up
// (a host command, a request running beside this one) is what a change of
// the list is checked against, under the file's lock: alice's change of a
// role, which asks nothing on the list she saw, would take frank out
// unasked.
func TestAMemberChangeIsCheckedOnTheListInTheFile(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	if err := wk.EditSpaceFile("bob", "garden", func(f *settingsfile.File, _ Space, _ *spaceLogLine) {
		f.Set("", "members", "alice:owns, bob:writes, frank:writes")
	}); err != nil {
		t.Fatal(err)
	}
	if sp, _ := wk.Space("garden"); SpaceEntriesText(sp.Entries) != "alice:owns, bob:writes" {
		t.Fatalf("the change was taken up already: %s", SpaceEntriesText(sp.Entries))
	}
	var ask *AskError
	err := wk.SpaceMembersOp(access.AsUser("alice"), "garden", entries(t, wk, "alice:owns, bob:owns"), "")
	if !errors.As(err, &ask) || !strings.Contains(ask.Text(), "frank will no longer see") {
		t.Fatalf("frank taken out unasked: %v (%s)", err, membersOf(t, wk, "garden"))
	}
	if got := membersOf(t, wk, "garden"); got != "alice:owns, bob:writes, frank:writes" {
		t.Errorf("written before the yes: %q", got)
	}
}

// A yes to a member change is a yes to the people its question named: had
// a group the list names changed meanwhile, the yes holds no longer.
func TestAYesToAMemberChangeHoldsOnlyForThePeopleItNamed(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	writeSpace(t, wk, "garden", "members = alice:owns, @ops\n")
	alice, want := access.AsUser("alice"), entries(t, wk, "alice:owns")
	var ask *AskError
	if err := wk.SpaceMembersOp(alice, "garden", want, ""); !errors.As(err, &ask) || !strings.Contains(ask.Text(), "vera will no longer see") {
		t.Fatalf("taking out @ops: %v", err)
	}
	yes := spaceMembersYes(wk, "garden", want)
	s := wk.Settings()
	s.Users["frank"].Groups = []string{"ops"}
	s.JoinGroups()
	if err := wk.SpaceMembersOp(alice, "garden", want, yes); !errors.As(err, &ask) || !strings.Contains(ask.Text(), "frank, vera will no longer see") {
		t.Fatalf("frank taken out by a yes that named vera alone: %v (%s)", err, membersOf(t, wk, "garden"))
	}
}

// A yes to an end that moves the pages is a yes to the people its question
// said would see them: had the list of the space they go to changed
// meanwhile, it holds no longer.
func TestAYesToAnEndHoldsOnlyForThePeopleItNamed(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	writeSpace(t, wk, "shed", "members = alice:owns\n")
	alice := access.AsUser("alice")
	wk.PagesMu.Lock()
	defer wk.PagesMu.Unlock()
	var ask *AskError
	if _, err := wk.EndSpaceOp(alice, "garden", SpacePagesMove, "shed", "beds", "", false); !errors.As(err, &ask) || !strings.Contains(ask.Text(), "where alice sees") {
		t.Fatalf("the question: %v", err)
	}
	yes := endSpaceYes(wk, alice, "garden", SpacePagesMove, "shed", "beds")
	writeSpace(t, wk, "shed", "members = alice:owns, frank\n")
	if _, err := wk.EndSpaceOp(alice, "garden", SpacePagesMove, "shed", "beds", yes, false); !errors.As(err, &ask) || !strings.Contains(ask.Text(), "frank") {
		t.Fatalf("moved to frank by a yes that named alice alone: %v", err)
	}
}

func TestASpaceKeepsAnOwnerAndItsEntriesNameSomeone(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	alice := access.AsUser("alice")
	if err := wk.SpaceMembersOp(alice, "garden", entries(t, wk, "alice, bob"), "alice:writes, bob:writes"); err == nil || !strings.Contains(err.Error(), "keeps an owner") {
		t.Errorf("the last owner lowered: %v", err)
	}
	if err := wk.SpaceMembersOp(alice, "garden", entries(t, wk, "bob"), "bob:writes"); err == nil {
		t.Error("the last owner taken out")
	}
	for _, bad := range []string{"ghost", "@nogroup", "everyone:owns", "bob, bob:owns", "Ali ce"} {
		if _, err := ParseSpaceEntries(wk.Settings(), bad); err == nil {
			t.Errorf("%q is a list", bad)
		}
	}
	if _, err := ParseSpaceEntries(wk.Settings(), "everyone, admins:owns, @product"); err != nil {
		t.Errorf("everyone and admins are in a made space: %v", err)
	}
	if _, err := ParseSpaceEntries(wk.Settings(), "everyone:reads, bob:reads, @product:reads, admins:reads, alice:owns"); err != nil {
		t.Errorf("an entry of each kind reads: %v", err)
	}
}

func TestWhoTheListNamesLeavesButItsLastOwner(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	if err := wk.LeaveSpaceOp(access.AsUser("alice"), "garden"); err == nil || !strings.Contains(err.Error(), "last owner") {
		t.Errorf("the last owner left: %v", err)
	}
	if err := wk.LeaveSpaceOp(access.AsUser("frank"), "garden"); !refusedWith(err, refusal.RefusedNotFound) {
		t.Errorf("an outsider: %v", err)
	}
	if err := wk.LeaveSpaceOp(readOnly("bob"), "garden"); !refusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("a read-only connection: %v", err)
	}
	if err := wk.LeaveSpaceOp(access.AsUser("bob"), "garden"); err != nil {
		t.Fatal(err)
	}
	if wk.Sees(access.SpacePlace("garden"), access.AsUser("bob")) {
		t.Error("bob is in it still")
	}
	writeSpace(t, wk, "shed", "members = alice:owns, @dev:writes\n")
	if err := wk.LeaveSpaceOp(access.AsUser("carol"), "shed"); err == nil {
		t.Error("carol is disabled: she isn't in it")
	}
	writeSpace(t, wk, "shed", "members = frank:owns, @ops:writes\n")
	if err := wk.LeaveSpaceOp(access.AsUser("alice"), "shed"); err == nil || !strings.Contains(err.Error(), "through a group") {
		t.Errorf("one in it through a group: %v", err)
	}
}

// endIt: the space name ended by user as asked, with the yes.
func endIt(t *testing.T, wk *Wiki, user access.Asker, name, pages, to, folder string) (string, error) {
	t.Helper()
	wk.PagesMu.Lock()
	defer wk.PagesMu.Unlock()
	_, err := wk.EndSpaceOp(user, name, pages, to, folder, "", false)
	var ask *AskError
	if !errors.As(err, &ask) {
		return "", err
	}
	return wk.EndSpaceOp(user, name, pages, to, folder, endSpaceYes(wk, user, name, pages, to, folder), false)
}

// The question Restore the space asks names whom its row under Ended
// shows: the same people for every kind of entry, a disabled member
// (carol, in dev) and a viewer (vera) among them.
func TestRestoreAsksOfWhomItsEndedRowShows(t *testing.T) {
	t.Parallel()
	for _, list := range []string{"alice:owns, everyone", "alice:owns, admins", "@dev:owns, bob", "@product:owns", "alice:owns, vera, carol"} {
		wk := opsWiki(t)
		writeSpace(t, wk, "yard", "title = Yard\nended = yes\nmembers = "+list+"\n")
		wk.TakeSpacesNow()
		sp, _ := wk.Space("yard")
		ask, _ := wk.restoreAsk(access.AsUser("alice"), sp)
		rows := wk.EndedSpaces(&Req{User: access.AsUser("alice")})
		i := slices.IndexFunc(rows, func(r SpaceShown) bool { return r.Name == "yard" })
		if i < 0 {
			t.Fatalf("%s: no row under Ended", list)
		}
		if want := msgSpaceRestoreAsk.With("Yard", peopleSaid(rows[i].People)); ask.String() != want.String() {
			t.Errorf("%s: asks %q, its row shows %v", list, ask, rows[i].People)
		}
	}
}

func TestASpaceEndedIsClosedAndKeepsItsName(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	if _, err := endIt(t, wk, access.AsUser("bob"), "garden", SpacePagesDelete, "", ""); !refusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("a member who writes ended it: %v", err)
	}
	if _, err := endIt(t, wk, access.AsUser("alice"), "garden", "", "", ""); err == nil {
		t.Error("ended with no word of its pages")
	}
	if _, err := endIt(t, wk, access.AsUser("alice"), "garden", SpacePagesDelete, "", ""); err != nil {
		t.Fatal(err)
	}
	sp, ok := wk.Space("garden")
	if !ok || !sp.Ended || wk.ManagesSpace(access.AsUser("dana"), "garden") {
		t.Fatalf("%+v", sp)
	}
	// Kept, closed: its members read it (its history, its Deleted Pages),
	// and nobody changes anything there, its owner neither.
	p := access.SpacePlace("garden")
	if pagefiles.Exists(filepath.Join(wk.Cfg.Data, "spaces/garden/beds.md")) || !wk.Sees(p, access.AsUser("alice")) {
		t.Error("its pages are there, or its owner doesn't read it")
	}
	if wk.Writes(p, access.AsUser("alice")) || wk.OwnedBy(p, access.AsUser("alice")) || !wk.RestoredBy(p, access.AsUser("alice")) || wk.RestoredBy(p, access.AsUser("bob")) {
		t.Error("its owner writes or owns it while it is ended, or its owner alone doesn't restore it")
	}
	if _, err := wk.MakeSpaceOp(access.AsUser("frank"), "garden", "", nil); !refusedWith(err, refusal.RefusedExists) {
		t.Errorf("its name: %v", err)
	}
}

// Ending a space with nothing in it is asked first ("removed after a plain
// question"), as any end is, and ends at the yes.
func TestAnEmptySpacesEndIsAskedFirst(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	writeSpace(t, wk, "shed", "members = alice:owns\n")
	wk.PagesMu.Lock()
	_, err := wk.EndSpaceOp(access.AsUser("alice"), "shed", SpacePagesDelete, "", "", "", false)
	wk.PagesMu.Unlock()
	var ask *AskError
	if sp, _ := wk.Space("shed"); !errors.As(err, &ask) || !strings.Contains(ask.Text(), "It holds nothing") || sp.Ended {
		t.Errorf("ended without a question: %v (ended: %v)", err, sp.Ended)
	}
	if _, err := endIt(t, wk, access.AsUser("alice"), "shed", SpacePagesDelete, "", ""); err != nil {
		t.Fatal(err)
	}
	if sp, _ := wk.Space("shed"); !sp.Ended {
		t.Error("not ended at the yes")
	}
}

// A connection given only garden reaches no space once garden ends (an
// empty list, never every space), in the format written now and in the
// one from before spaces ("groups"), which also reached the main space.
func TestAConnectionGivenOnlyAnEndedSpaceReachesNone(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	exp := wk.Now().Add(time.Hour).Format(time.RFC3339)
	raw := `[{"id":"a","user":"alice","spaces":["garden"],"refresh_expires":"` + exp + `"},` +
		`{"id":"b","user":"alice","groups":["garden"],"refresh_expires":"` + exp + `"}]`
	if err := os.MkdirAll(filepath.Dir(wk.GrantsPath()), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wk.GrantsPath(), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := endIt(t, wk, access.AsUser("alice"), "garden", SpacePagesDelete, "", ""); err != nil {
		t.Fatal(err)
	}
	grants, err := wk.ReadGrants()
	if err != nil || len(grants) != 2 {
		t.Fatalf("%v %+v", err, grants)
	}
	if s := grants[0].Less.Spaces; s == nil || len(*s) != 0 {
		t.Errorf("only garden became %v", s)
	}
	if s := grants[1].Less.Spaces; s == nil || strings.Join(*s, " ") != place.MainSpaceFile {
		t.Errorf("the old groups limit became %v", s)
	}
	b, _ := os.ReadFile(wk.GrantsPath())
	if strings.Contains(string(b), `"spaces": null`) || strings.Contains(string(b), "garden") {
		t.Errorf("written back:\n%s", b)
	}
}

// A limit written before spaces names a group no space has: making a
// space of that name later is refused, so the connection never reaches it.
func TestAnOldLimitsNameIsTakenForNewSpaces(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	exp := wk.Now().Add(time.Hour).Format(time.RFC3339)
	raw := `[{"id":"b","user":"alice","groups":["attic"],"refresh_expires":"` + exp + `"}]`
	_ = os.MkdirAll(filepath.Dir(wk.GrantsPath()), 0o777)
	if err := os.WriteFile(wk.GrantsPath(), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.MakeSpaceOp(access.AsUser("alice"), "attic", "", nil); !refusedWith(err, refusal.RefusedExists) {
		t.Errorf("made a space an old limit names: %v", err)
	}
	if _, err := wk.MakeSpaceOnHost("attic", entries(t, wk, "alice:owns"), false); !refusedWith(err, refusal.RefusedExists) {
		t.Errorf("the host made a space an old limit names: %v", err)
	}
}

func TestAnEndMovesItsPagesToASpaceTheAskerWritesIn(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	writeSpace(t, wk, "shed", "members = frank:owns\n")
	if _, err := endIt(t, wk, access.AsUser("alice"), "garden", SpacePagesMove, "shed", ""); err == nil || !strings.Contains(err.Error(), "called shed") {
		t.Errorf("into a space she isn't in: %v", err)
	}
	if _, err := endIt(t, wk, access.AsUser("dana"), "garden", SpacePagesMove, place.MainSpaceFile, ""); !refusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("an admin outside moved its pages: %v", err)
	}
	folder, err := endIt(t, wk, access.AsUser("alice"), "garden", SpacePagesMove, place.MainSpaceFile, "old-garden")
	if err != nil || folder != "old-garden" {
		t.Fatalf("%q: %v", folder, err)
	}
	if !pagefiles.Exists(filepath.Join(wk.Cfg.Data, "old-garden/beds.md")) || pagefiles.Exists(filepath.Join(wk.Cfg.Data, "spaces/garden")) {
		out, _ := exec.Command("find", wk.Cfg.Data, "-not", "-path", "*/.git*").Output()
		t.Errorf("the page didn't move:\n%s", out)
	}
}

// A space's lists close with its end: its question names them (counts
// them to an admin who isn't in it) and their open tasks; the end deletes
// its pages and leaves its task folder as it was; then nobody, its
// members neither, sees, finds in the history or writes its tasks, and
// Restore brings them back as they were, the same task by its id.
func TestASpacesListsCloseWithItsEndAndComeBackWithRestore(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	alice, dana := access.AsUser("alice"), access.AsUser("dana")
	if _, err := wk.CreateListOp(alice, "chores", false, false, "garden", ""); err != nil {
		t.Fatal(err)
	}
	task := newTestTask(t, wk, "bob", "Rake the zebrawombat leaves", false, "list", "garden/chores")
	file := "spaces/garden/_tasks/lists/chores/tasks.json"
	before, _ := os.ReadFile(filepath.Join(wk.Cfg.Data, file))
	if !wk.CanSeeInHistoryAt(alice, file, "") || !wk.CanSeeTask(alice, task) {
		t.Fatal("alice doesn't see the open space's list")
	}
	asked := func(user access.Asker) string {
		wk.PagesMu.Lock()
		defer wk.PagesMu.Unlock()
		_, err := wk.EndSpaceOp(user, "garden", SpacePagesDelete, "", "", "", false)
		return fmt.Sprint(err)
	}
	if got := asked(alice); !strings.Contains(got, "lists #chores (1 open task) close") {
		t.Errorf("alice is asked %q", got)
	}
	if got := asked(dana); strings.Contains(got, "chores") || !strings.Contains(got, "(1 task list, 1 open task)") {
		t.Errorf("an admin outside is asked %q", got)
	}
	if _, err := endIt(t, wk, alice, "garden", SpacePagesDelete, "", ""); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(filepath.Join(wk.Cfg.Data, file))
	if err != nil || string(after) != string(before) || pagefiles.Exists(filepath.Join(wk.Cfg.Data, "spaces/garden/beds.md")) {
		t.Errorf("the end changed the task folder or kept the page: %v", err)
	}
	for _, who := range []string{"alice", "bob", "dana"} {
		user := access.AsUser(who)
		if openByID(wk, who)[task.ID] != nil || wk.CanSeeTask(user, task) || wk.CanSeeInHistoryAt(user, file, "") {
			t.Errorf("%s sees the closed list's task, or its file's past", who)
		}
	}
	if wk.MayWriteTasksAt(alice, wk.OwnerPlace(task.Owner)) == nil {
		t.Error("alice writes in the closed list")
	}
	if a, _ := wk.restoreAsk(alice, mustSpace(t, wk, "garden")); !strings.Contains(a.String(), "lists #chores (1 open task) come back") {
		t.Errorf("restore asks %q", a)
	}
	if err := wk.RestoreSpaceOp(alice, "garden", restoreSpaceYes(wk, alice, "garden")); err != nil {
		t.Fatal(err)
	}
	if got := openByID(wk, "bob")[task.ID]; got == nil || got.Title != task.Title || !wk.CanSeeInHistoryAt(alice, file, "") {
		t.Errorf("the task didn't come back: %+v", got)
	}
}

// mustSpace: the space name as its file has it now.
func mustSpace(t *testing.T, wk *Wiki, name string) Space {
	t.Helper()
	return people.ReadSpace(wk.StatePath(people.SpaceFilesDir, name), name)
}

func TestAnEndTakesTheNameOutOfEveryConnectionsLimit(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	if err := wk.ChangeGrants(func(g []access.Grant) ([]access.Grant, error) {
		return append(g, access.Grant{ID: "x", User: "alice", Less: access.Less{Spaces: &[]string{"garden", "dev"}}, RefreshExpires: wk.Now().Add(time.Hour)}), nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := endIt(t, wk, access.AsUser("alice"), "garden", SpacePagesDelete, "", ""); err != nil {
		t.Fatal(err)
	}
	grants, _ := wk.ReadGrants()
	if len(grants) != 1 || strings.Join(*grants[0].Less.Spaces, " ") != "dev" {
		t.Errorf("%+v", grants)
	}
}

func TestTheMainSpaceIsManagedButNeverEnded(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	writeSpace(t, wk, place.MainSpaceFile, "members = everyone:writes, admins:owns, frank:owns\n")
	for who, user := range map[string]access.Asker{"owner": access.AsUser("frank"), "admin": access.AsUser("dana")} {
		if err := wk.SpaceTitleOp(user, place.MainSpaceFile, "Home of "+who); err != nil {
			t.Errorf("%s: %v", who, err)
		}
	}
	if err := wk.SpaceTitleOp(access.AsUser("bob"), place.MainSpaceFile, "Bob's"); !refusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("a member who writes: %v", err)
	}
	if sp, _ := wk.MainSpace(); sp.Title != "Home of admin" && sp.Title != "Home of owner" {
		t.Errorf("%+v", sp)
	}
	// everyone out: asked, with how many people lose it.
	var ask *AskError
	err := wk.SpaceMembersOp(access.AsUser("frank"), place.MainSpaceFile, entries(t, wk, "admins:owns, frank:owns"), "")
	if !errors.As(err, &ask) || !strings.Contains(ask.Text(), "alice, bob, vera will no longer see") {
		t.Fatalf("%v", err)
	}
	if err := wk.SpaceMembersOp(access.AsUser("frank"), place.MainSpaceFile, entries(t, wk, "admins:owns, frank:owns"), spaceMembersYes(wk, place.MainSpaceFile, entries(t, wk, "admins:owns, frank:owns"))); err != nil {
		t.Fatal(err)
	}
	if wk.Sees(place.Everyone(), access.AsUser("bob")) || !wk.Sees(place.Everyone(), access.AsUser("frank")) {
		t.Error("the main space's list isn't what was saved")
	}
	if _, err := endIt(t, wk, access.AsUser("frank"), place.MainSpaceFile, SpacePagesDelete, "", ""); err == nil || !strings.Contains(err.Error(), "can't be removed") {
		t.Errorf("the main space ended: %v", err)
	}
	if err := wk.LeaveSpaceOp(access.AsUser("frank"), place.MainSpaceFile); err != nil {
		t.Errorf("an owner who isn't the last leaves: %v", err)
	}
}

func TestManyLosingTheMainSpaceAreCounted(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	for i := range 9 {
		wk.Settings().Users["u"+store.Itoa(i)] = &User{Name: "u" + store.Itoa(i)}
	}
	writeSpace(t, wk, place.MainSpaceFile, "members = everyone:writes, admins:owns\n")
	var ask *AskError
	if err := wk.SpaceMembersOp(access.AsUser("dana"), place.MainSpaceFile, entries(t, wk, "admins:owns"), ""); !errors.As(err, &ask) || !strings.HasPrefix(ask.Text(), "13 people will no longer see") {
		t.Fatalf("%v", err)
	}
}

func TestAMemberWhoDoesntOwnIsToldWhoManages(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	if err := wk.SpaceTitleOp(access.AsUser("bob"), "garden", "Bob's"); !refusedWith(err, refusal.RefusedReadOnly) || !strings.Contains(err.Error(), "Only the owners of The garden") {
		t.Errorf("%v", err)
	}
}

// gitOpsWiki: opsWiki with git, garden's page committed.
func gitOpsWiki(t *testing.T) *Wiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := opsWiki(t)
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	if err := wk.GitCommit("alice", "Save", filepath.Join(wk.Cfg.Data, "spaces/garden/beds.md")); err != nil {
		t.Fatal(err)
	}
	return wk
}

// The pages of an ended space take their links along only into the space
// they enter: a page of another space, cellar, which alice isn't in, keeps
// its links as they were (nobody in it learns of shed, nor is it written in
// her name), while shed's own pages follow.
func TestAnEndRepointsLinksOnlyInTheSpaceThePagesEnter(t *testing.T) {
	t.Parallel()
	wk := gitOpsWiki(t)
	writeSpace(t, wk, "shed", "members = alice:owns\n")
	writeSpace(t, wk, "cellar", "members = bob:owns\n")
	const text = "# Notes\n\nSee [[spaces/garden/beds]] and [beds](/page/spaces/garden/beds).\n"
	notes, tools := filepath.Join(wk.Cfg.Data, "spaces/cellar/notes.md"), filepath.Join(wk.Cfg.Data, "spaces/shed/tools.md")
	for _, f := range []string{notes, tools} {
		_ = os.MkdirAll(filepath.Dir(f), 0o777)
		if err := os.WriteFile(f, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if err := wk.GitCommit("bob", "Save", notes, tools); err != nil {
		t.Fatal(err)
	}
	if wk.Sees(access.SpacePlace("cellar"), access.AsUser("alice")) || wk.Sees(access.SpacePlace("shed"), access.AsUser("bob")) {
		t.Fatal("alice is in cellar, or bob in shed")
	}
	if _, err := endIt(t, wk, access.AsUser("alice"), "garden", SpacePagesMove, "shed", "old-garden"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(notes); string(got) != text {
		t.Errorf("a page of cellar, which alice isn't in, was rewritten:\n%s", got)
	}
	if out, _ := exec.Command("git", "-C", wk.Cfg.Data, "log", "-1", "--format=%an", "--", "spaces/cellar/notes.md").Output(); strings.TrimSpace(string(out)) != "bob" {
		t.Errorf("committed into cellar by %s", out)
	}
	if got, _ := os.ReadFile(tools); !strings.Contains(string(got), "[[spaces/shed/old-garden/beds]]") || !strings.Contains(string(got), "/page/spaces/shed/old-garden/beds") {
		t.Errorf("shed's page didn't follow:\n%s", got)
	}
}

// The commit that brings an ended space's pages into another says nothing
// of the space they came from, nor of the folder: frank, in the main space
// but never in garden, reads no "garden" in Changes. No folder is made up
// from the space's name: an end by move without one is refused, and the
// question says that the people where they go see the folder's name.
func TestAnEndsMoveNamesNoSpaceToWhoWasntInIt(t *testing.T) {
	t.Parallel()
	wk := gitOpsWiki(t)
	if wk.Sees(access.SpacePlace("garden"), access.AsUser("frank")) || !wk.Sees(place.Everyone(), access.AsUser("frank")) {
		t.Fatal("frank is in garden, or not in the main space")
	}
	for _, folder := range []string{"", " / "} {
		if _, err := endIt(t, wk, access.AsUser("alice"), "garden", SpacePagesMove, place.MainSpaceFile, folder); err == nil || strings.Contains(err.Error(), "garden/") {
			t.Errorf("ended into the folder %q: %v", folder, err)
		}
	}
	wk.PagesMu.Lock()
	_, err := wk.EndSpaceOp(access.AsUser("alice"), "garden", SpacePagesMove, place.MainSpaceFile, "old-stuff", "", false)
	wk.PagesMu.Unlock()
	var ask *AskError
	if !errors.As(err, &ask) || !strings.Contains(ask.Text(), "see them and the folder's name") {
		t.Errorf("the question: %v", err)
	}
	if _, err := endIt(t, wk, access.AsUser("alice"), "garden", SpacePagesMove, place.MainSpaceFile, "old-stuff"); err != nil {
		t.Fatal(err)
	}
	seen := must(wk.WikiChanges(access.AsUser("frank"), ChangesOf{}, 50))
	if len(seen) == 0 {
		t.Fatal("frank sees no change: the move into the main space should show")
	}
	for _, e := range seen {
		if strings.Contains(e.Msg, "garden") || strings.Contains(e.Msg, "old-stuff") {
			t.Errorf("frank, who was never in garden, reads its name or the folder in a message: %q", e.Msg)
		}
	}
}

// Taking everyone out of the main space says how many pages go dark for
// who loses it (its shared pages; a made space's and a personal one's
// aren't its), as well as who.
func TestTakingEveryoneOutOfTheMainSpaceSaysHowManyPages(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	writeSpace(t, wk, place.MainSpaceFile, "members = everyone:writes, admins:owns\n")
	for _, rel := range []string{"index.md", "notes/a.md", "notes/b.md", "spaces/~/bob/mine.md"} {
		writeTestPage(t, wk, rel)
	}
	var ask *AskError
	err := wk.SpaceMembersOp(access.AsUser("dana"), place.MainSpaceFile, entries(t, wk, "admins:owns"), "")
	if !errors.As(err, &ask) || !strings.Contains(ask.Text(), "will no longer see") || !strings.Contains(ask.Text(), "its 3 pages") {
		t.Fatalf("%v", err)
	}
	// Taking out one person and letting in another says it too.
	err = wk.SpaceMembersOp(access.AsUser("dana"), place.MainSpaceFile, entries(t, wk, "admins:owns, frank, alice"), "")
	if !errors.As(err, &ask) || !strings.Contains(ask.Text(), "its 3 pages") {
		t.Fatalf("%v", err)
	}
	// One page is said singular, taking out alone and beside letting in.
	one := opsWiki(t)
	writeSpace(t, one, place.MainSpaceFile, "members = everyone:writes, admins:owns\n")
	writeTestPage(t, one, "index.md")
	for _, list := range []string{"admins:owns", "admins:owns, frank, alice"} {
		err = one.SpaceMembersOp(access.AsUser("dana"), place.MainSpaceFile, entries(t, one, list), "")
		if !errors.As(err, &ask) || !strings.Contains(ask.Text(), "its 1 page,") {
			t.Fatalf("%s: %v", list, err)
		}
	}
	// A made space's question stays as it was.
	err = wk.SpaceMembersOp(access.AsUser("alice"), "garden", entries(t, wk, "alice:owns"), "")
	if !errors.As(err, &ask) || strings.ContainsAny(ask.Text(), "0123456789") {
		t.Fatalf("%v", err)
	}
}

// The wiki's guide pulls in pages of the main space, which a line it holds
// already keeps readable by every user however the main space is narrowed:
// narrowing it says how many of its pages that is, apart from those that
// go dark. A question that takes no one out says nothing of it.
func TestNarrowingTheMainSpaceSaysWhatTheGuideKeepsRead(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	writeSpace(t, wk, place.MainSpaceFile, "members = everyone:writes, admins:owns\n")
	for _, rel := range []string{"index.md", "notes/a.md", "notes/b.md", "notes/style.md", "notes/terms.md"} {
		writeTestPage(t, wk, rel)
	}
	if err := os.WriteFile(filepath.Join(wk.Cfg.Data, "wiki-guide.md"), []byte("# Guide\n\n@notes/style.md\n@notes/terms.md\n@notes/none.md\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wk.Cfg.Data, "AGENTS.md"), []byte("@wiki-guide.md\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	var ask *AskError
	keeps := "The wiki's guide pulls in 2 more of its pages, which every user still reads."
	err := wk.SpaceMembersOp(access.AsUser("dana"), place.MainSpaceFile, entries(t, wk, "admins:owns"), "")
	if !errors.As(err, &ask) || !strings.Contains(ask.Text(), "its 3 pages") || !strings.Contains(ask.Text(), keeps) {
		t.Fatalf("%v", err)
	}
	err = wk.SpaceMembersOp(access.AsUser("dana"), place.MainSpaceFile, entries(t, wk, "admins:owns, frank, alice"), "")
	if !errors.As(err, &ask) || !strings.Contains(ask.Text(), "its 3 pages") || !strings.Contains(ask.Text(), keeps) {
		t.Fatalf("%v", err)
	}
	writeSpace(t, wk, place.MainSpaceFile, "members = frank:owns\n")
	err = wk.SpaceMembersOp(access.AsUser("frank"), place.MainSpaceFile, entries(t, wk, "frank:owns, alice"), "")
	if !errors.As(err, &ask) || strings.Contains(ask.Text(), "guide") {
		t.Fatalf("%v", err)
	}
}

// A folder in spaces/ that no space's file is of (an admin sees it on
// Spaces) is given one by the host only when asked to take the folder:
// then the space is made on it, its pages its members'. Never a folder
// whose name is otherwise taken: a space's file (an ended one's too); a
// folder of the name in groups/ is a main-space path, which takes nothing.
func TestTheHostGivesALeftoverFolderAFileWhenAsked(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	writeTestPage(t, wk, "spaces/stray/page.md")
	if noSpace, err := wk.FoldersNoSpace(); err != nil || !slices.Contains(noSpace, "spaces/stray") {
		t.Fatalf("not listed as no space: %v %v", noSpace, err)
	}
	if _, err := wk.MakeSpaceOnHost("stray", entries(t, wk, "alice:owns"), false); !refusedWith(err, refusal.RefusedExists) {
		t.Errorf("made on the folder unasked: %v", err)
	}
	if _, err := wk.MakeSpaceOnHost("nofolder", entries(t, wk, "alice:owns"), true); err == nil {
		t.Error("a folder that isn't there taken")
	}
	if _, err := wk.MakeSpaceOnHost("garden", entries(t, wk, "frank:owns"), true); !refusedWith(err, refusal.RefusedExists) {
		t.Errorf("a space's folder taken: %v", err)
	}
	writeTestPage(t, wk, "spaces/old2/page.md")
	writeTestPage(t, wk, "groups/old2/page.md")
	if name, err := wk.MakeSpaceOnHost("old2", entries(t, wk, "alice:owns"), true); err != nil || name != "old2" {
		t.Errorf("a name with a folder in groups/ not taken: %q %v", name, err)
	}
	if name, err := wk.MakeSpaceOnHost("stray", entries(t, wk, "alice:owns"), true); err != nil || name != "stray" {
		t.Fatalf("%q: %v", name, err)
	}
	if noSpace, _ := wk.FoldersNoSpace(); slices.Contains(noSpace, "spaces/stray") || !wk.Sees(access.SpacePlace("stray"), access.AsUser("alice")) || wk.Sees(access.SpacePlace("stray"), access.AsUser("bob")) {
		t.Errorf("the folder isn't alice's space: %v", noSpace)
	}
}

// Manage… lists the changes to a space's member list (.zone/spaces.log)
// to who is in it and who manages it: an admin who adds themselves and
// takes themselves out again is seen to by its members. Only that space's
// lines, newest first, and to no one else.
func TestASpacesMembersSeeTheChangesToItsList(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	writeSpace(t, wk, "shed", "members = frank:owns\n")
	if err := wk.SetSpaceTitle("frank", "shed", "The shed"); err != nil {
		t.Fatal(err)
	}
	set := func(text string) {
		t.Helper()
		e := entries(t, wk, text)
		if err := wk.SpaceMembersOp(access.AsUser("dana"), "garden", e, spaceMembersYes(wk, "garden", e)); err != nil {
			t.Fatal(err)
		}
	}
	set("alice:owns, bob:writes, dana")
	set("alice:owns, bob:writes")
	set("alice:owns, bob:owns")
	got := wk.SpaceChanges(access.AsUser("bob"), "garden")
	if len(got) != 3 {
		t.Fatalf("%+v", got)
	}
	if got[2].By != "dana" || !slices.Equal(got[2].Added, []string{"dana:writes"}) || got[1].By != "dana" || !slices.Equal(got[1].Removed, []string{"dana"}) ||
		!slices.Equal(got[0].Changed, []string{"bob:owns"}) || got[0].At.IsZero() {
		t.Errorf("%+v", got)
	}
	if len(wk.SpaceChanges(access.AsUser("dana"), "garden")) != 3 {
		t.Error("the admin who manages it doesn't see them")
	}
	for _, who := range []string{"carol", "frank"} {
		if c := wk.SpaceChanges(access.AsUser(who), "garden"); c != nil {
			t.Errorf("%s, outside the garden, sees %+v", who, c)
		}
	}
	if c := wk.SpaceChanges(access.AsUser("bob"), "shed"); c != nil {
		t.Errorf("bob sees the shed's: %+v", c)
	}
	if c := wk.SpaceChanges(access.AsUser("frank"), "shed"); len(c) != 1 || c[0].Title != "The shed" {
		t.Errorf("the shed's own: %+v", c)
	}
}

// A task of an ended space: its members neither read it nor write it, its
// files neither (Writes of its files' place, which upload and undo
// ask), and a write there is told that the space has ended.
func TestAnEndedSpacesTaskFilesAreWrittenByNoOne(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	ref, err := wk.CreateListOp(access.AsUser("alice"), "beds", false, false, "garden", "")
	if err != nil {
		t.Fatal(err)
	}
	data := jsonobj.Obj{}
	data.Set("title", "Water")
	data.Set("list", ref)
	task, err := wk.CreateTask(access.AsUser("bob"), data, "Create task")
	if err != nil {
		t.Fatal(err)
	}
	writeSpace(t, wk, "garden", "title = The garden\nmembers = alice:owns, bob:writes\nended = true\n")
	if !wk.Closed(access.SpacePlace("garden")) {
		t.Fatal("garden isn't ended")
	}
	if _, ok := wk.TaskUploadPlace(access.AsUser("bob"), task.ID); ok || wk.CanSeeTask(access.AsUser("bob"), task) {
		t.Errorf("bob reads a task of the ended space garden, or its files")
	}
	p := wk.OwnerPlace(task.Owner)
	if wk.Writes(p, access.AsUser("bob")) {
		t.Errorf("bob writes the files of a task of the ended space garden")
	}
	if got, want := wk.WriteRefused(access.AsUser("bob"), p).String(), msgSpaceEndedClosed.With("The garden").String(); got != want {
		t.Errorf("bob is told %q, want %q", got, want)
	}
}

// A space whose owning entries are gone (its one owner taken out of the
// wiki) is still left by whoever its list names, a reader too: no one of
// them is its last owner, and Spaces offers them Leave….
func TestAMemberLeavesASpaceWithoutAnOwner(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	writeSpace(t, wk, "garden", "members = bob:writes, frank:reads\n")
	for _, who := range []string{"frank", "bob"} {
		var shown []SpaceShown
		for _, sp := range wk.SpacesOf(&Req{User: access.AsUser(who)}) {
			if sp.Name == "garden" {
				shown = append(shown, sp)
			}
		}
		if len(shown) != 1 || !shown[0].Leaves {
			t.Errorf("%s isn't offered Leave…: %+v", who, shown)
		}
		if err := wk.LeaveSpaceOp(access.AsUser(who), "garden"); err != nil {
			t.Errorf("%s doesn't leave: %v", who, err)
		}
		wk.TakeSpacesNow()
	}
	if sp, _ := wk.Space("garden"); len(sp.Entries) != 0 {
		t.Errorf("%+v", sp.Entries)
	}
}

// whileTasksHeld: op run while the task files' lock is held, and the
// garden's list changed to members meanwhile, as a member list changes,
// taking no lock a write holds; then the lock let go: op's error. op asks
// who writes under that lock, so it answers by the list changed.
func whileTasksHeld(t *testing.T, wk *Wiki, members string, op func() error) error {
	t.Helper()
	wk.TaskFiles.Lock()
	done := make(chan error, 1)
	go func() { done <- op() }()
	time.Sleep(100 * time.Millisecond) // op is past what it asks before the lock
	writeSpace(t, wk, "garden", members)
	wk.TaskFiles.Unlock()
	return <-done
}

func TestARenameAsksWhoWritesUnderTheTaskFilesLock(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	if _, err := wk.CreateListOp(access.AsUser("alice"), "beds", false, false, "garden", ""); err != nil {
		t.Fatal(err)
	}
	data := jsonobj.Obj{}
	data.Set("title", "Sow #seed")
	data.Set("tags", []string{"seed"})
	data.Set("list", "garden/beds")
	if _, err := wk.CreateTask(access.AsUser("bob"), data, "Create task"); err != nil {
		t.Fatal(err)
	}
	if err := whileTasksHeld(t, wk, "members = bob:owns, alice:reads\n", func() error {
		_, err := wk.RenameListOp(access.AsUser("alice"), "garden/beds", "rows", "")
		return err
	}); err == nil {
		t.Error("alice renamed garden's list after she was made to only read")
	}
	if err := whileTasksHeld(t, wk, "members = alice:owns, bob:reads\n", func() error {
		_, err := wk.RenameTagOp(access.AsUser("bob"), "seed", "sprout", false, "")
		return err
	}); err == nil {
		t.Error("bob renamed a tag of garden's after he was made to only read")
	}
	if lists := wk.TaskLists(access.AsUser("alice")); lists["garden/beds"].Name != "beds" {
		t.Errorf("garden's lists: %v", lists)
	}
}

// An archived space is read alone by everyone in it (ListOf): bob, who
// wrote, and alice, its owner, write no page, task or list there and her
// guide neither, and are told it is archived; alice still manages it, and
// Unarchive gives both their roles back. bob, who doesn't manage it,
// archives nothing, and the main space is never archived.
func TestAnArchivedSpaceIsReadAloneAndManagedByItsOwners(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	p, alice, bob := access.SpacePlace("garden"), access.AsUser("alice"), access.AsUser("bob")
	if err := wk.SpaceArchiveOp(bob, "garden", true); err == nil {
		t.Fatal("bob, who writes in it, archived it")
	}
	if err := wk.SpaceArchiveOp(alice, "garden", true); err != nil {
		t.Fatal(err)
	}
	for _, u := range []access.Asker{alice, bob} {
		if !wk.Sees(p, u) || wk.Writes(p, u) || wk.CanWrite(u, "spaces/garden/beds") || wk.CanWrite(u, "spaces/garden/AGENTS") ||
			wk.MayWriteTasksAt(u, p) == nil || wk.OwnsTasksAt(u, p) {
			t.Errorf("%s: sees %v, writes %v", u.Name, wk.Sees(p, u), wk.Writes(p, u))
		}
		if why := wk.ReadOnlyWhy(u, "spaces/garden/beds").String(); !strings.Contains(why, "The garden is archived") {
			t.Errorf("%s is told %q", u.Name, why)
		}
	}
	if !wk.OwnedBy(p, alice) || !wk.ManagesSpace(alice, "garden") || wk.ManagesSpace(bob, "garden") {
		t.Error("its owner doesn't manage it, or bob does")
	}
	if slices.Contains(wk.MenuSpaces(bob), "garden") || !slices.Contains(wk.SpacesFor(bob), "garden") {
		t.Error("in the Spaces menu, or out of what bob's spaces are by name")
	}
	if err := wk.SpaceArchiveOp(alice, "garden", false); err != nil {
		t.Fatal(err)
	}
	if !wk.Writes(p, bob) || !wk.Writes(p, alice) || !wk.OwnedBy(p, alice) || wk.OwnedBy(p, bob) {
		t.Error("Unarchive didn't give the roles back as they were")
	}
	if err := wk.SpaceArchiveOp(access.AsUser("dana"), place.MainSpaceName, true); err == nil {
		t.Error("the main space archived")
	}
}

// A space's file whose archived can't be read is no one's, as any file
// that can't be read: no one sees or writes there.
func TestAnArchivedThatCantBeReadOpensNothing(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	writeSpace(t, wk, "garden", "members = alice:owns, bob:writes\narchived = maybe\n")
	for _, u := range []access.Asker{access.AsUser("alice"), access.AsUser("bob")} {
		if p := access.SpacePlace("garden"); wk.Sees(p, u) || wk.Writes(p, u) {
			t.Errorf("%s is in it", u.Name)
		}
	}
}

// Restoring an ended space that was archived brings it back archived: its
// question says its people will read it again, not that they write in it
// as before, and its row comes back under Archived.
func TestRestoringAnArchivedSpaceSaysItComesBackArchived(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	writeSpace(t, wk, "yard", "title = Yard\nended = yes\narchived = yes\nmembers = alice:owns, bob\n")
	wk.TakeSpacesNow()
	sp, _ := wk.Space("yard")
	ask, _ := wk.restoreAsk(access.AsUser("alice"), sp)
	if want := msgSpaceRestoreArchivedAsk.With("Yard", "alice, bob"); ask.String() != want.String() || strings.Contains(ask.String(), "write in it") {
		t.Errorf("asks %q", ask)
	}
}

// A tag on a task of an ended space is no tag in use to its members
// (SeesTasksAt): a member's rename of their own #foo to #zebra, which only
// a closed task carries, isn't told that #zebra is in use, as someone
// outside the space isn't, and leaves the closed task as it was.
func TestATagOfAClosedTaskIsNoneInUse(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	ref, err := wk.CreateListOp(access.AsUser("alice"), "beds", false, false, "garden", "")
	if err != nil {
		t.Fatal(err)
	}
	closed := jsonobj.Obj{}
	closed.Set("title", "Water")
	closed.Set("tags", []string{"zebra"})
	closed.Set("list", ref)
	own := jsonobj.Obj{}
	own.Set("title", "Sow")
	own.Set("tags", []string{"foo"})
	for _, data := range []jsonobj.Obj{closed, own} {
		if _, err := wk.CreateTask(access.AsUser("alice"), data, "Create task"); err != nil {
			t.Fatal(err)
		}
	}
	writeSpace(t, wk, "garden", "title = The garden\nmembers = alice:owns, bob:writes\nended = true\n")
	file := filepath.Join(wk.TaskFiles.Dir(taskmodel.SpaceOwner("garden")), "lists", "beds", "tasks.json")
	before, _ := os.ReadFile(file)
	if _, err := wk.RenameTagOp(access.AsUser("alice"), "foo", "zebra", false, ""); err != nil {
		t.Errorf("alice's rename: %v", err)
	}
	if after, _ := os.ReadFile(file); len(before) == 0 || string(after) != string(before) {
		t.Errorf("the closed task changed:\n%s", after)
	}
}

// A page's rename re-points the links in an ended space's closed tasks
// too, so a task Restore brings back still leads to the page; the renamer
// is told nothing of it (the files the rename names to them, their own
// commit), since nobody sees those tasks while the space is ended.
func TestARenameRepointsClosedTasksUnseen(t *testing.T) {
	t.Parallel()
	wk := gitOpsWiki(t)
	alice := access.AsUser("alice")
	putTestFile(t, wk, "notes.md", "# Notes\n")
	mustDo(t, wk.GitCommit("alice", "Save", filepath.Join(wk.Cfg.Data, "notes.md")))
	ref, err := wk.CreateListOp(alice, "beds", false, false, "garden", "")
	if err != nil {
		t.Fatal(err)
	}
	data := jsonobj.Obj{}
	data.Set("title", "Rake [[notes]]")
	data.Set("list", ref)
	task, err := wk.CreateTask(alice, data, "Create task")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := endIt(t, wk, alice, "garden", SpacePagesDelete, "", ""); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(wk.TaskFiles.Dir(taskmodel.SpaceOwner("garden")), "lists", "beds", "tasks.json")
	changed, _, err := wk.RenamePageOp(alice, "notes", "notes2", "", yesTo(wk, alice, "notes", "notes2"))
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(changed, file) {
		t.Errorf("the renamer is told of the closed task file: %v", changed)
	}
	if text, _ := os.ReadFile(file); !strings.Contains(string(text), "[[notes2]]") {
		t.Errorf("the closed task's link isn't re-pointed:\n%s", text)
	}
	if mine := gitOut(wk, "log", "-1", "--author=alice", "--format=%s", "--name-only"); strings.Contains(mine, "_tasks") {
		t.Errorf("the renamer's commit holds the closed task file:\n%s", mine)
	}
	if err := wk.RestoreSpaceOp(alice, "garden", restoreSpaceYes(wk, alice, "garden")); err != nil {
		t.Fatal(err)
	}
	wk.TakeSpacesNow()
	if got := wk.FindTasks(alice, task.ID); len(got) != 1 || got[0].Title != "Rake [[notes2]]" {
		t.Errorf("restored: %+v", got)
	}
}

// An ended space's task files are closed in its past
// (spaces/<name>/_tasks/): its members read them while it is open, not
// once it is ended. What the history holds in groups/<name>/_tasks/ is
// read as any main-space path, not the space's: the end changes nothing
// of it.
func TestAnEndedSpacesTaskFilesAreClosedInItsPast(t *testing.T) {
	t.Parallel()
	wk := gitOpsWiki(t)
	const id = "d9a38915-4ade-4ed2-a753-cba3d8032aff"
	files := []string{"spaces/garden/_tasks/tasks.json", "spaces/garden/_tasks/files/" + id + "/a.txt"}
	mainFiles := []string{"groups/garden/_tasks/tasks.json", "groups/garden/_tasks/files/" + id + "/a.txt"}
	bob := access.AsUser("bob")
	before := map[string]bool{}
	for _, rel := range mainFiles {
		before[rel] = wk.CanSeeInHistory(bob, rel)
	}
	for _, ended := range []bool{false, true} {
		text := "title = The garden\nmembers = alice:owns, bob:writes\n"
		if ended {
			text += "ended = true\n"
		}
		writeSpace(t, wk, "garden", text)
		for _, rel := range files {
			if got := wk.CanSeeInHistory(bob, rel); got == ended {
				t.Errorf("ended %v: bob sees %s in the history: %v", ended, rel, got)
			}
		}
		for _, rel := range mainFiles {
			if got := wk.CanSeeInHistory(bob, rel); got != before[rel] {
				t.Errorf("ended %v: bob sees %s in the history: %v, before the space's file %v", ended, rel, got, before[rel])
			}
		}
	}
}
