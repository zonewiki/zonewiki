package wiki

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// grantsNamed: wk's folder says the wiki is named, as its naming's last
// step does (NoteFormat): configWiki makes the folder and its lists, and
// runs no naming.
func grantsNamed(t *testing.T, wk *Wiki) {
	t.Helper()
	if err := wk.Store.NoteFormat(); err != nil {
		t.Fatal(err)
	}
}

// grantsLaterStart: the start of another process on wk's folder, its
// settings file now holding text; the wiki named before (grantsNamed), as a
// start that names it ends every connection of before; share links on or off
// as they were.
func grantsLaterStart(t *testing.T, wk *Wiki, text string) *Wiki {
	t.Helper()
	grantsNamed(t, wk)
	wk.Settle()
	shares := wk.Store.Cfg.ShareLinks
	wk, err := NewWikiIn(wk.Store.Cfg.Data, nil, text)
	if err != nil {
		t.Fatal(err)
	}
	wk.Store.Cfg.ShareLinks = shares
	t.Cleanup(wk.Settle)
	if kind := wk.StartFromSettings(wk.Store.Settings()); kind != store.Named {
		t.Fatalf("the start took the wiki as %v, not as one with users", kind)
	}
	return wk
}

// A user taken out of the settings file while Zonewiki was down loses
// their connections at the start, as with a reload: the start has no set
// before to miss them from, and else they came alive again for a user
// later made under that name.
func TestAUserRemovedWhileDownLosesTheirConnectionsAtStart(t *testing.T) {
	bob := "[user bob]\npassword = " + people.HashPassword("bob-pw") + "\nrole = admin\n"
	wk, _ := configWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n"+bob)
	for _, user := range []string{"alice", "bob"} {
		if _, _, err := wk.Access.NewGrant(user, "C", people.HashToken("c"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
			t.Fatal(err)
		}
	}
	wk = grantsLaterStart(t, wk, bob)
	grants, _ := wk.Access.ReadGrants()
	if len(grants) != 1 || grants[0].User != "bob" {
		t.Errorf("connections left: %+v", grants)
	}
}

// An invite whose name was made a user by hand while Zonewiki was down ends
// at the start, as with a reload; who is no user yet keeps theirs, also one
// who was taken out meanwhile: the start can't tell them apart.
func TestAnInviteOfAUserAddedWhileDownEndsAtStart(t *testing.T) {
	alice := "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\nrole = admin\n"
	wk, _ := configWiki(t, alice)
	for _, name := range []string{"bob", "carol"} {
		if _, err := wk.Spaces.MakeLink(wk.Store.Settings(), "invite", name, people.RoleEditor, "alice"); err != nil {
			t.Fatal(err)
		}
	}
	wk = grantsLaterStart(t, wk, alice+"[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	if links, err := wk.Spaces.ReadLinks(); err != nil || len(links) != 1 || links[0].User != "carol" {
		t.Errorf("links left: %+v, %v; want carol's alone", links, err)
	}
}

// A start without the settings file of a wiki that had users is refused
// (StartKind: restore it from a backup, as its users' spaces are there);
// it ends no connection before, else every assistant had to connect again
// once the file was back; nor an admin's welcome link. Zonewiki's own
// start, in a child process (the refusal ends it), so a sweep moved above
// the refusal is seen.
func TestAStartWithoutTheSettingsFileOfAWikiWithUsersEndsNoConnection(t *testing.T) {
	wk, path := configWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n")
	grantsNamed(t, wk)
	if _, err := wk.Spaces.MakeLink(wk.Store.Settings(), "invite", "carol", people.RoleEditor, "alice"); err != nil {
		t.Fatal(err)
	}
	writeTestPage(t, wk, "~/alice/home/p.md")
	if _, _, err := wk.Access.NewGrant("alice", "C", people.HashToken("c"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	wk.Settle()
	if out, err := startKindChildRun(wk.Store.Cfg.Data); err == nil || !strings.Contains(out, "the users' file is lost") {
		t.Fatalf("the start isn't refused: %v\n%s", err, out)
	}
	if grants, _ := wk.Access.ReadGrants(); len(grants) != 1 {
		t.Errorf("connections left: %+v", grants)
	}
	if links, _ := wk.Spaces.ReadLinks(); len(links) != 1 {
		t.Errorf("links left: %+v", links)
	}
}

// startKindChild: set in the environment of Zonewiki's start run in a
// child process of the test binary (startKindChildRun), where a refusal
// ends the process (Fatal).
const startKindChild = "ZONE_TEST_START_CHILD"

// startKindChildRun: Zonewiki's start of the wiki in dir as main makes it
// (OpenFolder, StartFromSettings, MakeReady), in a child process; its output and
// error (a refused start: exit status 1). env: more of its environment.
func startKindChildRun(dir string, env ...string) (string, error) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestStartKindChild$", "-test.count=1", "-test.v")
	cmd.Env = append(append(os.Environ(), startKindChild+"=1", "ZONE_DATA="+dir), env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// TestStartKindChild: the start of startKindChildRun, only in its child
// process.
func TestStartKindChild(t *testing.T) {
	if os.Getenv(startKindChild) == "" {
		return
	}
	wk := NewWiki()
	wk.MakeReady(wk.StartFromSettings(wk.OpenFolder(false)))
}

// A grants file that can't be read (half-written by hand) is left as it is
// by the start's end of the connections of who is no user: nothing
// removed, nothing written over.
func TestAStartLeavesAnUnreadableGrantsFileAsItIs(t *testing.T) {
	bob := "[user bob]\npassword = " + people.HashPassword("bob-pw") + "\n"
	wk, _ := configWiki(t, bob)
	half := `[{"id": "C", "user": "alice", "client": "C"`
	if err := os.WriteFile(wk.Access.GrantsPath(), []byte(half), 0o600); err != nil {
		t.Fatal(err)
	}
	wk = grantsLaterStart(t, wk, bob)
	if b, _ := os.ReadFile(wk.Access.GrantsPath()); string(b) != half {
		t.Errorf("grants file now %q", b)
	}
}
