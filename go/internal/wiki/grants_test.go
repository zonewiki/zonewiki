package wiki

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"zonewiki/internal/settingsfile"
)

// A user taken out of the settings file while Zonewiki was down loses
// their connections at the start, as with a reload: the start has no set
// before to miss them from, and else they came alive again for a user
// later made under that name.
func TestAUserRemovedWhileDownLosesTheirConnectionsAtStart(t *testing.T) {
	bob := "[user bob]\npassword = " + HashPassword("bob-pw") + "\nrole = admin\n"
	wk, path := configWiki(t, "[user alice]\npassword = "+HashPassword("alice-pw")+"\n"+bob)
	for _, user := range []string{"alice", "bob"} {
		if _, _, err := wk.NewGrant(user, "C", HashToken("c"), "client.example", Less{}, func(string) bool { return true }); err != nil {
			t.Fatal(err)
		}
	}
	if err := settingsfile.Write(path, bob); err != nil {
		t.Fatal(err)
	}
	f, err := ReadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings(f)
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
// (MissingUsers: restore it from a backup); it ends no connection before,
// else every assistant had to connect again once the file was back; nor
// an admin's welcome link. So with a history git can't read (a commit's
// object lost): that is no history without users, the start is refused
// with git's error.
func TestAStartWithoutTheSettingsFileOfAWikiWithUsersEndsNoConnection(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for _, broken := range []bool{false, true} {
		t.Run(fmt.Sprint("history broken ", broken), func(t *testing.T) { startWithoutTheSettingsFile(t, broken) })
	}
}

func startWithoutTheSettingsFile(t *testing.T, broken bool) {
	wk, path := configWiki(t, "[user alice]\npassword = "+HashPassword("alice-pw")+"\nrole = admin\n")
	if _, err := wk.MakeLink(wk.Settings(), "invite", "carol", RoleEditor, "alice"); err != nil {
		t.Fatal(err)
	}
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	page := filepath.Join(wk.Cfg.Data, "p.md")
	if err := os.WriteFile(page, []byte("p\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	wk.GitCommit("alice", "By alice", page)
	if _, _, err := wk.NewGrant("alice", "C", HashToken("c"), "client.example", Less{}, func(string) bool { return true }); err != nil {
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
	s, err := LoadSettings(nil)
	if err != nil {
		t.Fatal(err)
	}
	wk.StartFromSettings(s)
	if err := wk.MissingUsers(); err == nil || broken != strings.Contains(err.Error(), "bad object") {
		t.Fatalf("the start isn't refused (with git's error if it failed): %v", err)
	}
	if grants, _ := wk.ReadGrants(); len(grants) != 1 {
		t.Errorf("connections left: %+v", grants)
	}
	if links, _ := wk.ReadLinks(); len(links) != 1 {
		t.Errorf("links left: %+v", links)
	}
}

// A grants file that can't be read (half-written by hand) is left as it is
// by the start's end of the connections of who is no user: nothing
// removed, nothing written over.
func TestAStartLeavesAnUnreadableGrantsFileAsItIs(t *testing.T) {
	wk, _ := configWiki(t, "[user bob]\npassword = "+HashPassword("bob-pw")+"\n")
	half := `[{"id": "C", "user": "alice", "client": "C"`
	if err := os.WriteFile(wk.grantsPath(), []byte(half), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.StartFromSettings(wk.Settings())
	if b, _ := os.ReadFile(wk.grantsPath()); string(b) != half {
		t.Errorf("grants file now %q", b)
	}
}

// A connection whose user was allowed just before a reload took their
// removal, and that is written while the reload's end of the gone users'
// connections runs, is ended by it too: else it lived on until the next
// change of the settings.
func TestAConnectionWrittenWhileTheGoneUsersAreEndedIsEndedToo(t *testing.T) {
	wk, _ := configWiki(t, "[user alice]\npassword = "+HashPassword("alice-pw")+"\n")
	without, err := LoadSettings(nil)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	may := func(string) bool {
		// Allowed under the set before; the end of the gone users'
		// connections starts before this connection is written.
		go func() { wk.endGoneUsersGrants(without); close(done) }()
		select {
		case <-done:
		case <-time.After(300 * time.Millisecond):
		}
		return true
	}
	if _, _, err := wk.NewGrant("alice", "C", HashToken("c"), "client.example", Less{}, may); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the end of the gone users' connections never ran")
	}
	if grants, _ := wk.ReadGrants(); len(grants) != 0 {
		t.Errorf("connections left: %+v", grants)
	}
}

// A link made by an admin whose request was judged under the set before,
// and written after their demotion took effect (a request that ran past
// DrainWait), isn't made: else it outlived the end of the former admins'
// links (endFormerAdminsLinks), and came back if they were made admin
// again.
func TestALinkWrittenAfterItsMakersDemotionTookEffectIsNotMade(t *testing.T) {
	wk, _ := configWiki(t, "[user alice]\npassword = "+HashPassword("alice-pw")+"\nrole = admin\n"+
		"[user bob]\npassword = "+HashPassword("bob-pw")+"\nrole = admin\n")
	before := wk.Settings()
	after := *before
	after.Users = map[string]*User{"bob": before.Users["bob"]}
	wk.betweenRequests(&after)
	if _, err := wk.MakeLink(before, "invite", "carol", RoleEditor, "alice"); err == nil {
		t.Error("a link of who is no admin any more was made")
	}
	if links, _ := wk.ReadLinks(); len(links) != 0 {
		t.Errorf("links: %+v", links)
	}
}
