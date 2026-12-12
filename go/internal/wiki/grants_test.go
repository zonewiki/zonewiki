package wiki

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/store"

	"zonewiki/internal/settingsfile"
)

// A user taken out of the settings file while Zonewiki was down loses
// their connections at the start, as with a reload: the start has no set
// before to miss them from, and else they came alive again for a user
// later made under that name.
func TestAUserRemovedWhileDownLosesTheirConnectionsAtStart(t *testing.T) {
	bob := "[user bob]\npassword = " + people.HashPassword("bob-pw") + "\nrole = admin\n"
	wk, path := configWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n"+bob)
	if _, err := wk.WriteWikiFormat(store.SpacesFormat); err != nil { // named: one named now ends every user's
		t.Fatal(err)
	}
	for _, user := range []string{"alice", "bob"} {
		if _, _, err := wk.NewGrant(user, "C", people.HashToken("c"), "client.example", Less{}, func(string) bool { return true }); err != nil {
			t.Fatal(err)
		}
	}
	if err := settingsfile.Write(path, bob); err != nil {
		t.Fatal(err)
	}
	f, err := people.ReadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	wk.StartFromSettings(s)
	grants, _ := wk.ReadGrants()
	if len(grants) != 1 || grants[0].User != "bob" {
		t.Errorf("connections left: %+v", grants)
	}
}

// A start without the settings file of a wiki that had users is refused
// (StartKind: restore it from a backup); it ends no connection before,
// else every assistant had to connect again once the file was back; nor
// an admin's welcome link. So with a history git can't read (a commit's
// object lost): that is no history without users, the start is refused
// with git's error. Zonewiki's own start, in a child process (the refusal
// ends it), so a sweep moved above the refusal is seen.
func TestAStartWithoutTheSettingsFileOfAWikiWithUsersEndsNoConnection(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for _, broken := range []bool{false, true} {
		t.Run(fmt.Sprint("history broken ", broken), func(t *testing.T) { startWithoutTheSettingsFile(t, broken) })
	}
}

func startWithoutTheSettingsFile(t *testing.T, broken bool) {
	wk, path := configWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n")
	if _, err := wk.MakeLink(wk.Settings(), "invite", "carol", people.RoleEditor, "alice"); err != nil {
		t.Fatal(err)
	}
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.WriteWikiFormat(store.FirstFormat); err != nil { // a wiki from before format 2: its history is asked
		t.Fatal(err)
	}
	page := filepath.Join(wk.Cfg.Data, "p.md")
	if err := os.WriteFile(page, []byte("p\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	wk.GitCommit("alice", "By alice", page)
	if _, _, err := wk.NewGrant("alice", "C", people.HashToken("c"), "client.example", Less{}, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if broken {
		head := strings.TrimSpace(wk.RunGit("rev-parse", "HEAD").Stdout)
		if err := os.Remove(filepath.Join(wk.Cfg.Data, ".git", "objects", head[:2], head[2:])); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	wk.Settle()
	refusal := map[bool]string{false: "alice made changes", true: "bad object"}[broken]
	if out, err := startKindChildRun(wk.Cfg.Data); err == nil || !strings.Contains(out, refusal) {
		t.Fatalf("the start isn't refused (with git's error if it failed): %v\n%s", err, out)
	}
	if grants, _ := wk.ReadGrants(); len(grants) != 1 {
		t.Errorf("connections left: %+v", grants)
	}
	if links, _ := wk.ReadLinks(); len(links) != 1 {
		t.Errorf("links left: %+v", links)
	}
}

// startKindChild: set in the environment of Zonewiki's start run in a
// child process of the test binary (startKindChildRun), where a refusal
// ends the process (Fatal).
const startKindChild = "ZONE_TEST_START_CHILD"

// startKindChildRun: Zonewiki's start of the wiki in dir as main makes it
// (OpenFolder, StartFromSettings), in a child process; its output and
// error (a refused start: exit status 1).
func startKindChildRun(dir string) (string, error) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestStartKindChild$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), startKindChild+"=1", "ZONE_DATA="+dir)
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
	wk.StartFromSettings(wk.OpenFolder(false))
}

// A grants file that can't be read (half-written by hand) is left as it is
// by the start's end of the connections of who is no user: nothing
// removed, nothing written over.
func TestAStartLeavesAnUnreadableGrantsFileAsItIs(t *testing.T) {
	wk, _ := configWiki(t, "[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	half := `[{"id": "C", "user": "alice", "client": "C"`
	if err := os.WriteFile(wk.GrantsPath(), []byte(half), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.WriteWikiFormat(store.SpacesFormat); err != nil { // named: a naming start stops instead
		t.Fatal(err)
	}
	wk.StartFromSettings(wk.Settings())
	if b, _ := os.ReadFile(wk.GrantsPath()); string(b) != half {
		t.Errorf("grants file now %q", b)
	}
}

// A link made by an admin whose request was judged under the set before,
// and written after their demotion took effect (a request that ran past
// DrainWait), isn't made: else it outlived the end of the former admins'
// links (EndFormerAdminsLinks), and came back if they were made admin
// again.
func TestALinkWrittenAfterItsMakersDemotionTookEffectIsNotMade(t *testing.T) {
	wk, _ := configWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n"+
		"[user bob]\npassword = "+people.HashPassword("bob-pw")+"\nrole = admin\n")
	before := wk.Settings()
	after := *before
	after.Users = map[string]*User{"bob": before.Users["bob"]}
	wk.BetweenRequests(&after)
	if _, err := wk.MakeLink(before, "invite", "carol", people.RoleEditor, "alice"); err == nil {
		t.Error("a link of who is no admin any more was made")
	}
	if links, _ := wk.ReadLinks(); len(links) != 0 {
		t.Errorf("links: %+v", links)
	}
}

// The same for the links file and the end of the former admins' links.
func TestTheEndOfTheFormerAdminsLinksLogsAnUnreadableFile(t *testing.T) {
	wk, _ := configWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n")
	if err := os.MkdirAll(wk.linksPath(), 0o700); err != nil {
		t.Fatal(err)
	}
	without, err := people.LoadSettings(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := stderrOf(t, func() { wk.EndFormerAdminsLinks(nil, without) }); !strings.Contains(got, "ending the links of who is no admin any more: reading the links:") {
		t.Errorf("log: %q", got)
	}
}

// endingsRemovedWhileUnreadable: the file at path unreadable (a directory
// in its place) while sweep runs, then readable again as it was.
func endingsRemovedWhileUnreadable(t *testing.T, path string, sweep func()) {
	t.Helper()
	if err := os.Rename(path, path+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	stderrOf(t, sweep)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".aside", path); err != nil {
		t.Fatal(err)
	}
}

// The same for the links of an admin demoted while the links file couldn't
// be read and made admin again before any other change.
func TestALinkOfAnAdminDemotedWhileUnreadableEndsWhenMadeAdminAgain(t *testing.T) {
	wk, _ := configWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\nrole = admin\n")
	admin := wk.Settings()
	token, err := wk.MakeLink(admin, "invite", "carol", "editor", "bob")
	if err != nil {
		t.Fatal(err)
	}
	demoted := *admin
	bob := *admin.Users["bob"]
	bob.Role = people.RoleEditor
	demoted.Users = map[string]*User{"alice": admin.Users["alice"], "bob": &bob}
	endingsRemovedWhileUnreadable(t, wk.linksPath(), func() { wk.EndFormerAdminsLinks(admin, &demoted) })
	wk.EndFormerAdminsLinks(&demoted, admin)
	if l := wk.FindLink(token); l != nil {
		t.Errorf("bob's old link opens again: %+v", l)
	}
}
